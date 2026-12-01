package server

// Olay günlükleri (Web Console → Loglar):
//   file    — uzak oturumlarda aktarılan dosyalar (ajan bildirir)
//   alarm   — güvenlik uyarıları: hatalı cihaz parolası, 2FA, izinsiz IP, engelli cihaz, panel girişi hatası
//   console — yönetim panelinde yapılan işlemler (kim, ne zaman, ne yaptı)

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

const eventsSchema = `
CREATE TABLE IF NOT EXISTS events(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ts INTEGER NOT NULL,
  kind TEXT NOT NULL,
  device TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  ip TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS events_kind_ts ON events(kind, ts);
`

type Event struct {
	ID     int64  `json:"id"`
	TS     int64  `json:"ts"`
	Kind   string `json:"kind"`
	Device string `json:"device"`
	Actor  string `json:"actor"`
	IP     string `json:"ip"`
	Action string `json:"action"`
	Detail string `json:"detail"`
}

// AddEvent olay kaydeder; en fazla 50.000 kayıt tutulur (eskiler silinir).
func (d *DB) AddEvent(kind, device, actor, ip, action, detail string) {
	d.Exec(`INSERT INTO events(ts,kind,device,actor,ip,action,detail) VALUES(?,?,?,?,?,?,?)`,
		time.Now().Unix(), kind, trim(device, 64), trim(actor, 128), trim(ip, 64), trim(action, 128), trim(detail, 1000))
	d.Exec(`DELETE FROM events WHERE id <= (SELECT MAX(id) FROM events) - 50000`)
}

// Events türe göre en yeni olaylar; q boş değilse cihaz/kişi/IP/ayrıntıda arar.
func (d *DB) Events(kind, q string, since int64, limit int) ([]Event, error) {
	like := "%" + q + "%"
	rows, err := d.Query(`SELECT id,ts,kind,device,actor,ip,action,detail FROM events
		WHERE (?='' OR kind=?) AND ts>=? AND (?='' OR device LIKE ? OR actor LIKE ? OR ip LIKE ? OR action LIKE ? OR detail LIKE ?)
		ORDER BY id DESC LIMIT ?`, kind, kind, since, q, like, like, like, like, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var e Event
		if rows.Scan(&e.ID, &e.TS, &e.Kind, &e.Device, &e.Actor, &e.IP, &e.Action, &e.Detail) == nil {
			out = append(out, e)
		}
	}
	return out, rows.Err()
}

// CountEvents belirtilen zamandan bu yana türdeki olay sayısı.
func (d *DB) CountEvents(kind string, since int64) int {
	var n int
	d.QueryRow(`SELECT COUNT(*) FROM events WHERE kind=? AND ts>=?`, kind, since).Scan(&n)
	return n
}

// CountSessions belirtilen zamandan bu yana başarılı oturum sayısı.
func (d *DB) CountSessions(since int64) int {
	var n int
	d.QueryRow(`SELECT COUNT(*) FROM conn_log WHERE started>=? AND status='bağlandı'`, since).Scan(&n)
	return n
}

func (s *Server) apiEvents(w http.ResponseWriter, r *http.Request, u *User) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	ev, err := s.DB.Events(q.Get("kind"), strings.TrimSpace(q.Get("q")), since, limit)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, ev)
}

// apiSummary Web Console karşılama sayfası için özet.
func (s *Server) apiSummary(w http.ResponseWriter, r *http.Request, u *User) {
	ds, _ := s.DB.Devices()
	day := time.Now().Add(-24 * time.Hour).Unix()
	writeJSON(w, map[string]any{
		"devices":     len(ds),
		"online":      s.OnlineCount(),
		"sessions24":  s.DB.CountSessions(day),
		"alarms24":    s.DB.CountEvents("alarm", day),
		"files24":     s.DB.CountEvents("file", day),
		"version":     s.Version,
		"fingerprint": s.Fingerprint,
	})
}

// auditAction yönetim API'sindeki değişiklik isteklerinin günlükte görünen adı.
var auditAction = map[string]string{
	"PATCH /api/admin/devices/{id}":  "Cihaz güncellendi",
	"DELETE /api/admin/devices/{id}": "Cihaz silindi",
	"POST /api/admin/users":          "Kullanıcı eklendi",
	"PATCH /api/admin/users/{id}":    "Kullanıcı güncellendi",
	"DELETE /api/admin/users/{id}":   "Kullanıcı silindi",
	"PUT /api/admin/settings":        "Sunucu ayarları değişti",
	"POST /api/admin/logs/purge":     "Günlükler silindi",
	"POST /api/admin/password":       "Parolasını değiştirdi",
	"POST /api/admin/update":         "Güncelleme paketi yayımlandı",
	"DELETE /api/admin/update":       "Güncelleme yayımdan kaldırıldı",
	"PUT /api/admin/update/auto":     "Otomatik güncelleme ayarı değişti",
}

type statusRec struct {
	http.ResponseWriter
	code int
}

func (s *statusRec) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }

// audited başarılı değişiklik isteklerini Console günlüğüne yazar.
func (s *Server) audited(f adminFunc) adminFunc {
	return func(w http.ResponseWriter, r *http.Request, u *User) {
		if r.Method == http.MethodGet {
			f(w, r, u)
			return
		}
		rec := &statusRec{ResponseWriter: w, code: 200}
		f(rec, r, u)
		if rec.code >= 400 || r.Pattern == "POST /api/admin/logs/purge" { // temizleme kendi kaydını yazar
			return
		}
		action := auditAction[r.Pattern]
		if action == "" {
			action = r.Method + " " + r.URL.Path
		}
		detail := ""
		if id := r.PathValue("id"); id != "" {
			detail = "ID: " + id
			if strings.Contains(r.Pattern, "/users/") {
				if n, _ := strconv.ParseInt(id, 10, 64); n > 0 {
					if t, _ := s.DB.UserByID(n); t != nil {
						detail = "Kullanıcı: " + t.Username
					}
				}
			}
		}
		dev := ""
		if strings.Contains(r.Pattern, "/devices/") {
			dev = r.PathValue("id")
		}
		s.DB.AddEvent("console", dev, u.Username, clientIP(r), action, detail)
	}
}
