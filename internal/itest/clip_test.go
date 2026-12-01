package itest

import (
	"bytes"
	"context"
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
	"prognext/internal/win"
)

// TestClipboardFiles: Ctrl+C / Ctrl+V ile dosya kopyalama, iki yönde.
// Gerçek Windows panosunu kullandığı için yalnızca PROGNEXT_PANO_TEST=1 iken çalışır;
// sonunda panodaki metin geri yüklenir.
func TestClipboardFiles(t *testing.T) {
	if os.Getenv("PROGNEXT_PANO_TEST") != "1" {
		t.Skip("PROGNEXT_PANO_TEST=1 değil (gerçek panoyu değiştirir)")
	}
	prevText, _ := win.ClipboardText()
	defer func() {
		if prevText != "" {
			win.SetClipboardText(prevText)
		}
	}()

	dir := t.TempDir()
	os.Setenv("LOCALAPPDATA", filepath.Join(dir, "local"))
	os.Setenv("APPDATA", filepath.Join(dir, "appdata"))
	os.Setenv("TMP", filepath.Join(dir, "tmp"))
	os.Setenv("TEMP", filepath.Join(dir, "tmp"))
	os.MkdirAll(filepath.Join(dir, "tmp"), 0755)

	db, err := server.OpenDB(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ts := httptest.NewTLSServer(server.New(db, "", "test").Handler())
	defer ts.Close()
	fp := netx.CertFingerprint(ts.Certificate().Raw)
	addr := strings.TrimPrefix(ts.URL, "https://")

	acfg, _ := agent.LoadConfig(filepath.Join(dir, "ajan.json"))
	acfg.Server, acfg.Pin = addr, fp
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var lock agent.Lockout
	cred := agent.TempCred("pano-parola")
	online := make(chan string, 4)
	a := &agent.Agent{Cfg: acfg, OnStatus: func(id string, on bool, err error) {
		if on {
			online <- id
		}
	}}
	a.Handle = agent.InProcessHandler(acfg, &lock, func() []agent.Cred { return []agent.Cred{cred} }, nil, nil, nil)
	go a.Run(ctx)
	id := <-online

	ccfg := client.LoadConfig()
	ccfg.Server, ccfg.Pin = addr, fp
	v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: "pano-parola"}
	go v.Run(ctx)
	wait := func(what string, d time.Duration, f func() bool) {
		end := time.Now().Add(d)
		for !f() && time.Now().Before(end) {
			time.Sleep(100 * time.Millisecond)
		}
		if !f() {
			t.Fatalf("%s gerçekleşmedi; olaylar: %v", what, v.Events())
		}
	}
	events := func() string { return strings.Join(v.Events(), "\n") }
	wait("bağlantı", 20*time.Second, func() bool { return strings.Contains(events(), `"t":"auth"`) })

	// Kopyalanacak öğeler: bir dosya + içinde alt klasör olan bir klasör
	src := filepath.Join(dir, "kaynak")
	os.MkdirAll(filepath.Join(src, "Rapor", "Alt"), 0755)
	big := bytes.Repeat([]byte("ProgNEXT pano "), 200000) // ~2.8 MB
	os.WriteFile(filepath.Join(src, "tek.txt"), []byte("merhaba"), 0644)
	os.WriteFile(filepath.Join(src, "Rapor", "ocak.bin"), big, 0644)
	os.WriteFile(filepath.Join(src, "Rapor", "Alt", "not.txt"), []byte("alt klasör"), 0644)
	items := []string{filepath.Join(src, "tek.txt"), filepath.Join(src, "Rapor")}

	check := func(root string) {
		t.Helper()
		for rel, want := range map[string][]byte{
			"tek.txt":                                []byte("merhaba"),
			filepath.Join("Rapor", "ocak.bin"):       big,
			filepath.Join("Rapor", "Alt", "not.txt"): []byte("alt klasör"),
		} {
			got, err := os.ReadFile(filepath.Join(root, rel))
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("%s içeriği farklı (%v)", rel, err)
			}
		}
	}
	under := func(paths []string, root string) bool {
		if len(paths) != 2 {
			return false
		}
		for _, p := range paths {
			if !strings.HasPrefix(strings.ToLower(p), strings.ToLower(root)) {
				return false
			}
		}
		return true
	}

	// 1) Uzakta Ctrl+C (ajanın panosu) → istemci indirir ve yerel panoya koyar
	if err := win.SetClipboardFiles(items); err != nil {
		t.Fatal(err)
	}
	localRoot := filepath.Join(dir, "local", "ProgNEXT", "pano")
	wait("uzaktan kopyalama", 30*time.Second, func() bool {
		p, _ := win.ClipboardFiles()
		return under(p, localRoot)
	})
	p, _ := win.ClipboardFiles()
	check(filepath.Dir(p[0]))
	t.Logf("uzak→yerel tamam: %v", p)

	// 2) Ctrl+V → dosyalar uzağa yüklenir, uzak panoya konur, sonra tuş gönderilir
	v.Command(`{"t":"paste"}`)
	wait("yapıştırmaya hazır", 30*time.Second, func() bool { return strings.Contains(events(), `"t":"pasteReady"`) })
	agentRoot := filepath.Join(dir, "tmp", "ProgNEXT-pano")
	p, _ = win.ClipboardFiles()
	if !under(p, agentRoot) {
		t.Fatalf("uzak pano beklenen klasörde değil: %v", p)
	}
	check(filepath.Dir(p[0]))
	t.Logf("yerel→uzak tamam: %v", p)
	if strings.Contains(events(), `"state":"error"`) {
		t.Fatalf("hata bildirimi var: %s", events())
	}
}
