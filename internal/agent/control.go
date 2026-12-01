package agent

import (
	"context"
	"fmt"
	"log"
	"sync"
	"sync/atomic"

	"prognext/internal/proto"
	"prognext/internal/win"
)

// Control, bağlanılan bilgisayardaki kişinin açık bir oturumu yönetmesini sağlar
// (Quick Support / bağlantı paneli): sesi paylaşmayı ve uzaktan kontrolü durdurma, bağlantıyı kesme.
type Control struct {
	NoAudio  atomic.Bool
	NoInput  atomic.Bool
	NoRecord atomic.Bool // destek verenin oturumu kaydetmesine izin verme
	// Recording destek veren oturumu şu an kaydediyor (panelde gösterilir; oturum günceller)
	Recording atomic.Bool
	cancel    context.CancelFunc
	changed   chan struct{}
}

func NewControl(cancel context.CancelFunc) *Control {
	return &Control{cancel: cancel, changed: make(chan struct{}, 1)}
}

// Set ses, kontrol ve kayıt izinlerini değiştirir; açık oturum bunu hemen uygular ve karşıya bildirir.
func (c *Control) Set(noAudio, noInput, noRecord bool) {
	c.NoAudio.Store(noAudio)
	c.NoInput.Store(noInput)
	c.NoRecord.Store(noRecord)
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

// Disconnect oturumu sonlandırır.
func (c *Control) Disconnect() {
	if c.cancel != nil {
		c.cancel()
	}
}

// ---- Oturum tarafı: ses ----

type audioState struct {
	mu     sync.Mutex
	want   bool // destek veren ses istiyor
	cancel context.CancelFunc
}

// audioUpdate istenen ve izin verilen duruma göre ses yakalamayı başlatır / durdurur.
func (s *session) audioUpdate() {
	a := &s.audio
	a.mu.Lock()
	defer a.mu.Unlock()
	run := a.want && !s.pol.NoAudio && (s.ctl == nil || !s.ctl.NoAudio.Load())
	if run == (a.cancel != nil) {
		return
	}
	if !run {
		a.cancel()
		a.cancel = nil
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	a.cancel = cancel
	go func() {
		err := win.CaptureAudio(ctx, func(c win.AudioChunk) {
			if s.inflightAudio.Load() > 8 { // ağ yavaşsa eski sesi biriktirme, at
				return
			}
			s.inflightAudio.Add(1)
			go func() {
				defer s.inflightAudio.Add(-1)
				s.send(proto.EncodeAudio(c.Rate, c.Channels, c.PCM))
			}()
		})
		if err != nil && ctx.Err() == nil {
			log.Printf("ses yakalama: %v", err)
			s.sendJSON(proto.TStatus, s.statusMsg("Ses aktarılamıyor: "+err.Error()))
		}
	}()
}

func (s *session) audioStop() {
	s.audio.mu.Lock()
	if s.audio.cancel != nil {
		s.audio.cancel()
		s.audio.cancel = nil
	}
	s.audio.mu.Unlock()
}

// controlLoop bağlantı panelindeki değişiklikleri uygular ve destek verene bildirir.
func (s *session) controlLoop() {
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.ctl.changed:
			s.audioUpdate()
			if s.ctl.NoInput.Load() {
				s.do(func() { s.kb.ReleaseAll() })
			}
			if s.ctl.NoRecord.Load() && s.remoteRec.Load() {
				s.setRemoteRec(false) // destek veren kaydı durdurur (izleyici bu bildirimi uygular)
			}
			s.sendJSON(proto.TStatus, s.statusMsg(""))
		}
	}
}

// statusMsg oturumun güncel durum bildirimi (blocked yalnızca masaüstü iş parçacığında
// değişir; burada okunması yalnızca gösterim amaçlıdır).
func (s *session) statusMsg(errText string) proto.Status {
	st := proto.Status{BlockInput: s.blocked, Privacy: s.privacy.Active(), Error: errText}
	if s.ctl != nil {
		st.HostNoAudio, st.HostNoInput, st.HostNoRecord = s.ctl.NoAudio.Load(), s.ctl.NoInput.Load(), s.ctl.NoRecord.Load()
	}
	return st
}

// ---- Oturum bandı (bilgisayarın başındaki kişiye bağlantı ve kayıt bildirimi) ----

func (s *session) bannerUpdate() {
	if s.bannerOff {
		return
	}
	who := s.in.ClientName
	if who == "" {
		who = "?"
	}
	if s.in.ClientIP != "" {
		who += " (" + s.in.ClientIP + ")"
	}
	recOn := s.remoteRec.Load() || s.rec != nil
	var text string
	if win.TurkishUI() {
		text = "● ProgNEXT: " + who + " bu bilgisayara bağlı"
		if recOn {
			text += "  ·  Oturum kaydediliyor"
		}
	} else {
		text = "● ProgNEXT: " + who + " is connected to this computer"
		if recOn {
			text += "  ·  Session is being recorded"
		}
	}
	s.banner.Set(text, recOn)
}

func (s *session) setRemoteRec(on bool) {
	s.remoteRec.Store(on)
	if s.ctl != nil {
		s.ctl.Recording.Store(on)
	}
	s.bannerUpdate()
	if on {
		s.event("file", "Oturum kaydı başlatıldı", "destek veren tarafta video kaydı")
	}
}

// event panel günlüğüne olay bildirir (bildirim kanalı yoksa yok sayılır).
func (s *session) event(kind, action, detail string) {
	if s.ev != nil {
		go s.ev(kind, action, detail)
	}
}

func fmtBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}
