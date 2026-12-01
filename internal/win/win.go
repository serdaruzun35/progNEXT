//go:build windows

// Package win, ekran yakalama, giriş, pano ve oturum işlemleri için Win32 çağrıları.
package win

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	wtsapi32 = windows.NewLazySystemDLL("wtsapi32.dll")
	userenv  = windows.NewLazySystemDLL("userenv.dll")
	sas      = windows.NewLazySystemDLL("sas.dll")

	pGetDC                         = user32.NewProc("GetDC")
	pReleaseDC                     = user32.NewProc("ReleaseDC")
	pEnumDisplayMonitors           = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	pGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	pSendInput                     = user32.NewProc("SendInput")
	pGetCursorInfo                 = user32.NewProc("GetCursorInfo")
	pOpenInputDesktop              = user32.NewProc("OpenInputDesktop")
	pSetThreadDesktop              = user32.NewProc("SetThreadDesktop")
	pCloseDesktop                  = user32.NewProc("CloseDesktop")
	pGetUserObjectInformationW     = user32.NewProc("GetUserObjectInformationW")
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	pOpenClipboard                 = user32.NewProc("OpenClipboard")
	pCloseClipboard                = user32.NewProc("CloseClipboard")
	pEmptyClipboard                = user32.NewProc("EmptyClipboard")
	pGetClipboardData              = user32.NewProc("GetClipboardData")
	pSetClipboardData              = user32.NewProc("SetClipboardData")
	pGetClipboardSequenceNumber    = user32.NewProc("GetClipboardSequenceNumber")
	pIsClipboardFormatAvailable    = user32.NewProc("IsClipboardFormatAvailable")
	pMapVirtualKeyW                = user32.NewProc("MapVirtualKeyW")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pBitBlt             = gdi32.NewProc("BitBlt")

	pGlobalAlloc                  = kernel32.NewProc("GlobalAlloc")
	pGlobalLock                   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock                 = kernel32.NewProc("GlobalUnlock")
	pGlobalFree                   = kernel32.NewProc("GlobalFree")
	pWTSGetActiveConsoleSessionId = kernel32.NewProc("WTSGetActiveConsoleSessionId")
	pProcessIdToSessionId         = kernel32.NewProc("ProcessIdToSessionId")

	pCreateEnvironmentBlock  = userenv.NewProc("CreateEnvironmentBlock")
	pDestroyEnvironmentBlock = userenv.NewProc("DestroyEnvironmentBlock")
	pSendSAS                 = sas.NewProc("SendSAS")
	_                        = wtsapi32
)

// DPI farkındalığı: gerçek piksel koordinatları için süreç başında çağrılmalı.
func SetDPIAware() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	if pSetProcessDpiAwarenessContext.Find() == nil {
		r, _, _ := pSetProcessDpiAwarenessContext.Call(uintptr(^uintptr(3)))
		if r != 0 {
			return
		}
	}
	pSetProcessDPIAware.Call()
}

type rect struct{ Left, Top, Right, Bottom int32 }

type monitorInfoEx struct {
	CbSize  uint32
	Monitor rect
	Work    rect
	Flags   uint32
	Device  [32]uint16
}

// Monitor bir ekranın sanal masaüstündeki konumu.
type Monitor struct {
	Name    string
	X, Y    int
	W, H    int
	Primary bool
}

// Monitors bağlı ekranları listeler (birincil ilk sırada).
func Monitors() []Monitor {
	var out []Monitor
	cb := syscall.NewCallback(func(hmon, hdc, lprc, lparam uintptr) uintptr {
		var mi monitorInfoEx
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		pGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi)))
		out = append(out, Monitor{
			Name:    windows.UTF16ToString(mi.Device[:]),
			X:       int(mi.Monitor.Left),
			Y:       int(mi.Monitor.Top),
			W:       int(mi.Monitor.Right - mi.Monitor.Left),
			H:       int(mi.Monitor.Bottom - mi.Monitor.Top),
			Primary: mi.Flags&1 != 0,
		})
		return 1
	})
	pEnumDisplayMonitors.Call(0, 0, cb, 0)
	// birincili başa al
	for i, m := range out {
		if m.Primary && i != 0 {
			out[0], out[i] = out[i], out[0]
			break
		}
	}
	if len(out) == 0 {
		w, _, _ := pGetSystemMetrics.Call(0)
		h, _, _ := pGetSystemMetrics.Call(1)
		out = append(out, Monitor{Name: "Ekran", W: int(w), H: int(h), Primary: true})
	}
	return out
}

// VirtualScreen sanal masaüstü sınırları.
func VirtualScreen() (x, y, w, h int) {
	a, _, _ := pGetSystemMetrics.Call(76) // SM_XVIRTUALSCREEN
	b, _, _ := pGetSystemMetrics.Call(77)
	c, _, _ := pGetSystemMetrics.Call(78)
	d, _, _ := pGetSystemMetrics.Call(79)
	return int(int32(a)), int(int32(b)), int(int32(c)), int(int32(d))
}

// ---- Masaüstü (Default / Winlogon) değişimi ----

// DesktopTracker çağıran iş parçacığını o anki giriş masaüstüne (Default, Winlogon…) bağlı tutar.
// İş parçacığı runtime.LockOSThread ile kilitlenmiş olmalı ve pencere sahibi olmamalı.
type DesktopTracker struct {
	cur  uintptr
	Name string
}

// Sync masaüstü değiştiyse iş parçacığını yenisine taşır; changed=true döner.
func (d *DesktopTracker) Sync() (changed bool) {
	const GENERIC_ALL = 0x10000000
	h, _, _ := pOpenInputDesktop.Call(0, 0, GENERIC_ALL)
	if h == 0 {
		return false
	}
	n := desktopName(h)
	if d.cur != 0 && n == d.Name {
		pCloseDesktop.Call(h)
		return false
	}
	r, _, _ := pSetThreadDesktop.Call(h)
	if r == 0 {
		pCloseDesktop.Call(h)
		return false
	}
	if d.cur != 0 {
		pCloseDesktop.Call(d.cur)
	}
	d.cur, d.Name = h, n
	return true
}

func desktopName(h uintptr) string {
	var buf [256]uint16
	var n uint32
	pGetUserObjectInformationW.Call(h, 2 /*UOI_NAME*/, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&n)))
	return windows.UTF16ToString(buf[:])
}

// InputDesktopName iş parçacığını değiştirmeden giriş masaüstünün adını verir.
func InputDesktopName() string {
	h, _, _ := pOpenInputDesktop.Call(0, 0, 0x0001 /*DESKTOP_READOBJECTS*/)
	if h == 0 {
		return ""
	}
	defer pCloseDesktop.Call(h)
	return desktopName(h)
}

// ---- İmleç ----

type cursorInfo struct {
	CbSize uint32
	Flags  uint32
	Cursor uintptr
	X, Y   int32
}

// CursorPos imlecin sanal masaüstü koordinatı; görünmüyorsa ok=false.
func CursorPos() (x, y int, ok bool) {
	var ci cursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	r, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	if r == 0 {
		return 0, 0, false
	}
	return int(ci.X), int(ci.Y), ci.Flags&1 != 0
}

// ---- Ctrl+Alt+Del ----

// SendSAS güvenli dikkat dizisini gönderir (SYSTEM olarak çalışmalı; ilke SoftwareSASGeneration gerekli).
func SendSAS() error {
	if err := pSendSAS.Find(); err != nil {
		return err
	}
	pSendSAS.Call(0)
	return nil
}

// ActiveConsoleSession etkin konsol oturum kimliği.
func ActiveConsoleSession() uint32 {
	r, _, _ := pWTSGetActiveConsoleSessionId.Call()
	return uint32(r)
}

// CurrentSession bu sürecin oturum kimliği.
func CurrentSession() uint32 {
	var s uint32
	pProcessIdToSessionId.Call(uintptr(windows.GetCurrentProcessId()), uintptr(unsafe.Pointer(&s)))
	return s
}

// uptr Win32'nin döndürdüğü adresi işaretçiye çevirir (go vet uyarısı olmadan).
func uptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

var pMessageBoxW = user32.NewProc("MessageBoxW")

// MessageBox basit bir Windows ileti kutusu gösterir. yesNo=true ise Evet=true döner.
func MessageBox(title, text string, yesNo bool, warn bool) bool {
	t, _ := windows.UTF16PtrFromString(title)
	m, _ := windows.UTF16PtrFromString(text)
	var flags uintptr = 0x40 // MB_ICONINFORMATION
	if warn {
		flags = 0x30 // MB_ICONWARNING
	}
	if yesNo {
		flags |= 0x4 // MB_YESNO
	}
	r, _, _ := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags|0x10000 /*MB_SETFOREGROUND*/)
	return r == 6 || (!yesNo && r == 1) // IDYES / IDOK
}

var (
	pSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")
	pLockWorkStation         = user32.NewProc("LockWorkStation")
)

// KeepAwake çağıran iş parçacığı için ekranın ve sistemin uykuya geçmesini engeller (on=false: bırakır).
// İş parçacığı runtime.LockOSThread ile kilitli olmalı.
func KeepAwake(on bool) {
	const esContinuous, esSystem, esDisplay = 0x80000000, 0x00000001, 0x00000002
	if on {
		pSetThreadExecutionState.Call(esContinuous | esSystem | esDisplay)
	} else {
		pSetThreadExecutionState.Call(esContinuous)
	}
}

// LockWorkStation oturumu kilitler (Win+L ile aynı).
func LockWorkStation() error {
	if r, _, err := pLockWorkStation.Call(); r == 0 {
		return err
	}
	return nil
}

var (
	pBlockInput                = user32.NewProc("BlockInput")
	advapi32                   = windows.NewLazySystemDLL("advapi32.dll")
	pInitiateSystemShutdownExW = advapi32.NewProc("InitiateSystemShutdownExW")
)

// BlockInput yerel klavye ve fareyi engeller/açar. Engelleyen iş parçacığının SendInput ile
// gönderdiği girdiler çalışmaya devam eder. Yönetici/SYSTEM gerektirir; Ctrl+Alt+Del engeli kaldırır.
func BlockInput(on bool) error {
	v := uintptr(0)
	if on {
		v = 1
	}
	if r, _, err := pBlockInput.Call(v); r == 0 {
		if e, ok := err.(windows.Errno); !ok || e == 0 || e == windows.ERROR_ACCESS_DENIED {
			return errors.New("yönetici yetkisi gerekiyor (gözetimsiz servis kuruluysa çalışır)")
		}
		return err
	}
	return nil
}

// Reboot bilgisayarı hemen yeniden başlatır (açık uygulamalar kapatılır).
func Reboot(message string) error {
	if err := enablePrivilege("SeShutdownPrivilege"); err != nil {
		return err
	}
	msg, _ := windows.UTF16PtrFromString(message)
	const reasonPlanned = 0x80000000 | 0x00040000 // SHTDN_REASON_FLAG_PLANNED | MAJOR_APPLICATION
	r, _, err := pInitiateSystemShutdownExW.Call(0, uintptr(unsafe.Pointer(msg)), 0, 1 /*force*/, 1 /*reboot*/, reasonPlanned)
	if r == 0 {
		return err
	}
	return nil
}

func enablePrivilege(name string) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		return err
	}
	defer tok.Close()
	var luid windows.LUID
	n, _ := windows.UTF16PtrFromString(name)
	if err := windows.LookupPrivilegeValue(nil, n, &luid); err != nil {
		return err
	}
	tp := windows.Tokenprivileges{PrivilegeCount: 1}
	tp.Privileges[0] = windows.LUIDAndAttributes{Luid: luid, Attributes: windows.SE_PRIVILEGE_ENABLED}
	return windows.AdjustTokenPrivileges(tok, false, &tp, 0, nil, nil)
}
