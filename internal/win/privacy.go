//go:build windows

package win

// Gizlilik modu: uzaktan bağlanılan bilgisayarın ekranlarını siyah bir perdeyle kapatır.
// Perde ekran yakalamadan hariç tutulur (SetWindowDisplayAffinity WDA_EXCLUDEFROMCAPTURE,
// Windows 10 2004+), böylece bağlanan kişi masaüstünü görmeye devam eder; tıklamalar perdenin
// altındaki uygulamalara geçer (WS_EX_TRANSPARENT).

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pRegisterClassExW         = user32.NewProc("RegisterClassExW")
	pCreateWindowExW          = user32.NewProc("CreateWindowExW")
	pDestroyWindow            = user32.NewProc("DestroyWindow")
	pDefWindowProcW           = user32.NewProc("DefWindowProcW")
	pGetMessageW              = user32.NewProc("GetMessageW")
	pTranslateMessage         = user32.NewProc("TranslateMessage")
	pDispatchMessageW         = user32.NewProc("DispatchMessageW")
	pPostThreadMessageW       = user32.NewProc("PostThreadMessageW")
	pShowWindow               = user32.NewProc("ShowWindow")
	pSetWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")
	pSetLayeredWindowAttrs    = user32.NewProc("SetLayeredWindowAttributes")
	pBeginPaint               = user32.NewProc("BeginPaint")
	pEndPaint                 = user32.NewProc("EndPaint")
	pDrawTextW                = user32.NewProc("DrawTextW")
	pGetClientRect            = user32.NewProc("GetClientRect")
	pFillRect                 = user32.NewProc("FillRect")
	pSetTextColor             = gdi32.NewProc("SetTextColor")
	pSetBkMode                = gdi32.NewProc("SetBkMode")
	pGetStockObject           = gdi32.NewProc("GetStockObject")
	pCreateFontW              = gdi32.NewProc("CreateFontW")
	pGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
	pGetCurrentThreadId       = kernel32.NewProc("GetCurrentThreadId")
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
	_       uint32
}

type paintStruct struct {
	Hdc       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

const privacyText = "Bu bilgisayar şu anda uzaktan yönetiliyor\n\nProgNEXT gizlilik modu"

var (
	privClassOnce sync.Once
	privClassName *uint16
	privFont      uintptr
	privProc      = syscall.NewCallback(privacyWndProc)
)

func privacyWndProc(hwnd, m, wp, lp uintptr) uintptr {
	const wmPaint, wmNCHitTest, htTransparent = 0x000F, 0x0084, ^uintptr(0)
	switch m {
	case wmNCHitTest:
		return htTransparent // tıklamalar alttaki pencerelere geçsin
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		black, _, _ := pGetStockObject.Call(4) // BLACK_BRUSH
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), black)
		if privFont != 0 {
			pSelectObject.Call(hdc, privFont)
		}
		pSetTextColor.Call(hdc, 0x00B0B0B0)
		pSetBkMode.Call(hdc, 1) // TRANSPARENT
		txt, _ := windows.UTF16FromString(privacyText)
		rc.Top = rc.Bottom/2 - 60
		pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&txt[0])), uintptr(len(txt)-1), uintptr(unsafe.Pointer(&rc)), 0x1 /*DT_CENTER*/)
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, m, wp, lp)
	return r
}

// Privacy perde pencerelerini kendi iş parçacığında (mesaj döngüsüyle) yönetir.
type Privacy struct {
	mu     sync.Mutex
	tid    uintptr
	done   chan struct{}
	active bool
}

// Show tüm monitörlere perdeyi açar. Perde yakalamadan hariç tutulamazsa (eski Windows)
// açmaz ve hata döndürür; aksi halde bağlanan kişi de siyah ekran görürdü.
func (p *Privacy) Show() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active {
		return nil
	}
	if pSetWindowDisplayAffinity.Find() != nil {
		return errors.New("bu Windows sürümü gizlilik modunu desteklemiyor")
	}
	ready := make(chan error, 1)
	p.done = make(chan struct{})
	go p.loop(ready)
	if err := <-ready; err != nil {
		return err
	}
	p.active = true
	return nil
}

// Hide perdeyi kaldırır.
func (p *Privacy) Hide() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.active {
		return
	}
	pPostThreadMessageW.Call(p.tid, 0x0012 /*WM_QUIT*/, 0, 0)
	<-p.done
	p.active = false
}

// Active perde açık mı.
func (p *Privacy) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.active
}

func (p *Privacy) loop(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(p.done)
	tid, _, _ := pGetCurrentThreadId.Call()
	p.tid = tid
	inst, _, _ := pGetModuleHandleW.Call(0)
	privClassOnce.Do(func() {
		privClassName, _ = windows.UTF16PtrFromString("ProgNEXTGizlilik")
		wc := wndClassEx{WndProc: privProc, Instance: inst, ClassName: privClassName}
		wc.Size = uint32(unsafe.Sizeof(wc))
		wc.Background, _, _ = pGetStockObject.Call(4)
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		face, _ := windows.UTF16PtrFromString("Segoe UI")
		fontH := int32(-36)
		privFont, _, _ = pCreateFontW.Call(uintptr(fontH), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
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
	var hwnds []uintptr
	for _, m := range Monitors() {
		h, _, _ := pCreateWindowExW.Call(wsExTopmost|wsExToolWindow|wsExLayered|wsExTransparent|wsExNoActivate,
			uintptr(unsafe.Pointer(privClassName)), 0, wsPopup,
			uintptr(m.X), uintptr(m.Y), uintptr(m.W), uintptr(m.H), 0, 0, inst, 0)
		if h == 0 {
			continue
		}
		pSetLayeredWindowAttrs.Call(h, 0, 255, 2 /*LWA_ALPHA*/)
		if r, _, _ := pSetWindowDisplayAffinity.Call(h, wdaExclude); r == 0 {
			// yakalamadan hariç tutulamıyor: perdeyi açma
			pDestroyWindow.Call(h)
			for _, x := range hwnds {
				pDestroyWindow.Call(x)
			}
			ready <- errors.New("perde ekran yakalamadan hariç tutulamadı (Windows 10 2004 veya üstü gerekir)")
			return
		}
		pShowWindow.Call(h, 4) // SW_SHOWNOACTIVATE
		hwnds = append(hwnds, h)
	}
	if len(hwnds) == 0 {
		ready <- errors.New("perde penceresi oluşturulamadı")
		return
	}
	ready <- nil
	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || int32(r) == -1 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	for _, h := range hwnds {
		pDestroyWindow.Call(h)
	}
}
