package main

import (
	"flag"
	"log"
	"os"
	"os/exec"

	"golang.org/x/sys/windows"

	"prognext/internal/client"
	"prognext/internal/win"
)

const title = "ProgNEXT"

// instanceRunning ana pencere açık mı (tek kopya kilidi var mı).
func instanceRunning() bool {
	name, _ := windows.UTF16PtrFromString(`Local\ProgNEXTAnaPencere`)
	h, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
	if err != nil {
		return false
	}
	windows.CloseHandle(h)
	return true
}

func quitSelf() {
	if instanceMutex != 0 {
		windows.CloseHandle(instanceMutex)
	}
	os.Exit(0)
}

// runInstall: ProgNEXT.exe kur [--sessiz] [--masaustu=false]
// Yönetici izni gerekmez; bu kullanıcı için kurar ve (sessiz değilse) kurulu sürümü açar.
func runInstall(args []string) {
	fs := flag.NewFlagSet("kur", flag.ExitOnError)
	quiet := fs.Bool("sessiz", false, "soru/ileti gösterme, kurulumdan sonra açma")
	desktop := fs.Bool("masaustu", true, "masaüstü kısayolu oluştur")
	accept := fs.Bool("lisans-kabul", false, "ProgNEXT Son Kullanıcı Lisans Sözleşmesi'ni kabul ettiğinizi belirtir (zorunlu)")
	fs.Parse(args)
	if !*accept {
		msg := "Kurulum için lisans sözleşmesini kabul etmelisiniz.\n\n" +
			"Sözleşmeyi programın Ayarlar → Hakkında bölümünden okuyabilirsiniz. Komut satırından kurarken --lisans-kabul seçeneğini ekleyin."
		log.Print("kurulum: lisans sözleşmesi kabul edilmedi (--lisans-kabul yok)")
		if !*quiet {
			win.MessageBox(title, msg, false, true)
		}
		os.Exit(2)
	}
	client.RecordLicense()
	if err := client.Install(client.InstallOptions{Desktop: *desktop}); err != nil {
		log.Printf("kurulum: %v", err)
		if !*quiet {
			win.MessageBox(title, "Kurulum yapılamadı:\n\n"+err.Error(), false, true)
		}
		os.Exit(1)
	}
	log.Printf("kuruldu: %s", client.InstalledExe())
	if *quiet {
		return
	}
	if !instanceRunning() {
		exec.Command(client.InstalledExe()).Start()
	} else {
		win.MessageBox(title, "ProgNEXT kuruldu. Açık olan pencereyi kapatıp Başlat menüsünden yeniden açın.", false, false)
	}
}

// runUninstall: ProgNEXT.exe kaldir [--sessiz] [--verisil]
// "Uygulamalar ve özellikler" bu komutu çağırır.
func runUninstall(args []string) {
	fs := flag.NewFlagSet("kaldir", flag.ExitOnError)
	quiet := fs.Bool("sessiz", false, "soru sorma")
	removeData := fs.Bool("verisil", false, "ayarları ve günlükleri de sil")
	fs.Parse(args)

	if instanceRunning() {
		if *quiet {
			os.Exit(2)
		}
		win.MessageBox(title, "ProgNEXT penceresi açık. Önce pencereyi (ve açık uzak bağlantı pencerelerini) kapatıp tekrar deneyin.", false, true)
		os.Exit(2)
	}
	if !*quiet {
		if !win.MessageBox(title, "ProgNEXT bu bilgisayardan kaldırılsın mı?", true, false) {
			return
		}
		*removeData = win.MessageBox(title,
			"Ayarlarınız da silinsin mi?\n\n(sunucu adresi, son bağlantılar, bu bilgisayarın geçici ID'si, günlükler)\n\nHayır derseniz yeniden kurulumda aynen kullanılır.", true, false)
	}
	// İleti, silme başlamadan önce gösterilir: kurulu exe kendini ancak bu süreç kapanınca silebilir.
	if !*quiet {
		msg := "ProgNEXT kaldırılıyor. Tamam'a bastıktan birkaç saniye sonra dosyalar silinecek."
		if client.ServiceState() != "yok" {
			msg += "\n\nNot: Gözetimsiz erişim servisi ayrıca kurulu ve çalışmaya devam edecek. Kaldırmak için (yönetici):\n" +
				`"C:\Program Files\ProgNEXT\ProgNEXT.exe" service uninstall --tumu`
		}
		win.MessageBox(title, msg, false, false)
	}
	if err := client.Uninstall(*removeData); err != nil {
		log.Printf("kaldırma: %v", err)
		os.Exit(1)
	}
}
