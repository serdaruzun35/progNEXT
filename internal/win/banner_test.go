package win

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Oturum bandı açılınca pencere var olmalı, Hide ile kapanmalı.
func TestBanner(t *testing.T) {
	find := user32.NewProc("FindWindowW")
	cls, _ := windows.UTF16PtrFromString("ProgNEXTOturumBandi")
	var b Banner
	b.Set("● ProgNEXT: SINAMA (127.0.0.1) bu bilgisayara bağlı", false)
	if h, _, _ := find.Call(uintptr(unsafe.Pointer(cls)), 0); h == 0 {
		t.Fatal("bant penceresi açılmadı")
	}
	b.Set("● ProgNEXT: SINAMA  ·  Oturum kaydediliyor", true) // güncelleme yeni pencere açmamalı
	b.Hide()
	if h, _, _ := find.Call(uintptr(unsafe.Pointer(cls)), 0); h != 0 {
		t.Fatal("bant kapanmadı")
	}
}
