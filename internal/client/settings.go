package client

// Ayarlar sayfasının arka ucu (RustDesk: Genel, Güvenlik, Ağ, Görüntüle, Hesap, Hakkında).

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"prognext/internal/agent"
	"prognext/internal/netx"
	"prognext/internal/proto"
)

// randomPasswordOf tek seferlik parola üretir (uzunluk 6/8/10, isteğe bağlı yalnız rakam).
func randomPasswordOf(n int, numeric bool) string {
	chars := "abcdefghjkmnpqrstuvwxyz23456789"
	if numeric {
		chars = "0123456789"
	}
	if n != 6 && n != 10 {
		n = 8
	}
	b := make([]byte, n)
	for i := range b {
		k, _ := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		b[i] = chars[k.Int64()]
	}
	return string(b)
}

// currentPolicy bu bilgisayarın geçerli güvenlik ayarları (servis kuruluysa servisinkiler).
func (h *Home) currentPolicy() (agent.Policy, bool, bool) {
	if ServiceState() == "çalışıyor" {
		if st, err := agent.ReadStatus(); err == nil && st.Policy != nil {
			p := *st.Policy
			p.Normalize()
			return p, true, st.HasPerm
		}
		p := agent.Policy{}
		p.Normalize()
		return p, true, false
	}
	cfg, err := agent.LoadConfig(agent.UserConfigPath())
	if err != nil {
		p := agent.Policy{}
		p.Normalize()
		return p, false, false
	}
	p := cfg.Policy
	p.Normalize()
	return p, false, len(cfg.PermKey) > 0
}

func (h *Home) apiPrefs(w http.ResponseWriter, r *http.Request) {
	h.Cfg.Reload()
	pol, service, hasPerm := h.currentPolicy()
	writeJSON(w, map[string]any{
		"server": h.Cfg.Server, "pin": h.Cfg.Pin, "proxy": h.Cfg.Proxy,
		"client_name": h.Cfg.ClientName, "confirm": h.Cfg.Confirm, "fps": h.Cfg.FPS, "opt": h.Cfg.Opt,
		"username": h.Cfg.Username, "logged_in": h.Cfg.Token != "",
		"policy": pol, "policy_service": service, "has_perm": hasPerm,
		"service": ServiceState(), "version": proto.Version, "id": h.myIDFor(service),
		"install":        map[string]any{"running_installed": RunningInstalled(), "dir": InstallDir()},
		"record_out_dir": OutgoingRecordDir(h.Cfg.Opt), "record_in_dir": incomingRecordDir(service),
	})
}

func incomingRecordDir(service bool) string {
	if service {
		return filepath.Join(filepath.Dir(agent.ProgramDataDir()), "Kayitlar")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Videos", "ProgNEXT", "Gelen")
}

// apiOpenFolder kayıt klasörünü Gezgin'de açar (yalnızca bu iki klasör).
func (h *Home) apiOpenFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Which string `json:"which"`
	}
	readJSON(r, &in)
	h.Cfg.Reload()
	_, service, _ := h.currentPolicy()
	dir := OutgoingRecordDir(h.Cfg.Opt)
	if in.Which == "in" {
		dir = incomingRecordDir(service)
	}
	os.MkdirAll(dir, 0755)
	exec.Command("explorer.exe", dir).Start()
	writeJSON(w, map[string]bool{"ok": true})
}

func (h *Home) myIDFor(service bool) string {
	if service {
		if st, err := agent.ReadStatus(); err == nil {
			return st.ID
		}
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.myID
}

// apiPrefsClient istemci tercihlerini kaydeder (Genel / Görüntüle / Ağ → vekil). Değişiklik anında geçerli.
func (h *Home) apiPrefsClient(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientName *string  `json:"client_name"`
		Confirm    *bool    `json:"confirm"`
		FPS        *int     `json:"fps"`
		Proxy      *string  `json:"proxy"`
		Opt        *Options `json:"opt"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	if in.Proxy != nil {
		*in.Proxy = strings.TrimSpace(*in.Proxy)
		if err := netx.ValidProxy(*in.Proxy); err != nil {
			jsonErr(w, err.Error())
			return
		}
	}
	if in.Opt != nil {
		switch in.Opt.Theme {
		case "", "light", "dark":
		default:
			in.Opt.Theme = ""
		}
		if in.Opt.Lang != "tr" && in.Opt.Lang != "en" {
			in.Opt.Lang = ""
		}
		if in.Opt.Codec != "h264" && in.Opt.Codec != "jpeg" {
			in.Opt.Codec = ""
		}
	}
	proxyChanged := false
	h.Cfg.Update(func(c *Config) {
		if in.ClientName != nil && strings.TrimSpace(*in.ClientName) != "" {
			c.ClientName = strings.TrimSpace(*in.ClientName)
		}
		if in.Confirm != nil {
			c.Confirm = *in.Confirm
		}
		if in.FPS != nil && *in.FPS >= 0 && *in.FPS <= 30 {
			c.FPS = *in.FPS
		}
		if in.Proxy != nil && c.Proxy != *in.Proxy {
			c.Proxy, proxyChanged = *in.Proxy, true
		}
		if in.Opt != nil {
			c.Opt = *in.Opt
		}
	})
	if proxyChanged {
		h.restartAgent()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiPrefsPolicy güvenlik ayarlarını kaydeder. Gözetimsiz servis kuruluysa yönetici izni ister.
func (h *Home) apiPrefsPolicy(w http.ResponseWriter, r *http.Request) {
	var p agent.Policy
	if err := readJSON(r, &p); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	for _, e := range p.IPWhitelist {
		if strings.TrimSpace(e) != "" && !agent.ValidWhitelistEntry(e) {
			jsonErr(w, "geçersiz IP / ağ: "+e+" (ör. 192.168.1.20 veya 10.0.0.0/8)")
			return
		}
	}
	p.Normalize()
	if ServiceState() == "çalışıyor" {
		h.Cfg.Reload()
		b, _ := json.Marshal(struct {
			Policy agent.Policy `json:"policy"`
			Proxy  string       `json:"proxy"`
		}{p, h.Cfg.Proxy})
		f, err := os.CreateTemp("", "pn-ayar-*.json")
		if err != nil {
			jsonErr(w, err.Error())
			return
		}
		f.Write(b)
		f.Close()
		if err := RunElevated([]string{"service", "policy", "--file", f.Name()}); err != nil {
			os.Remove(f.Name())
			jsonErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "elevated": true})
		return
	}
	cfg, err := agent.LoadConfig(agent.UserConfigPath())
	if err != nil {
		jsonErr(w, err.Error())
		return
	}
	old := cfg.Policy
	old.Normalize()
	p.TwoFA = cfg.Policy.TwoFA
	cfg.Policy = p
	if err := cfg.Save(); err != nil {
		jsonErr(w, err.Error())
		return
	}
	if old.TempLen != p.TempLen || old.TempNumeric != p.TempNumeric {
		h.newTempPassword()
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// newTempPassword ayarlara uygun yeni tek seferlik parola üretir.
func (h *Home) newTempPassword() string {
	p := agent.Policy{}
	if cfg, err := agent.LoadConfig(agent.UserConfigPath()); err == nil {
		p = cfg.Policy
	}
	p.Normalize()
	pw := randomPasswordOf(p.TempLen, p.TempNumeric)
	c := agent.TempCred(pw)
	h.mu.Lock()
	h.tempPw, h.creds = pw, []agent.Cred{c}
	h.mu.Unlock()
	return pw
}

// apiPrefsPermPass kalıcı parolayı ayarlar (kurulumsuz modda doğrudan, serviste yönetici izniyle).
func (h *Home) apiPrefsPermPass(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, "geçersiz istek")
		return
	}
	if len(in.Password) < 8 && in.Password != "" {
		jsonErr(w, "kalıcı parola en az 8 karakter olmalı")
		return
	}
	if ServiceState() != "yok" {
		if in.Password == "" {
			jsonErr(w, "gözetimsiz serviste kalıcı parola kaldırılamaz")
			return
		}
		f, err := os.CreateTemp("", "ue-*.tmp")
		if err != nil {
			jsonErr(w, err.Error())
			return
		}
		f.WriteString(in.Password)
		f.Close()
		if err := RunElevated([]string{"service", "password", "--passfile", f.Name()}); err != nil {
			os.Remove(f.Name())
			jsonErr(w, err.Error())
			return
		}
		writeJSON(w, map[string]any{"ok": true, "elevated": true})
		return
	}
	cfg, err := agent.LoadConfig(agent.UserConfigPath())
	if err != nil {
		jsonErr(w, err.Error())
		return
	}
	cfg.SetPermanentPassword(in.Password)
	if err := cfg.Save(); err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// apiServiceCtl gözetimsiz servisi başlatır / durdurur (yönetici izni ister).
func (h *Home) apiServiceCtl(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	readJSON(r, &in)
	if in.Action != "start" && in.Action != "stop" {
		jsonErr(w, "bilinmeyen işlem")
		return
	}
	if ServiceState() == "yok" {
		jsonErr(w, errors.New("gözetimsiz servis kurulu değil").Error())
		return
	}
	if err := RunElevated([]string{"service", in.Action}); err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
