// ProgNEXT Quick Support: kurulum gerektirmeyen destek alma programı.
// Çift tıklayınca bu bilgisayarın ID'sini ve tek seferlik parolasını gösterir; destek veren kişi
// ProgNEXT ile bu bilgilerle bağlanır. Pencere kapatılınca bağlantı da kapanır.
package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"prognext/internal/client"
	"prognext/internal/win"
)

func main() {
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "ProgNEXT")
	os.MkdirAll(dir, 0700)
	if f, err := os.OpenFile(filepath.Join(dir, "quicksupport.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); err == nil {
		log.SetOutput(f)
	}
	win.SetDPIAware()

	// Tek kopya: ikinci kez açılırsa yeni ID/parola üretilmesin
	name, _ := windows.UTF16PtrFromString(`Local\ProgNEXTQuickSupport`)
	if _, err := windows.CreateMutex(nil, false, name); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		win.MessageBox("ProgNEXT Quick Support", "ProgNEXT Quick Support zaten açık.", false, false)
		return
	}

	q := &client.QuickSupport{}
	if err := q.Start(); err != nil {
		win.MessageBox("ProgNEXT Quick Support", "Başlatılamadı:\n\n"+err.Error(), false, true)
		return
	}
	base, err := client.Serve(q.Handler())
	if err != nil {
		log.Fatal(err)
	}
	if os.Getenv("PROGNEXT_DEBUG") != "" {
		log.Printf("arayüz: %s", base)
	}
	client.OpenWindow("ProgNEXT Quick Support", base+"qs.html?dil="+client.UILang(""), 430, 680, q.Stop)
}
