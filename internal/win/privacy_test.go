//go:build windows

package win

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
	"testing"
	"time"
)

// Perde açıkken ekran yakalaması siyah olmamalı (perde yakalamadan hariç).
// Ekranı birkaç saniye siyaha boyar: yalnızca PROGNEXT_GIZLILIK_TEST=1 iken çalışır.
func TestPrivacyExcludedFromCapture(t *testing.T) {
	if os.Getenv("PROGNEXT_GIZLILIK_TEST") != "1" {
		t.Skip("PROGNEXT_GIZLILIK_TEST=1 değil (ekranı kısa süre karartır)")
	}
	SetDPIAware()
	m := Monitors()[0]
	c, err := NewCapturer(m.X, m.Y, m.W, m.H)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	bright := func() (float64, int) {
		pix, err := c.Capture()
		if err != nil {
			t.Fatal(err)
		}
		var sum, nonBlack int
		for i := 0; i < len(pix); i += 4 * 97 {
			v := int(pix[i]) + int(pix[i+1]) + int(pix[i+2])
			sum += v
			if v > 30 {
				nonBlack++
			}
		}
		return float64(sum) / float64(len(pix)/(4*97)), nonBlack
	}
	before, _ := bright()
	var p Privacy
	if err := p.Show(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)
	cls, _ := windows.UTF16PtrFromString("ProgNEXTGizlilik")
	h, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(cls)), 0)
	vis, _, _ := user32.NewProc("IsWindowVisible").Call(h)
	if h == 0 || vis == 0 {
		p.Hide()
		t.Fatal("perde penceresi ekranda görünmüyor")
	}
	during, nb := bright()
	p.Hide()
	t.Logf("parlaklık: önce %.1f, perde açıkken yakalanan %.1f (siyah olmayan nokta %d)", before, during, nb)
	if before > 20 && during < before*0.5 {
		t.Fatal("perde yakalamaya girdi: bağlanan kişi siyah ekran görürdü")
	}
}
