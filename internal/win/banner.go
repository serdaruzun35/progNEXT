//go:build windows

package win

// Oturum bandı: bu bilgisayara uzaktan bağlanıldığı sürece ekranın üst ortasında görünen,
// tıklamaları geçiren küçük bir uyarı şeridi ("… bu bilgisayara bağlı", "Oturum kaydediliyor").
// Bilgisayarın başındaki kişinin bağlantıdan ve kayıttan haberdar olması için gösterilir (KVKK:
// aydınlatma). Bağlanan kişinin görüntüsünü kapatmasın diye ekran yakalamadan hariç tutulur.

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pInvalidateRect           = user32.NewProc("InvalidateRect")
	pCreateSolidBrush         = gdi32.NewProc("CreateSolidBrush")
	pGetUserDefaultUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")
)

// TurkishUI Windows görüntüleme dili Türkçe mi.
func TurkishUI() bool {
	r, _, _ := pGetUserDefaultUILanguage.Call()
	return r&0x3FF == 0x1F
}

var (
	bannerClassOnce sync.Once
	bannerClassName *uint16
	bannerFont      uintptr
	bannerBrushes   [2]uintptr // 0: bağlı (koyu mavi), 1: kaydediliyor (kırmızı)
	bannerProc      = syscall.NewCallback(bannerWndProc)

	bannerMu   sync.Mutex
	bannerText string
	bannerRec  bool
)

func bannerWndProc(hwnd, m, wp, lp uintptr) uintptr {
	const wmPaint, wmNCHitTest, htTransparent = 0x000F, 0x0084, ^uintptr(0)
	switch m {
	case wmNCHitTest:
		return htTransparent
	case wmPaint:
		bannerMu.Lock()
		text, recOn := bannerText, bannerRec
		bannerMu.Unlock()
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		br := bannerBrushes[0]
		if recOn {
			br = bannerBrushes[1]
		}
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), br)
		if bannerFont != 0 {
			pSelectObject.Call(hdc, bannerFont)
		}
		pSetTextColor.Call(hdc, 0x00FFFFFF)
		pSetBkMode.Call(hdc, 1)
		txt, _ := windows.UTF16FromString(text)
		const dtCenter, dtVCenter, dtSingle, dtEndEllipsis = 0x1, 0x4, 0x20, 0x8000
		pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&txt[0])), uintptr(len(txt)-1), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingle|dtEndEllipsis)
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
	return r
}

// Banner oturum bandını kendi iş parçacığında yönetir.
type Banner struct {
	mu   sync.Mutex
	tid  uintptr
	hwnd uintptr
	done chan struct{}
}

// Set bandı gösterir veya metnini günceller. recording true ise band kırmızı olur.
func (b *Banner) Set(text string, recording bool) {
	bannerMu.Lock()
	bannerText, bannerRec = text, recording
	bannerMu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done != nil {
		pInvalidateRect.Call(b.hwnd, 0, 1)
		return
	}
	ready := make(chan struct{})
	b.done = make(chan struct{})
	go b.loop(ready)
	<-ready
}

// Hide bandı kaldırır.
func (b *Banner) Hide() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.done == nil {
		return
	}
	pPostThreadMessageW.Call(b.tid, 0x0012 /*WM_QUIT*/, 0, 0)
	<-b.done
	b.done = nil
}

func (b *Banner) loop(ready chan<- struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(b.done)
	tid, _, _ := pGetCurrentThreadId.Call()
	b.tid = tid
	inst, _, _ := pGetModuleHandleW.Call(0)
	bannerClassOnce.Do(func() {
		bannerClassName, _ = windows.UTF16PtrFromString("ProgNEXTOturumBandi")
		wc := wndClassEx{WndProc: bannerProc, Instance: inst, ClassName: bannerClassName}
		wc.Size = uint32(unsafe.Sizeof(wc))
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		face, _ := windows.UTF16PtrFromString("Segoe UI Semibold")
		fontH := int32(-15)
		bannerFont, _, _ = pCreateFontW.Call(uintptr(fontH), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
		bannerBrushes[0], _, _ = pCreateSolidBrush.Call(0x00A0501F) // BGR: #1F50A0
		bannerBrushes[1], _, _ = pCreateSolidBrush.Call(0x002323C8) // BGR: #C82323
	})
	const (
		wsPopup         = 0x80000000
		wsExTopmost     = 0x00000008
		wsExToolWindow  = 0x00000080
		wsExLayered     = 0x00080000
		wsExTransparent = 0x00000020
		wsExNoActivate  = 0x08000000
		wdaExclude      = 0x00000011
	)
	x, y, w, h := 0, 0, 560, 32
	for _, m := range Monitors() {
		if m.Primary {
			x, y = m.X+(m.W-w)/2, m.Y
		}
	}
	hwnd, _, _ := pCreateWindowExW.Call(wsExTopmost|wsExToolWindow|wsExLayered|wsExTransparent|wsExNoActivate,
		uintptr(unsafe.Pointer(bannerClassName)), 0, wsPopup,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, inst, 0)
	b.hwnd = hwnd
	if hwnd != 0 {
		pSetLayeredWindowAttrs.Call(hwnd, 0, 235, 2 /*LWA_ALPHA*/)
		pSetWindowDisplayAffinity.Call(hwnd, wdaExclude) // desteklenmiyorsa band yine görünür
		pShowWindow.Call(hwnd, 4)                        // SW_SHOWNOACTIVATE
	}
	close(ready)
	if hwnd == 0 {
		return
	}
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || int32(r) == -1 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	pDestroyWindow.Call(hwnd)
}
