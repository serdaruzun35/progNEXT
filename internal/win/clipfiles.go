//go:build windows

package win

import (
	"encoding/binary"
	"errors"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Gezgin'de Ctrl+C ile kopyalanan dosyalar panoda CF_HDROP biçiminde durur.

const cfHDrop = 15

var (
	shell32                   = windows.NewLazySystemDLL("shell32.dll")
	pDragQueryFileW           = shell32.NewProc("DragQueryFileW")
	pRegisterClipboardFormatW = user32.NewProc("RegisterClipboardFormatW")
)

// ClipboardHasFiles panoda kopyalanmış dosya/klasör var mı.
func ClipboardHasFiles() bool {
	r, _, _ := pIsClipboardFormatAvailable.Call(cfHDrop)
	return r != 0
}

// ClipboardFiles panodaki dosya ve klasörlerin tam yollarını döndürür (yoksa boş).
func ClipboardFiles() ([]string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !ClipboardHasFiles() {
		return nil, nil
	}
	if err := openClipboard(); err != nil {
		return nil, err
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(cfHDrop)
	if h == 0 {
		return nil, nil
	}
	n, _, _ := pDragQueryFileW.Call(h, 0xFFFFFFFF, 0, 0)
	out := make([]string, 0, n)
	for i := uintptr(0); i < n; i++ {
		l, _, _ := pDragQueryFileW.Call(h, i, 0, 0)
		buf := make([]uint16, l+1)
		pDragQueryFileW.Call(h, i, uintptr(unsafe.Pointer(&buf[0])), l+1)
		out = append(out, windows.UTF16ToString(buf))
	}
	return out, nil
}

// SetClipboardFiles panoya dosya listesi koyar (Gezgin'de Ctrl+V ile yapıştırılabilir).
// "Preferred DropEffect" = kopyala olarak işaretlenir (taşıma değil).
func SetClipboardFiles(paths []string) error {
	if len(paths) == 0 {
		return errors.New("dosya yok")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// DROPFILES { DWORD pFiles; POINT pt; BOOL fNC; BOOL fWide; } + UTF-16 yollar, çift NUL sonlu
	var list []uint16
	for _, p := range paths {
		u, err := windows.UTF16FromString(p) // NUL dahil
		if err != nil {
			return err
		}
		list = append(list, u...)
	}
	list = append(list, 0)
	const hdr = 20
	data := make([]byte, hdr+len(list)*2)
	binary.LittleEndian.PutUint32(data[0:], hdr)
	binary.LittleEndian.PutUint32(data[16:], 1) // fWide
	for i, c := range list {
		binary.LittleEndian.PutUint16(data[hdr+i*2:], c)
	}

	if err := openClipboard(); err != nil {
		return err
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	if err := setClipData(cfHDrop, data); err != nil {
		return err
	}
	name, _ := windows.UTF16PtrFromString("Preferred DropEffect")
	if f, _, _ := pRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(name))); f != 0 {
		eff := make([]byte, 4)
		binary.LittleEndian.PutUint32(eff, 1) // DROPEFFECT_COPY
		setClipData(f, eff)
	}
	return nil
}

func setClipData(format uintptr, data []byte) error {
	h, _, _ := pGlobalAlloc.Call(0x0002 /*GMEM_MOVEABLE*/, uintptr(len(data)))
	if h == 0 {
		return errors.New("GlobalAlloc başarısız")
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return errors.New("GlobalLock başarısız")
	}
	copy(unsafe.Slice((*byte)(uptr(p)), len(data)), data)
	pGlobalUnlock.Call(h)
	if r, _, _ := pSetClipboardData.Call(format, h); r == 0 {
		pGlobalFree.Call(h)
		return errors.New("SetClipboardData başarısız")
	}
	return nil
}

// MakeSharedDir, yalnızca SYSTEM, Yöneticiler ve oturum açmış (etkileşimli) kullanıcının
// okuyabileceği bir klasör oluşturur. Servis (SYSTEM) panoya koyduğu dosyaları burada tutar;
// kullanıcının Gezgin'i yapıştırırken bunları okuyabilmelidir.
func MakeSharedDir(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;IU)")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.CreateDirectory(p, &sa)
}

// MakePrivateDir yalnızca SYSTEM ve Yöneticilerin erişebildiği bir klasör oluşturur.
func MakePrivateDir(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.CreateDirectory(p, &sa)
}
