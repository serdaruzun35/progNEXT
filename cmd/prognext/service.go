package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/kardianos/service"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"prognext/internal/agent"
	"prognext/internal/client"
	"prognext/internal/netx"
	"prognext/internal/update"
	"prognext/internal/win"
)

const (
	sidSystem = "*S-1-5-18"
	sidAdmins = "*S-1-5-32-544"
	sidUsers  = "*S-1-5-32-545"
)

var instanceMutex windows.Handle

// singleInstance ana pencerenin tek kopya çalışmasını sağlar. wait>0 ise (güncelleme sonrası
// yeniden başlatma) eski sürecin kapanmasını o kadar bekler.
func singleInstance(wait time.Duration) bool {
	name, _ := windows.UTF16PtrFromString(`Local\ProgNEXTAnaPencere`)
	deadline := time.Now().Add(wait)
	for {
		h, err := windows.CreateMutex(nil, false, name)
		if !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			instanceMutex = h
			return true
		}
		windows.CloseHandle(h)
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// restartSelf güncellenmiş exe'yi başlatır ve bu süreci sonlandırır.
func restartSelf(exe string) {
	if instanceMutex != 0 {
		windows.CloseHandle(instanceMutex)
	}
	if err := exec.Command(exe, "--guncellendi").Start(); err != nil {
		log.Printf("yeni sürüm başlatılamadı: %v", err)
	}
	os.Exit(0)
}

func installDir() string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, "ProgNEXT")
}

func svcConfig() *service.Config {
	return &service.Config{
		Name:        client.AgentServiceName,
		DisplayName: "ProgNEXT Ajan",
		Description: "ProgNEXT gözetimsiz uzak erişim ajanı",
		Executable:  filepath.Join(installDir(), "ProgNEXT.exe"),
		Arguments:   []string{"service", "run"},
		Option:      service.KeyValue{"StartType": "automatic", "OnFailure": "restart"},
	}
}

type svcProgram struct{ cancel context.CancelFunc }

func (p *svcProgram) Start(s service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	go runAgentService(ctx)
	return nil
}

func (p *svcProgram) Stop(s service.Service) error {
	if p.cancel != nil {
		p.cancel()
	}
	agent.WriteStatus(agent.Status{Error: "servis durduruldu"})
	return nil
}

func runAgentService(ctx context.Context) {
	go win.ServeSAS(ctx) // yardımcı süreçlerin Ctrl+Alt+Del isteklerini karşılar
	update.CleanupOld()
	go autoUpdateLoop(ctx)
	cfg, err := agent.LoadConfig(agent.ServiceConfigPath())
	if err != nil {
		log.Printf("ayar okunamadı: %v", err)
		agent.WriteStatus(agent.Status{Error: err.Error()})
		return
	}
	var lock agent.Lockout
	a := &agent.Agent{Cfg: cfg, Service: true, Handle: agent.ServiceHandler(&lock)}
	if !cfg.Policy.NoDirect { // doğrudan (P2P) bağlantılar: servis kabul eder, yardımcıya köprüler
		if d, err := agent.ListenDirect(agent.DefaultDirectPort); err == nil {
			a.Direct = d
		} else {
			log.Printf("doğrudan bağlantı dinlenemiyor: %v", err)
		}
	}
	write := func(online bool, e error) {
		// kalıcı parola başka süreçten değişmiş olabilir
		if c2, err := agent.LoadConfig(agent.ServiceConfigPath()); err == nil {
			cfg.PermKey, cfg.PermSalt, cfg.Policy = c2.PermKey, c2.PermSalt, c2.Policy
		}
		pol := cfg.Policy
		st := agent.Status{ID: cfg.ID, Server: cfg.Server, Online: online, HasPerm: len(cfg.PermKey) > 0, Policy: &pol}
		if e != nil {
			st.Error = e.Error()
		}
		agent.WriteStatus(st)
	}
	var online bool
	a.OnStatus = func(id string, on bool, err error) {
		online = on
		write(on, err)
	}
	write(false, nil)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				write(online, nil)
			}
		}
	}()
	a.Run(ctx)
}

// autoUpdateLoop panelde "otomatik kur" açıksa servisi yeni sürüme günceller.
func autoUpdateLoop(ctx context.Context) {
	if !update.Enabled() {
		return
	}
	delay := 2 * time.Minute
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = time.Hour
		if err := serviceSelfUpdate(ctx); err != nil {
			log.Printf("otomatik güncelleme: %v", err)
		}
	}
}

func serviceSelfUpdate(ctx context.Context) error {
	cfg, err := agent.LoadConfig(agent.ServiceConfigPath())
	if err != nil || cfg.Server == "" {
		return err
	}
	srv := netx.Server{Addr: cfg.Server, Pin: cfg.Pin, Proxy: cfg.Proxy}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	m, newer, err := update.Check(cctx, srv)
	cancel()
	if err != nil || !newer || !m.Auto {
		return err
	}
	log.Printf("yeni sürüm %s bulundu, indiriliyor", m.Version)
	newExe, err := update.Download(ctx, srv, m, filepath.Join(agent.ProgramDataDir(), "guncelleme"))
	if err != nil {
		return err
	}
	exe, _ := os.Executable()
	if err := update.Replace(exe, newExe); err != nil {
		return err
	}
	log.Printf("program %s sürümüyle değiştirildi; servis yeniden başlatılıyor", m.Version)
	// Servis kendini durdurup başlatamaz: yeni exe ile ayrı bir süreç yeniden başlatır.
	cmd := exec.Command(exe, "service", "restart")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00000008}
	return cmd.Start()
}

func readPassFile(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	b, err := os.ReadFile(path)
	os.Remove(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func icacls(args ...string) {
	out, err := exec.Command("icacls", args...).CombinedOutput()
	if err != nil {
		log.Printf("icacls %v: %v %s", args, err, out)
	}
}

// secureDirs ProgramData klasörlerinin izinlerini ayarlar:
// ProgNEXT (ve Durum): SYSTEM/Yöneticiler tam, Kullanıcılar okuma; Ajan: yalnızca SYSTEM/Yöneticiler.
func secureDirs() {
	root := filepath.Dir(agent.ProgramDataDir())
	os.MkdirAll(agent.ProgramDataDir(), 0700)
	os.MkdirAll(agent.StatusDir(), 0755)
	ajan := agent.ProgramDataDir()
	// Önceden (ör. yetkisiz bir kullanıcı tarafından) oluşturulmuş olabilir: sahipliği al.
	icacls(root, "/setowner", sidAdmins, "/T", "/C", "/Q")
	// Miras bayrakları yalnızca klasörlere verilir; /T kullanılmaz (dosyalarda başarısız olup
	// izinsiz dosya bırakıyordu).
	icacls(root, "/inheritance:r", "/grant:r", sidSystem+":(OI)(CI)F", sidAdmins+":(OI)(CI)F", sidUsers+":(OI)(CI)RX", "/Q")
	icacls(ajan, "/inheritance:r", "/grant:r", sidSystem+":(OI)(CI)F", sidAdmins+":(OI)(CI)F", "/Q")
	icacls(ajan, "/remove:g", sidUsers, "/Q")
	icacls(agent.StatusDir(), "/reset", "/Q")
	// Alt öğeler klasörlerinden miras alsın (açık izinleri temizle)
	icacls(filepath.Join(ajan, "*"), "/reset", "/T", "/C", "/Q")
	icacls(filepath.Join(agent.StatusDir(), "*"), "/reset", "/T", "/C", "/Q")
}

// sasMarker, SoftwareSASGeneration değerini kurulumun ayarladığını gösteren işaret dosyası.
func sasMarker() string { return filepath.Join(agent.ProgramDataDir(), "sas-ayarlandi") }

// purgeAll servis kaldırıldıktan sonra ProgNEXT'in makinede bıraktığı her şeyi siler:
// %ProgramData%\ProgNEXT (ayarlar, cihaz kimliği, günlükler, durum), Program Files\ProgNEXT
// ve (yalnızca kurulum ayarladıysa) SoftwareSASGeneration kayıt defteri değeri.
// Kullanıcıların kendi %APPDATA%\ProgNEXT istemci ayarlarına dokunmaz.
func purgeAll() {
	if _, err := os.Stat(sasMarker()); err == nil {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.SET_VALUE); err == nil {
			if err := k.DeleteValue("SoftwareSASGeneration"); err != nil && !errors.Is(err, registry.ErrNotExist) {
				fmt.Println("Uyarı: SoftwareSASGeneration silinemedi:", err)
			}
			k.Close()
		}
	}
	closeLog()

	root := filepath.Dir(agent.ProgramDataDir())
	var err error
	for i := 0; i < 10; i++ { // sonlanmakta olan yardımcı süreçler dosya tutuyor olabilir
		if err = os.RemoveAll(root); err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		fmt.Println("Uyarı:", root, "tamamen silinemedi:", err)
	}

	dir := installDir()
	exe, _ := os.Executable()
	if rel, e := filepath.Rel(dir, exe); e == nil && !strings.HasPrefix(rel, "..") {
		// Çalışan exe kendini silemez: süreç kapandıktan sonra klasörü silecek gizli bir komut bırak.
		cmd := exec.Command("cmd.exe")
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CmdLine:       fmt.Sprintf(`cmd.exe /c ping 127.0.0.1 -n 4 >nul & rmdir /s /q "%s"`, dir),
			HideWindow:    true,
			CreationFlags: 0x08000000 | 0x00000008, // CREATE_NO_WINDOW | DETACHED_PROCESS
		}
		if err := cmd.Start(); err != nil {
			fmt.Println("Uyarı:", dir, "silinemedi:", err)
		}
	} else if err := os.RemoveAll(dir); err != nil {
		fmt.Println("Uyarı:", dir, "silinemedi:", err)
	}
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".yeni"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	out.Close()
	os.Remove(dst + ".eski")
	os.Rename(dst, dst+".eski")
	return os.Rename(tmp, dst)
}

func fail(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	log.Print(msg)
	agent.WriteStatus(agent.Status{Error: msg})
	os.Exit(1)
}

func runService(args []string) {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	fs := flag.NewFlagSet("service", flag.ExitOnError)
	server := fs.String("server", "", "sunucu adresi host:port")
	pin := fs.String("pin", "", "sunucu sertifika parmak izi")
	passfile := fs.String("passfile", "", "kalıcı parolanın bulunduğu geçici dosya (okunduktan sonra silinir)")
	newID := fs.String("id", "", "change-id: yeni ID")
	polfile := fs.String("file", "", "policy: güvenlik ayarlarının bulunduğu geçici JSON (okunduktan sonra silinir)")
	password := fs.String("password", "", "kalıcı parola (komut satırından; tavsiye edilmez)")
	all := fs.Bool("tumu", false, "uninstall: ayarları, cihaz kimliğini, program dosyalarını ve kayıt defteri ayarını da sil")
	fs.BoolVar(all, "all", false, "--tumu ile aynı")
	fs.Parse(args)

	logTo("servis")
	prg := &svcProgram{}
	s, err := service.New(prg, svcConfig())
	if err != nil {
		log.Fatal(err)
	}

	switch sub {
	case "run":
		if err := s.Run(); err != nil {
			log.Fatal(err)
		}
	case "install":
		pw, err := readPassFile(*passfile)
		if err != nil {
			fail("parola dosyası okunamadı: %v", err)
		}
		if pw == "" {
			pw = *password
		}
		if *server == "" {
			fail("sunucu adresi gerekli (--server)")
		}
		s.Stop()
		time.Sleep(500 * time.Millisecond)
		secureDirs()
		cfg, err := agent.LoadConfig(agent.ServiceConfigPath())
		if err != nil {
			fail("ayar dosyası: %v", err)
		}
		cfg.Server, cfg.Pin = *server, netx.NormalizeFP(*pin)
		if pw != "" {
			cfg.SetPermanentPassword(pw)
		}
		if err := cfg.Save(); err != nil {
			fail("ayar kaydedilemedi: %v", err)
		}
		secureDirs()

		exe, _ := os.Executable()
		dst := filepath.Join(installDir(), "ProgNEXT.exe")
		if !strings.EqualFold(filepath.Clean(exe), filepath.Clean(dst)) {
			os.MkdirAll(installDir(), 0755)
			if err := copyFile(exe, dst); err != nil {
				fail("program kopyalanamadı: %v", err)
			}
		}
		// Ctrl+Alt+Del'in servisten gönderilebilmesi için (SoftwareSASGeneration = 1: servisler)
		if k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`, registry.SET_VALUE|registry.QUERY_VALUE); err == nil {
			if v, _, err := k.GetIntegerValue("SoftwareSASGeneration"); err != nil || v == 0 {
				if k.SetDWordValue("SoftwareSASGeneration", 1) == nil {
					// Değeri biz ayarladık: tam kaldırmada geri alınabilsin diye işaretle
					os.WriteFile(sasMarker(), []byte("1"), 0600)
				}
			}
			k.Close()
		}
		if st, _ := s.Status(); st == service.StatusUnknown {
			if err := s.Install(); err != nil {
				fail("servis kurulamadı: %v", err)
			}
		}
		firewallRule(true)
		if err := s.Start(); err != nil {
			fail("servis başlatılamadı: %v", err)
		}
		log.Printf("servis kuruldu: sunucu %s", *server)
		fmt.Println("ProgNEXT Ajan servisi kuruldu ve başlatıldı.")
	case "uninstall":
		s.Stop()
		installed := true
		if st, _ := s.Status(); st == service.StatusUnknown {
			installed = false
		}
		if installed {
			if err := s.Uninstall(); err != nil {
				fail("servis kaldırılamadı: %v", err)
			}
		} else if !*all {
			fail("servis kurulu değil")
		}
		firewallRule(false)
		os.Remove(agent.StatusPath())
		log.Printf("servis kaldırıldı")
		if !*all {
			fmt.Println("Servis kaldırıldı. Ayarlar korunur:", agent.ProgramDataDir())
			fmt.Println("Ayarları, kimliği ve program dosyalarını da silmek için: service uninstall --tumu")
			return
		}
		purgeAll()
		fmt.Println("Servis, ayarlar, cihaz kimliği ve program dosyaları kaldırıldı.")
	case "password":
		pw, err := readPassFile(*passfile)
		if err != nil {
			fail("parola dosyası okunamadı: %v", err)
		}
		if pw == "" {
			pw = *password
		}
		cfg, err := agent.LoadConfig(agent.ServiceConfigPath())
		if err != nil {
			fail("ayar dosyası: %v", err)
		}
		cfg.SetPermanentPassword(pw)
		if err := cfg.Save(); err != nil {
			fail("ayar kaydedilemedi: %v", err)
		}
		s.Restart()
		fmt.Println("Kalıcı parola güncellendi.")
	case "restart":
		time.Sleep(time.Second)
		if err := s.Restart(); err != nil {
			fail("servis yeniden başlatılamadı: %v", err)
		}
		log.Printf("servis yeniden başlatıldı")
	case "update":
		// Elle tetikleme (yönetici): yeni sürüm varsa hemen kur
		if err := serviceSelfUpdate(context.Background()); err != nil {
			fail("güncelleme: %v", err)
		}
	case "policy":
		// Ayarlar → Güvenlik (gözetimsiz servis): yönetici olarak çalıştırılır
		b, err := os.ReadFile(*polfile)
		os.Remove(*polfile)
		if err != nil {
			fail("ayar dosyası okunamadı: %v", err)
		}
		var in struct {
			Policy     agent.Policy `json:"policy"`
			Proxy      string       `json:"proxy"`
			SetTOTP    bool         `json:"set_totp"`
			TOTPSecret string       `json:"totp_secret"`
		}
		if err := json.Unmarshal(b, &in); err != nil {
			fail("ayar dosyası bozuk: %v", err)
		}
		if err := netx.ValidProxy(in.Proxy); err != nil {
			fail("%v", err)
		}
		in.Policy.Normalize()
		cfg, err := agent.LoadConfig(agent.ServiceConfigPath())
		if err != nil {
			fail("ayar dosyası: %v", err)
		}
		if !in.SetTOTP { // 2FA sırrı yalnızca 2FA ekranından değişir
			in.Policy.TwoFA = cfg.Policy.TwoFA
		} else {
			cfg.TOTPSecret = in.TOTPSecret
		}
		cfg.Policy, cfg.Proxy = in.Policy, in.Proxy
		if err := cfg.Save(); err != nil {
			fail("ayar kaydedilemedi: %v", err)
		}
		s.Restart() // durum dosyası ve vekil ayarı hemen yenilensin
		log.Printf("güvenlik ayarları güncellendi")
	case "change-id":
		cfg, err := agent.LoadConfig(agent.ServiceConfigPath())
		if err != nil {
			fail("ayar dosyası: %v", err)
		}
		if err := agent.ChangeID(context.Background(), cfg, true, *newID); err != nil {
			fail("ID değiştirilemedi: %v", err)
		}
		s.Restart()
		log.Printf("ID değiştirildi: %s", cfg.ID)
	case "start":
		if err := s.Start(); err != nil {
			fail("servis başlatılamadı: %v", err)
		}
	case "stop":
		if err := s.Stop(); err != nil {
			fail("servis durdurulamadı: %v", err)
		}
		agent.WriteStatus(agent.Status{Error: "servis durduruldu"})
	case "set-server":
		cfg, err := agent.LoadConfig(agent.ServiceConfigPath())
		if err != nil {
			fail("ayar dosyası: %v", err)
		}
		cfg.Server, cfg.Pin = *server, netx.NormalizeFP(*pin)
		cfg.Save()
		s.Restart()
		fmt.Println("Sunucu ayarı güncellendi.")
	default:
		fmt.Println("kullanım: service install|uninstall|password|set-server|run")
		os.Exit(2)
	}
}

// firewallRule doğrudan (P2P) bağlantılar için Windows Güvenlik Duvarı'nda yalnızca özel ve etki
// alanı ağlarında (genel ağlarda değil) gelen TCP 21118-21127 kuralını ekler / kaldırır.
func firewallRule(add bool) {
	const name = "ProgNEXT doğrudan bağlantı (P2P)"
	exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+name).Run()
	if !add {
		return
	}
	exe := filepath.Join(installDir(), "ProgNEXT.exe") // servisin çalıştırdığı kopya
	port := fmt.Sprintf("%d-%d", agent.DefaultDirectPort, agent.DefaultDirectPort+9)
	if out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule", "name="+name, "dir=in", "action=allow",
		"program="+exe, "protocol=TCP", "localport="+port, "profile=private,domain").CombinedOutput(); err != nil {
		log.Printf("güvenlik duvarı kuralı eklenemedi: %v %s", err, out)
	}
}
