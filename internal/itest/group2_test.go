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
	"prognext/internal/totp"
)

// TestGroup2: 2FA, ID değiştirme, giden oturum kaydı, yeniden başlatma izni, girişi engelleme.
func TestGroup2(t *testing.T) {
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

	secret := totp.NewSecret()
	acfg, _ := agent.LoadConfig(filepath.Join(dir, "ajan.json"))
	acfg.Server, acfg.Pin = addr, fp
	acfg.TOTPSecret = secret
	acfg.Policy = agent.Policy{TwoFA: true, NoRestart: true}
	acfg.Save()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var lock agent.Lockout
	cred := agent.TempCred("p4rola-test")
	online := make(chan string, 8)
	a := &agent.Agent{Cfg: acfg, OnStatus: func(id string, on bool, err error) {
		if on {
			online <- id
		}
	}}
	a.Handle = agent.InProcessHandler(acfg, &lock, func() []agent.Cred { return []agent.Cred{cred} }, nil, nil, nil)
	go a.Run(ctx)
	id := <-online

	recDir := filepath.Join(dir, "kayitlar")
	newViewer := func(target string) *client.Viewer {
		ccfg := client.LoadConfig()
		ccfg.Server, ccfg.Pin = addr, fp
		ccfg.Opt.RecordDir = recDir
		return &client.Viewer{Cfg: ccfg, TargetID: target, Password: "p4rola-test"}
	}
	events := func(v *client.Viewer) string { return strings.Join(v.Events(), "\n") }
	wait := func(v *client.Viewer, what string, f func(string) bool) {
		t.Helper()
		end := time.Now().Add(20 * time.Second)
		for time.Now().Before(end) {
			if f(events(v)) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("%s gerçekleşmedi: %s", what, events(v))
	}

	// 1) 2FA: yanlış kod reddedilir
	v := newViewer(id)
	go v.Run(ctx)
	wait(v, "2FA isteği", func(e string) bool { return strings.Contains(e, `"t":"need2fa"`) })
	v.Command(`{"t":"code2fa","code":"000000"}`)
	wait(v, "yanlış kod reddi", func(e string) bool { return strings.Contains(e, "doğrulama kodu hatalı") })

	// 2) 2FA: doğru kodla bağlanır
	v = newViewer(id)
	go v.Run(ctx)
	wait(v, "2FA isteği", func(e string) bool { return strings.Contains(e, `"t":"need2fa"`) })
	code, _ := totp.Code(secret, time.Now())
	v.Command(`{"t":"code2fa","code":"` + code + `"}`)
	wait(v, "doğru kodla bağlantı", func(e string) bool { return strings.Contains(e, `"t":"auth"`) })
	if !strings.Contains(events(v), `"restart":false`) || !strings.Contains(events(v), `"record":true`) {
		t.Fatalf("izinler: %s", events(v))
	}

	// 3) Kayıt: başlat, birkaç kare, durdur → AVI dosyası
	v.Command(`{"t":"record","on":true}`)
	wait(v, "kayıt başladı", func(e string) bool {
		return strings.Contains(e, `"t":"rec","on":true`) || strings.Contains(e, `"on":true,"t":"rec"`)
	})
	time.Sleep(1500 * time.Millisecond)
	v.Command(`{"t":"record","on":false}`)
	wait(v, "kayıt kaydedildi", func(e string) bool { return strings.Contains(e, "Oturum kaydedildi") })
	files, _ := filepath.Glob(filepath.Join(recDir, "*.avi"))
	if len(files) != 1 {
		t.Fatalf("AVI dosyası yok: %v", files)
	}
	if st, _ := os.Stat(files[0]); st.Size() < 1000 {
		t.Fatalf("AVI çok küçük: %d", st.Size())
	}
	t.Logf("kayıt: %s", files[0])

	// 4) Yeniden başlatma izni kapalı → reddedilir (bilgisayar yeniden başlamaz)
	v.Command(`{"t":"restart"}`) // istemci izin olmadığı için göndermez
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(events(v), "yeniden başlatılıyor") {
		t.Fatal("izin yokken yeniden başlatma gönderildi")
	}

	// 5) Girişi engelleme: ajan durum yanıtı verir (yönetici değilsek "engellenemedi" hatasıyla)
	v.Command(`{"t":"blockinput","on":true}`)
	wait(v, "giriş engeli yanıtı", func(e string) bool { return strings.Contains(e, `"t":"rstatus"`) })
	v.Command(`{"t":"blockinput","on":false}`)
	t.Logf("giriş engeli yanıtı: %s", events(v)[strings.LastIndex(events(v), `{"block_input"`):])
	v.Command(`{"t":"close"}`)

	// 6) ID değiştirme: yeni ID ile bağlanılabilir, eskisi artık bulunamaz
	c2, _ := agent.LoadConfig(acfg.Path())
	if err := agent.ChangeID(ctx, c2, false, "ProgTest-01"); err != nil {
		t.Fatal(err)
	}
	if c2.ID != "ProgTest-01" {
		t.Fatalf("ayar dosyası güncellenmedi: %s", c2.ID)
	}
	if err := agent.ChangeID(ctx, c2, false, "kısa"); err == nil {
		t.Fatal("geçersiz ID kabul edildi")
	}
	if d, _ := db.DeviceByID("ProgTest-01"); d == nil {
		t.Fatal("yeni ID sunucuda yok")
	}
	if d, _ := db.DeviceByID(id); d != nil {
		t.Fatal("eski ID hâlâ kayıtlı")
	}
	time.Sleep(3 * time.Second) // ajanın yeniden kayıt olması
	v = newViewer("ProgTest-01")
	go v.Run(ctx)
	wait(v, "yeni ID ile 2FA isteği", func(e string) bool { return strings.Contains(e, `"t":"need2fa"`) })
}
