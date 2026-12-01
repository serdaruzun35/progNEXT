package client

// Kullanıcı başına kurulum (yönetici izni gerekmez):
//   %LOCALAPPDATA%\Programs\ProgNEXT\ProgNEXT.exe
//   Başlat menüsü ve (isteğe bağlı) masaüstü kısayolu
//   "Uygulamalar ve özellikler" kaydı (HKCU ...\Uninstall\ProgNEXT)
// Kurulum klasörü kullanıcıya yazılabilir olduğu için tek tıkla güncelleme burada da çalışır.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"

	"prognext/internal/proto"
)

const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\ProgNEXT`

// InstallDir kullanıcı başına kurulum klasörü.
func InstallDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "ProgNEXT")
}

// InstalledExe kurulu programın yolu.
func InstalledExe() string { return filepath.Join(InstallDir(), "ProgNEXT.exe") }

// IsInstalled bu kullanıcı için kurulu mu.
func IsInstalled() bool {
	_, err := os.Stat(InstalledExe())
	return err == nil
}

// RunningInstalled çalışan program kurulu kopya mı.
func RunningInstalled() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return strings.EqualFold(filepath.Clean(exe), filepath.Clean(InstalledExe()))
}

// InstalledVersion kayıt defterindeki kurulu sürüm.
func InstalledVersion() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("DisplayVersion")
	return v
}

func startMenuShortcut() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, "ProgNEXT.lnk")
}

func desktopShortcut() string {
	home, _ := os.UserHomeDir()
	if d, err := windowsKnownDesktop(); err == nil {
		return filepath.Join(d, "ProgNEXT.lnk")
	}
	return filepath.Join(home, "Desktop", "ProgNEXT.lnk")
}

// windowsKnownDesktop OneDrive'a yönlendirilmiş masaüstünü de doğru bulur.
func windowsKnownDesktop() (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	v, _, err := k.GetStringValue("Desktop")
	if err != nil {
		return "", err
	}
	return registry.ExpandString(v)
}

func psQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

func createShortcut(lnk, target string) error {
	if err := os.MkdirAll(filepath.Dir(lnk), 0755); err != nil {
		return fmt.Errorf("kısayol klasörü oluşturulamadı: %w", err)
	}
	script := fmt.Sprintf(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut(%s);$s.TargetPath=%s;$s.WorkingDirectory=%s;$s.IconLocation=%s;$s.Description='ProgNEXT uzak masaüstü';$s.Save()`,
		psQuote(lnk), psQuote(target), psQuote(filepath.Dir(target)), psQuote(target+",0"))
	out, err := hiddenCmd("powershell", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("kısayol oluşturulamadı: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// InstallOptions kurulum seçenekleri.
type InstallOptions struct {
	Desktop bool // masaüstü kısayolu
}

// Install çalışan programı kurulum klasörüne kopyalar, kısayolları ve kaldırma kaydını oluşturur.
// Kurulu bir sürüm varsa onunla değiştirir (ayarlar ve ID korunur).
func Install(o InstallOptions) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(InstallDir(), 0755); err != nil {
		return err
	}
	dst := InstalledExe()
	if !strings.EqualFold(filepath.Clean(self), filepath.Clean(dst)) {
		old := dst + ".eski"
		hadOld := false
		if _, err := os.Stat(dst); err == nil {
			// Kurulu kopya açık bir görüntüleyici tarafından kullanılıyor olabilir: silmek yerine
			// yeniden adlandır (Windows çalışan exe'nin adının değişmesine izin verir).
			os.Remove(old)
			if err := os.Rename(dst, old); err != nil {
				return fmt.Errorf("kurulu sürüm değiştirilemedi (ProgNEXT pencerelerini kapatıp tekrar deneyin): %w", err)
			}
			hadOld = true
		}
		if err := copyFileTo(self, dst); err != nil {
			if hadOld {
				os.Rename(old, dst)
			}
			return err
		}
		os.Remove(old) // kullanımda ise kurulu kopya sonraki açılışta temizler
	}
	if err := createShortcut(startMenuShortcut(), dst); err != nil {
		return err
	}
	if o.Desktop {
		if err := createShortcut(desktopShortcut(), dst); err != nil {
			return err
		}
	} else {
		os.Remove(desktopShortcut())
	}
	return writeUninstallEntry()
}

func copyFileTo(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	tmp := dst + ".yeni"
	if err := os.WriteFile(tmp, b, 0755); err != nil {
		return err
	}
	os.Remove(dst)
	return os.Rename(tmp, dst)
}

func writeUninstallEntry() error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()
	exe := InstalledExe()
	size := uint32(0)
	if st, err := os.Stat(exe); err == nil {
		size = uint32(st.Size() / 1024)
	}
	k.SetStringValue("DisplayName", "ProgNEXT")
	k.SetStringValue("DisplayVersion", proto.Version)
	k.SetStringValue("Publisher", "ProgNEXT")
	k.SetStringValue("DisplayIcon", exe+",0")
	k.SetStringValue("InstallLocation", InstallDir())
	k.SetStringValue("UninstallString", `"`+exe+`" kaldir`)
	k.SetStringValue("QuietUninstallString", `"`+exe+`" kaldir --sessiz`)
	k.SetDWordValue("EstimatedSize", size)
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	return nil
}

// RefreshRegistration kurulu kopya her açıldığında (ör. güncellemeden sonra) sürüm kaydını tazeler.
func RefreshRegistration() {
	if RunningInstalled() && InstalledVersion() != proto.Version {
		writeUninstallEntry()
	}
}

// Uninstall kısayolları ve kaydı siler; kurulum klasörünü bu süreç kapandıktan sonra siler.
// removeData true ise kullanıcı ayarları (sunucu adresi, son bağlantılar, bu bilgisayarın
// kurulumsuz ID'si) ve günlükler de silinir. Gözetimsiz servise dokunmaz.
func Uninstall(removeData bool) error {
	os.Remove(startMenuShortcut())
	os.Remove(desktopShortcut())
	registry.DeleteKey(registry.CURRENT_USER, uninstallKey)

	var dirs []string
	dirs = append(dirs, InstallDir())
	if removeData {
		dirs = append(dirs, filepath.Dir(ConfigPath()), filepath.Join(os.Getenv("LOCALAPPDATA"), "ProgNEXT"))
	}
	// Çalışan exe (ve WebView2 verisi) kendini silemez: süreç kapandıktan sonra silen gizli komut
	var parts []string
	for _, d := range dirs {
		parts = append(parts, fmt.Sprintf(`rmdir /s /q "%s"`, d))
	}
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /c ping 127.0.0.1 -n 4 >nul & ` + strings.Join(parts, " & "),
		HideWindow:    true,
		CreationFlags: 0x08000000 | 0x00000008, // CREATE_NO_WINDOW | DETACHED_PROCESS
	}
	return c.Start()
}
