// Uçtan uca test: sunucu (TLS) + ajan (kurulumsuz mod) + istemci aynı süreçte.
// Gerçek ekran yakalama kullanır; etkileşimli bir masaüstü oturumu gerekir.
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

	"prognext/internal/agent"
	"prognext/internal/client"
	"prognext/internal/netx"
	"prognext/internal/server"
)

func TestEndToEnd(t *testing.T) {
	dir := t.TempDir()
	db, err := server.OpenDB(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	srv := server.New(db, "", "test")
	ts := httptest.NewTLSServer(srv.Handler())
	defer ts.Close()
	fp := netx.CertFingerprint(ts.Certificate().Raw)
	addr := strings.TrimPrefix(ts.URL, "https://")

	acfg, err := agent.LoadConfig(filepath.Join(dir, "ajan.json"))
	if err != nil {
		t.Fatal(err)
	}
	acfg.Server, acfg.Pin = addr, fp
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var lock agent.Lockout
	cred := agent.TempCred("dogru-parola")
	online := make(chan string, 4)
	a := &agent.Agent{Cfg: acfg}
	a.OnStatus = func(id string, on bool, err error) {
		if on {
			online <- id
		}
	}
	a.Handle = agent.InProcessHandler(acfg, &lock, func() []agent.Cred { return []agent.Cred{cred} }, nil, nil, nil)
	go a.Run(ctx)
	var id string
	select {
	case id = <-online:
	case <-time.After(15 * time.Second):
		t.Fatal("ajan çevrimiçi olmadı")
	}
	t.Logf("ajan ID: %s", id)

	os.Setenv("APPDATA", dir) // istemci ayarları geçici klasöre
	ccfg := client.LoadConfig()
	ccfg.Server, ccfg.Pin = addr, fp

	// Yanlış parola reddedilmeli
	bad := &client.Viewer{Cfg: ccfg, TargetID: id, Password: "yanlis"}
	bctx, bcancel := context.WithTimeout(ctx, 30*time.Second)
	bad.Run(bctx)
	bcancel()
	if ev := strings.Join(bad.Events(), "\n"); !strings.Contains(ev, "parola hatalı") {
		t.Fatalf("yanlış parola reddedilmedi: %s", ev)
	}

	v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: "dogru-parola"}
	vctx, vcancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { v.Run(vctx); close(done) }()
	deadline := time.Now().Add(30 * time.Second)
	for v.Frames() < 1 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	// Ekran durağansa yeni kare gelmez; tam kare iste
	v.Command(`{"t":"refresh"}`)
	for v.Frames() < 2 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if v.Frames() < 2 {
		t.Fatalf("yeterli kare gelmedi (%d); olaylar: %v", v.Frames(), v.Events())
	}
	method := "?"
	for _, e := range v.Events() {
		if strings.Contains(e, `"capture":"DirectX"`) {
			method = "DirectX"
		} else if strings.Contains(e, `"capture":"GDI"`) && method == "?" {
			method = "GDI"
		}
	}
	t.Logf("%d kare alındı, yakalama: %s", v.Frames(), method)

	// Uzak dosya listesi
	v.Command(`{"t":"ls","side":"remote","path":"","req":7}`)
	time.Sleep(time.Second)
	if ev := strings.Join(v.Events(), "\n"); !strings.Contains(ev, `"side":"remote"`) || !strings.Contains(ev, `C:\`) {
		t.Fatalf("uzak sürücü listesi gelmedi: %s", ev)
	}

	// Dosya yükleme (istemci -> ajan)
	src := filepath.Join(dir, "gonder.txt")
	os.WriteFile(src, []byte(strings.Repeat("ProgNEXT ", 100000)), 0644)
	rdir := filepath.Join(dir, "uzak")
	os.MkdirAll(rdir, 0755)
	v.Command(`{"t":"upload","local":` + q(src) + `,"remote":` + q(rdir) + `}`)
	deadline = time.Now().Add(15 * time.Second)
	var got []byte
	for time.Now().Before(deadline) {
		if got, _ = os.ReadFile(filepath.Join(rdir, "gonder.txt")); len(got) == 900000 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(got) != 900000 {
		t.Fatalf("yükleme tamamlanmadı (%d bayt): %v", len(got), v.Events())
	}

	// Dosya indirme (ajan -> istemci)
	ldir := filepath.Join(dir, "yerel")
	os.MkdirAll(ldir, 0755)
	v.Command(`{"t":"download","remote":` + q(filepath.Join(rdir, "gonder.txt")) + `,"local":` + q(ldir) + `}`)
	deadline = time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if got, _ = os.ReadFile(filepath.Join(ldir, "gonder.txt")); len(got) == 900000 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(got) != 900000 {
		t.Fatalf("indirme tamamlanmadı (%d bayt)", len(got))
	}

	// Sunucu kaydı
	logs, _ := db.Logs(10, id)
	if len(logs) < 2 || logs[0].Status != "bağlandı" || logs[1].Status != "reddedildi" {
		for _, l := range logs {
			t.Logf("kayıt: %+v", *l)
		}
		t.Fatal("bağlantı kayıtları beklendiği gibi değil")
	}

	v.Command(`{"t":"close"}`)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("oturum kapanmadı")
	}
	vcancel()
}

func q(s string) string { b, _ := json.Marshal(s); return string(b) }
