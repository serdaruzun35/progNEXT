// ProgNEXT.exe: istemci + ajan (tek dosya).
//
//	ProgNEXT.exe                       ana pencere (bağlan + bu bilgisayarı paylaş)
//	ProgNEXT.exe view --id 123456789   görüntüleyici (parola stdin'den)
//	ProgNEXT.exe service install --server host:8443 --pin XX --passfile F   (yönetici)
//	ProgNEXT.exe service uninstall | password --passfile F | set-server --server S --pin P
//	ProgNEXT.exe service run           (Servis Denetim Yöneticisi çağırır)
//	ProgNEXT.exe helper ...            (servis tarafından oturumda başlatılır)
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"prognext/internal/agent"
	"prognext/internal/client"
	"prognext/internal/update"
	"prognext/internal/win"
)

func logTo(name string) {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "ProgNEXT")
	if name == "servis" || name == "yardimci" {
		dir = agent.ProgramDataDir()
	}
	os.MkdirAll(dir, 0700)
	f, err := os.OpenFile(filepath.Join(dir, name+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		if st, _ := f.Stat(); st != nil && st.Size() > 5<<20 {
			f.Truncate(0)
		}
		log.SetOutput(f)
		logFile = f
	}
	log.SetFlags(log.LstdFlags)
}

// logFile açık günlük dosyası (klasör silinmeden önce kapatılabilsin diye).
var logFile *os.File

func closeLog() {
	log.SetOutput(os.Stderr)
	if logFile != nil {
		logFile.Close()
		logFile = nil
	}
}

func main() {
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "", "--guncellendi":
		logTo("istemci")
		restarted = cmd == "--guncellendi"
		runHome()
	case "view":
		logTo("istemci")
		runView(args)
	case "helper":
		logTo("yardimci")
		runHelper(args)
	case "service":
		runService(args)
	case "kur", "install":
		logTo("istemci")
		runInstall(args)
	case "kaldir", "uninstall":
		runUninstall(args)
	case "-h", "--help", "help", "/?":
		fmt.Println("ProgNEXT — kullanım: ProgNEXT.exe [view|service install|service uninstall|service password]")
	default:
		fmt.Fprintln(os.Stderr, "bilinmeyen komut:", cmd)
		os.Exit(2)
	}
}

// restarted: güncelleme sonrası yeniden başlatıldı (eski sürecin kapanması beklenir).
var restarted bool

func runHome() {
	win.SetDPIAware()
	wait := time.Duration(0)
	if restarted {
		wait = 15 * time.Second
	}
	if !singleInstance(wait) {
		return
	}
	update.CleanupOld()
	client.RefreshRegistration()
	cfg := client.LoadConfig()
	h := &client.Home{Cfg: cfg, Restart: restartSelf, Quit: quitSelf}
	h.Start()
	base, err := client.Serve(h.Handler())
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("PROGNEXT_DEBUG") != "" {
		log.Printf("arayüz: %s", base) // yalnızca hata ayıklama/test için
	}
	client.OpenWindow("ProgNEXT", base+"index.html"+pageQuery(cfg.Opt), 980, 680, nil)
}

func runView(args []string) {
	win.SetDPIAware()
	fs := flag.NewFlagSet("view", flag.ExitOnError)
	id := fs.String("id", "", "hedef ID")
	fs.Parse(args)
	pw, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	pw = strings.TrimRight(pw, "\r\n")
	v := &client.Viewer{Cfg: client.LoadConfig(), TargetID: *id, Password: pw}
	ctx, cancel := context.WithCancel(context.Background())
	go v.Run(ctx)
	base, err := client.Serve(client.ViewerHandler(v))
	if err != nil {
		log.Fatal(err)
	}
	client.OpenWindow("ProgNEXT – "+*id, base+"view.html"+pageQuery(v.Cfg.Opt), 1280, 800, func() { v.Shutdown(); cancel() })
}

func runHelper(args []string) {
	fs := flag.NewFlagSet("helper", flag.ExitOnError)
	session := fs.String("session", "", "")
	token := fs.String("token", "", "")
	result := fs.String("result", "", "")
	clientName := fs.String("client", "", "")
	ip := fs.String("ip", "", "")
	bridge := fs.String("bridge", "", "")
	bridgeToken := fs.String("bridge-token", "", "")
	fs.Parse(args)
	if err := agent.RunHelper(*session, *token, *result, *clientName, *ip, *bridge, *bridgeToken); err != nil {
		log.Printf("yardımcı: %v", err)
		os.Exit(1)
	}
}

// pageQuery sayfa ilk açılırken doğru tema ve dilde çizilsin diye (Ayarlar → Genel → Tema / Dil).
func pageQuery(o client.Options) string {
	q := "?dil=" + client.UILang(o.Lang)
	if o.Theme == "light" || o.Theme == "dark" {
		q += "&tema=" + o.Theme
	}
	return q
}
