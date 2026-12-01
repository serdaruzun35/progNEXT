package server

import (
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"prognext/internal/srvproto"
	"prognext/internal/update"
)

//go:embed web
var webFS embed.FS

func copyBuf(w io.Writer, r io.Reader) (int64, error) { return io.Copy(w, r) }

const cookieName = "ue_oturum"

// Handler tüm HTTP uç noktalarını döndürür.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET "+srvproto.PathDevice, s.handleDevice)
	mux.HandleFunc("GET "+srvproto.PathConnect, s.handleConnect)
	mux.HandleFunc("GET "+srvproto.PathRelay, s.handleRelay)

	mux.HandleFunc("POST "+srvproto.PathClientLogin, s.apiClientLogin)
	mux.HandleFunc("GET "+srvproto.PathClientBook, s.apiClientBook)

	mux.HandleFunc("GET "+update.PathManifest, s.apiUpdateManifest)
	mux.HandleFunc("GET "+update.PathDownload, s.apiUpdateDownload)
	mux.HandleFunc("GET /api/admin/update", s.admin(s.apiAdminUpdate, true))
	mux.HandleFunc("POST /api/admin/update", s.admin(s.apiAdminUpdateUpload, true))
	mux.HandleFunc("DELETE /api/admin/update", s.admin(s.apiAdminUpdateDelete, true))
	mux.HandleFunc("PUT /api/admin/update/auto", s.admin(s.apiAdminUpdateAuto, true))

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "version": s.Version})
	})

	mux.HandleFunc("POST /api/admin/login", s.apiLogin)
	mux.HandleFunc("POST /api/admin/logout", s.apiLogout)
	mux.HandleFunc("GET /api/admin/me", s.admin(s.apiMe, false))
	mux.HandleFunc("POST /api/admin/password", s.admin(s.apiOwnPassword, false))
	mux.HandleFunc("GET /api/admin/devices", s.admin(s.apiDevices, true))
	mux.HandleFunc("PATCH /api/admin/devices/{id}", s.admin(s.apiDeviceUpdate, true))
	mux.HandleFunc("DELETE /api/admin/devices/{id}", s.admin(s.apiDeviceDelete, true))
	mux.HandleFunc("GET /api/admin/logs", s.admin(s.apiLogs, true))
	mux.HandleFunc("GET /api/admin/events", s.admin(s.apiEvents, true))
	mux.HandleFunc("GET /api/admin/summary", s.admin(s.apiSummary, true))
	mux.HandleFunc("POST /api/admin/logs/purge", s.admin(s.apiPurge, true))
	mux.HandleFunc("GET /api/admin/users", s.admin(s.apiUsers, true))
	mux.HandleFunc("POST /api/admin/users", s.admin(s.apiUserCreate, true))
	mux.HandleFunc("PATCH /api/admin/users/{id}", s.admin(s.apiUserUpdate, true))
	mux.HandleFunc("DELETE /api/admin/users/{id}", s.admin(s.apiUserDelete, true))
	mux.HandleFunc("GET /api/admin/settings", s.admin(s.apiSettings, true))
	mux.HandleFunc("PUT /api/admin/settings", s.admin(s.apiSettingsPut, true))

	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})

	return securityHeaders(mux)
}

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		w.Header().Set("Referrer-Policy", "no-referrer")
		h.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

type adminFunc func(w http.ResponseWriter, r *http.Request, u *User)

// admin oturum çerezi + CSRF başlığını denetler.
func (s *Server) admin(f adminFunc, needAdmin bool) http.HandlerFunc {
	f = s.audited(f)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Header.Get("X-Istek") != "1" {
			jsonErr(w, http.StatusForbidden, "geçersiz istek")
			return
		}
		ck, err := r.Cookie(cookieName)
		if err != nil {
			jsonErr(w, http.StatusUnauthorized, "oturum açın")
			return
		}
		u, err := s.DB.TokenUser(ck.Value, "panel")
		if err != nil || u == nil {
			jsonErr(w, http.StatusUnauthorized, "oturum süresi doldu")
			return
		}
		if needAdmin && u.Role != "admin" {
			jsonErr(w, http.StatusForbidden, "bu işlem için yönetici yetkisi gerekir")
			return
		}
		f(w, r, u)
	}
}

func (s *Server) checkLogin(w http.ResponseWriter, r *http.Request) (*User, bool) {
	ip := clientIP(r)
	if s.limiter.count("login:"+ip, 15*time.Minute) >= 10 {
		jsonErr(w, http.StatusTooManyRequests, "çok fazla hatalı deneme, 15 dakika sonra tekrar deneyin")
		return nil, false
	}
	var in struct{ Username, Password string }
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return nil, false
	}
	u, _ := s.DB.UserByName(strings.TrimSpace(in.Username))
	if u == nil || u.Disabled || !CheckPass(u, in.Password) {
		s.limiter.allow("login:"+ip, 1000, 15*time.Minute)
		s.DB.AddEvent("alarm", "", trim(strings.TrimSpace(in.Username), 64), ip, "Hatalı giriş denemesi", r.URL.Path)
		jsonErr(w, http.StatusUnauthorized, "kullanıcı adı veya parola hatalı")
		return nil, false
	}
	return u, true
}

func (s *Server) apiLogin(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Istek") != "1" {
		jsonErr(w, http.StatusForbidden, "geçersiz istek")
		return
	}
	u, ok := s.checkLogin(w, r)
	if !ok {
		return
	}
	t, exp, err := s.DB.NewToken(u.ID, "panel", 12*time.Hour)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "sunucu hatası")
		return
	}
	s.DB.AddEvent("console", "", u.Username, clientIP(r), "Panele giriş yaptı", "")
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: t, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteStrictMode, Expires: time.Unix(exp, 0),
	})
	writeJSON(w, u)
}

func (s *Server) apiLogout(w http.ResponseWriter, r *http.Request) {
	if ck, err := r.Cookie(cookieName); err == nil {
		s.DB.DeleteToken(ck.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiMe(w http.ResponseWriter, r *http.Request, u *User) {
	writeJSON(w, map[string]any{"user": u, "version": s.Version, "fingerprint": s.Fingerprint, "online": s.OnlineCount()})
}

func (s *Server) apiOwnPassword(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct{ Old, New string }
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	if !CheckPass(u, in.Old) {
		jsonErr(w, http.StatusBadRequest, "mevcut parola hatalı")
		return
	}
	if len(in.New) < 8 {
		jsonErr(w, http.StatusBadRequest, "yeni parola en az 8 karakter olmalı")
		return
	}
	if err := s.DB.SetUserPassword(u.ID, in.New); err != nil {
		jsonErr(w, http.StatusInternalServerError, "sunucu hatası")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiDevices(w http.ResponseWriter, r *http.Request, u *User) {
	ds, err := s.DB.Devices()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, d := range ds {
		d.Online = s.IsOnline(d.ID)
	}
	if ds == nil {
		ds = []*Device{}
	}
	writeJSON(w, ds)
}

func (s *Server) apiDeviceUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	id := r.PathValue("id")
	var in struct {
		Alias, Group, Note string
		Blocked            bool
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	if err := s.DB.UpdateDevice(id, trim(in.Alias, 64), trim(in.Group, 64), trim(in.Note, 500), in.Blocked); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if in.Blocked {
		s.Kick(id)
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiDeviceDelete(w http.ResponseWriter, r *http.Request, u *User) {
	id := r.PathValue("id")
	if err := s.DB.DeleteDevice(id); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Kick(id)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiLogs(w http.ResponseWriter, r *http.Request, u *User) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 2000 {
		limit = 300
	}
	ls, err := s.DB.Logs(limit, r.URL.Query().Get("target"))
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ls == nil {
		ls = []*ConnLog{}
	}
	writeJSON(w, ls)
}

func (s *Server) apiUsers(w http.ResponseWriter, r *http.Request, u *User) {
	us, err := s.DB.Users()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, us)
}

func validRole(r string) bool { return r == "admin" || r == "user" }

func (s *Server) apiUserCreate(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct{ Username, Password, Role string }
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.Username == "" || len(in.Username) > 64 || len(in.Password) < 8 || !validRole(in.Role) {
		jsonErr(w, http.StatusBadRequest, "kullanıcı adı gerekli, parola en az 8 karakter, rol admin/user olmalı")
		return
	}
	if err := s.DB.CreateUser(in.Username, in.Password, in.Role); err != nil {
		jsonErr(w, http.StatusBadRequest, "kullanıcı oluşturulamadı (ad kullanılıyor olabilir)")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiUserUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	target, _ := s.DB.UserByID(id)
	if target == nil {
		jsonErr(w, http.StatusNotFound, "kullanıcı bulunamadı")
		return
	}
	var in struct {
		Password string
		Role     string
		Disabled bool
	}
	if err := readJSON(r, &in); err != nil || !validRole(in.Role) {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	if target.Role == "admin" && (in.Role != "admin" || in.Disabled) {
		if n, _ := s.DB.AdminCount(); n <= 1 {
			jsonErr(w, http.StatusBadRequest, "son yöneticinin yetkisi kaldırılamaz")
			return
		}
	}
	if in.Password != "" {
		if len(in.Password) < 8 {
			jsonErr(w, http.StatusBadRequest, "parola en az 8 karakter olmalı")
			return
		}
		if err := s.DB.SetUserPassword(id, in.Password); err != nil {
			jsonErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.DB.UpdateUser(id, in.Role, in.Disabled); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiUserDelete(w http.ResponseWriter, r *http.Request, u *User) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if id == u.ID {
		jsonErr(w, http.StatusBadRequest, "kendinizi silemezsiniz")
		return
	}
	target, _ := s.DB.UserByID(id)
	if target != nil && target.Role == "admin" {
		if n, _ := s.DB.AdminCount(); n <= 1 {
			jsonErr(w, http.StatusBadRequest, "son yönetici silinemez")
			return
		}
	}
	if err := s.DB.DeleteUser(id); err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiSettings(w http.ResponseWriter, r *http.Request, u *User) {
	writeJSON(w, map[string]any{
		"require_login":  s.DB.Setting("require_login", "0") == "1",
		"fingerprint":    s.Fingerprint,
		"retention_days": s.RetentionDays(),
	})
}

func (s *Server) apiSettingsPut(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		RequireLogin  *bool `json:"require_login"`
		RetentionDays *int  `json:"retention_days"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	if in.RequireLogin != nil {
		v := "0"
		if *in.RequireLogin {
			v = "1"
		}
		s.DB.SetSetting("require_login", v)
	}
	if in.RetentionDays != nil {
		if !allowedRetention[*in.RetentionDays] {
			jsonErr(w, http.StatusBadRequest, "geçersiz saklama süresi")
			return
		}
		s.DB.SetSetting("retention_days", strconv.Itoa(*in.RetentionDays))
		s.DB.PruneLogs(*in.RetentionDays)
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// ---- İstemci (adres defteri) ----

func (s *Server) apiClientLogin(w http.ResponseWriter, r *http.Request) {
	u, ok := s.checkLogin(w, r)
	if !ok {
		return
	}
	t, exp, err := s.DB.NewToken(u.ID, "client", 30*24*time.Hour)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, "sunucu hatası")
		return
	}
	writeJSON(w, map[string]any{"token": t, "expires": exp, "username": u.Username})
}

func (s *Server) apiClientBook(w http.ResponseWriter, r *http.Request) {
	u, _ := s.DB.TokenUser(bearer(r), "client")
	if u == nil {
		jsonErr(w, http.StatusUnauthorized, "oturum açın")
		return
	}
	ds, err := s.DB.Devices()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := []srvproto.BookEntry{}
	for _, d := range ds {
		if d.Blocked {
			continue
		}
		out = append(out, srvproto.BookEntry{ID: d.ID, Alias: d.Alias, Hostname: d.Hostname, Group: d.Group, Online: s.IsOnline(d.ID), LastSeen: d.LastSeen})
	}
	writeJSON(w, out)
}
