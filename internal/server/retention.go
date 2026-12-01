package server

// Kişisel verilerin saklama süresi (KVKK): bağlantı ve olay günlükleri belirlenen süreden
// eski olunca kendiliğinden silinir. Süre Web Console → Ayarlar'dan seçilir (varsayılan 365 gün).

import (
	"log"
	"net/http"
	"strconv"
	"time"
)

const defaultRetentionDays = 365

// allowedRetention panelde seçilebilen süreler (gün).
var allowedRetention = map[int]bool{30: true, 90: true, 180: true, 365: true, 730: true}

// RetentionDays geçerli saklama süresi.
func (s *Server) RetentionDays() int {
	n, _ := strconv.Atoi(s.DB.Setting("retention_days", strconv.Itoa(defaultRetentionDays)))
	if !allowedRetention[n] {
		n = defaultRetentionDays
	}
	return n
}

// PruneLogs saklama süresi dolan bağlantı ve olay kayıtlarını siler; silinen satır sayısını verir.
func (d *DB) PruneLogs(days int) int64 {
	cut := time.Now().AddDate(0, 0, -days).Unix()
	var n int64
	if r, err := d.Exec(`DELETE FROM conn_log WHERE started < ?`, cut); err == nil {
		c, _ := r.RowsAffected()
		n += c
	}
	if r, err := d.Exec(`DELETE FROM events WHERE ts < ?`, cut); err == nil {
		c, _ := r.RowsAffected()
		n += c
	}
	return n
}

// PurgeAllLogs tüm bağlantı ve olay kayıtlarını siler.
func (d *DB) PurgeAllLogs() int64 {
	var n int64
	for _, q := range []string{`DELETE FROM conn_log WHERE ended > 0 OR started < strftime('%s','now') - 86400`, `DELETE FROM events`} {
		if r, err := d.Exec(q); err == nil {
			c, _ := r.RowsAffected()
			n += c
		}
	}
	return n
}

// retentionLoop açılışta ve 6 saatte bir süresi dolan kayıtları siler.
func (s *Server) retentionLoop() {
	for {
		if n := s.DB.PruneLogs(s.RetentionDays()); n > 0 {
			log.Printf("saklama süresi dolan %d günlük kaydı silindi", n)
		}
		time.Sleep(6 * time.Hour)
	}
}

// apiPurge: {"all": false} → süresi dolanları şimdi sil; {"all": true} → tüm günlükleri sil.
func (s *Server) apiPurge(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		All bool `json:"all"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	var n int64
	action := "Süresi dolan günlükler silindi"
	if in.All {
		n = s.DB.PurgeAllLogs()
		action = "Tüm günlükler silindi"
	} else {
		n = s.DB.PruneLogs(s.RetentionDays())
	}
	writeJSON(w, map[string]any{"ok": true, "deleted": n})
	s.DB.AddEvent("console", "", u.Username, clientIP(r), action, strconv.FormatInt(n, 10)+" kayıt")
}
