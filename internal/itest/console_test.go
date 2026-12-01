package itest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"prognext/internal/client"
	"prognext/internal/netx"
	"prognext/internal/server"
)

// TestConsoleEventsAndControl: hatalı parola Alarm günlüğüne, dosya aktarımı Dosya günlüğüne
// düşer; Quick Support panelinden "kontrolü durdur / sesi kapat" destek verene bildirilir;
// biten oturum Quick Support geçmişine yazılır.
func TestConsoleEventsAndControl(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("APPDATA", filepath.Join(dir, "appdata"))
	os.Setenv("LOCALAPPDATA", filepath.Join(dir, "local"))
	oldProfile := os.Getenv("USERPROFILE")
	os.Setenv("USERPROFILE", dir) // oturum kaydı geçici klasöre yazılsın
	defer os.Setenv("USERPROFILE", oldProfile)
	db, err := server.OpenDB(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ts := httptest.NewTLSServer(server.New(db, "", "test").Handler())
	defer ts.Close()
	fp := netx.CertFingerprint(ts.Certificate().Raw)
	addr := strings.TrimPrefix(ts.URL, "https://")
	oldS, oldP := client.DefaultServer, client.DefaultPin
	client.DefaultServer, client.DefaultPin = addr, fp
	defer func() { client.DefaultServer, client.DefaultPin = oldS, oldP }()

	q := &client.QuickSupport{}
	if err := q.Start(); err != nil {
		t.Fatal(err)
	}
	defer q.Stop()
	h := q.Handler()
	call := func(method, path string, body any) map[string]any {
		var rd *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		} else {
			rd = bytes.NewReader(nil)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, path, rd))
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return m
	}
	var st map[string]any
	for i := 0; i < 100; i++ {
		if st = call("GET", "/api/state", nil); st["online"] == true {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	id, pw := st["id"].(string), st["password"].(string)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	connect := func(password string) *client.Viewer {
		ccfg := client.LoadConfig()
		ccfg.Server, ccfg.Pin = addr, fp
		v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: password}
		go v.Run(ctx)
		waitFor(t, 20*time.Second, func() bool {
			e := strings.Join(v.Events(), "\n")
			return strings.Contains(e, `"t":"auth"`) || strings.Contains(e, `"t":"closed"`)
		})
		return v
	}

	// 1) Hatalı parola → Alarm
	connect("yanlisparola")
	waitFor(t, 5*time.Second, func() bool { ev, _ := db.Events("alarm", "", 0, 10); return len(ev) > 0 })
	ev, _ := db.Events("alarm", "", 0, 10)
	if ev[0].Action != "Hatalı cihaz parolası" || ev[0].Device != id {
		t.Fatalf("alarm beklenmedik: %+v", ev[0])
	}

	// 2) Doğru parola, dosya gönder → Dosya günlüğü
	v := connect(pw)
	if !strings.Contains(strings.Join(v.Events(), "\n"), `"t":"auth"`) {
		t.Fatalf("bağlanamadı: %v", v.Events())
	}
	src := filepath.Join(dir, "rapor.txt")
	os.WriteFile(src, []byte("merhaba dünya"), 0o600)
	dst := filepath.Join(dir, "hedef")
	os.MkdirAll(dst, 0o700)
	b, _ := json.Marshal(map[string]string{"t": "upload", "local": src, "remote": dst})
	v.Command(string(b))
	waitFor(t, 10*time.Second, func() bool { ev, _ := db.Events("file", "", 0, 10); return len(ev) > 0 })
	ev, _ = db.Events("file", "", 0, 10)
	if !strings.Contains(ev[0].Detail, "rapor.txt") || ev[0].Action != "Dosya bu bilgisayara gönderildi" {
		t.Fatalf("dosya olayı beklenmedik: %+v", ev[0])
	}

	// 3) Bağlantı panelinden kontrolü durdur ve sesi kapat → destek veren bildirim alır
	sess := call("GET", "/api/state", nil)["sessions"].([]any)[0].(map[string]any)
	sid := sess["in"].(map[string]any)["Session"].(string)
	call("POST", "/api/control", map[string]any{"session": sid, "no_input": true, "no_audio": true})
	waitFor(t, 5*time.Second, func() bool {
		return strings.Contains(strings.Join(v.Events(), "\n"), `"host_no_input":true`)
	})
	s2 := call("GET", "/api/state", nil)["sessions"].([]any)[0].(map[string]any)
	if s2["no_input"] != true || s2["no_audio"] != true {
		t.Fatalf("panel durumu güncellenmedi: %v", s2)
	}

	// 3b) Destek veren kaydı başlatır → panelde "kaydediliyor"; karşı taraf yasaklayınca kayıt durur
	call("POST", "/api/control", map[string]any{"session": sid, "no_record": false})
	waitFor(t, 5*time.Second, func() bool { return strings.Contains(strings.Join(v.Events(), "\n"), `"host_no_record":false`) })
	v.Command(`{"t":"record","on":true}`)
	waitFor(t, 5*time.Second, func() bool {
		s := call("GET", "/api/state", nil)["sessions"].([]any)[0].(map[string]any)
		return s["recording"] == true
	}, func() { t.Logf("olaylar: %v", v.Events()) })
	call("POST", "/api/control", map[string]any{"session": sid, "no_record": true})
	waitFor(t, 5*time.Second, func() bool {
		e := strings.Join(v.Events(), "\n")
		return strings.Contains(e, `"host_no_record":true`) && strings.Contains(e, `"on":false,"t":"rec"`) // JSON anahtarları alfabetik
	})
	if s := call("GET", "/api/state", nil)["sessions"].([]any)[0].(map[string]any); s["recording"] != false || s["no_record"] != true {
		t.Fatalf("kayıt yasaklanınca durum: %v", s)
	}

	// 4) Bağlantıyı panelden kes → geçmişe yazılır
	call("POST", "/api/control", map[string]any{"session": sid, "disconnect": true})
	waitFor(t, 10*time.Second, func() bool {
		hst, _ := call("GET", "/api/state", nil)["history"].([]any)
		return len(hst) == 1
	})
}

func init() { os.Setenv("PROGNEXT_NO_BANNER", "1") } // sınamalarda ekran bandı açılmasın

// TestRetention: saklama süresi dolan günlükler silinir.
func TestRetention(t *testing.T) {
	db, err := server.OpenDB(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.AddEvent("alarm", "1", "x", "1.1.1.1", "eski", "")
	db.Exec(`UPDATE events SET ts = ?`, time.Now().AddDate(0, 0, -40).Unix())
	db.AddEvent("alarm", "1", "x", "1.1.1.1", "yeni", "")
	if n := db.PruneLogs(30); n != 1 {
		t.Fatalf("silinen %d, beklenen 1", n)
	}
	ev, _ := db.Events("alarm", "", 0, 10)
	if len(ev) != 1 || ev[0].Action != "yeni" {
		t.Fatalf("kalan olaylar: %+v", ev)
	}
}

func waitFor(t *testing.T, d time.Duration, f func() bool, onFail ...func()) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if f() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, g := range onFail {
		g()
	}
	t.Fatalf("%v içinde koşul sağlanmadı", d)
}
