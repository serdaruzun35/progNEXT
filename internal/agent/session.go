package agent

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"log"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"prognext/internal/codec"
	"prognext/internal/e2e"
	"prognext/internal/filexfer"
	"prognext/internal/netx"
	"prognext/internal/proto"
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
}

// RunSession röle bağlantısı üzerinde oturumu yürütür; bitince döner.
func RunSession(ctx context.Context, conn *netx.Conn, key ed25519.PrivateKey, o SessionOpts) error {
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
	if o.Confirm != nil && !o.Confirm(o.In) {
		ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{Error: "karşı taraf bağlantıyı reddetti"}))
		report(false, "kullanıcı reddetti")
		time.Sleep(300 * time.Millisecond)
		return ErrDenied
	}
	report(true, "")
	log.Printf("oturum başladı: %s (%s) %s", o.In.ClientName, o.In.ClientUser, o.In.ClientIP)

	s := &session{ch: ch, ctx: ctx, cancel: cancel, service: o.Service, input: make(chan func(), 256), spare: make(chan []byte, 2)}
	s.quality.Store(70)
	s.fps.Store(15)
	mons := win.Monitors()
	if err := ch.Send(ctx, proto.MustEncode(proto.TAuthResult, proto.AuthResult{OK: true, Screens: toScreens(mons), Service: o.Service})); err != nil {
		return err
	}
	go s.desktopLoop()
	go s.clipboardLoop()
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
	ch      *e2e.Channel
	ctx     context.Context
	cancel  context.CancelFunc
	service bool

	input    chan func() // masaüstü iş parçacığında çalıştırılacak işler
	inflight atomic.Int32
	quality  atomic.Int32
	fps      atomic.Int32
	screen   atomic.Int32
	refresh  atomic.Bool

	clipSeq  atomic.Uint32 // kendi yazdığımız pano sırası (yankıyı önlemek için)
	recv     filexfer.Receiver
	xferMu   sync.Mutex
	xfers    map[uint32]context.CancelFunc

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
		switch t {
		case proto.TMouse:
			var ev proto.Mouse
			if json.Unmarshal(body, &ev) == nil {
				s.do(func() { s.applyMouse(ev) })
			}
		case proto.TKey:
			var ev proto.Key
			if json.Unmarshal(body, &ev) == nil {
				s.do(func() { s.kb.Key(ev.Code, ev.Down) })
			}
		case proto.TFrameAck:
			if s.inflight.Add(-1) < 0 {
				s.inflight.Store(0)
			}
		case proto.TSettings:
			var st proto.Settings
			if json.Unmarshal(body, &st) == nil {
				if st.Quality >= 10 && st.Quality <= 95 {
					s.quality.Store(int32(st.Quality))
				}
				if st.FPS >= 1 && st.FPS <= 30 {
					s.fps.Store(int32(st.FPS))
				}
				if st.Screen >= 0 && int32(st.Screen) != s.screen.Load() {
					s.screen.Store(int32(st.Screen))
				}
				s.refresh.Store(true)
			}
		case proto.TRefresh:
			s.refresh.Store(true)
		case proto.TCtrlAltDel:
			if err := win.RequestSAS(); err != nil {
				log.Printf("SendSAS: %v", err)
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
		case proto.TBye:
			return nil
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
		txt, err := win.ClipboardText()
		if err != nil || txt == "" || len(txt) > 4<<20 {
			continue
		}
		s.sendJSON(proto.TClipText, proto.ClipText{Text: txt})
	}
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
	dt   win.DesktopTracker
	cap  *win.Capturer
	mons []win.Monitor
	mon  win.Monitor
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
		interval := time.Second / time.Duration(max(s.fps.Load(), 1))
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
			c, err := win.NewCapturer(ds.mon.X, ds.mon.Y, ds.mon.W, ds.mon.H)
			if err != nil {
				log.Printf("yakalayıcı: %v", err)
				reinit = true
				timer.Reset(time.Second)
				continue
			}
			ds.cap = c
			resetNext = true
			s.sendJSON(proto.TInfo, proto.Info{Screens: toScreens(ds.mons), Desktop: ds.dt.Name})
		}
		if s.refresh.Swap(false) {
			resetNext = true
		}
		if s.inflight.Load() >= 2 && !resetNext {
			continue
		}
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
	var enc codec.Encoder
	var seq uint32
	lastCX, lastCY := -2, -2
	for j := range jobs {
		if j.reset {
			enc.Reset()
		}
		enc.Quality = j.quality
		tiles := enc.Encode(j.buf, j.w, j.h)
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
		if err := s.send(proto.EncodeVideo(seq, j.w, j.h, j.cx, j.cy, tiles)); err != nil {
			s.cancel()
			return
		}
	}
}
