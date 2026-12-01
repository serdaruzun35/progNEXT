package agent

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"prognext/internal/codec"
	"prognext/internal/e2e"
	"prognext/internal/filexfer"
	"prognext/internal/proto"
	"prognext/internal/rec"
	"prognext/internal/totp"
	"prognext/internal/win"
)

var ErrAuth = errors.New("parola hatalı")
var ErrDenied = errors.New("bağlantı reddedildi")

// SessionOpts tek bir uzak oturumun ayarları.
type SessionOpts struct {
	Creds   []Cred
	Service bool
	In      Incoming
	// Confirm nil değilse kimlik doğrulamadan sonra kullanıcı onayı istenir.
	Confirm func(in Incoming) bool
	// OnAuth kimlik doğrulama sonucu (sunucuya bildirmek için).
	OnAuth func(ok bool, reason string)
	// Policy bu bilgisayarın güvenlik ayarları (izinler, IP listesi, etkinlik zaman aşımı…).
	Policy Policy
	// TOTPSecret boş değilse paroladan sonra iki faktörlü doğrulama kodu istenir.
	TOTPSecret string
}

// RunSession röle bağlantısı üzerinde oturumu yürütür; bitince döner.
func RunSession(ctx context.Context, conn SessionConn, key ed25519.PrivateKey, o SessionOpts) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer conn.Close()
	report := func(ok bool, r string) {
		if o.OnAuth != nil {
			o.OnAuth(ok, r)
		}
	}

	hctx, hcancel := context.WithTimeout(ctx, 60*time.Second)
	ch, err := e2e.AgentHandshake(hctx, conn, key)
	if err != nil {
		hcancel()
		report(false, "el sıkışma: "+err.Error())
		return err
	}
	o.Policy.Normalize()
	// IP beyaz listesi: parola sorulmadan reddet
	if !o.Policy.IPAllowed(o.In.ClientIP) {
		ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{Error: "bu IP adresinden (" + o.In.ClientIP + ") bağlantıya izin verilmiyor"}))
		hcancel()
		report(false, "IP izinli değil: "+o.In.ClientIP)
		time.Sleep(300 * time.Millisecond)
		return ErrDenied
	}
	if len(o.Creds) == 0 {
		ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{Error: "karşı tarafta bu bağlantı türü için parola tanımlı değil"}))
		hcancel()
		report(false, "parola tanımlı değil")
		time.Sleep(300 * time.Millisecond)
		return ErrDenied
	}
	host, _ := os.Hostname()
	chal := proto.AuthChallenge{ArgonT: e2e.ArgonT, ArgonM: e2e.ArgonM, ArgonP: e2e.ArgonP, Hostname: host, Version: proto.Version}
	for _, c := range o.Creds {
		chal.Salts = append(chal.Salts, c.Salt)
	}
	if err := ch.Send(hctx, proto.MustEncode(proto.TAuthChallenge, chal)); err != nil {
		hcancel()
		report(false, err.Error())
		return err
	}
	m, err := ch.Recv(hctx)
	hcancel()
	if err != nil {
		report(false, err.Error())
		return err
	}
	t, body, _ := proto.Split(m)
	var resp proto.AuthResponse
	if t != proto.TAuthResponse || json.Unmarshal(body, &resp) != nil {
		report(false, "geçersiz yanıt")
		return errors.New("geçersiz kimlik yanıtı")
	}
	ok := false
	for i, c := range o.Creds {
		if i < len(resp.Proofs) && e2e.ProofEqual(resp.Proofs[i], e2e.Proof(c.Key, ch.TH)) {
			ok = true
		}
	}
	if !ok {
		ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{Error: "parola hatalı"}))
		report(false, "parola hatalı")
		time.Sleep(300 * time.Millisecond)
		return ErrAuth
	}
	o.In.ClientName = firstNonEmpty(resp.ClientName, o.In.ClientName)
	if o.TOTPSecret != "" {
		if err := ch.Send(ctx, proto.MustEncode(proto.TAuth2FA, struct{}{})); err != nil {
			report(false, err.Error())
			return err
		}
		cctx, ccancel := context.WithTimeout(ctx, 3*time.Minute)
		m, err := ch.Recv(cctx)
		ccancel()
		if err != nil {
			report(false, "2FA kodu girilmedi")
			return err
		}
		t, body, _ := proto.Split(m)
		var c proto.Auth2FACode
		if t != proto.TAuth2FACode || json.Unmarshal(body, &c) != nil || !totp.Verify(o.TOTPSecret, c.Code, time.Now()) {
			ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{Error: "iki faktörlü doğrulama kodu hatalı"}))
			report(false, "2FA kodu hatalı")
			time.Sleep(300 * time.Millisecond)
			return ErrAuth
		}
	}
	if o.Confirm != nil && !o.Confirm(o.In) {
		ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{Error: "karşı taraf bağlantıyı reddetti"}))
		report(false, "kullanıcı reddetti")
		time.Sleep(300 * time.Millisecond)
		return ErrDenied
	}
	report(true, "")
	log.Printf("oturum başladı: %s (%s) %s", o.In.ClientName, o.In.ClientUser, o.In.ClientIP)

	s := &session{ch: ch, ctx: ctx, cancel: cancel, service: o.Service, pol: o.Policy, ctl: o.In.Ctl, ev: o.In.Event, in: o.In, input: make(chan func(), 256), spare: make(chan []byte, 2)}
	s.lastInput.Store(time.Now().UnixNano())
	s.quality.Store(70)
	s.fps = newFPSCtl()
	mons := win.Monitors()
	perms := &proto.Perms{Input: !o.Policy.NoInput, Clipboard: !o.Policy.NoClipboard, Files: !o.Policy.NoFiles,
		Restart: !o.Policy.NoRestart, Record: !o.Policy.NoRecord, BlockInput: !o.Policy.NoBlock && !o.Policy.NoInput,
		Privacy: !o.Policy.NoPrivacy, Terminal: !o.Policy.NoTerminal, Audio: !o.Policy.NoAudio}
	if o.Policy.RecordIncoming {
		if p, err := incomingRecordPath(o.Service, o.In.ClientName); err == nil {
			s.rec = rec.Start(p)
			defer func() {
				if f, err := s.rec.Stop(); err == nil {
					log.Printf("gelen oturum kaydedildi: %s", f)
				}
			}()
		} else {
			log.Printf("kayıt klasörü: %v", err)
		}
	}
	if err := ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{OK: true, Screens: toScreens(mons), Service: o.Service, Perms: perms})); err != nil {
		return err
	}
	if o.Service && o.Policy.AllowRDP {
		cur := win.CurrentSession()
		var list []proto.WinSession
		for _, si := range win.ListSessions() {
			if si.Active {
				list = append(list, proto.WinSession{ID: si.ID, Name: si.Name, User: si.User, Current: si.ID == cur})
			}
		}
		if len(list) > 1 {
			s.sendJSON(proto.TSessions, proto.Sessions{List: list})
		}
	}
	s.bannerOff = os.Getenv("PROGNEXT_NO_BANNER") != ""
	s.bannerUpdate()
	defer s.banner.Hide()
	go s.desktopLoop()
	if s.ctl != nil {
		go s.controlLoop()
	}
	defer s.audioStop()
	if !o.Policy.NoClipboard {
		go s.clipboardLoop()
	}
	if o.Policy.IdleMinutes > 0 {
		go s.idleLoop(time.Duration(o.Policy.IdleMinutes) * time.Minute)
	}
	err = s.readLoop()
	log.Printf("oturum bitti: %v", err)
	return nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func toScreens(ms []win.Monitor) []proto.Screen {
	out := make([]proto.Screen, len(ms))
	for i, m := range ms {
		out[i] = proto.Screen{Index: i, Name: m.Name, X: m.X, Y: m.Y, W: m.W, H: m.H, Primary: m.Primary}
	}
	return out
}

type session struct {
	ch            *e2e.Channel
	ctx           context.Context
	cancel        context.CancelFunc
	service       bool
	pol           Policy
	rec           *rec.Recorder // gelen oturum kaydı (Ayarlar → Genel → Kaydediliyor)
	recLast       time.Time
	blocked       bool // yalnızca masaüstü iş parçacığı
	privacy       win.Privacy
	terms         terminals
	wantH264      atomic.Bool // izleyici H.264 çözebiliyor ve istiyor
	infoMu        sync.Mutex
	info          proto.Info // son gönderilen ekran bilgisi (kodlayıcı adı dahil)
	dxgiErr       string     // son DirectX hatası (günlüğe bir kez yazılır)
	in            Incoming
	banner        win.Banner
	bannerOff     bool                              // sınamalarda bant gösterilmez
	remoteRec     atomic.Bool                       // destek veren oturumu kaydediyor
	ev            func(kind, action, detail string) // panel günlüğüne bildirim (nil olabilir)
	putMu         sync.Mutex
	puts          map[uint32]string // gelen dosya aktarımlarının hedef yolu
	ctl           *Control          // bağlantı panelinden yönetim (nil olabilir)
	audio         audioState
	inflightAudio atomic.Int32
	lastInput     atomic.Int64 // son fare/klavye olayı (UnixNano)

	input    chan func() // masaüstü iş parçacığında çalıştırılacak işler
	inflight atomic.Int32
	quality  atomic.Int32
	fps      *fpsCtl
	screen   atomic.Int32
	refresh  atomic.Bool

	clipSeq    atomic.Uint32 // kendi yazdığımız pano sırası (yankıyı önlemek için)
	clipFileID uint32        // yalnızca clipboardLoop kullanır
	clipMu     sync.Mutex
	clipDirs   []string // yapıştırma için açılan geçici klasörler (oturum bitince silinir)
	recv       filexfer.Receiver
	xferMu     sync.Mutex
	xfers      map[uint32]context.CancelFunc

	// yalnızca masaüstü iş parçacığında kullanılır
	ds    deskState
	mouse win.Mouse
	kb    win.Keyboard
	spare chan []byte
}

func (s *session) send(b []byte) error { return s.ch.Send(s.ctx, b) }

func (s *session) sendJSON(t byte, v any) error {
	b, err := proto.Encode(t, v)
	if err != nil {
		return err
	}
	return s.send(b)
}

func (s *session) do(f func()) {
	select {
	case s.input <- f:
	case <-s.ctx.Done():
	}
}

// ---- Okuma döngüsü ----

func (s *session) readLoop() error {
	defer s.cancel()
	defer s.recv.CloseAll()
	defer s.cleanClipDirs()
	defer s.privacy.Hide()
	defer s.termCloseAll()
	for {
		m, err := s.ch.Recv(s.ctx)
		if err != nil {
			return err
		}
		t, body, err := proto.Split(m)
		if err != nil {
			continue
		}
		if t == proto.TFileData {
			x, off, data, err := proto.DecodeFileData(body)
			if err == nil {
				if err := s.recv.Data(x, off, data); err != nil {
					s.recv.Cancel(x)
					s.sendJSON(proto.TFileResult, proto.FileResult{Xfer: x, Error: err.Error()})
				}
			}
			continue
		}
		if s.denied(t, body) { // güvenlik ayarlarıyla kapatılmış işlem
			continue
		}
		switch t {
		case proto.TMouse:
			var ev proto.Mouse
			if json.Unmarshal(body, &ev) == nil {
				s.lastInput.Store(time.Now().UnixNano())
				s.do(func() { s.applyMouse(ev) })
			}
		case proto.TKey:
			var ev proto.Key
			if json.Unmarshal(body, &ev) == nil {
				s.lastInput.Store(time.Now().UnixNano())
				s.do(func() { s.kb.Key(ev.Code, ev.Down) })
			}
		case proto.TFrameAck:
			if s.inflight.Add(-1) < 0 {
				s.inflight.Store(0)
			}
			var a proto.FrameAck
			if json.Unmarshal(body, &a) == nil {
				s.fps.onAck(a.Seq)
			}
		case proto.TSettings:
			var st proto.Settings
			if json.Unmarshal(body, &st) == nil {
				if st.Quality >= 10 && st.Quality <= 95 {
					s.quality.Store(int32(st.Quality))
				}
				if st.FPS >= 0 && st.FPS <= 30 {
					s.fps.set(st.FPS) // 0 = bağlantı hızına göre otomatik
				}
				if st.Screen >= 0 && int32(st.Screen) != s.screen.Load() {
					s.screen.Store(int32(st.Screen))
				}
				s.wantH264.Store(st.Codec == "h264")
				s.refresh.Store(true)
			}
		case proto.TRefresh:
			s.refresh.Store(true)
		case proto.TCtrlAltDel:
			if err := win.RequestSAS(); err != nil {
				log.Printf("SendSAS: %v", err)
			}
		case proto.TClipPrepare:
			var c proto.ClipPrepare
			if json.Unmarshal(body, &c) == nil {
				res := proto.FileResult{Xfer: c.Req, OK: true}
				dir, err := s.clipPrepare()
				if err != nil {
					res.OK, res.Error = false, err.Error()
				}
				res.Path = dir
				s.sendJSON(proto.TFileResult, res)
			}
		case proto.TClipSet:
			var c proto.ClipSet
			if json.Unmarshal(body, &c) == nil {
				res := proto.FileResult{Xfer: c.Req, OK: true}
				if err := s.clipSet(c); err != nil {
					res.OK, res.Error = false, err.Error()
				}
				s.sendJSON(proto.TFileResult, res)
			}
		case proto.TClipText:
			var c proto.ClipText
			if json.Unmarshal(body, &c) == nil {
				if err := win.SetClipboardText(c.Text); err == nil {
					s.clipSeq.Store(win.ClipboardSeq())
				}
			}
		case proto.TFileList:
			var r proto.FileList
			if json.Unmarshal(body, &r) == nil {
				go func() {
					es, err := filexfer.ListDir(r.Path)
					resp := proto.FileListResp{Req: r.Req, Path: r.Path, Entries: es}
					if err != nil {
						resp.Error = err.Error()
					}
					s.sendJSON(proto.TFileListResp, resp)
				}()
			}
		case proto.TFileOp:
			var op proto.FileOp
			if json.Unmarshal(body, &op) == nil {
				go func() {
					res := proto.FileResult{Xfer: op.Req, OK: true}
					if err := filexfer.DoOp(op); err != nil {
						res.OK, res.Error = false, err.Error()
					}
					s.sendJSON(proto.TFileResult, res)
				}()
			}
		case proto.TFileGet:
			var g proto.FileGet
			if json.Unmarshal(body, &g) == nil {
				s.startDownload(g)
			}
		case proto.TFilePut:
			var p proto.FilePut
			if json.Unmarshal(body, &p) == nil {
				if p.Offset < 0 { // istemci "yarım kalan varsa devam et" diyor
					p.Offset = filexfer.PartialSize(p.Path)
				}
				off, err := s.recv.Begin(p.Xfer, p.Path, p.Size, p.Offset, nil)
				res := proto.FileResult{Xfer: p.Xfer, OK: err == nil, Offset: off}
				if err != nil {
					res.Error = err.Error()
				} else {
					s.putMu.Lock()
					if s.puts == nil {
						s.puts = map[uint32]string{}
					}
					s.puts[p.Xfer] = p.Path
					s.putMu.Unlock()
				}
				s.sendJSON(proto.TFileResult, res)
			}
		case proto.TFileEnd:
			var e proto.FileEnd
			if json.Unmarshal(body, &e) == nil {
				res := proto.FileResult{Xfer: e.Xfer, OK: true}
				if err := s.recv.End(e); err != nil {
					res.OK, res.Error = false, err.Error()
				}
				s.putMu.Lock()
				path := s.puts[e.Xfer]
				delete(s.puts, e.Xfer)
				s.putMu.Unlock()
				if res.OK && path != "" {
					s.event("file", "Dosya bu bilgisayara gönderildi", fmt.Sprintf("%s (%s)", path, fmtBytes(e.Size)))
				}
				s.sendJSON(proto.TFileResult, res)
			}
		case proto.TFileCancel:
			var c proto.FileCancel
			if json.Unmarshal(body, &c) == nil {
				s.recv.Cancel(c.Xfer)
				s.xferMu.Lock()
				if f := s.xfers[c.Xfer]; f != nil {
					f()
				}
				s.xferMu.Unlock()
			}
		case proto.TBlockInput:
			var b proto.BlockInput
			if json.Unmarshal(body, &b) == nil {
				s.do(func() {
					st := s.statusMsg("")
					if err := win.BlockInput(b.On); err != nil {
						st.Error = "kullanıcı girişi engellenemedi: " + err.Error()
					} else {
						s.blocked = b.On
						st.BlockInput = b.On
					}
					s.sendJSON(proto.TStatus, st)
				})
			}
		case proto.TPrivacy:
			var pv proto.Privacy
			if json.Unmarshal(body, &pv) == nil {
				st := s.statusMsg("")
				if pv.On {
					if err := s.privacy.Show(); err != nil {
						st.Error = "gizlilik modu açılamadı: " + err.Error()
					}
				} else {
					s.privacy.Hide()
				}
				st.Privacy = s.privacy.Active()
				s.sendJSON(proto.TStatus, st)
			}
		case proto.TAudioCtl:
			var a proto.AudioCtl
			if json.Unmarshal(body, &a) == nil {
				s.audio.mu.Lock()
				s.audio.want = a.On
				s.audio.mu.Unlock()
				s.audioUpdate()
			}
		case proto.TRecordNotice:
			var rn proto.RecordNotice
			if json.Unmarshal(body, &rn) == nil {
				if rn.On && (s.pol.NoRecord || (s.ctl != nil && s.ctl.NoRecord.Load())) {
					s.sendJSON(proto.TStatus, s.statusMsg("karşı taraf oturumun kaydedilmesine izin vermiyor"))
				} else {
					s.setRemoteRec(rn.On)
				}
			}
		case proto.TTermOpen:
			var o proto.TermOpen
			if json.Unmarshal(body, &o) == nil {
				s.termOpen(o) // sıralı: hemen ardından gelen girdi kaybolmasın
			}
		case proto.TTermInput:
			var in proto.TermInput
			if json.Unmarshal(body, &in) == nil {
				s.termInput(in)
			}
		case proto.TTermClose:
			var c proto.TermClose
			if json.Unmarshal(body, &c) == nil {
				go s.termClose(c.ID)
			}
		case proto.TRestart:
			log.Printf("uzaktan yeniden başlatma isteği")
			s.sendJSON(proto.TBye, proto.Bye{Reason: "Uzak bilgisayar yeniden başlatılıyor…", Restart: true})
			time.Sleep(300 * time.Millisecond)
			if err := win.Reboot("ProgNEXT: uzaktan yeniden başlatma"); err != nil {
				log.Printf("yeniden başlatma: %v", err)
			}
			return nil
		case proto.TBye:
			var b proto.Bye
			if json.Unmarshal(body, &b) == nil && b.Lock {
				if err := win.LockWorkStation(); err != nil {
					log.Printf("kilitleme: %v", err)
				}
			}
			return nil
		}
	}
}

// denied güvenlik ayarlarıyla kapatılmış bir istek geldiyse yanıtlar ve true döner.
func (s *session) denied(t byte, body []byte) bool {
	p := s.pol
	var req uint32
	var msg string
	switch t {
	case proto.TMouse, proto.TKey, proto.TCtrlAltDel:
		return p.NoInput || (s.ctl != nil && s.ctl.NoInput.Load()) // sessizce yok say
	case proto.TBlockInput:
		if p.NoBlock || p.NoInput {
			s.sendJSON(proto.TStatus, proto.Status{Error: "karşı taraf kullanıcı girişini engellemeye izin vermiyor"})
			return true
		}
		return false
	case proto.TPrivacy:
		if p.NoPrivacy {
			s.sendJSON(proto.TStatus, proto.Status{Error: "karşı taraf gizlilik moduna izin vermiyor"})
			return true
		}
		return false
	case proto.TTermOpen, proto.TTermInput:
		if p.NoTerminal {
			var o proto.TermOpen
			json.Unmarshal(body, &o)
			s.sendJSON(proto.TTermEvent, proto.TermEvent{ID: o.ID, Error: "karşı taraf terminale izin vermiyor"})
			return true
		}
		return false
	case proto.TRestart:
		if p.NoRestart {
			s.sendJSON(proto.TStatus, proto.Status{Error: "karşı taraf uzaktan yeniden başlatmaya izin vermiyor"})
			return true
		}
		return false
	case proto.TClipText:
		return p.NoClipboard
	case proto.TClipPrepare, proto.TClipSet:
		if !p.NoClipboard && !p.NoFiles {
			return false
		}
		var c struct {
			Req uint32 `json:"req"`
		}
		json.Unmarshal(body, &c)
		req, msg = c.Req, "karşı tarafta dosya kopyalama kapalı"
	case proto.TFileList:
		if !p.NoFiles {
			return false
		}
		var r proto.FileList
		json.Unmarshal(body, &r)
		s.sendJSON(proto.TFileListResp, proto.FileListResp{Req: r.Req, Path: r.Path, Entries: []proto.FileEntry{}, Error: "karşı tarafta dosya transferi kapalı"})
		return true
	case proto.TFileOp, proto.TFilePut, proto.TFileGet, proto.TFileEnd:
		if !p.NoFiles {
			return false
		}
		var r struct {
			Req  uint32 `json:"req"`
			Xfer uint32 `json:"xfer"`
		}
		json.Unmarshal(body, &r)
		req, msg = max(r.Req, r.Xfer), "karşı tarafta dosya transferi kapalı"
		if t == proto.TFileGet {
			s.sendJSON(proto.TFileEnd, proto.FileEnd{Xfer: req, Error: msg})
			return true
		}
	default:
		return false
	}
	s.sendJSON(proto.TFileResult, proto.FileResult{Xfer: req, Error: msg})
	return true
}

// idleLoop belirtilen süre boyunca fare/klavye etkinliği olmazsa oturumu kapatır.
func (s *session) idleLoop(limit time.Duration) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		if time.Since(time.Unix(0, s.lastInput.Load())) > limit {
			log.Printf("etkinlik olmadığı için oturum kapatıldı (%v)", limit)
			s.sendJSON(proto.TBye, proto.Bye{Reason: fmt.Sprintf("%d dakika etkinlik olmadığı için bağlantı kapatıldı", int(limit.Minutes()))})
			time.Sleep(200 * time.Millisecond)
			s.cancel()
			return
		}
	}
}

func (s *session) startDownload(g proto.FileGet) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.xferMu.Lock()
	if s.xfers == nil {
		s.xfers = map[uint32]context.CancelFunc{}
	}
	s.xfers[g.Xfer] = cancel
	s.xferMu.Unlock()
	go func() {
		defer func() {
			cancel()
			s.xferMu.Lock()
			delete(s.xfers, g.Xfer)
			s.xferMu.Unlock()
		}()
		end := filexfer.SendFile(ctx, g.Xfer, g.Path, g.Offset, s.send, nil)
		s.sendJSON(proto.TFileEnd, end)
		if end.Error == "" {
			s.event("file", "Dosya bu bilgisayardan alındı", fmt.Sprintf("%s (%s)", g.Path, fmtBytes(end.Size)))
		}
	}()
}

// ---- Pano ----

func (s *session) clipboardLoop() {
	last := win.ClipboardSeq()
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-t.C:
		}
		seq := win.ClipboardSeq()
		if seq == last {
			continue
		}
		last = seq
		if seq == s.clipSeq.Load() {
			continue
		}
		// Gezgin'de Ctrl+C ile dosya/klasör kopyalandıysa listesini istemciye bildir;
		// istemci bunları indirip kendi panosuna koyar (orada Ctrl+V ile yapıştırılır).
		if win.ClipboardHasFiles() {
			if s.pol.NoFiles {
				continue
			}
			paths, err := win.ClipboardFiles()
			if err != nil || len(paths) == 0 {
				continue
			}
			roots, files, total, trunc := filexfer.WalkClip(paths)
			if len(files) == 0 {
				continue
			}
			s.clipFileID++
			s.sendJSON(proto.TClipFiles, proto.ClipFiles{ID: s.clipFileID, Roots: roots, Files: files, Total: total, Truncated: trunc})
			continue
		}
		txt, err := win.ClipboardText()
		if err != nil || txt == "" || len(txt) > 4<<20 {
			continue
		}
		s.sendJSON(proto.TClipText, proto.ClipText{Text: txt})
	}
}

// clipRoot yapıştırma için yüklenen dosyaların geçici kök klasörü.
// Serviste (SYSTEM) yalnızca SYSTEM/Yöneticiler/etkileşimli kullanıcı okuyabilir.
func (s *session) clipRoot() string {
	if s.service {
		return filepath.Join(filepath.Dir(ProgramDataDir()), "Pano")
	}
	return filepath.Join(os.TempDir(), "ProgNEXT-pano")
}

// clipPrepare yeni bir geçici klasör açar (öncekileri temizler).
func (s *session) clipPrepare() (string, error) {
	root := s.clipRoot()
	if s.service {
		if err := win.MakeSharedDir(root); err != nil {
			return "", err
		}
	} else if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	s.cleanClipDirs()
	dir := filepath.Join(root, fmt.Sprintf("%d-%x", time.Now().Unix(), e2e.RandomBytes(4)))
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	s.clipMu.Lock()
	s.clipDirs = append(s.clipDirs, dir)
	s.clipMu.Unlock()
	return dir, nil
}

// cleanClipDirs bu oturumun önceki geçici klasörlerini siler (son yapıştırılan hariç tutulmaz:
// Gezgin kopyalamayı bitirmiş olur; yeni yapıştırma yeni klasör açar).
func (s *session) cleanClipDirs() {
	s.clipMu.Lock()
	dirs := s.clipDirs
	s.clipDirs = nil
	s.clipMu.Unlock()
	for _, d := range dirs {
		os.RemoveAll(d)
	}
}

func (s *session) clipSet(c proto.ClipSet) error {
	root := filepath.Clean(s.clipRoot()) + string(filepath.Separator)
	dir := filepath.Clean(c.Dir)
	if !strings.HasPrefix(dir+string(filepath.Separator), root) {
		return fmt.Errorf("geçersiz klasör")
	}
	var paths []string
	for _, r := range c.Roots {
		if !filexfer.SafeRel(r) {
			return fmt.Errorf("geçersiz ad: %s", r)
		}
		p := filepath.Join(dir, r)
		if _, err := os.Stat(p); err == nil {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return fmt.Errorf("yapıştırılacak dosya bulunamadı")
	}
	if err := win.SetClipboardFiles(paths); err != nil {
		return err
	}
	s.clipSeq.Store(win.ClipboardSeq())
	return nil
}

// ---- Masaüstü (yakalama + giriş) iş parçacığı ----

type frameJob struct {
	buf     []byte
	w, h    int
	cx, cy  int
	quality int
	reset   bool
}

// desktopLoop'a ait durum (yalnız o iş parçacığından erişilir)
type deskState struct {
	dt     win.DesktopTracker
	cap    frameSource
	method string // "DirectX" | "GDI"
	mons   []win.Monitor
	mon    win.Monitor
}

// frameSource ekran yakalayıcı (DXGI veya GDI).
type frameSource interface {
	Capture() ([]byte, error)
	Close()
}

// openCapture önce DirectX (DXGI Desktop Duplication), olmazsa GDI yakalayıcı açar.
func (s *session) openCapture(m win.Monitor) (frameSource, string, error) {
	if !s.pol.NoDXGI {
		c, err := win.NewDXGICapturer(m.X, m.Y, m.W, m.H)
		if err == nil {
			return c, "DirectX", nil
		}
		if s.dxgiErr != err.Error() {
			s.dxgiErr = err.Error()
			log.Printf("DirectX yakalama kullanılamıyor, GDI'ya geçiliyor: %v", err)
		}
	}
	c, err := win.NewCapturer(m.X, m.Y, m.W, m.H)
	if err != nil {
		return nil, "", err
	}
	return c, "GDI", nil
}

func (s *session) applyMouse(ev proto.Mouse) {
	m := s.ds.mon
	if m.W == 0 || m.H == 0 {
		return
	}
	x := min(max(ev.X, 0), m.W-1)
	y := min(max(ev.Y, 0), m.H-1)
	s.mouse.Apply(m.X+x, m.Y+y, ev.Buttons, ev.WheelY, ev.WheelX)
}

func (s *session) desktopLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if s.pol.KeepAwake {
		win.KeepAwake(true)
		defer win.KeepAwake(false)
	}
	defer func() {
		if s.blocked { // oturum biterken yerel klavye/fareyi mutlaka geri aç
			win.BlockInput(false)
			s.blocked = false
		}
	}()
	defer s.cancel()

	jobs := make(chan frameJob, 1)
	go s.encodeLoop(jobs)
	defer close(jobs)

	ds := &s.ds
	ds.dt.Sync()
	reinit := true
	lastMonCheck := time.Now()
	timer := time.NewTimer(0)
	defer timer.Stop()
	defer func() {
		s.mouse.ReleaseAll()
		s.kb.ReleaseAll()
		if ds.cap != nil {
			ds.cap.Close()
		}
	}()
	curScreen := int32(-1)
	resetNext := true

	for {
		select {
		case <-s.ctx.Done():
			return
		case f := <-s.input:
			ds.dt.Sync()
			f()
			continue
		case <-timer.C:
		}
		interval := time.Second / time.Duration(max(s.fps.current(), 1))
		timer.Reset(interval)

		if ds.dt.Sync() {
			reinit = true
		}
		if time.Since(lastMonCheck) > 2*time.Second {
			lastMonCheck = time.Now()
			if !sameMonitors(win.Monitors(), ds.mons) {
				reinit = true
			}
		}
		if sc := s.screen.Load(); sc != curScreen {
			reinit = true
		}
		if reinit {
			reinit = false
			ds.mons = win.Monitors()
			idx := int(s.screen.Load())
			if idx < 0 || idx >= len(ds.mons) {
				idx = 0
			}
			curScreen = s.screen.Load()
			ds.mon = ds.mons[idx]
			if ds.cap != nil {
				ds.cap.Close()
				ds.cap = nil
			}
			c, method, err := s.openCapture(ds.mon)
			if err != nil {
				log.Printf("yakalayıcı: %v", err)
				reinit = true
				timer.Reset(time.Second)
				continue
			}
			ds.cap, ds.method = c, method
			resetNext = true
			s.setInfo(proto.Info{Screens: toScreens(ds.mons), Desktop: ds.dt.Name, Capture: method})
		}
		if s.refresh.Swap(false) {
			resetNext = true
		}
		if s.inflight.Load() >= 2 && !resetNext {
			s.fps.onTick(true)
			continue
		}
		s.fps.onTick(false)
		pix, err := ds.cap.Capture()
		if err != nil {
			reinit = true
			continue
		}
		cx, cy, vis := win.CursorPos()
		cx, cy = cx-ds.mon.X, cy-ds.mon.Y
		if !vis {
			cx, cy = -1, -1
		}
		job := frameJob{w: ds.mon.W, h: ds.mon.H, cx: cx, cy: cy, quality: int(s.quality.Load()), reset: resetNext}
		select {
		case old := <-s.spare:
			job.buf = old
		default:
		}
		if cap(job.buf) < len(pix) {
			job.buf = make([]byte, len(pix))
		}
		job.buf = job.buf[:len(pix)]
		copy(job.buf, pix)
		select {
		case jobs <- job:
			resetNext = false
		default:
			// kodlayıcı meşgul; tamponu geri koy
			select {
			case s.spare <- job.buf:
			default:
			}
		}
	}
}

func sameMonitors(a, b []win.Monitor) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *session) encodeLoop(jobs <-chan frameJob) {
	runtime.LockOSThread() // H.264 kodlayıcı (COM) aynı iş parçacığında kalmalı
	defer runtime.UnlockOSThread()
	var enc codec.Encoder
	var seq uint32
	lastCX, lastCY := -2, -2
	hs := &h264State{}
	defer hs.close()
	lastCodec := ""
	for j := range jobs {
		// H.264: izleyici istiyorsa ve kodlayıcı açılabiliyorsa
		if s.wantH264.Load() && !hs.failed {
			sent, err := s.encodeH264(hs, j, &seq, &lastCX, &lastCY, lastCodec != "H.264")
			if err == nil {
				if lastCodec != "H.264" {
					lastCodec = "H.264"
					s.setCodecName(lastCodec)
				}
				enc.Reset() // JPEG'e dönülürse tam kare gönderilsin
				_ = sent
				continue
			}
			log.Printf("H.264 kullanılamıyor, JPEG'e dönülüyor: %v", err)
			hs.failed = true
			hs.close()
			j.reset = true
		}
		if lastCodec != "JPEG" {
			lastCodec = "JPEG"
			j.reset = true
			s.setCodecName(lastCodec)
		}
		if j.reset {
			enc.Reset()
		}
		enc.Quality = j.quality
		tiles := enc.Encode(j.buf, j.w, j.h)
		if s.rec != nil && time.Since(s.recLast) >= time.Second/rec.FPS {
			s.recLast = time.Now()
			s.rec.SetBGRA(j.buf, j.w, j.h)
		}
		select {
		case s.spare <- j.buf:
		default:
		}
		if len(tiles) == 0 && j.cx == lastCX && j.cy == lastCY {
			continue
		}
		lastCX, lastCY = j.cx, j.cy
		seq++
		s.inflight.Add(1)
		s.fps.onSend(seq)
		if err := s.send(proto.EncodeVideo(seq, j.w, j.h, j.cx, j.cy, tiles)); err != nil {
			s.cancel()
			return
		}
	}
}

// incomingRecordPath gelen oturum kaydının dosya yolu. Serviste yalnızca yöneticilerin
// okuyabildiği %ProgramData%\ProgNEXT\Kayitlar, kurulumsuz modda kullanıcının Videolar klasörü.
func incomingRecordPath(service bool, client string) (string, error) {
	var dir string
	if service {
		dir = filepath.Join(filepath.Dir(ProgramDataDir()), "Kayitlar")
		if err := win.MakePrivateDir(dir); err != nil {
			return "", err
		}
	} else {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Videos", "ProgNEXT", "Gelen")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", err
		}
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\\/:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, firstNonEmpty(client, "bilinmeyen"))
	return filepath.Join(dir, time.Now().Format("2006-01-02_15-04-05")+"_"+name+".avi"), nil
}

// ---- H.264 ----

type h264State struct {
	enc     *win.H264Encoder
	w, h    int
	quality int
	prev    []byte
	failed  bool
}

func (hs *h264State) close() {
	if hs.enc != nil {
		hs.enc.Close()
		hs.enc = nil
	}
	hs.prev = nil
}

// h264Bitrate görüntü kalitesine ve çözünürlüğe göre bit hızı (1080p: düşük 1,5 / dengeli 3 / yüksek 6 Mbit/sn).
func h264Bitrate(quality, w, h int) int {
	base := 3_000_000
	switch {
	case quality <= 45:
		base = 1_500_000
	case quality >= 80:
		base = 6_000_000
	}
	return int(float64(base) * float64(w*h) / (1920 * 1080))
}

// encodeH264 kareyi H.264 ile kodlayıp gönderir. Ekran değişmediyse yalnızca imleç güncellenir.
// sent: bir mesaj gönderildi mi. err: kodlayıcı kullanılamıyor (JPEG'e dönülmeli).
func (s *session) encodeH264(hs *h264State, j frameJob, seq *uint32, lastCX, lastCY *int, force bool) (bool, error) {
	defer func() {
		select {
		case s.spare <- j.buf:
		default:
		}
	}()
	if s.rec != nil && time.Since(s.recLast) >= time.Second/rec.FPS {
		s.recLast = time.Now()
		s.rec.SetBGRA(j.buf, j.w, j.h)
	}
	if hs.enc == nil || hs.w != j.w || hs.h != j.h {
		hs.close()
		e, err := win.NewH264Encoder(j.w, j.h, 30, h264Bitrate(j.quality, j.w, j.h))
		if err != nil {
			return false, err
		}
		hs.enc, hs.w, hs.h, hs.quality = e, j.w, j.h, j.quality
		force = true
	}
	if j.quality != hs.quality {
		hs.quality = j.quality
		hs.enc.SetBitrate(h264Bitrate(j.quality, j.w, j.h))
	}
	key := force || j.reset
	if !key && hs.prev != nil && bytes.Equal(hs.prev, j.buf) {
		if j.cx == *lastCX && j.cy == *lastCY {
			return false, nil
		}
		// yalnızca imleç hareket etti: karosuz JPEG çerçevesiyle imleci gönder
		*lastCX, *lastCY = j.cx, j.cy
		*seq++
		s.inflight.Add(1)
		s.fps.onSend(*seq)
		if err := s.send(proto.EncodeVideo(*seq, hs.enc.W, hs.enc.H, j.cx, j.cy, nil)); err != nil {
			s.cancel()
		}
		return true, nil
	}
	data, isKey, err := hs.enc.EncodeBGRA(j.buf, j.w, key)
	if err != nil {
		return false, err
	}
	if cap(hs.prev) < len(j.buf) {
		hs.prev = make([]byte, len(j.buf))
	}
	hs.prev = hs.prev[:len(j.buf)]
	copy(hs.prev, j.buf)
	if len(data) == 0 {
		return false, nil
	}
	*lastCX, *lastCY = j.cx, j.cy
	*seq++
	s.inflight.Add(1)
	s.fps.onSend(*seq)
	if err := s.send(proto.EncodeVideoH264(*seq, hs.enc.W, hs.enc.H, j.cx, j.cy, isKey, data)); err != nil {
		s.cancel()
	}
	return true, nil
}

// setInfo ekran bilgisini (masaüstü iş parçacığından) günceller ve gönderir; kodlayıcı adı korunur.
func (s *session) setInfo(i proto.Info) {
	s.infoMu.Lock()
	i.Codec = s.info.Codec
	s.info = i
	s.infoMu.Unlock()
	s.sendJSON(proto.TInfo, i)
}

// setCodecName kodlayıcı değişince (kodlama iş parçacığından) ekran bilgisini yeniden gönderir.
func (s *session) setCodecName(c string) {
	s.infoMu.Lock()
	s.info.Codec = c
	i := s.info
	s.infoMu.Unlock()
	if i.Screens != nil {
		s.sendJSON(proto.TInfo, i)
	}
}
