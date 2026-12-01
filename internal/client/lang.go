package client

import (
	"net/http"
	"time"

	"golang.org/x/sys/windows"

	"prognext/internal/lisans"
)

var procGetUserDefaultUILanguage = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

// UILang arayüz dilini verir: ayarda seçilen ("tr" / "en"), seçilmemişse Windows'un
// görüntüleme dili Türkçe ise "tr", değilse "en".
func UILang(pref string) string {
	if pref == "tr" || pref == "en" {
		return pref
	}
	r, _, _ := procGetUserDefaultUILanguage.Call()
	if r&0x3FF == 0x1F { // LANG_TURKISH
		return "tr"
	}
	return "en"
}

// LicenseVersion lisans sözleşmesi metninin sürümü (metin değişince güncellenir).
const LicenseVersion = "2026-12-01"

// licenseStamp onay kaydı: zaman damgası ve sözleşme sürümü.
func licenseStamp() string {
	return time.Now().Format(time.RFC3339) + " EULA " + LicenseVersion
}

// apiLicense lisans sözleşmesi metnini istenen dilde verir (?dil=tr|en).
func apiLicense(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(lisans.Text(r.URL.Query().Get("dil"))))
}

// apiPrivacy kişisel veri bilgilendirmesini istenen dilde verir (?dil=tr|en).
func apiPrivacy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(lisans.Privacy(r.URL.Query().Get("dil"))))
}

// RecordLicense komut satırından yapılan kurulumda onayı ayar dosyasına yazar.
func RecordLicense() {
	if c := LoadConfig(); c != nil {
		c.Update(func(c *Config) { c.LicenseAccepted = licenseStamp() })
	}
}
