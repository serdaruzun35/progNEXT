package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"prognext/internal/e2e"
	"prognext/internal/filexfer"
	"prognext/internal/netx"
	"prognext/internal/proto"
	"prognext/internal/srvproto"
	"prognext/internal/win"
)

// Viewer bir uzak bilgisayara bağlantıyı yürütür ve yerel arayüze (tarayıcı) köprü kurar.
type Viewer struct {
	Cfg      *Config
	TargetID string
	Password string

	ch       *e2e.Channel
	ctx      context.Context
	cancel   context.CancelFunc
	peerName string

	uiMu sync.Mutex
	ui   *websocket.Conn
	// arayüz bağlanmadan önce gelen olaylar
	early [][]byte

	frames   atomic.Int64
	clipOn   atomic.Bool
	clipSeq  atomic.Uint32
	nextXfer atomic.Uint32
	recv     filexfer.Receiver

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
	v.ctx, v.cancel = context.WithCancel(ctx)
	defer v.cancel()
	v.waiters = map[uint32]chan proto.FileResult{}
	v.xfers = map[uint32]context.CancelFunc{}
	v.clipOn.Store(true)

	err := v.connect()
	if err != nil {
		v.toUI(uiMsg{"t": "closed", "reason": err.Error()})
		return err
	}
	go v.clipboardLoop()
	err = v.readLoop()
	reason := "bağlantı kapandı"
	if err != nil && !errors.Is(err, context.Canceled) {
		reason = "bağlantı kesildi: " + err.Error()
	}
	v.toUI(uiMsg{"t": "closed", "reason": reason})
	return nil
}

func (v *Viewer) connect() error {
	cfg := v.Cfg
	if cfg.Server == "" {
		return errors.New("sunucu adresi ayarlanmadı (Ayarlar)")
	}
	v.status("Sunucuya bağlanılıyor…")
	srv := netx.Server{Addr: cfg.Server, Pin: cfg.Pin}
	h := http.Header{}
	if cfg.Token != "" {
		h.Set("Authorization", "Bearer "+cfg.Token)
	}
	h.Set("X-Client-Name", cfg.ClientName)
	dctx, cancel := context.WithTimeout(v.ctx, 20*time.Second)
	conn, err := srv.Dial(dctx, srvproto.PathConnect, url.Values{"target": {v.TargetID}}, h)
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
	v.status("Şifreli kanal kuruluyor…")
	ch, err := e2e.ClientHandshake(wctx, conn, ed25519.PublicKey(peer.PubKey))
	if err != nil {
		return err
	}
	m, err := ch.Recv(wctx)
	if err != nil {
		return err
	}
	t, body, _ := proto.Split(m)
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
	var res proto.AuthResult
	if t != proto.TAuthResult || json.Unmarshal(body, &res) != nil {
		return errors.New("geçersiz yanıt")
	}
	if !res.OK {
		return errors.New(res.Error)
	}
	v.ch = ch
	if _, ok := cfg.KnownPeers[v.TargetID]; !ok {
		cfg.Update(func(c *Config) { c.KnownPeers[v.TargetID] = peer.PubKey })
	}
	name := v.peerName
	cfg.AddRecent(v.TargetID, name)
	home, _ := os.UserHomeDir()
	v.toUI(uiMsg{"t": "auth", "screens": res.Screens, "service": res.Service, "host": chal.Hostname, "id": v.TargetID,
		"version": chal.Version, "fingerprint": e2e.Fingerprint(peer.PubKey), "local_home": home})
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
			if err := v.toUIBinary(m); err != nil {
				// arayüz yoksa kareyi onayla ki akış durmasın
				hdr, _ := proto.DecodeVideoHeader(body)
				v.sendJSON(proto.TFrameAck, proto.FrameAck{Seq: hdr.Seq})
			}
		case proto.TFileData:
			x, off, data, err := proto.DecodeFileData(body)
			if err == nil {
				if err := v.recv.Data(x, off, data); err != nil {
					v.recv.Cancel(x)
					v.sendJSON(proto.TFileCancel, proto.FileCancel{Xfer: x})
					v.toUI(uiMsg{"t": "xfer", "id": x, "state": "error", "error": err.Error()})
				}
			}
		case proto.TInfo:
			var i proto.Info
			if json.Unmarshal(body, &i) == nil {
				v.toUI(uiMsg{"t": "info", "screens": i.Screens, "desktop": i.Desktop})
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
				if err != nil {
					v.toUI(uiMsg{"t": "xfer", "id": e.Xfer, "state": "error", "error": err.Error()})
				} else {
					v.toUI(uiMsg{"t": "xfer", "id": e.Xfer, "state": "done"})
				}
			}
		case proto.TBye:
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
	Local   string `json:"local"`
}

func (v *Viewer) handleUI(c uiCmd) {
	switch c.T {
	case "mouse":
		v.sendJSON(proto.TMouse, proto.Mouse{X: c.X, Y: c.Y, Buttons: c.B, WheelY: c.WY, WheelX: c.WX})
	case "key":
		v.sendJSON(proto.TKey, proto.Key{Code: c.Code, Down: c.Down})
	case "ack":
		v.sendJSON(proto.TFrameAck, proto.FrameAck{Seq: c.Seq})
	case "settings":
		v.sendJSON(proto.TSettings, proto.Settings{Screen: c.Screen, Quality: c.Quality, FPS: c.FPS})
	case "refresh":
		v.sendJSON(proto.TRefresh, struct{}{})
	case "cad":
		v.sendJSON(proto.TCtrlAltDel, struct{}{})
	case "clipsync":
		v.clipOn.Store(c.On)
	case "close":
		v.sendJSON(proto.TBye, proto.Bye{})
		v.cancel()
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
	fail := func(e string) { v.toUI(uiMsg{"t": "xfer", "id": id, "state": "error", "error": e}) }
	st, err := os.Stat(local)
	if err != nil || st.IsDir() {
		fail("yalnızca dosyalar gönderilebilir")
		return
	}
	r := v.request(id, func() error {
		return v.sendJSON(proto.TFilePut, proto.FilePut{Xfer: id, Path: remote, Size: st.Size(), Offset: -1})
	})
	if !r.OK {
		fail(r.Error)
		return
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
	end := filexfer.SendFile(ctx, id, local, r.Offset, v.send, progressFn(v, id))
	if end.Error != "" {
		v.sendJSON(proto.TFileCancel, proto.FileCancel{Xfer: id})
		fail(end.Error)
		return
	}
	r = v.request(id, func() error { return v.sendJSON(proto.TFileEnd, end) })
	if !r.OK {
		fail(r.Error)
		return
	}
	v.toUI(uiMsg{"t": "xfer", "id": id, "state": "done"})
}
