package itest

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"prognext/internal/client"
)

// TestServiceTarget kurulu bir gözetimsiz servise bağlanır.
// Ortam: PROGNEXT_HEDEF=ID PROGNEXT_SUNUCU=host:port PROGNEXT_PIN=... PROGNEXT_PAROLA=...
// PROGNEXT_CAD=1 ise Ctrl+Alt+Del gönderip güvenli masaüstüne geçişi de dener.
func TestServiceTarget(t *testing.T) {
	id := os.Getenv("PROGNEXT_HEDEF")
	if id == "" {
		t.Skip("PROGNEXT_HEDEF tanımlı değil")
	}
	os.Setenv("APPDATA", t.TempDir())
	cfg := client.LoadConfig()
	cfg.Server, cfg.Pin = os.Getenv("PROGNEXT_SUNUCU"), os.Getenv("PROGNEXT_PIN")

	v := &client.Viewer{Cfg: cfg, TargetID: id, Password: os.Getenv("PROGNEXT_PAROLA")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { v.Run(ctx); close(done) }()

	waitFor := func(what string, d time.Duration, f func() bool) {
		end := time.Now().Add(d)
		for !f() && time.Now().Before(end) {
			time.Sleep(100 * time.Millisecond)
		}
		if !f() {
			t.Fatalf("%s gerçekleşmedi; olaylar: %v", what, v.Events())
		}
	}
	events := func() string { return strings.Join(v.Events(), "\n") }

	waitFor("ilk kare", 30*time.Second, func() bool { return v.Frames() >= 1 })
	if !strings.Contains(events(), `"service":true`) {
		t.Fatalf("servis modunda değil: %s", events())
	}
	t.Logf("servis üzerinden bağlanıldı, %d kare", v.Frames())

	if os.Getenv("PROGNEXT_CAD") == "1" {
		v.Command(`{"t":"cad"}`)
		waitFor("güvenli masaüstüne geçiş", 10*time.Second, func() bool { return strings.Contains(events(), `"desktop":"Winlogon"`) })
		f := v.Frames()
		v.Command(`{"t":"refresh"}`)
		waitFor("güvenli masaüstü görüntüsü", 10*time.Second, func() bool { return v.Frames() > f })
		t.Logf("güvenli masaüstü (Winlogon) yakalandı")
		v.Command(`{"t":"key","code":"Escape","down":true}`)
		v.Command(`{"t":"key","code":"Escape","down":false}`)
		waitFor("normal masaüstüne dönüş", 10*time.Second, func() bool {
			e := v.Events()
			return strings.Contains(e[len(e)-1], `"desktop":"Default"`) || strings.Count(events(), `"desktop":"Default"`) >= 2
		})
		t.Logf("Esc ile normal masaüstüne dönüldü")
	}
	v.Command(`{"t":"close"}`)
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("oturum kapanmadı")
	}
}
