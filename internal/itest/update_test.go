package itest

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"prognext/internal/client"
	"prognext/internal/netx"
	"prognext/internal/proto"
	"prognext/internal/server"
	"prognext/internal/update"
)

// TestUpdateFlow: panelden paket yükleme → istemci denetimi → "Güncelle" ile exe değişimi.
func TestUpdateFlow(t *testing.T) {
	dir := t.TempDir()
	pub, priv, _ := ed25519.GenerateKey(nil)
	oldKey, oldVer := update.PublicKeyHex, proto.Version
	update.PublicKeyHex, proto.Version = hex.EncodeToString(pub), "1.0.0"
	defer func() { update.PublicKeyHex, proto.Version = oldKey, oldVer }()

	db, err := server.OpenDB(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.CreateUser("admin", "yonetici-parola", "admin")
	srv := server.New(db, "", "test")
	srv.SetUpdateDir(filepath.Join(dir, "guncelleme"))
	ts := httptest.NewTLSServer(srv.Handler())
	defer ts.Close()

	hc := ts.Client()
	hc.Jar, _ = cookiejar.New(nil)
	post := func(method, path string, body []byte) (int, string) {
		req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(body))
		req.Header.Set("X-Istek", "1")
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b bytes.Buffer
		b.ReadFrom(resp.Body)
		return resp.StatusCode, b.String()
	}
	if code, body := post("POST", "/api/admin/login", []byte(`{"username":"admin","password":"yonetici-parola"}`)); code != 200 {
		t.Fatal("giriş", code, body)
	}

	// Yayımlanmış sürüm yokken
	if code, _ := post("GET", update.PathManifest, nil); code != 404 {
		t.Fatal("boş depoda manifest 404 olmalı", code)
	}

	fakeExe := []byte("MZ ProgNEXT 2.0.0 sahte program " + strings.Repeat("x", 300000))
	exePath := filepath.Join(dir, "yeni.exe")
	os.WriteFile(exePath, fakeExe, 0644)
	pkg := filepath.Join(dir, "p.pnu")
	if _, err := update.Sign(priv, "2.0.0", exePath, pkg); err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(pkg)

	// Bozuk içerik reddedilmeli
	bad := append([]byte{}, good...)
	bad[len(bad)-1] ^= 1
	if code, body := post("POST", "/api/admin/update", bad); code != 400 || !strings.Contains(body, "SHA-256") {
		t.Fatal("bozuk paket kabul edildi", code, body)
	}
	// Başka anahtarla imzalı paket reddedilmeli
	_, other, _ := ed25519.GenerateKey(nil)
	update.Sign(other, "2.0.0", exePath, filepath.Join(dir, "o.pnu"))
	ob, _ := os.ReadFile(filepath.Join(dir, "o.pnu"))
	if code, body := post("POST", "/api/admin/update", ob); code != 400 || !strings.Contains(body, "imza") {
		t.Fatal("yabancı imzalı paket kabul edildi", code, body)
	}
	if code, body := post("POST", "/api/admin/update", good); code != 200 {
		t.Fatal("yükleme", code, body)
	}

	// İstemci (ana pencere) tarafı
	os.Setenv("APPDATA", dir)
	os.Setenv("LOCALAPPDATA", dir)
	cfg := client.LoadConfig()
	cfg.Server = strings.TrimPrefix(ts.URL, "https://")
	cfg.Pin = netx.CertFingerprint(ts.Certificate().Raw)
	cfg.Save()
	restarted := make(chan string, 1)
	h := &client.Home{Cfg: cfg, Restart: func(exe string) { restarted <- exe }}
	hd := h.Handler()
	call := func(path string) map[string]any {
		rec := httptest.NewRecorder()
		hd.ServeHTTP(rec, httptest.NewRequest("POST", path, nil))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %v", path, rec.Code, out)
		}
		return out
	}
	info := call("/api/update/check")
	if info["available"] != true || info["version"] != "2.0.0" {
		t.Fatalf("yeni sürüm görünmedi: %v", info)
	}

	// "Güncelle": test ikilisi sahte exe ile değiştirilir (geçici klasörde)
	self, _ := os.Executable()
	call("/api/update")
	select {
	case exe := <-restarted:
		if exe != self {
			t.Fatalf("yanlış exe yeniden başlatıldı: %s", exe)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("yeniden başlatma çağrılmadı")
	}
	got, _ := os.ReadFile(self)
	if !bytes.Equal(got, fakeExe) {
		t.Fatal("program dosyası yeni sürümle değiştirilmedi")
	}
	if _, err := os.Stat(self + ".eski"); err != nil {
		t.Fatal("eski sürüm yedeği yok")
	}
	// Aynı sürüm artık "yeni" sayılmamalı
	proto.Version = "2.0.0"
	if info := call("/api/update/check"); info["available"] == true {
		t.Fatal("aynı sürüm yeniden önerildi")
	}
}
