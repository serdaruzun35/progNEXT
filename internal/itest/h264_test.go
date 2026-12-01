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

// TestH264Session: izleyici H.264 isteyince ajan H.264 karelerine geçer; tam ekran (anahtar kare)
// boyutu JPEG tam ekrandan küçük olmalı. Kodlayıcı yoksa (Windows N) atlanır.
func TestH264Session(t *testing.T) {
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
	acfg, _ := agent.LoadConfig(filepath.Join(dir, "ajan.json"))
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
	os.Setenv("APPDATA", dir)
	ccfg := client.LoadConfig()
	ccfg.Server, ccfg.Pin = addr, fp
	v := &client.Viewer{Cfg: ccfg, TargetID: id, Password: "dogru-parola"}
	go v.Run(ctx)
	waitFor(t, 30*time.Second, func() bool { return v.Frames() >= 1 }, func() { t.Log(v.Events()) })

	full := func() int64 { // tam ekran iste, gelen görüntü baytları
		time.Sleep(500 * time.Millisecond)
		b := v.VideoBytes()
		v.Command(`{"t":"refresh"}`)
		time.Sleep(1500 * time.Millisecond)
		return v.VideoBytes() - b
	}
	jpeg := full()

	v.Command(`{"t":"settings","screen":0,"quality":65,"codec":"h264"}`)
	waitFor(t, 10*time.Second, func() bool {
		e := strings.Join(v.Events(), "\n")
		return v.H264Frames() > 0 || strings.Contains(e, `"codec":"JPEG"`) && strings.Count(e, `"codec":"JPEG"`) > 1
	})
	if v.H264Frames() == 0 {
		t.Skip("H.264 kodlayıcı bu bilgisayarda kullanılamıyor; JPEG'e dönüldü")
	}
	if !strings.Contains(strings.Join(v.Events(), "\n"), `"codec":"H.264"`) {
		t.Fatalf("arayüze kodlayıcı bildirilmedi: %v", v.Events())
	}
	h264 := full()
	t.Logf("tam ekran: JPEG %d KB, H.264 %d KB (%d H.264 kare)", jpeg/1024, h264/1024, v.H264Frames())
	if h264 >= jpeg {
		t.Fatalf("H.264 tam ekran JPEG'den küçük değil (%d >= %d)", h264, jpeg)
	}

	// JPEG'e geri dön
	f0 := v.H264Frames()
	v.Command(`{"t":"settings","screen":0,"quality":65,"codec":"jpeg"}`)
	time.Sleep(1500 * time.Millisecond)
	before := v.H264Frames()
	v.Command(`{"t":"refresh"}`)
	time.Sleep(1 * time.Second)
	if v.H264Frames() != before {
		t.Fatalf("JPEG'e dönülmedi (%d → %d H.264 kare)", f0, v.H264Frames())
	}
}
