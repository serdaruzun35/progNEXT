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

// TestPolicyEnforcement: Ayarlar → Güvenlik seçenekleri gelen bağlantıda uygulanıyor mu.
func TestPolicyEnforcement(t *testing.T) {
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
	cred := agent.TempCred("gecici-parola")
	online := make(chan string, 4)
	a := &agent.Agent{Cfg: acfg, OnStatus: func(id string, on bool, err error) {
		if on {
			online <- id
		}
	}}
	a.Handle = agent.InProcessHandler(acfg, &lock, func() []agent.Cred { return []agent.Cred{cred} }, nil, nil, nil)
	go a.Run(ctx)
	id := <-online

	setPolicy := func(p agent.Policy) {
		c, _ := agent.LoadConfig(acfg.Path())
		c.Policy = p
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
	}
	connect := func(pw string) *client.Viewer {
		ccfg := client.LoadConfig()
		ccfg.Server, ccfg.Pin = addr, fp
		v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: pw}
		go v.Run(ctx)
		end := time.Now().Add(20 * time.Second)
		for time.Now().Before(end) {
			ev := strings.Join(v.Events(), "\n")
			if strings.Contains(ev, `"t":"auth"`) || strings.Contains(ev, `"t":"closed"`) {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		return v
	}
	events := func(v *client.Viewer) string { return strings.Join(v.Events(), "\n") }

	// 1) IP beyaz listesi: 127.0.0.1 listede değil → parola sorulmadan reddedilir
	setPolicy(agent.Policy{IPWhitelist: []string{"10.0.0.0/8"}})
	v := connect("gecici-parola")
	if ev := events(v); !strings.Contains(ev, "IP adresinden") {
		t.Fatalf("IP listesi uygulanmadı: %s", ev)
	}
	// 2) Yalnız kalıcı parola modu, kalıcı parola yok → reddedilir
	setPolicy(agent.Policy{PassMode: "perm"})
	v = connect("gecici-parola")
	if ev := events(v); !strings.Contains(ev, "parola tanımlı değil") {
		t.Fatalf("parola modu uygulanmadı: %s", ev)
	}
	// 3) Dosya transferi ve klavye/fare kapalı: bağlanır ama izinler kısıtlı gelir
	setPolicy(agent.Policy{NoFiles: true, NoInput: true, IPWhitelist: []string{"127.0.0.1"}})
	v = connect("gecici-parola")
	ev := events(v)
	if !strings.Contains(ev, `"perms":{"input":false,"clipboard":true,"files":false,`) {
		t.Fatalf("izinler bildirilmedi: %s", ev)
	}
	v.Command(`{"t":"ls","side":"remote","path":"","req":3}`)
	time.Sleep(800 * time.Millisecond)
	if ev := events(v); !strings.Contains(ev, "dosya transferi kapalı") {
		t.Fatalf("dosya izni uygulanmadı: %s", ev)
	}
	v.Command(`{"t":"close"}`)
}
