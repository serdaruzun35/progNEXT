//go:build windows

package win

import (
	"errors"
	"unsafe"
)

// Capturer GDI BitBlt ile bir ekran bölgesini BGRA tampona yakalar.
// Aynı iş parçacığından kullanılmalıdır (masaüstü bağlamı iş parçacığına özgü).
type Capturer struct {
	X, Y, W, H int
	memDC      uintptr
	bmp        uintptr
	old        uintptr
	bits       unsafe.Pointer
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

func NewCapturer(x, y, w, h int) (*Capturer, error) {
	c := &Capturer{X: x, Y: y, W: w, H: h}
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("GetDC başarısız")
	}
	defer pReleaseDC.Call(0, screen)
	c.memDC, _, _ = pCreateCompatibleDC.Call(screen)
	if c.memDC == 0 {
		return nil, errors.New("CreateCompatibleDC başarısız")
	}
	bi := bitmapInfoHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	c.bmp, _, _ = pCreateDIBSection.Call(screen, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if c.bmp == 0 {
		pDeleteDC.Call(c.memDC)
		return nil, errors.New("CreateDIBSection başarısız")
	}
	c.bits = bits
	c.old, _, _ = pSelectObject.Call(c.memDC, c.bmp)
	return c, nil
}

// Capture ekranı yakalar; dönen dilim bir sonraki çağrıya kadar geçerlidir (BGRA, satır = W*4).
func (c *Capturer) Capture() ([]byte, error) {
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("GetDC başarısız")
	}
	const SRCCOPY = 0x00CC0020
	const CAPTUREBLT = 0x40000000
	r, _, _ := pBitBlt.Call(c.memDC, 0, 0, uintptr(c.W), uintptr(c.H), screen, uintptr(c.X), uintptr(c.Y), SRCCOPY|CAPTUREBLT)
	pReleaseDC.Call(0, screen)
	if r == 0 {
		return nil, errors.New("BitBlt başarısız")
	}
	return unsafe.Slice((*byte)(c.bits), c.W*c.H*4), nil
}

func (c *Capturer) Close() {
	if c.memDC != 0 {
		pSelectObject.Call(c.memDC, c.old)
		pDeleteObject.Call(c.bmp)
		pDeleteDC.Call(c.memDC)
		c.memDC = 0
	}
}
