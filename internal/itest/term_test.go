package itest

import (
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
)

// TestTerminal: uzak terminalde PowerShell ve Komut İstemi komutu çalışıp çıktısı geliyor mu;
// izin kapalıyken reddediliyor mu.
func TestTerminal(t *testing.T) {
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

	acfg, _ := agent.LoadConfig(filepath.Join(dir, "ajan.json"))
	acfg.Server, acfg.Pin = addr, fp
	acfg.Save()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var lock agent.Lockout
	cred := agent.TempCred("terminal-parola")
	online := make(chan string, 4)
	a := &agent.Agent{Cfg: acfg, OnStatus: func(id string, on bool, err error) {
		if on {
			online <- id
		}
	}}
	a.Handle = agent.InProcessHandler(acfg, &lock, func() []agent.Cred { return []agent.Cred{cred} }, nil, nil, nil)
	go a.Run(ctx)
	id := <-online

	connect := func() *client.Viewer {
		ccfg := client.LoadConfig()
		ccfg.Server, ccfg.Pin = addr, fp
		v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: "terminal-parola"}
		go v.Run(ctx)
		return v
	}
	events := func(v *client.Viewer) string { return strings.Join(v.Events(), "\n") }
	wait := func(v *client.Viewer, what string, d time.Duration, f func(string) bool) {
		t.Helper()
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			if f(events(v)) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("%s gerçekleşmedi: %s", what, events(v))
	}

	v := connect()
	wait(v, "bağlantı", 20*time.Second, func(e string) bool { return strings.Contains(e, `"t":"auth"`) })
	if !strings.Contains(events(v), `"terminal":true`) {
		t.Fatalf("terminal izni bildirilmedi")
	}
	// PowerShell
	v.Command(`{"t":"term_open","id":1,"shell":"powershell"}`)
	wait(v, "PowerShell açıldı", 20*time.Second, func(e string) bool {
		return strings.Contains(e, `"id":1,"opened":true`) || strings.Contains(e, `"opened":true`)
	})
	v.Command(`{"t":"term_input","id":1,"data":"Write-Output ('PN' + '_PS_' + 'TAMAM ğüşıöç')\r\n"}`)
	wait(v, "PowerShell çıktısı", 20*time.Second, func(e string) bool { return strings.Contains(e, "PN_PS_TAMAM ğüşıöç") })
	// Komut İstemi
	v.Command(`{"t":"term_open","id":2,"shell":"cmd"}`)
	v.Command(`{"t":"term_input","id":2,"data":"echo PN_CMD_%COMPUTERNAME%\r\n"}`)
	host, _ := os.Hostname()
	wait(v, "cmd çıktısı", 20*time.Second, func(e string) bool { return strings.Contains(strings.ToUpper(e), "PN_CMD_"+strings.ToUpper(host)) })
	// Kapat
	v.Command(`{"t":"term_close","id":1}`)
	wait(v, "terminal kapandı", 15*time.Second, func(e string) bool { return strings.Contains(e, `"exited":true`) })
	v.Command(`{"t":"close"}`)

	// İzin kapalıyken reddedilir
	c, _ := agent.LoadConfig(acfg.Path())
	c.Policy.NoTerminal = true
	c.Save()
	v = connect()
	wait(v, "bağlantı", 20*time.Second, func(e string) bool { return strings.Contains(e, `"t":"auth"`) })
	if !strings.Contains(events(v), `"terminal":false`) {
		t.Fatal("kapalı terminal izni bildirilmedi")
	}
	v.Command(`{"t":"close"}`)
}
