// ProgNEXTSunucu: kayıt, eşleştirme, röle ve yönetim paneli sunucusu.
//
// Kullanım:
//
//	ProgNEXTSunucu.exe                 ön planda çalıştır
//	ProgNEXTSunucu.exe install         Windows servisi olarak kur (+ güvenlik duvarı kuralı)
//	ProgNEXTSunucu.exe uninstall|start|stop
//	ProgNEXTSunucu.exe reset-admin     'admin' kullanıcısının parolasını sıfırla
package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kardianos/service"

	"prognext/internal/e2e"
	"prognext/internal/netx"
	"prognext/internal/proto"
	"prognext/internal/server"
)

const svcName = "ProgNEXTSunucu"

type Config struct {
	Listen     string   `json:"listen"`
	CertFile   string   `json:"cert_file"`
	KeyFile    string   `json:"key_file"`
	ExtraHosts []string `json:"extra_hosts"` // sertifikaya eklenecek alan adları / IP'ler
}

var flagVeri = flag.String("veri", "", "veri klasörü (varsayılan %ProgramData%\\ProgNEXT\\Sunucu)")

func dataDir() string {
	if *flagVeri != "" {
		return *flagVeri
	}
	if d := os.Getenv("PROGNEXT_SUNUCU_VERI"); d != "" {
		return d
	}
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	return filepath.Join(pd, "ProgNEXT", "Sunucu")
}

func loadConfig(dir string) (*Config, error) {
	p := filepath.Join(dir, "sunucu.json")
	c := &Config{Listen: ":8443"}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		b, _ = json.MarshalIndent(c, "", "  ")
		return c, os.WriteFile(p, b, 0644)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("sunucu.json okunamadı: %w", err)
	}
	return c, nil
}

type program struct {
	srv *http.Server
}

func (p *program) Start(s service.Service) error {
	go func() {
		if err := p.run(); err != nil {
			log.Printf("HATA: %v", err)
			os.Exit(1)
		}
	}()
	return nil
}

func (p *program) Stop(s service.Service) error {
	if p.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		p.srv.Shutdown(ctx)
	}
	return nil
}

func (p *program) run() error {
	dir := dataDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return err
	}
	certFile, keyFile := cfg.CertFile, cfg.KeyFile
	if certFile == "" {
		certFile, keyFile = filepath.Join(dir, "sunucu.crt"), filepath.Join(dir, "sunucu.key")
	}
	cert, fp, err := server.LoadOrCreateCert(certFile, keyFile, cfg.ExtraHosts)
	if err != nil {
		return fmt.Errorf("sertifika: %w", err)
	}
	db, err := server.OpenDB(filepath.Join(dir, "prognext.db"))
	if err != nil {
		return fmt.Errorf("veritabanı: %w", err)
	}
	if err := ensureAdmin(db, dir, false); err != nil {
		return err
	}
	s := server.New(db, fp, proto.Version)
	s.SetUpdateDir(filepath.Join(dir, "guncelleme"))
	p.srv = &http.Server{
		Addr:              cfg.Listen,
		Handler:           s.Handler(),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		ReadHeaderTimeout: 15 * time.Second,
		ErrorLog:          log.New(os.Stderr, "http: ", 0),
	}
	log.Printf("ProgNEXT sunucusu %s başlıyor, dinleme %s", proto.Version, cfg.Listen)
	log.Printf("Sertifika parmak izi: %s", fp)
	log.Printf("Veri klasörü: %s", dir)
	err = p.srv.ListenAndServeTLS("", "")
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func ensureAdmin(db *server.DB, dir string, reset bool) error {
	n, err := db.UserCount()
	if err != nil {
		return err
	}
	if n > 0 && !reset {
		return nil
	}
	pw := strings.ToUpper(fmt.Sprintf("%x", e2e.RandomBytes(6)))
	if reset {
		u, _ := db.UserByName("admin")
		if u != nil {
			if err := db.SetUserPassword(u.ID, pw); err != nil {
				return err
			}
			db.UpdateUser(u.ID, "admin", false)
		} else if err := db.CreateUser("admin", pw, "admin"); err != nil {
			return err
		}
	} else if err := db.CreateUser("admin", pw, "admin"); err != nil {
		return err
	}
	f := filepath.Join(dir, "ilk-yonetici-parolasi.txt")
	os.WriteFile(f, []byte("Kullanıcı: admin\r\nParola: "+pw+"\r\nGiriş yaptıktan sonra parolayı değiştirin ve bu dosyayı silin.\r\n"), 0600)
	log.Printf("Yönetici hesabı: admin / %s  (dosya: %s)", pw, f)
	return nil
}

// secureDataDir veri klasörünü (veritabanı, sertifika anahtarı, ilk parola) yalnızca
// SYSTEM ve Yöneticilerin erişebileceği hale getirir. ProgramData varsayılanda Kullanıcılara okuma verir.
func secureDataDir() {
	dir := dataDir()
	os.MkdirAll(dir, 0700)
	run := func(args ...string) {
		if out, err := exec.Command("icacls", args...).CombinedOutput(); err != nil {
			log.Printf("icacls %v: %v %s", args, err, out)
		}
	}
	run(dir, "/setowner", "*S-1-5-32-544", "/T", "/C", "/Q")
	run(dir, "/inheritance:r", "/grant:r", "*S-1-5-18:(OI)(CI)F", "*S-1-5-32-544:(OI)(CI)F", "/Q")
	run(filepath.Join(dir, "*"), "/reset", "/T", "/C", "/Q")
}

// printInfo kurulum betiği ve yönetici için özet bilgi yazar.
func printInfo(s service.Service) {
	dir := dataDir()
	durum := map[service.Status]string{service.StatusRunning: "çalışıyor", service.StatusStopped: "durdu"}
	st, err := s.Status()
	ds := durum[st]
	if err != nil || ds == "" {
		ds = "kurulu değil"
	}
	cfg, _ := loadConfigRO(dir)
	listen := ":8443"
	certFile := filepath.Join(dir, "sunucu.crt")
	if cfg != nil {
		listen = cfg.Listen
		if cfg.CertFile != "" {
			certFile = cfg.CertFile
		}
	}
	fmt.Println("ProgNEXT Sunucu", proto.Version)
	fmt.Println("  Servis        :", ds)
	fmt.Println("  Veri klasörü  :", dir)
	fmt.Println("  Dinleme       :", listen)
	if b, err := os.ReadFile(certFile); err == nil {
		if blk, _ := pem.Decode(b); blk != nil {
			fp := netx.CertFingerprint(blk.Bytes)
			var parts []string
			for i := 0; i < len(fp); i += 2 {
				parts = append(parts, fp[i:i+2])
			}
			fmt.Println("  Parmak izi    :", strings.Join(parts, ":"))
		}
	} else {
		fmt.Println("  Parmak izi    : (sertifika henüz oluşmadı; servis ilk başlatılınca üretilir)")
	}
	if b, err := os.ReadFile(filepath.Join(dir, "ilk-yonetici-parolasi.txt")); err == nil {
		fmt.Println()
		fmt.Println("  İlk yönetici hesabı (giriş yapıp parolayı değiştirin, sonra dosyayı silin):")
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			fmt.Println("   ", strings.TrimSpace(l))
		}
	}
}

// loadConfigRO ayar dosyasını oluşturmadan okur.
func loadConfigRO(dir string) (*Config, error) {
	b, err := os.ReadFile(filepath.Join(dir, "sunucu.json"))
	if err != nil {
		return nil, err
	}
	c := &Config{Listen: ":8443"}
	return c, json.Unmarshal(b, c)
}

func main() {
	flag.Parse()
	svcConfig := &service.Config{
		Name:        svcName,
		DisplayName: "ProgNEXT Sunucu",
		Description: "ProgNEXT uzak masaüstü kayıt, röle ve yönetim sunucusu",
		Option:      service.KeyValue{"StartType": "automatic", "OnFailure": "restart"},
	}
	prg := &program{}
	s, err := service.New(prg, svcConfig)
	if err != nil {
		log.Fatal(err)
	}
	if service.Interactive() {
		// konsolda: günlük ekrana
	} else {
		os.MkdirAll(dataDir(), 0700)
		if f, err := os.OpenFile(filepath.Join(dataDir(), "sunucu.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
			log.SetOutput(f)
		}
	}

	if cmd := flag.Arg(0); cmd != "" {
		switch cmd {
		case "reset-admin":
			dir := dataDir()
			os.MkdirAll(dir, 0700)
			db, err := server.OpenDB(filepath.Join(dir, "prognext.db"))
			if err != nil {
				log.Fatal(err)
			}
			if err := ensureAdmin(db, dir, true); err != nil {
				log.Fatal(err)
			}
			return
		case "bilgi":
			printInfo(s)
			return
		case "install":
			if st, _ := s.Status(); st == service.StatusUnknown {
				if err := s.Install(); err != nil {
					log.Fatal(err)
				}
			} else {
				fmt.Println("Servis zaten kurulu; yalnızca başlatılıyor.")
			}
			cfg, _ := func() (*Config, error) { os.MkdirAll(dataDir(), 0700); return loadConfig(dataDir()) }()
			secureDataDir()
			port := "8443"
			if cfg != nil {
				if i := strings.LastIndex(cfg.Listen, ":"); i >= 0 {
					port = cfg.Listen[i+1:]
				}
			}
			exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name=ProgNEXT Sunucu").Run()
			out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule", "name=ProgNEXT Sunucu",
				"dir=in", "action=allow", "protocol=TCP", "localport="+port).CombinedOutput()
			if err != nil {
				log.Printf("güvenlik duvarı kuralı eklenemedi: %v %s", err, out)
			}
			if st, _ := s.Status(); st != service.StatusRunning {
				if err := s.Start(); err != nil {
					log.Fatal(err)
				}
			}
			fmt.Println("Servis kuruldu ve başlatıldı. Yönetici parolası:", filepath.Join(dataDir(), "ilk-yonetici-parolasi.txt"))
			return
		case "uninstall":
			s.Stop()
			if err := s.Uninstall(); err != nil {
				log.Fatal(err)
			}
			exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name=ProgNEXT Sunucu").Run()
			fmt.Println("Servis kaldırıldı (veriler korunur):", dataDir())
			return
		default:
			if err := service.Control(s, cmd); err != nil {
				log.Fatalf("%v (komutlar: install, uninstall, start, stop, restart, reset-admin)", err)
			}
			return
		}
	}
	if err := s.Run(); err != nil {
		log.Fatal(err)
	}
}
