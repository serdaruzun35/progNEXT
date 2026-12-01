//go:build windows

package win

import (
	"context"
	"log"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SendSAS yalnızca bir servis sürecinden çağrıldığında çalışır. Oturumdaki yardımcı süreç
// bu adlandırılmış olayı tetikler; servis olayı bekleyip SendSAS'ı çağırır.
const sasEventName = `Global\ProgNEXT-SAS`

// ServeSAS servis içinde çalışır: olay tetiklendikçe Ctrl+Alt+Del gönderir.
func ServeSAS(ctx context.Context) {
	// Yalnızca SYSTEM erişebilir
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)")
	if err != nil {
		log.Printf("SAS olay izni: %v", err)
		return
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafeSizeofSA)
	name, _ := windows.UTF16PtrFromString(sasEventName)
	ev, err := windows.CreateEvent(&sa, 0, 0, name)
	if err != nil {
		log.Printf("SAS olayı oluşturulamadı: %v", err)
		return
	}
	defer windows.CloseHandle(ev)
	for ctx.Err() == nil {
		r, _ := windows.WaitForSingleObject(ev, 1000)
		if r == windows.WAIT_OBJECT_0 {
			if err := pSendSAS.Find(); err != nil {
				log.Printf("sas.dll: %v", err)
				continue
			}
			pSendSAS.Call(0)
			log.Printf("Ctrl+Alt+Del gönderildi")
		}
	}
}

// RequestSAS servisten Ctrl+Alt+Del göndermesini ister; servis yoksa doğrudan dener.
func RequestSAS() error {
	name, _ := windows.UTF16PtrFromString(sasEventName)
	ev, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return SendSAS()
	}
	defer windows.CloseHandle(ev)
	return windows.SetEvent(ev)
}

var unsafeSizeofSA = unsafe.Sizeof(windows.SecurityAttributes{})
