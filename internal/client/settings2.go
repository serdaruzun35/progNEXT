package client

// Ayarlar → Güvenlik: ID değiştirme ve iki faktörlü doğrulama (TOTP).

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"prognext/internal/agent"
	"prognext/internal/totp"
)

var pending2FA struct {
	sync.Mutex
	secret string
}

// apiChangeID bu bilgisayarın ID'sini değiştirir.
func (h *Home) apiChangeID(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	readJSON(r, &in)
	in.ID = strings.TrimSpace(in.ID)
	if ServiceState() == "çalışıyor" {
		if err := RunElevated([]string{"service", "change-id", "--id", in.ID}); err != nil {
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
	h.Cfg.Reload()
	cfg.Server, cfg.Pin, cfg.Proxy = h.Cfg.Server, h.Cfg.Pin, h.Cfg.Proxy
	if err := agent.ChangeID(r.Context(), cfg, false, in.ID); err != nil {
		jsonErr(w, err.Error())
		return
	}
	h.restartAgent()
	writeJSON(w, map[string]any{"ok": true, "id": cfg.ID})
}

// api2FANew yeni bir TOTP sırrı ve QR kodu üretir (henüz kaydetmez).
func (h *Home) api2FANew(w http.ResponseWriter, r *http.Request) {
	secret := totp.NewSecret()
	pending2FA.Lock()
	pending2FA.secret = secret
	pending2FA.Unlock()
	host, _ := os.Hostname()
	uri := totp.URI(secret, host)
	png, err := qrcode.Encode(uri, qrcode.Medium, 220)
	if err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]string{
		"secret": secret, "uri": uri,
		"qr": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	})
}

// api2FASet doğrulama kodunu denetleyip 2FA'yı açar ya da kapatır.
func (h *Home) api2FASet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enable bool   `json:"enable"`
		Code   string `json:"code"`
	}
	readJSON(r, &in)
	secret := ""
	if in.Enable {
		pending2FA.Lock()
		secret = pending2FA.secret
		pending2FA.Unlock()
		if secret == "" {
			jsonErr(w, "önce QR kodunu oluşturun")
			return
		}
		if !totp.Verify(secret, in.Code, time.Now()) {
			jsonErr(w, "kod doğrulanamadı; uygulamadaki güncel 6 haneli kodu girin")
			return
		}
	}
	pol, _, _ := h.currentPolicy()
	pol.TwoFA = in.Enable
	if ServiceState() == "çalışıyor" {
		h.Cfg.Reload()
		b, _ := json.Marshal(map[string]any{"policy": pol, "proxy": h.Cfg.Proxy, "totp_secret": secret, "set_totp": true})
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
	cfg.Policy.TwoFA, cfg.TOTPSecret = in.Enable, secret
	if err := cfg.Save(); err != nil {
		jsonErr(w, err.Error())
		return
	}
	pending2FA.Lock()
	pending2FA.secret = ""
	pending2FA.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}
