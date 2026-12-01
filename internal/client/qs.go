package client

// ProgNEXT Quick Support: TeamViewer QuickSupport benzeri, kurulum gerektirmeyen tek pencere.
// Yalnızca bu bilgisayarın ID'sini ve tek seferlik parolasını gösterir; destek veren kişi bu
// bilgilerle bağlanır. Başka bilgisayara bağlanma, kurulum, gözetimsiz servis veya ayar yoktur.

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"prognext/internal/agent"
	"prognext/internal/netx"
	"prognext/internal/proto"
)

// QSConfigPath Quick Support'un kendi ajan kimliği (ana ProgNEXT'ten ayrı ID).
func QSConfigPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "ProgNEXT", "quicksupport.json")
}

// qsLogPath Quick Support'a gelen bağlantıların geçmişi.
func qsLogPath() string { return connLogPath("quicksupport-gecmis.json") }

// QuickSupport Quick Support penceresinin arka ucu.
type QuickSupport struct {
	mu        sync.Mutex
	cfg       *agent.Config
	stop      context.CancelFunc
	lock      agent.Lockout
	tempPw    string
	creds     []agent.Cred
	id        string
	online    bool
	err       string
	untrusted string
	sessions  map[string]*inSession
}

// Start ajanı başlatır. Sunucu adresi derlemeye gömülüdür (varsayilan-sunucu.json);
// gömülü değilse pencereden bir kez girilir.
func (q *QuickSupport) Start() error {
	cfg, err := agent.LoadConfig(QSConfigPath())
	if err != nil {
		return err
	}
	if DefaultServer != "" { // gömülü sunucu her zaman geçerli
		cfg.Server, cfg.Pin = DefaultServer, netx.NormalizeFP(DefaultPin)
	}
	// Quick Support: yalnızca tek seferlik parola, kalıcı parola ve 2FA yok
	cfg.Policy.PassMode = "temp"
	cfg.Policy.TwoFA = false
	cfg.Save()
	q.cfg = cfg
	q.sessions = map[string]*inSession{}
	q.newPassword()
	q.run()
	return nil
}

func (q *QuickSupport) newPassword() string {
	pw := randomPasswordOf(8, false)
	q.mu.Lock()
	q.tempPw, q.creds = pw, []agent.Cred{agent.TempCred(pw)}
	q.mu.Unlock()
	return pw
}

func (q *QuickSupport) run() {
	ctx, cancel := context.WithCancel(context.Background())
	q.mu.Lock()
	if q.stop != nil {
		q.stop()
	}
	q.stop = cancel
	q.id, q.online, q.err, q.untrusted = q.cfg.ID, false, "", ""
	q.mu.Unlock()
	a := &agent.Agent{Cfg: q.cfg}
	a.OnStatus = func(id string, online bool, err error) {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.id, q.online, q.err, q.untrusted = id, online, "", ""
		if err != nil {
			q.err = err.Error()
			var ue *netx.UntrustedCertError
			if errors.As(err, &ue) {
				q.untrusted = ue.Fingerprint
			}
		}
	}
	a.Handle = agent.InProcessHandler(q.cfg, &q.lock,
		func() []agent.Cred {
			q.mu.Lock()
			defer q.mu.Unlock()
			return append([]agent.Cred{}, q.creds...)
		},
		nil,
		func(in agent.Incoming, cancel context.CancelFunc) {
			q.mu.Lock()
			q.sessions[in.Session] = &inSession{In: in, Started: time.Now().Unix(), cancel: cancel}
			q.mu.Unlock()
		},
		func(in agent.Incoming) {
			q.mu.Lock()
			s := q.sessions[in.Session]
			delete(q.sessions, in.Session)
			q.mu.Unlock()
			if s != nil {
				AddConnLog(qsLogPath(), s)
			}
			// Bir destek oturumu bitince parola yenilenir: aynı parolayla tekrar girilemez
			q.newPassword()
		})
	go a.Run(ctx)
}

// Stop açık oturumları ve sunucu bağlantısını kapatır.
func (q *QuickSupport) Stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, s := range q.sessions {
		s.cancel()
	}
	if q.stop != nil {
		q.stop()
	}
}

func (q *QuickSupport) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", staticFiles())
	mux.HandleFunc("GET /api/state", q.apiState)
	mux.HandleFunc("GET /api/privacy", apiPrivacy)
	mux.HandleFunc("POST /api/newpass", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"password": q.newPassword()})
	})
	mux.HandleFunc("POST /api/kick", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Session string }
		readJSON(r, &in)
		q.mu.Lock()
		s := q.sessions[in.Session]
		q.mu.Unlock()
		if s != nil {
			s.cancel()
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/server", q.apiServer)
	mux.HandleFunc("POST /api/control", func(w http.ResponseWriter, r *http.Request) {
		var in controlReq
		readJSON(r, &in)
		q.mu.Lock()
		s := q.sessions[in.Session]
		q.mu.Unlock()
		controlSession(s, in.NoAudio, in.NoInput, in.NoRecord, in.Disconnect)
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/history/clear", func(w http.ResponseWriter, r *http.Request) {
		ClearConnLog(qsLogPath())
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/trust", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Fingerprint string }
		if readJSON(r, &in) != nil || in.Fingerprint == "" {
			jsonErr(w, "geçersiz istek")
			return
		}
		q.mu.Lock()
		q.cfg.Pin = netx.NormalizeFP(in.Fingerprint)
		q.mu.Unlock()
		q.cfg.Save()
		q.run()
		writeJSON(w, map[string]bool{"ok": true})
	})
	return mux
}

func (q *QuickSupport) apiState(w http.ResponseWriter, r *http.Request) {
	q.mu.Lock()
	defer q.mu.Unlock()
	sessions := []*inSession{}
	for _, s := range q.sessions {
		sessions = append(sessions, s)
	}
	writeJSON(w, map[string]any{
		"id": q.id, "password": q.tempPw, "online": q.online, "error": q.err, "untrusted": q.untrusted,
		"server": q.cfg.Server, "server_fixed": DefaultServer != "", "sessions": sessions, "version": proto.Version,
		"history": LoadConnLog(qsLogPath()),
	})
}

// apiServer gömülü sunucu yoksa pencereden sunucu adresini ve parmak izini alır.
func (q *QuickSupport) apiServer(w http.ResponseWriter, r *http.Request) {
	if DefaultServer != "" {
		jsonErr(w, "sunucu bu sürümde sabittir")
		return
	}
	var in struct {
		Server string `json:"server"`
		Pin    string `json:"pin"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	in.Server = strings.TrimSuffix(strings.TrimSpace(strings.TrimPrefix(in.Server, "https://")), "/")
	if in.Server == "" {
		jsonErr(w, "sunucu adresi gerekli")
		return
	}
	q.mu.Lock()
	q.cfg.Server, q.cfg.Pin = in.Server, netx.NormalizeFP(in.Pin)
	q.mu.Unlock()
	q.cfg.Save()
	q.run()
	writeJSON(w, map[string]bool{"ok": true})
}
