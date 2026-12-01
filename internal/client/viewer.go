package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"prognext/internal/e2e"
	"prognext/internal/filexfer"
	"prognext/internal/netx"
	"prognext/internal/proto"
	"prognext/internal/rec"
	"prognext/internal/srvproto"
	"prognext/internal/win"
)

// Viewer bir uzak bilgisayara bağlantıyı yürütür ve yerel arayüze (tarayıcı) köprü kurar.
type Viewer struct {
	Cfg      *Config
	TargetID string
	WTS      uint32 // istenen Windows oturumu (RDP); 0 = konsol
	Password string

	ch       *e2e.Channel
	ctx      context.Context
	cancel   context.CancelFunc
	peerName string

	uiMu sync.Mutex
	ui   *websocket.Conn
	// arayüz bağlanmadan önce gelen olaylar
	early [][]byte

	frames       atomic.Int64
	h264Frames   atomic.Int64
	direct       atomic.Bool // oturum doğrudan (P2P) bağlantı üzerinden mi
	directAddr   string
	videoBytes   atomic.Int64
	clipOn       atomic.Bool
	clipSeq      atomic.Uint32
	clip         clipState
	opt          Options
	parent       context.Context
	code2fa      chan string
	recMu        sync.Mutex
	rec          *rec.Recorder
	hostNoRecord bool // karşı taraf kayda izin vermiyor (recMu ile)
	perms        proto.Perms

	setMu        sync.Mutex
	lastScreen   int
	lastCodec    string // arayüzün istediği kodlayıcı ("h264" / "jpeg")
	lastQuality  int
	settingsSent bool
	sentFPS      atomic.Int32
	nextXfer     atomic.Uint32
	recv         filexfer.Receiver

	waitMu  sync.Mutex
	waiters map[uint32]chan proto.FileResult
	xferMu  sync.Mutex
	xfers   map[uint32]context.CancelFunc
}

type uiMsg map[string]any

// toUI arayüze JSON olay gönderir.
func (v *Viewer) toUI(m uiMsg) {
	b, _ := json.Marshal(m)
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	if v.ui == nil {
		v.early = append(v.early, b)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v.ui.Write(ctx, websocket.MessageText, b)
}

func (v *Viewer) toUIBinary(b []byte) error {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	v.frames.Add(1)
	if v.ui == nil {
		return errors.New("arayüz yok")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return v.ui.Write(ctx, websocket.MessageBinary, b)
}

// Frames alınan video karesi sayısı.
func (v *Viewer) Frames() int64 { return v.frames.Load() }

// H264Frames gelen H.264 kare sayısı; VideoBytes gelen görüntü verisi (bayt). Sınamalar içindir.
func (v *Viewer) H264Frames() int64 { return v.h264Frames.Load() }
func (v *Viewer) VideoBytes() int64 { return v.videoBytes.Load() }

// Direct oturum doğrudan (P2P) bağlantı üzerinden mi.
func (v *Viewer) Direct() bool { return v.direct.Load() }

// Events arayüz bağlanmadan biriken olaylar (test/teşhis için).
func (v *Viewer) Events() []string {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	out := make([]string, len(v.early))
	for i, b := range v.early {
		out[i] = string(b)
	}
	return out
}

// Command arayüz komutu çalıştırır (test için).
func (v *Viewer) Command(js string) {
	var c uiCmd
	if json.Unmarshal([]byte(js), &c) == nil {
		v.handleUI(c)
	}
}

func (v *Viewer) status(s string) { v.toUI(uiMsg{"t": "status", "text": s}) }

// Run bağlantıyı kurar ve oturum bitene kadar bekler.
func (v *Viewer) Run(ctx context.Context) error {
	if v.parent == nil {
		v.parent = ctx
	}
	v.code2fa = make(chan string, 1)
	v.ch = nil
	v.ctx, v.cancel = context.WithCancel(ctx)
	defer v.cancel()
	v.waiters = map[uint32]chan proto.FileResult{}
	v.xfers = map[uint32]context.CancelFunc{}
	v.opt = v.Cfg.Opt // görüntüleyici süreci ayarları açılışta zaten diskten okur
	v.clipOn.Store(!v.opt.NoClipSync)

	err := v.connect()
	if err != nil {
		v.toUI(uiMsg{"t": "closed", "reason": err.Error()})
		return err
	}
	if v.perms.Clipboard {
		go v.clipboardLoop()
	}
	go v.watchFPS()
	if v.opt.KeepAwake {
		go keepAwakeWhile(v.ctx)
	}
	if v.opt.RecordOutgoing && v.perms.Record {
		v.startRecording()
	}
	err = v.readLoop()
	v.stopRecording()
	reason := "bağlantı kapandı"
	restarting := false
	var bye *byeError
	if errors.As(err, &bye) {
		reason, restarting = bye.reason, bye.restart
	} else if err != nil && !errors.Is(err, context.Canceled) {
		reason = "bağlantı kesildi: " + err.Error()
	}
	v.toUI(uiMsg{"t": "closed", "reason": reason, "restarting": restarting})
	return nil
}

func (v *Viewer) connect() error {
	cfg := v.Cfg
	if cfg.Server == "" {
		return errors.New("sunucu adresi ayarlanmadı (Ayarlar)")
	}
	v.status("Sunucuya bağlanılıyor…")
	srv := netx.Server{Addr: cfg.Server, Pin: cfg.Pin, Proxy: cfg.Proxy}
	h := http.Header{}
	if cfg.Token != "" {
		h.Set("Authorization", "Bearer "+cfg.Token)
	}
	h.Set("X-Client-Name", cfg.ClientName)
	dctx, cancel := context.WithTimeout(v.ctx, 20*time.Second)
	q := url.Values{"target": {v.TargetID}}
	if !v.Cfg.Opt.NoP2P {
		q.Set("p2p", "1")
	}
	if v.WTS != 0 {
		q.Set("wts", strconv.FormatUint(uint64(v.WTS), 10))
	}
	conn, err := srv.Dial(dctx, srvproto.PathConnect, q, h)
	cancel()
	if err != nil {
		return err
	}
	v.status("Karşı taraf bekleniyor…")
	wctx, wcancel := context.WithTimeout(v.ctx, 40*time.Second)
	defer wcancel()
	first, err := conn.ReadMsg(wctx)
	if err != nil {
		var ce websocket.CloseError
		if errors.As(err, &ce) && ce.Reason != "" {
			return errors.New(ce.Reason)
		}
		return err
	}
	var peer srvproto.Msg
	if json.Unmarshal(first, &peer) != nil || peer.Type != "peer" || len(peer.PubKey) != ed25519.PublicKeySize {
		return errors.New("sunucudan geçersiz yanıt")
	}
	if known, ok := cfg.KnownPeers[v.TargetID]; ok && !bytes.Equal(known, peer.PubKey) {
		return fmt.Errorf("UYARI: %s kimliğinin anahtarı değişmiş (eski %s, yeni %s). Cihaz yeniden kurulduysa Ayarlar > Bilinen cihazları temizle.",
			v.TargetID, e2e.Fingerprint(known), e2e.Fingerprint(peer.PubKey))
	}
	v.peerName = peer.Hostname
	// Doğrudan (P2P) yol: aynı ağdaysa röle yerine doğrudan bağlan. Röle açık kalır (oturumun
	// bitişini ve sunucu günlüğünü o belirler); başarısız olursa röle kullanılır.
	var transport e2e.Transport = conn
	v.direct.Store(false)
	if len(peer.Direct) > 0 && peer.DirectToken != "" {
		v.status("Doğrudan bağlantı deneniyor…")
		if dc, addr, err := netx.DialDirect(wctx, peer.Direct, peer.DirectToken, 1500*time.Millisecond); err == nil {
			transport = dc
			v.direct.Store(true)
			v.directAddr = addr
			go func() { // röle kapanınca (karşı taraf / sunucu kesti) oturumu bitir
				for {
					if _, err := conn.ReadMsg(v.ctx); err != nil {
						dc.Close()
						v.cancel()
						return
					}
				}
			}()
			go func() { <-v.ctx.Done(); dc.Close() }()
		}
	}
	v.status("Şifreli kanal kuruluyor…")
	ch, err := e2e.ClientHandshake(wctx, transport, ed25519.PublicKey(peer.PubKey))
	if err != nil {
		return err
	}
	m, err := ch.Recv(wctx)
	if err != nil {
		return err
	}
	t, body, _ := proto.Split(m)
	if t == proto.TAuthResult { // karşı taraf parola sormadan reddetti (IP listesi vb.)
		var res proto.AuthResult
		json.Unmarshal(body, &res)
		return errors.New(firstNonEmpty(res.Error, "karşı taraf bağlantıyı reddetti"))
	}
	var chal proto.AuthChallenge
	if t != proto.TAuthChallenge || json.Unmarshal(body, &chal) != nil {
		return errors.New("geçersiz kimlik doğrulama isteği")
	}
	if chal.ArgonM > e2e.MaxArgonM || chal.ArgonT > e2e.MaxArgonT || chal.ArgonP == 0 || chal.ArgonP > 8 || len(chal.Salts) > 4 {
		return errors.New("karşı tarafın parola ayarları kabul edilemez")
	}
	if len(chal.Salts) == 0 {
		return errors.New("karşı tarafta parola tanımlı değil (gözetimsiz erişim için kalıcı parola belirlenmeli)")
	}
	v.status("Parola doğrulanıyor…")
	resp := proto.AuthResponse{ClientName: cfg.ClientName, ClientUser: cfg.Username}
	for _, s := range chal.Salts {
		k := e2e.PasswordKey(v.Password, s, chal.ArgonT, chal.ArgonM, chal.ArgonP)
		resp.Proofs = append(resp.Proofs, e2e.Proof(k, ch.TH))
	}
	if err := ch.Send(wctx, proto.MustEncode(proto.TAuthResponse, resp)); err != nil {
		return err
	}
	v.status("Karşı tarafın onayı bekleniyor…")
	m, err = ch.Recv(v.ctx) // onay penceresi uzun sürebilir
	if err != nil {
		return err
	}
	t, body, _ = proto.Split(m)
	if t == proto.TAuth2FA { // karşı tarafta iki faktörlü doğrulama açık
		v.toUI(uiMsg{"t": "need2fa"})
		var code string
		select {
		case code = <-v.code2fa:
		case <-time.After(3 * time.Minute):
			return errors.New("iki faktörlü doğrulama kodu girilmedi")
		case <-v.ctx.Done():
			return v.ctx.Err()
		}
		v.status("Kod doğrulanıyor…")
		if err := ch.Send(v.ctx, proto.MustEncode(proto.TAuth2FACode, proto.Auth2FACode{Code: code})); err != nil {
			return err
		}
		if m, err = ch.Recv(v.ctx); err != nil {
			return err
		}
		t, body, _ = proto.Split(m)
	}
	var res proto.AuthResult
	if t != proto.TAuthResult || json.Unmarshal(body, &res) != nil {
		return errors.New("geçersiz yanıt")
	}
	if !res.OK {
		return errors.New(res.Error)
	}
	v.ch = ch
	v.perms = proto.Perms{Input: true, Clipboard: true, Files: true}
	if res.Perms != nil {
		v.perms = *res.Perms
	}
	if !v.perms.Clipboard {
		v.clipOn.Store(false)
	}
	if _, ok := cfg.KnownPeers[v.TargetID]; !ok {
		cfg.Update(func(c *Config) { c.KnownPeers[v.TargetID] = peer.PubKey })
	}
	name := v.peerName
	cfg.AddRecent(v.TargetID, name)
	home, _ := os.UserHomeDir()
	v.toUI(uiMsg{"t": "auth", "direct": v.direct.Load(), "screens": res.Screens, "service": res.Service, "host": chal.Hostname, "id": v.TargetID,
		"version": chal.Version, "fingerprint": e2e.Fingerprint(peer.PubKey), "local_home": home,
		"perms": v.perms, "clip_on": v.clipOn.Load(), "opt": map[string]any{
			"scale": v.opt.ViewStyle, "scroll": v.opt.ScrollStyle, "quality": v.opt.QualityValue(),
			"view_only": v.opt.ViewOnly, "hide_cursor": v.opt.HideCursor, "reverse_wheel": v.opt.ReverseWheel,
			"swap_buttons": v.opt.SwapButtons, "clip_files": !v.opt.NoClipFiles && v.perms.Files && v.perms.Clipboard,
			"show_stats": v.opt.ShowStats, "lock_after": v.opt.LockAfter, "theme": v.opt.Theme,
		}})
	return nil
}

func (v *Viewer) send(b []byte) error {
	if v.ch == nil {
		return errors.New("bağlı değil")
	}
	return v.ch.Send(v.ctx, b)
}

func (v *Viewer) sendJSON(t byte, x any) error {
	b, err := proto.Encode(t, x)
	if err != nil {
		return err
	}
	return v.send(b)
}

func (v *Viewer) readLoop() error {
	defer v.recv.CloseAll()
	for {
		m, err := v.ch.Recv(v.ctx)
		if err != nil {
			return err
		}
		t, body, err := proto.Split(m)
		if err != nil {
			continue
		}
		switch t {
		case proto.TVideo:
			v.videoBytes.Add(int64(len(m)))
			if r := v.recorder(); r != nil {
				recordTiles(r, body)
			}
			if err := v.toUIBinary(m); err != nil {
				// arayüz yoksa kareyi onayla ki akış durmasın
				hdr, _ := proto.DecodeVideoHeader(body)
				v.sendJSON(proto.TFrameAck, proto.FrameAck{Seq: hdr.Seq})
			}
		case proto.TVideoH264:
			v.h264Frames.Add(1)
			v.videoBytes.Add(int64(len(m)))
			if err := v.toUIBinary(m); err != nil && len(body) >= 4 {
				v.sendJSON(proto.TFrameAck, proto.FrameAck{Seq: binary.LittleEndian.Uint32(body)})
			}
		case proto.TAudio:
			v.toUIBinary(m) // arayüz Web Audio ile çalar
		case proto.TFileData:
			x, off, data, err := proto.DecodeFileData(body)
			if err == nil {
				if err := v.recv.Data(x, off, data); err != nil {
					v.recv.Cancel(x)
					v.sendJSON(proto.TFileCancel, proto.FileCancel{Xfer: x})
					if !v.signalEnd(x, err) {
						v.toUI(uiMsg{"t": "xfer", "id": x, "state": "error", "error": err.Error()})
					}
				}
			}
		case proto.TInfo:
			var i proto.Info
			if json.Unmarshal(body, &i) == nil {
				v.toUI(uiMsg{"t": "info", "screens": i.Screens, "desktop": i.Desktop, "capture": i.Capture, "codec": i.Codec})
			}
		case proto.TClipFiles:
			var c proto.ClipFiles
			if json.Unmarshal(body, &c) == nil && v.clipOn.Load() {
				go v.pullClip(c)
			}
		case proto.TClipText:
			var c proto.ClipText
			if json.Unmarshal(body, &c) == nil && v.clipOn.Load() {
				if err := win.SetClipboardText(c.Text); err == nil {
					v.clipSeq.Store(win.ClipboardSeq())
				}
			}
		case proto.TFileListResp:
			var r proto.FileListResp
			if json.Unmarshal(body, &r) == nil {
				v.toUI(uiMsg{"t": "filelist", "side": "remote", "req": r.Req, "path": r.Path, "entries": nz(r.Entries), "error": r.Error})
			}
		case proto.TFileResult:
			var r proto.FileResult
			if json.Unmarshal(body, &r) == nil {
				v.waitMu.Lock()
				w := v.waiters[r.Xfer]
				v.waitMu.Unlock()
				if w != nil {
					select {
					case w <- r:
					default:
					}
				}
			}
		case proto.TFileEnd:
			var e proto.FileEnd
			if json.Unmarshal(body, &e) == nil {
				err := v.recv.End(e)
				if v.signalEnd(e.Xfer, err) {
					continue
				}
				if err != nil {
					v.toUI(uiMsg{"t": "xfer", "id": e.Xfer, "state": "error", "error": err.Error()})
				} else {
					v.toUI(uiMsg{"t": "xfer", "id": e.Xfer, "state": "done"})
				}
			}
		case proto.TStatus:
			var st proto.Status
			if json.Unmarshal(body, &st) == nil {
				v.recMu.Lock()
				v.hostNoRecord = st.HostNoRecord
				v.recMu.Unlock()
				if st.HostNoRecord && v.recorder() != nil {
					v.stopRecording()
				}
				v.toUI(uiMsg{"t": "rstatus", "block_input": st.BlockInput, "privacy": st.Privacy, "error": st.Error,
					"host_no_audio": st.HostNoAudio, "host_no_input": st.HostNoInput, "host_no_record": st.HostNoRecord})
			}
		case proto.TTermOut:
			if len(body) >= 4 {
				id := binary.LittleEndian.Uint32(body)
				v.toUI(uiMsg{"t": "termout", "id": id, "data": strings.ToValidUTF8(string(body[4:]), "?")})
			}
		case proto.TTermEvent:
			var e proto.TermEvent
			if json.Unmarshal(body, &e) == nil {
				v.toUI(uiMsg{"t": "term", "id": e.ID, "opened": e.Opened, "exited": e.Exited, "user": e.User, "error": e.Error})
			}
		case proto.TSessions:
			var ss proto.Sessions
			if json.Unmarshal(body, &ss) == nil {
				v.toUI(uiMsg{"t": "sessions", "list": ss.List})
			}
		case proto.TBye:
			var b proto.Bye
			if json.Unmarshal(body, &b) == nil && b.Reason != "" {
				return &byeError{reason: b.Reason, restart: b.Restart}
			}
			return nil
		}
	}
}

func nz(e []proto.FileEntry) []proto.FileEntry {
	if e == nil {
		return []proto.FileEntry{}
	}
	return e
}

func (v *Viewer) clipboardLoop() {
	last := win.ClipboardSeq()
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-v.ctx.Done():
			return
		case <-t.C:
		}
		seq := win.ClipboardSeq()
		if seq == last {
			continue
		}
		last = seq
		if seq == v.clipSeq.Load() || !v.clipOn.Load() {
			continue
		}
		txt, err := win.ClipboardText()
		if err != nil || txt == "" || len(txt) > 4<<20 {
			continue
		}
		v.sendJSON(proto.TClipText, proto.ClipText{Text: txt})
	}
}

// ---- Arayüzden gelen komutlar ----

type uiCmd struct {
	Codec   string `json:"codec"`
	T       string `json:"t"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	B       int    `json:"b"`
	WY      int    `json:"wy"`
	WX      int    `json:"wx"`
	Code    string `json:"code"`
	Down    bool   `json:"down"`
	Seq     uint32 `json:"seq"`
	Screen  int    `json:"screen"`
	Quality int    `json:"quality"`
	FPS     int    `json:"fps"`
	On      bool   `json:"on"`
	Side    string `json:"side"`
	Path    string `json:"path"`
	To      string `json:"to"`
	Op      string `json:"op"`
	Req     uint32 `json:"req"`
	ID      uint32 `json:"id"`
	Remote  string `json:"remote"`
	Shell   string `json:"shell"`
	Data    string `json:"data"`
	Local   string `json:"local"`
}

func (v *Viewer) handleUI(c uiCmd) {
	switch c.T {
	case "mouse", "key", "cad":
		if v.opt.ViewOnly || !v.perms.Input {
			return
		}
	}
	switch c.T {
	case "mouse":
		v.sendJSON(proto.TMouse, proto.Mouse{X: c.X, Y: c.Y, Buttons: c.B, WheelY: c.WY, WheelX: c.WX})
	case "key":
		v.sendJSON(proto.TKey, proto.Key{Code: c.Code, Down: c.Down})
	case "ack":
		v.sendJSON(proto.TFrameAck, proto.FrameAck{Seq: c.Seq})
	case "settings":
		v.setMu.Lock()
		v.lastScreen, v.lastQuality, v.lastCodec, v.settingsSent = c.Screen, c.Quality, c.Codec, true
		v.setMu.Unlock()
		v.sendSettings()
	case "refresh":
		v.sendJSON(proto.TRefresh, struct{}{})
	case "cad":
		v.sendJSON(proto.TCtrlAltDel, struct{}{})
	case "clipsync":
		v.clipOn.Store(c.On && v.perms.Clipboard)
	case "close":
		v.Shutdown()
	case "ls":
		if c.Side == "remote" {
			v.sendJSON(proto.TFileList, proto.FileList{Req: c.Req, Path: c.Path})
		} else {
			go func() {
				es, err := filexfer.ListDir(c.Path)
				m := uiMsg{"t": "filelist", "side": "local", "req": c.Req, "path": c.Path, "entries": nz(es)}
				if err != nil {
					m["error"] = err.Error()
				}
				v.toUI(m)
			}()
		}
	case "fileop":
		op := proto.FileOp{Req: c.Req, Op: c.Op, Path: c.Path, To: c.To}
		if c.Side == "remote" {
			go func() {
				id := v.nextXfer.Add(1) | 1<<31
				op.Req = id
				r := v.request(id, func() error { return v.sendJSON(proto.TFileOp, op) })
				v.toUI(uiMsg{"t": "fileop", "side": "remote", "req": c.Req, "ok": r.OK, "error": r.Error})
			}()
		} else {
			err := filexfer.DoOp(op)
			m := uiMsg{"t": "fileop", "side": "local", "req": c.Req, "ok": err == nil}
			if err != nil {
				m["error"] = err.Error()
			}
			v.toUI(m)
		}
	case "download":
		v.download(c.Remote, c.Local)
	case "code2fa":
		select {
		case v.code2fa <- c.Code:
		default:
		}
	case "blockinput":
		if v.perms.BlockInput && !v.opt.ViewOnly {
			v.sendJSON(proto.TBlockInput, proto.BlockInput{On: c.On})
		}
	case "audio":
		if v.perms.Audio {
			v.sendJSON(proto.TAudioCtl, proto.AudioCtl{On: c.On})
		}
	case "privacy":
		if v.perms.Privacy {
			v.sendJSON(proto.TPrivacy, proto.Privacy{On: c.On})
		}
	case "term_open":
		if v.perms.Terminal && !v.opt.ViewOnly {
			v.sendJSON(proto.TTermOpen, proto.TermOpen{ID: c.ID, Shell: c.Shell})
		}
	case "term_input":
		if v.perms.Terminal && !v.opt.ViewOnly {
			v.sendJSON(proto.TTermInput, proto.TermInput{ID: c.ID, Data: c.Data})
		}
	case "term_close":
		v.sendJSON(proto.TTermClose, proto.TermClose{ID: c.ID})
	case "restart":
		if v.perms.Restart {
			v.sendJSON(proto.TRestart, struct{}{})
		}
	case "record":
		if c.On && v.perms.Record {
			v.startRecording()
		} else {
			v.stopRecording()
		}
	case "switch_session":
		// başka bir Windows oturumuna (RDP) geç: kapat ve o oturumla yeniden bağlan
		v.WTS = c.ID
		v.Shutdown()
		go func() {
			time.Sleep(500 * time.Millisecond)
			v.Run(v.parent)
		}()
	case "reconnect":
		if v.ctx == nil || v.ctx.Err() != nil {
			go v.Run(v.parent)
		}
	case "paste":
		go v.pasteToRemote()
	case "upload":
		go v.upload(c.Local, c.Remote)
	case "cancel":
		v.recv.Cancel(c.ID)
		v.sendJSON(proto.TFileCancel, proto.FileCancel{Xfer: c.ID})
		v.xferMu.Lock()
		if f := v.xfers[c.ID]; f != nil {
			f()
		}
		v.xferMu.Unlock()
		v.toUI(uiMsg{"t": "xfer", "id": c.ID, "state": "error", "error": "iptal edildi"})
	}
}

// request bir FileResult bekleyen istek gönderir.
func (v *Viewer) request(id uint32, sendFn func() error) proto.FileResult {
	w := make(chan proto.FileResult, 1)
	v.waitMu.Lock()
	v.waiters[id] = w
	v.waitMu.Unlock()
	defer func() {
		v.waitMu.Lock()
		delete(v.waiters, id)
		v.waitMu.Unlock()
	}()
	if err := sendFn(); err != nil {
		return proto.FileResult{Xfer: id, Error: err.Error()}
	}
	select {
	case r := <-w:
		return r
	case <-time.After(60 * time.Second):
		return proto.FileResult{Xfer: id, Error: "zaman aşımı"}
	case <-v.ctx.Done():
		return proto.FileResult{Xfer: id, Error: "bağlantı kapandı"}
	}
}

func progressFn(v *Viewer, id uint32) func(done, total int64) {
	var last time.Time
	return func(done, total int64) {
		if time.Since(last) < 200*time.Millisecond && done < total {
			return
		}
		last = time.Now()
		v.toUI(uiMsg{"t": "xfer", "id": id, "state": "run", "done": done, "total": total})
	}
}

func (v *Viewer) download(remote, localDir string) {
	id := v.nextXfer.Add(1)
	name := remote[strings.LastIndexAny(remote, `\/`)+1:]
	local := filepath.Join(localDir, name)
	v.toUI(uiMsg{"t": "xfer", "id": id, "state": "start", "dir": "down", "name": name, "from": remote, "to": local})
	partial := filexfer.PartialSize(local)
	off, err := v.recv.Begin(id, local, 0, partial, progressFn(v, id))
	if err != nil {
		v.toUI(uiMsg{"t": "xfer", "id": id, "state": "error", "error": err.Error()})
		return
	}
	v.sendJSON(proto.TFileGet, proto.FileGet{Xfer: id, Path: remote, Offset: off})
}

func (v *Viewer) upload(local, remoteDir string) {
	id := v.nextXfer.Add(1)
	name := filepath.Base(local)
	sep := `\`
	if strings.HasSuffix(remoteDir, `\`) || strings.HasSuffix(remoteDir, "/") {
		sep = ""
	}
	remote := remoteDir + sep + name
	v.toUI(uiMsg{"t": "xfer", "id": id, "state": "start", "dir": "up", "name": name, "from": local, "to": remote})
	if err := v.uploadWait(id, local, remote, -1, progressFn(v, id)); err != nil {
		v.toUI(uiMsg{"t": "xfer", "id": id, "state": "error", "error": err.Error()})
		return
	}
	v.toUI(uiMsg{"t": "xfer", "id": id, "state": "done"})
}

// uploadWait bir dosyayı uzak yola yükler ve bitene kadar bekler.
// offset -1: uzakta yarım kalan varsa devam et; 0: baştan yükle.
func (v *Viewer) uploadWait(id uint32, local, remote string, offset int64, progress func(done, total int64)) error {
	st, err := os.Stat(local)
	if err != nil || st.IsDir() {
		return errors.New("yalnızca dosyalar gönderilebilir")
	}
	r := v.request(id, func() error {
		return v.sendJSON(proto.TFilePut, proto.FilePut{Xfer: id, Path: remote, Size: st.Size(), Offset: offset})
	})
	if !r.OK {
		return errors.New(r.Error)
	}
	ctx, cancel := context.WithCancel(v.ctx)
	v.xferMu.Lock()
	v.xfers[id] = cancel
	v.xferMu.Unlock()
	defer func() {
		cancel()
		v.xferMu.Lock()
		delete(v.xfers, id)
		v.xferMu.Unlock()
	}()
	end := filexfer.SendFile(ctx, id, local, r.Offset, v.send, progress)
	if end.Error != "" {
		v.sendJSON(proto.TFileCancel, proto.FileCancel{Xfer: id})
		return errors.New(end.Error)
	}
	r = v.request(id, func() error { return v.sendJSON(proto.TFileEnd, end) })
	if !r.OK {
		return errors.New(r.Error)
	}
	return nil
}

// sendSettings ekran/kalite seçimini ve Ayarlar'daki kare hızını (0 = otomatik) ajana gönderir.
func (v *Viewer) sendSettings() {
	v.Cfg.Reload()
	fps := v.Cfg.FPS
	if fps < 0 || fps > 30 {
		fps = 0
	}
	v.setMu.Lock()
	st := proto.Settings{Screen: v.lastScreen, Quality: v.lastQuality, FPS: fps, Codec: v.lastCodec}
	v.setMu.Unlock()
	if v.recorder() != nil {
		st.Codec = "jpeg" // oturum kaydı JPEG karelerinden yapılır
	}
	v.sentFPS.Store(int32(fps))
	v.sendJSON(proto.TSettings, st)
}

// watchFPS ana pencerede Ayarlar'dan kare hızı değiştirilirse açık oturuma uygular.
func (v *Viewer) watchFPS() {
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-v.ctx.Done():
			return
		case <-t.C:
		}
		v.setMu.Lock()
		sent := v.settingsSent
		v.setMu.Unlock()
		if !sent {
			continue
		}
		v.Cfg.Reload()
		if int32(v.Cfg.FPS) != v.sentFPS.Load() {
			v.sendSettings()
		}
	}
}

// byeError karşı tarafın açıklamalı kapatması (ör. etkinlik zaman aşımı, yeniden başlatma).
type byeError struct {
	reason  string
	restart bool
}

func (e *byeError) Error() string { return e.reason }

// Shutdown pencere kapatılırken çağrılır: karşı tarafa veda eder (ayar açıksa kilitletir).
func (v *Viewer) Shutdown() {
	if v.ch != nil && v.ctx != nil && v.ctx.Err() == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		b, _ := proto.Encode(proto.TBye, proto.Bye{Lock: v.opt.LockAfter})
		v.ch.Send(ctx, b)
		cancel()
	}
	if v.cancel != nil {
		v.cancel()
	}
}

// keepAwakeWhile bağlam bitene kadar bu bilgisayarın ekranını açık tutar.
func keepAwakeWhile(ctx context.Context) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	win.KeepAwake(true)
	<-ctx.Done()
	win.KeepAwake(false)
}
