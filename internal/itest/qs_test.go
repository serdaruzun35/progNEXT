package itest

import (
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

// TestQuickSupport: Quick Support ID + tek seferlik parola üretir, destek veren bağlanır,
// oturum bitince parola değişir ve eski parola reddedilir.
func TestQuickSupport(t *testing.T) {
	dir := t.TempDir()
	os.Setenv("APPDATA", filepath.Join(dir, "appdata"))
	os.Setenv("LOCALAPPDATA", filepath.Join(dir, "local"))
	db, err := server.OpenDB(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ts := httptest.NewTLSServer(server.New(db, "", "test").Handler())
	defer ts.Close()
	fp := netx.CertFingerprint(ts.Certificate().Raw)
	addr := strings.TrimPrefix(ts.URL, "https://")

	// Sunucu adresi derlemeye gömülüymüş gibi
	oldS, oldP := client.DefaultServer, client.DefaultPin
	client.DefaultServer, client.DefaultPin = addr, fp
	defer func() { client.DefaultServer, client.DefaultPin = oldS, oldP }()

	q := &client.QuickSupport{}
	if err := q.Start(); err != nil {
		t.Fatal(err)
	}
	defer q.Stop()
	h := q.Handler()
	state := func() map[string]any {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/state", nil))
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return m
	}
	var st map[string]any
	for i := 0; i < 100; i++ {
		st = state()
		if st["online"] == true && st["id"] != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if st["online"] != true {
		t.Fatalf("Quick Support sunucuya bağlanmadı: %v", st)
	}
	id, pw := st["id"].(string), st["password"].(string)
	if len(id) != 9 || len(pw) != 8 || st["server_fixed"] != true {
		t.Fatalf("ID/parola beklenmedik: %v", st)
	}
	t.Logf("Quick Support ID %s, parola %s", id, pw)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	connect := func(password string) *client.Viewer {
		ccfg := client.LoadConfig()
		ccfg.Server, ccfg.Pin = addr, fp
		v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: password}
		go v.Run(ctx)
		end := time.Now().Add(20 * time.Second)
		for time.Now().Before(end) {
			e := strings.Join(v.Events(), "\n")
			if strings.Contains(e, `"t":"auth"`) || strings.Contains(e, `"t":"closed"`) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		return v
	}
	v := connect(pw)
	if e := strings.Join(v.Events(), "\n"); !strings.Contains(e, `"t":"auth"`) {
		t.Fatalf("destek veren bağlanamadı: %s", e)
	}
	time.Sleep(300 * time.Millisecond)
	if s := state()["sessions"].([]any); len(s) != 1 {
		t.Fatalf("bağlı oturum görünmüyor: %v", s)
	}
	v.Command(`{"t":"close"}`)
	var pw2 string
	for i := 0; i < 50; i++ {
		st = state()
		if pw2 = st["password"].(string); pw2 != pw && len(st["sessions"].([]any)) == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if pw2 == pw {
		t.Fatal("oturum bitince parola değişmedi")
	}
	v = connect(pw) // eski parola
	if e := strings.Join(v.Events(), "\n"); !strings.Contains(e, "parola hatalı") {
		t.Fatalf("eski parola reddedilmedi: %s", e)
	}
}
