//go:build windows

package win

// DirectX ekran yakalama: DXGI Desktop Duplication (Windows 8+). GDI BitBlt'e göre çok daha
// az işlemci kullanır ve yüksek çözünürlükte hızlıdır. Ekran değişmediyse yeni kare istemez,
// son görüntüyü tekrar verir. Güvenli masaüstü (UAC / oturum açma) veya döndürülmüş ekran gibi
// desteklenmeyen durumlarda hata döner; çağıran GDI yakalamaya geçer.
// Saf Go: D3D11 / DXGI COM arayüzleri sanal tablo üzerinden çağrılır (bkz. audio.go comObj).

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	moddxgi                = windows.NewLazySystemDLL("dxgi.dll")
	modd3d11               = windows.NewLazySystemDLL("d3d11.dll")
	procCreateDXGIFactory1 = moddxgi.NewProc("CreateDXGIFactory1")
	procD3D11CreateDevice  = modd3d11.NewProc("D3D11CreateDevice")
)

var (
	iidIDXGIFactory1  = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidIDXGIOutput1   = windows.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidID3D11Texture2 = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

const (
	dxgiErrorNotFound      = 0x887A0002
	dxgiErrorWaitTimeout   = 0x887A0027
	dxgiErrorAccessLost    = 0x887A0026
	dxgiFormatB8G8R8A8     = 87
	d3d11UsageStaging      = 3
	d3d11CPUAccessRead     = 0x20000
	d3d11MapRead           = 1
	dxgiModeRotationIdent  = 1
	dxgiModeRotationUnspec = 0
)

// ErrDXGIAccessLost masaüstü değişti (UAC, kilit, çözünürlük); yakalayıcı yeniden kurulmalı.
var ErrDXGIAccessLost = errors.New("DXGI erişimi kayboldu")

type dxgiOutputDesc struct {
	DeviceName [32]uint16
	Left, Top  int32
	Right      int32
	Bottom     int32
	Attached   int32
	Rotation   uint32
	Monitor    uintptr
}

type dxgiOutduplDesc struct {
	Width, Height    uint32
	RefreshNum       uint32
	RefreshDen       uint32
	Format           uint32
	ScanlineOrdering uint32
	Scaling          uint32
	Rotation         uint32
	InSystemMemory   int32
}

type d3d11Texture2DDesc struct {
	Width, Height  uint32
	MipLevels      uint32
	ArraySize      uint32
	Format         uint32
	SampleCount    uint32
	SampleQuality  uint32
	Usage          uint32
	BindFlags      uint32
	CPUAccessFlags uint32
	MiscFlags      uint32
}

type d3d11Mapped struct {
	Data       unsafe.Pointer
	RowPitch   uint32
	DepthPitch uint32
}

// DXGICapturer bir monitörü Desktop Duplication ile yakalar. Aynı iş parçacığından kullanılmalıdır.
type DXGICapturer struct {
	X, Y, W, H int
	device     *comObj
	context    *comObj
	dup        *comObj
	staging    *comObj
	buf        []byte
	haveFrame  bool
}

// NewDXGICapturer (x, y, w, h) masaüstü dikdörtgenine denk gelen çıkış için yakalayıcı açar.
func NewDXGICapturer(x, y, w, h int) (c *DXGICapturer, err error) {
	if procCreateDXGIFactory1.Find() != nil || procD3D11CreateDevice.Find() != nil {
		return nil, errors.New("DirectX 11 yok")
	}
	var factory *comObj
	if err := hr(callProc(procCreateDXGIFactory1, uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory))), "CreateDXGIFactory1"); err != nil {
		return nil, err
	}
	defer factory.release()

	// Monitörü veren bağdaştırıcı ve çıkışı bul
	var adapter, output *comObj
	for ai := uintptr(0); adapter == nil; ai++ {
		var a *comObj
		if r := factory.call(12, ai, uintptr(unsafe.Pointer(&a))); uint32(r) == dxgiErrorNotFound {
			break
		} else if int32(r) < 0 {
			return nil, hr(r, "EnumAdapters1")
		}
		for oi := uintptr(0); ; oi++ {
			var o *comObj
			if r := a.call(7, oi, uintptr(unsafe.Pointer(&o))); int32(r) < 0 {
				break
			}
			var d dxgiOutputDesc
			o.call(7, uintptr(unsafe.Pointer(&d)))
			if d.Attached != 0 && int(d.Left) == x && int(d.Top) == y && int(d.Right-d.Left) == w && int(d.Bottom-d.Top) == h {
				adapter, output = a, o
				break
			}
			o.release()
		}
		if adapter == nil {
			a.release()
		}
	}
	if output == nil {
		return nil, errors.New("monitör DXGI çıkışlarında bulunamadı")
	}
	defer adapter.release()
	defer output.release()

	c = &DXGICapturer{X: x, Y: y, W: w, H: h}
	self := c // "return nil, err" c'yi nil yapar; kaynakları self üzerinden bırak
	defer func() {
		if err != nil {
			self.Close()
			c = nil
		}
	}()
	// D3D11 aygıtı (bağdaştırıcı verildiğinde sürücü türü UNKNOWN olmalı)
	var level uint32
	if err := hr(callProc(procD3D11CreateDevice, uintptr(unsafe.Pointer(adapter)), 0, 0, 0, 0, 0, 7, /*SDK*/
		uintptr(unsafe.Pointer(&c.device)), uintptr(unsafe.Pointer(&level)), uintptr(unsafe.Pointer(&c.context))), "D3D11CreateDevice"); err != nil {
		return nil, err
	}
	var out1 *comObj
	if err := hr(output.call(0, uintptr(unsafe.Pointer(&iidIDXGIOutput1)), uintptr(unsafe.Pointer(&out1))), "IDXGIOutput1"); err != nil {
		return nil, err
	}
	defer out1.release()
	if err := hr(out1.call(22, uintptr(unsafe.Pointer(c.device)), uintptr(unsafe.Pointer(&c.dup))), "DuplicateOutput"); err != nil {
		return nil, err
	}
	var dd dxgiOutduplDesc
	c.dup.call(7, uintptr(unsafe.Pointer(&dd)))
	if dd.Rotation != dxgiModeRotationIdent && dd.Rotation != dxgiModeRotationUnspec {
		return nil, errors.New("döndürülmüş ekran DXGI ile desteklenmiyor")
	}
	if dd.Format != dxgiFormatB8G8R8A8 {
		return nil, fmt.Errorf("DXGI biçimi desteklenmiyor (%d; HDR açık olabilir)", dd.Format)
	}
	if int(dd.Width) != w || int(dd.Height) != h {
		return nil, fmt.Errorf("DXGI boyutu farklı (%dx%d)", dd.Width, dd.Height)
	}
	td := d3d11Texture2DDesc{Width: dd.Width, Height: dd.Height, MipLevels: 1, ArraySize: 1, Format: dxgiFormatB8G8R8A8,
		SampleCount: 1, Usage: d3d11UsageStaging, CPUAccessFlags: d3d11CPUAccessRead}
	if err := hr(c.device.call(5, uintptr(unsafe.Pointer(&td)), 0, uintptr(unsafe.Pointer(&c.staging))), "CreateTexture2D"); err != nil {
		return nil, err
	}
	c.buf = make([]byte, w*h*4)
	return c, nil
}

func callProc(p *windows.LazyProc, args ...uintptr) uintptr {
	r, _, _ := p.Call(args...)
	return r
}

// Capture güncel ekran görüntüsünü verir (BGRA, satır = W*4). Ekran değişmediyse son
// görüntüyü döner. Masaüstü değişince ErrDXGIAccessLost döner.
func (c *DXGICapturer) Capture() ([]byte, error) {
	var info [64]byte
	var res *comObj
	timeout := uintptr(0)
	if !c.haveFrame {
		timeout = 500 // ilk kare: masaüstü görüntüsü gelene kadar bekle
	}
	r := c.dup.call(8, timeout, uintptr(unsafe.Pointer(&info[0])), uintptr(unsafe.Pointer(&res)))
	switch {
	case uint32(r) == dxgiErrorWaitTimeout:
		if !c.haveFrame {
			return c.seed()
		}
		return c.buf, nil
	case uint32(r) == dxgiErrorAccessLost:
		return nil, ErrDXGIAccessLost
	case int32(r) < 0:
		return nil, hr(r, "AcquireNextFrame")
	}
	defer c.dup.call(14) // ReleaseFrame
	defer res.release()
	lastPresent := *(*int64)(unsafe.Pointer(&info[0]))
	if lastPresent == 0 {
		if c.haveFrame {
			return c.buf, nil // yalnızca fare hareket etti, görüntü aynı
		}
		// İlk karede henüz masaüstü görüntüsü yok (ekran durgunsa hiç gelmeyebilir): bir kez GDI ile al
		return c.seed()
	}
	var tex *comObj
	if err := hr(res.call(0, uintptr(unsafe.Pointer(&iidID3D11Texture2)), uintptr(unsafe.Pointer(&tex))), "ID3D11Texture2D"); err != nil {
		return nil, err
	}
	defer tex.release()
	c.context.call(47, uintptr(unsafe.Pointer(c.staging)), uintptr(unsafe.Pointer(tex))) // CopyResource
	var m d3d11Mapped
	if err := hr(c.context.call(14, uintptr(unsafe.Pointer(c.staging)), 0, d3d11MapRead, 0, uintptr(unsafe.Pointer(&m))), "Map"); err != nil {
		return nil, err
	}
	row := c.W * 4
	src := unsafe.Slice((*byte)(m.Data), int(m.RowPitch)*(c.H-1)+row)
	for y := 0; y < c.H; y++ {
		copy(c.buf[y*row:(y+1)*row], src[y*int(m.RowPitch):y*int(m.RowPitch)+row])
	}
	c.context.call(15, uintptr(unsafe.Pointer(c.staging)), 0) // Unmap
	c.haveFrame = true
	return c.buf, nil
}

// Close kaynakları bırakır.
func (c *DXGICapturer) Close() {
	for _, o := range []**comObj{&c.staging, &c.dup, &c.context, &c.device} {
		if *o != nil {
			(*o).release()
			*o = nil
		}
	}
}

// seed ilk görüntüyü GDI ile alır; sonraki değişiklikler DXGI karelerinden gelir.
func (c *DXGICapturer) seed() ([]byte, error) {
	g, err := NewCapturer(c.X, c.Y, c.W, c.H)
	if err != nil {
		return nil, err
	}
	defer g.Close()
	pix, err := g.Capture()
	if err != nil {
		return nil, err
	}
	copy(c.buf, pix)
	c.haveFrame = true
	return c.buf, nil
}
