package client

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"prognext/internal/agent"
	"prognext/internal/netx"
	"prognext/internal/proto"
	"prognext/internal/srvproto"
)

const AgentServiceName = "ProgNEXTAjan"

// Home ana pencerenin arka ucu: bu bilgisayarın paylaşımı + bağlantı başlatma.
type Home struct {
	Cfg *Config
	// Restart güncellemeden sonra yeni exe'yi başlatıp bu süreci sonlandırır (main ayarlar).
	Restart func(exe string)
	// Quit bu süreci kapatır (kaldırmadan sonra; main ayarlar).
	Quit func()
	upd  updState
	// direct doğrudan (P2P) bağlantı dinleyicisi (nil: kapalı)
	direct *agent.DirectListener

	mu        sync.Mutex
	agentCfg  *agent.Config
	agentStop context.CancelFunc
	lock      agent.Lockout
	tempPw    string
	creds     []agent.Cred
	myID      string
	online    bool
	agentErr  string
	untrusted string
	sessions  map[string]*inSession
	pending   map[string]chan bool
	pendingIn map[string]agent.Incoming
}

type inSession struct {
	In      agent.Incoming `json:"in"`
	Started int64          `json:"started"`
	cancel  context.CancelFunc
}

func randomPassword() string {
	const chars = "abcdefghjkmnpqrstuvwxyz23456789"
	b := make([]byte, 8)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		b[i] = chars[n.Int64()]
	}
	return string(b)
}

// ServiceState ajan servisinin durumu: "yok", "çalışıyor", "durdu".
func ServiceState() string {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "yok"
	}
	defer windows.CloseServiceHandle(m)
	name, _ := windows.UTF16PtrFromString(AgentServiceName)
	s, err := windows.OpenService(m, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return "yok"
	}
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(s, &st); err != nil {
		return "yok"
	}
	if st.CurrentState == windows.SERVICE_RUNNING {
		return "çalışıyor"
	}
	return "durdu"
}

// Start servis yoksa kurulumsuz (geçici parolalı) paylaşımı başlatır.
func (h *Home) Start() {
	h.sessions = map[string]*inSession{}
	h.pending = map[string]chan bool{}
	h.pendingIn = map[string]agent.Incoming{}
	h.newTempPassword()
	go h.updateLoop()
	go h.recordPruneLoop()
	go func() {
		for {
			if ServiceState() == "çalışıyor" {
				h.stopAgent()
			} else {
				h.mu.Lock()
				running := h.agentStop != nil
				h.mu.Unlock()
				if !running {
					h.startAgent()
				}
			}
			time.Sleep(3 * time.Second)
		}
	}()
}

func (h *Home) stopAgent() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.agentStop != nil {
		h.agentStop()
		h.agentStop = nil
		h.online = false
	}
}

func (h *Home) restartAgent() {
	h.stopAgent()
	if ServiceState() != "çalışıyor" {
		h.startAgent()
	}
}

func (h *Home) startAgent() {
	h.Cfg.Reload()
	cfg, err := agent.LoadConfig(agent.UserConfigPath())
	if err != nil {
		h.mu.Lock()
		h.agentErr = err.Error()
		h.mu.Unlock()
		return
	}
	if cfg.Server != h.Cfg.Server || cfg.Pin != h.Cfg.Pin || cfg.Proxy != h.Cfg.Proxy {
		cfg.Server, cfg.Pin, cfg.Proxy = h.Cfg.Server, h.Cfg.Pin, h.Cfg.Proxy
		cfg.Save()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	h.agentCfg = cfg
	h.agentStop = cancel
	h.myID = cfg.ID
	h.mu.Unlock()

	a := &agent.Agent{Cfg: cfg}
	// Doğrudan (P2P) bağlantı dinleyicisi: süreç başına bir kez açılır; ayarla kapatılabilir
	if !cfg.Policy.NoDirect {
		h.mu.Lock()
		if h.direct == nil {
			if d, err := agent.ListenDirect(agent.DefaultDirectPort); err == nil {
				h.direct = d
			} else {
				log.Printf("doğrudan bağlantı dinlenemiyor: %v", err)
			}
		}
		a.Direct = h.direct
		h.mu.Unlock()
	}
	a.OnStatus = func(id string, online bool, err error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.myID, h.online = id, online
		h.agentErr, h.untrusted = "", ""
		if err != nil {
			h.agentErr = err.Error()
			var ue *netx.UntrustedCertError
			if errors.As(err, &ue) {
				h.untrusted = ue.Fingerprint
			}
		}
	}
	a.Handle = agent.InProcessHandler(cfg, &h.lock,
		func() []agent.Cred {
			h.mu.Lock()
			defer h.mu.Unlock()
			return append([]agent.Cred{}, h.creds...) // kalıcı parola ve ayarlar ajan tarafında eklenir
		},
		h.confirm,
		func(in agent.Incoming, cancel context.CancelFunc) {
			h.mu.Lock()
			h.sessions[in.Session] = &inSession{In: in, Started: time.Now().Unix(), cancel: cancel}
			h.mu.Unlock()
		},
		func(in agent.Incoming) {
			h.mu.Lock()
			s := h.sessions[in.Session]
			delete(h.sessions, in.Session)
			h.mu.Unlock()
			if s != nil {
				AddConnLog(connLogPath("gelen-gecmis.json"), s)
			}
		})
	go a.Run(ctx)
}

func (h *Home) confirm(in agent.Incoming) bool {
	h.Cfg.Reload()
	if !h.Cfg.Confirm {
		return true
	}
	ch := make(chan bool, 1)
	h.mu.Lock()
	h.pending[in.Session] = ch
	h.pendingIn[in.Session] = in
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.pending, in.Session)
		delete(h.pendingIn, in.Session)
		h.mu.Unlock()
	}()
	select {
	case ok := <-ch:
		return ok
	case <-time.After(60 * time.Second):
		return false
	}
}

// ---- HTTP API ----

func (h *Home) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", staticFiles())
	mux.HandleFunc("GET /api/state", h.apiState)
	mux.HandleFunc("POST /api/connect", h.apiConnect)
	mux.HandleFunc("POST /api/settings", h.apiSettings)
	mux.HandleFunc("POST /api/trust", h.apiTrust)
	mux.HandleFunc("POST /api/login", h.apiLogin)
	mux.HandleFunc("POST /api/logout", h.apiLogout)
	mux.HandleFunc("GET /api/book", h.apiBook)
	mux.HandleFunc("POST /api/newpass", h.apiNewPass)
	mux.HandleFunc("POST /api/confirm", h.apiConfirm)
	mux.HandleFunc("POST /api/kick", h.apiKick)
	mux.HandleFunc("POST /api/control", func(w http.ResponseWriter, r *http.Request) {
		var in controlReq
		readJSON(r, &in)
		h.mu.Lock()
		s := h.sessions[in.Session]
		h.mu.Unlock()
		controlSession(s, in.NoAudio, in.NoInput, in.NoRecord, in.Disconnect)
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/recent/remove", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID string `json:"id"`
		}
		readJSON(r, &in)
		h.Cfg.Update(func(c *Config) {
			out := c.Recent[:0]
			for _, x := range c.Recent {
				if x.ID != in.ID {
					out = append(out, x)
				}
			}
			c.Recent = out
		})
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/incoming-log", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, LoadConnLog(connLogPath("gelen-gecmis.json")))
	})
	mux.HandleFunc("POST /api/incoming-log/clear", func(w http.ResponseWriter, r *http.Request) {
		ClearConnLog(connLogPath("gelen-gecmis.json"))
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/forget-peers", h.apiForgetPeers)
	mux.HandleFunc("POST /api/service", h.apiService)
	mux.HandleFunc("POST /api/update", h.apiUpdate)
	mux.HandleFunc("POST /api/install", h.apiInstall)
	mux.HandleFunc("GET /api/license", apiLicense)
	mux.HandleFunc("GET /api/privacy", apiPrivacy)
	mux.HandleFunc("GET /api/prefs", h.apiPrefs)
	mux.HandleFunc("POST /api/prefs/client", h.apiPrefsClient)
	mux.HandleFunc("POST /api/prefs/policy", h.apiPrefsPolicy)
	mux.HandleFunc("POST /api/prefs/permpass", h.apiPrefsPermPass)
	mux.HandleFunc("POST /api/service/ctl", h.apiServiceCtl)
	mux.HandleFunc("POST /api/prefs/changeid", h.apiChangeID)
	mux.HandleFunc("POST /api/prefs/open", h.apiOpenFolder)
	mux.HandleFunc("POST /api/prefs/2fa/new", h.api2FANew)
	mux.HandleFunc("POST /api/prefs/2fa/set", h.api2FASet)
	mux.HandleFunc("POST /api/uninstall", h.apiUninstall)
	mux.HandleFunc("POST /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		h.checkUpdateEx(true)
		writeJSON(w, h.updateInfo())
	})
	return mux
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func (h *Home) apiState(w http.ResponseWriter, r *http.Request) {
	h.Cfg.Reload()
	svc := ServiceState()
	me := map[string]any{"mode": "portable", "service": svc}
	h.mu.Lock()
	if svc == "çalışıyor" {
		me["mode"] = "service"
		if st, err := agent.ReadStatus(); err == nil {
			me["id"], me["online"], me["error"], me["has_perm"] = st.ID, st.Online, st.Error, st.HasPerm
			me["server"] = st.Server
			me["service_version"] = st.Version
		}
	} else {
		me["id"], me["online"], me["error"], me["temp_password"] = h.myID, h.online, h.agentErr, h.tempPw
		me["untrusted"] = h.untrusted
		if cfg, err := agent.LoadConfig(agent.UserConfigPath()); err == nil {
			p := cfg.Policy
			p.Normalize()
			me["pass_mode"], me["has_perm"] = p.PassMode, len(cfg.PermKey) > 0
		}
	}
	sessions := []*inSession{}
	for _, s := range h.sessions {
		sessions = append(sessions, s)
	}
	pending := []agent.Incoming{}
	for _, in := range h.pendingIn {
		pending = append(pending, in)
	}
	h.mu.Unlock()
	writeJSON(w, map[string]any{
		"me": me,
		"settings": map[string]any{
			"server": h.Cfg.Server, "pin": h.Cfg.Pin, "username": h.Cfg.Username, "logged_in": h.Cfg.Token != "",
			"client_name": h.Cfg.ClientName, "confirm": h.Cfg.Confirm, "fps": h.Cfg.FPS, "theme": h.Cfg.Opt.Theme,
		},
		"recent":   h.Cfg.Recent,
		"sessions": sessions,
		"pending":  pending,
		"version":  proto.Version,
		"update":   h.updateInfo(),
		"install": map[string]any{
			"installed": IsInstalled(), "running_installed": RunningInstalled(),
			"installed_version": InstalledVersion(), "dir": InstallDir(),
		},
	})
}

func (h *Home) apiConnect(w http.ResponseWriter, r *http.Request) {
	var in struct{ ID, Password string }
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	id := strings.ReplaceAll(strings.TrimSpace(in.ID), " ", "")
	if id == "" || in.Password == "" {
		jsonErr(w, "ID ve parola gerekli")
		return
	}
	if err := LaunchViewer(id, in.Password); err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// LaunchViewer ayrı bir süreçte görüntüleyici penceresi açar; parola stdin ile aktarılır.
func LaunchViewer(id, password string) error {
	exe, _ := os.Executable()
	cmd := exec.Command(exe, "view", "--id", id)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	io.WriteString(stdin, password+"\n")
	stdin.Close()
	go cmd.Wait()
	return nil
}

func (h *Home) apiSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Server string `json:"server"`
		Pin    string `json:"pin"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	in.Server = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(in.Server, "https://"), "wss://"))
	in.Server = strings.TrimSuffix(in.Server, "/")
	changed := false
	h.Cfg.Update(func(c *Config) {
		changed = c.Server != in.Server || c.Pin != netx.NormalizeFP(in.Pin)
		c.Server, c.Pin = in.Server, netx.NormalizeFP(in.Pin)
		if changed {
			c.Token, c.Username = "", ""
		}
	})
	if changed {
		h.restartAgent()
		go h.checkUpdate()
	}
	// Bağlantı testi
	res := map[string]any{"ok": true}
	if in.Server != "" {
		cl := netx.Server{Addr: in.Server, Pin: h.Cfg.Pin, Proxy: h.Cfg.Proxy}.HTTPClient()
		resp, err := cl.Get(netx.Server{Addr: in.Server}.URL("/api/health", nil))
		if err != nil {
			var ue *netx.UntrustedCertError
			if errors.As(err, &ue) {
				res["untrusted"] = ue.Fingerprint
			} else {
				res["warning"] = "sunucuya ulaşılamadı: " + err.Error()
			}
		} else {
			resp.Body.Close()
		}
	}
	writeJSON(w, res)
}

func (h *Home) apiTrust(w http.ResponseWriter, r *http.Request) {
	var in struct{ Fingerprint string }
	if err := readJSON(r, &in); err != nil || in.Fingerprint == "" {
		jsonErr(w, "geçersiz istek")
		return
	}
	h.Cfg.Update(func(c *Config) { c.Pin = netx.NormalizeFP(in.Fingerprint) })
	h.restartAgent()
	writeJSON(w, map[string]bool{"ok": true})
}

func (h *Home) srv() netx.Server {
	return netx.Server{Addr: h.Cfg.Server, Pin: h.Cfg.Pin, Proxy: h.Cfg.Proxy}
}

func (h *Home) apiLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	b, _ := json.Marshal(in)
	s := h.srv()
	resp, err := s.HTTPClient().Post(s.URL(srvproto.PathClientLogin, nil), "application/json", strings.NewReader(string(b)))
	if err != nil {
		jsonErr(w, err.Error())
		return
	}
	defer resp.Body.Close()
	var out struct {
		Token    string `json:"token"`
		Username string `json:"username"`
		Error    string `json:"error"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || out.Token == "" {
		jsonErr(w, firstNonEmpty(out.Error, resp.Status))
		return
	}
	h.Cfg.Update(func(c *Config) { c.Token, c.Username = out.Token, out.Username })
	writeJSON(w, map[string]bool{"ok": true})
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (h *Home) apiLogout(w http.ResponseWriter, r *http.Request) {
	h.Cfg.Update(func(c *Config) { c.Token, c.Username = "", "" })
	writeJSON(w, map[string]bool{"ok": true})
}

func (h *Home) apiBook(w http.ResponseWriter, r *http.Request) {
	h.Cfg.Reload()
	if h.Cfg.Token == "" {
		writeJSON(w, []srvproto.BookEntry{})
		return
	}
	s := h.srv()
	req, _ := http.NewRequest("GET", s.URL(srvproto.PathClientBook, nil), nil)
	req.Header.Set("Authorization", "Bearer "+h.Cfg.Token)
	resp, err := s.HTTPClient().Do(req)
	if err != nil {
		jsonErr(w, err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		h.Cfg.Update(func(c *Config) { c.Token = "" })
		jsonErr(w, "sunucu oturumu sona erdi, yeniden giriş yapın")
		return
	}
	var book []srvproto.BookEntry
	json.NewDecoder(resp.Body).Decode(&book)
	if book == nil {
		book = []srvproto.BookEntry{}
	}
	writeJSON(w, book)
}

func (h *Home) apiNewPass(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"password": h.newTempPassword()})
}

func (h *Home) apiConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Session string
		Accept  bool
	}
	readJSON(r, &in)
	h.mu.Lock()
	ch := h.pending[in.Session]
	h.mu.Unlock()
	if ch != nil {
		select {
		case ch <- in.Accept:
		default:
		}
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (h *Home) apiKick(w http.ResponseWriter, r *http.Request) {
	var in struct{ Session string }
	readJSON(r, &in)
	h.mu.Lock()
	s := h.sessions[in.Session]
	h.mu.Unlock()
	if s != nil {
		s.cancel()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (h *Home) apiForgetPeers(w http.ResponseWriter, r *http.Request) {
	h.Cfg.Update(func(c *Config) { c.KnownPeers = map[string][]byte{} })
	writeJSON(w, map[string]bool{"ok": true})
}

// apiService gözetimsiz erişim servisini yönetici yetkisiyle kurar / kaldırır / parolasını ayarlar.
func (h *Home) apiService(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action   string `json:"action"` // install | uninstall | password
		Password string `json:"password"`
		All      bool   `json:"all"` // uninstall: ayarları ve kimliği de sil
		// install: lisans sözleşmesi onayı
		AcceptLicense bool `json:"accept_license"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	if in.Action == "install" {
		if !in.AcceptLicense {
			jsonErr(w, "Kurulum için lisans sözleşmesini kabul etmelisiniz.")
			return
		}
		h.Cfg.Update(func(c *Config) { c.LicenseAccepted = licenseStamp() })
	}
	h.Cfg.Reload()
	args := []string{"service", in.Action}
	switch in.Action {
	case "install", "password":
		if len(in.Password) < 8 {
			jsonErr(w, "kalıcı parola en az 8 karakter olmalı")
			return
		}
		f, err := os.CreateTemp("", "ue-*.tmp")
		if err != nil {
			jsonErr(w, err.Error())
			return
		}
		f.WriteString(in.Password)
		f.Close()
		args = append(args, "--passfile", f.Name())
		if in.Action == "install" {
			if h.Cfg.Server == "" {
				os.Remove(f.Name())
				jsonErr(w, "önce Ayarlar'dan sunucu adresini girin")
				return
			}
			args = append(args, "--server", h.Cfg.Server, "--pin", h.Cfg.Pin)
		}
		go func() { time.Sleep(2 * time.Minute); os.Remove(f.Name()) }()
	case "uninstall":
		if in.All {
			args = append(args, "--tumu")
		}
	default:
		jsonErr(w, "bilinmeyen işlem")
		return
	}
	if err := RunElevated(args); err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// RunElevated bu programı yönetici olarak (UAC istemiyle) çalıştırır.
func RunElevated(args []string) error {
	exe, _ := os.Executable()
	q := make([]string, len(args))
	for i, a := range args {
		q[i] = `"` + strings.ReplaceAll(a, `"`, ``) + `"`
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(strings.Join(q, " "))
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	if err := windows.ShellExecute(0, verb, file, params, dir, windows.SW_HIDE); err != nil {
		return fmt.Errorf("yönetici izni alınamadı: %w", err)
	}
	log.Printf("yönetici işlemi başlatıldı: %v", args[:2])
	return nil
}

func (h *Home) apiInstall(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Desktop       bool `json:"desktop"`
		AcceptLicense bool `json:"accept_license"`
	}
	readJSON(r, &in)
	if !in.AcceptLicense {
		jsonErr(w, "Kurulum için lisans sözleşmesini kabul etmelisiniz.")
		return
	}
	h.Cfg.Update(func(c *Config) { c.LicenseAccepted = licenseStamp() })
	if err := Install(InstallOptions{Desktop: in.Desktop}); err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
	if h.Restart != nil {
		go func() {
			time.Sleep(300 * time.Millisecond)
			h.Restart(InstalledExe()) // kurulu kopyayı aç, bu pencereyi kapat
		}()
	}
}

func (h *Home) apiUninstall(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RemoveData bool `json:"remove_data"`
	}
	readJSON(r, &in)
	h.stopAgent()
	if err := Uninstall(in.RemoveData); err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
	if h.Quit != nil {
		go func() {
			time.Sleep(300 * time.Millisecond)
			h.Quit()
		}()
	}
}
