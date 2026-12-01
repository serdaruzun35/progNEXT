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

// TestP2P: ajan doğrudan bağlantı dinliyorsa istemci röle yerine doğrudan bağlanır ve görüntü
// gelir; dinlemiyorsa veya istemcide P2P kapalıysa röle kullanılır.
func TestP2P(t *testing.T) {
	dir := t.TempDir()
	db, err := server.OpenDB(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ts := httptest.NewTLSServer(server.New(db, "", "test").Handler())
	defer ts.Close()
	fp := netx.CertFingerprint(ts.Certificate().Raw)
	addr := strings.TrimPrefix(ts.URL, "https://")

	start := func(direct bool) (string, context.CancelFunc) {
		acfg, _ := agent.LoadConfig(filepath.Join(dir, "ajan-"+map[bool]string{true: "p2p", false: "role"}[direct]+".json"))
		acfg.Server, acfg.Pin = addr, fp
		ctx, cancel := context.WithCancel(context.Background())
		var lock agent.Lockout
		cred := agent.TempCred("dogru-parola")
		online := make(chan string, 4)
		a := &agent.Agent{Cfg: acfg}
		if direct {
			d, err := agent.ListenDirect(agent.DefaultDirectPort + 50)
			if err != nil {
				t.Fatal(err)
			}
			a.Direct = d
			go func() { <-ctx.Done(); d.Close() }()
		}
		a.OnStatus = func(id string, on bool, err error) {
			if on {
				online <- id
			}
		}
		a.Handle = agent.InProcessHandler(acfg, &lock, func() []agent.Cred { return []agent.Cred{cred} }, nil, nil, nil)
		go a.Run(ctx)
		select {
		case id := <-online:
			return id, cancel
		case <-time.After(15 * time.Second):
			t.Fatal("ajan çevrimiçi olmadı")
		}
		return "", cancel
	}
	os.Setenv("APPDATA", dir)
	connect := func(id string, noP2P bool) *client.Viewer {
		ccfg := client.LoadConfig()
		ccfg.Server, ccfg.Pin = addr, fp
		ccfg.Opt.NoP2P = noP2P
		v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: "dogru-parola"}
		go v.Run(context.Background())
		waitFor(t, 30*time.Second, func() bool { return v.Frames() >= 1 }, func() { t.Log(v.Events()) })
		return v
	}

	id, stop := start(true)
	defer stop()
	v := connect(id, false)
	if !v.Direct() {
		t.Fatalf("doğrudan bağlantı kullanılmadı; olaylar: %v", v.Events())
	}
	if !strings.Contains(strings.Join(v.Events(), "\n"), `"direct":true`) {
		t.Fatal("arayüze doğrudan bağlantı bildirilmedi")
	}
	// Dosya listesi gibi istek/yanıtlar doğrudan yoldan da çalışmalı
	v.Command(`{"t":"ls","side":"remote","path":"","req":7}`)
	waitFor(t, 10*time.Second, func() bool { return strings.Contains(strings.Join(v.Events(), "\n"), `"req":7`) })
	v.Command(`{"t":"close"}`)

	// İstemcide P2P kapalı → röle
	v2 := connect(id, true)
	if v2.Direct() {
		t.Fatal("P2P kapalıyken doğrudan bağlanıldı")
	}
	v2.Command(`{"t":"close"}`)

	// Ajan dinlemiyor → röle
	id2, stop2 := start(false)
	defer stop2()
	v3 := connect(id2, false)
	if v3.Direct() {
		t.Fatal("ajan dinlemiyorken doğrudan bağlanıldı")
	}
	v3.Command(`{"t":"close"}`)
}
