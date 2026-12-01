package win

import (
	"sync"
	"unsafe"
)

var (
	procGetWindowLongPtrW  = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW  = user32.NewProc("SetWindowLongPtrW")
	procGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	procSetWindowPlacement = user32.NewProc("SetWindowPlacement")
	procMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW    = user32.NewProc("GetMonitorInfoW")
	procSetWindowPosFS     = user32.NewProc("SetWindowPos")
)

const (
	gwlStyle           = ^uintptr(15) // -16
	wsOverlappedWindow = 0x00CF0000
	swpNoZOrder        = 0x0004
	swpFrameChanged    = 0x0020
	swpNoOwnerZOrder   = 0x0200
	monitorNearest     = 2
)

type windowPlacement struct {
	Length, Flags, ShowCmd uint32
	MinPos, MaxPos         [2]int32
	Normal                 [4]int32
}

type monitorInfo struct {
	Size    uint32
	Monitor [4]int32
	Work    [4]int32
	Flags   uint32
}

var fsState sync.Map // hwnd -> windowPlacement (tam ekrandaysa)

// ToggleFullscreen pencereyi çerçevesiz tam ekran yapar veya eski hâline döndürür.
// Yeni durumu (true = tam ekran) döner.
func ToggleFullscreen(hwnd uintptr) bool {
	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlStyle)
	if v, ok := fsState.LoadAndDelete(hwnd); ok {
		wp := v.(windowPlacement)
		procSetWindowLongPtrW.Call(hwnd, gwlStyle, style|wsOverlappedWindow)
		procSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
		procSetWindowPosFS.Call(hwnd, 0, 0, 0, 0, 0, 0x0001|0x0002|swpNoZOrder|swpNoOwnerZOrder|swpFrameChanged)
		return false
	}
	wp := windowPlacement{Length: uint32(unsafe.Sizeof(windowPlacement{}))}
	procGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp)))
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	hm, _, _ := procMonitorFromWindow.Call(hwnd, monitorNearest)
	procGetMonitorInfoW.Call(hm, uintptr(unsafe.Pointer(&mi)))
	fsState.Store(hwnd, wp)
	procSetWindowLongPtrW.Call(hwnd, gwlStyle, style&^wsOverlappedWindow)
	m := mi.Monitor
	procSetWindowPosFS.Call(hwnd, 0, uintptr(m[0]), uintptr(m[1]), uintptr(m[2]-m[0]), uintptr(m[3]-m[1]), swpNoOwnerZOrder|swpFrameChanged)
	return true
}
