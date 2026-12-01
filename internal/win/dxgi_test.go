package win

import (
	"testing"
	"time"
)

// DXGI yakalama: birincil monitörü yakalar, GDI ile aynı boyutta ve boş olmayan görüntü
// vermeli; hız karşılaştırması günlüğe yazılır. Etkileşimli masaüstü yoksa (CI) atlanır.
func TestDXGICapture(t *testing.T) {
	var mon Monitor
	for _, m := range Monitors() {
		if m.Primary {
			mon = m
		}
	}
	if mon.W == 0 {
		t.Skip("monitör yok")
	}
	d, err := NewDXGICapturer(mon.X, mon.Y, mon.W, mon.H)
	if err != nil {
		t.Skipf("DXGI kullanılamıyor: %v", err)
	}
	defer d.Close()
	pix, err := d.Capture()
	if err != nil {
		t.Fatal(err)
	}
	if len(pix) != mon.W*mon.H*4 {
		t.Fatalf("boyut %d, beklenen %d", len(pix), mon.W*mon.H*4)
	}
	nonzero := 0
	for i := 0; i < len(pix); i += 4 * 97 {
		if pix[i]|pix[i+1]|pix[i+2] != 0 {
			nonzero++
		}
	}
	if nonzero == 0 {
		t.Fatal("DXGI görüntüsü tamamen siyah")
	}
	// Gerçek DXGI kopyası: tamponu sıfırla, ekranda bir değişiklik (saat, imleç…) gelene kadar bekle,
	// sonra GDI görüntüsüyle karşılaştır.
	clear(d.buf)
	got := false
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end) && !got; time.Sleep(30 * time.Millisecond) {
		p, err := d.Capture()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(p); i += 4 * 131 {
			if p[i]|p[i+1]|p[i+2] != 0 {
				got = true
				break
			}
		}
	}
	if !got {
		t.Log("ekran değişmedi; DXGI kopya yolu denenemedi")
	} else {
		g, _ := NewCapturer(mon.X, mon.Y, mon.W, mon.H)
		gp, _ := g.Capture()
		same, total := 0, 0
		for i := 0; i < len(gp); i += 4 * 61 {
			total++
			if gp[i] == d.buf[i] && gp[i+1] == d.buf[i+1] && gp[i+2] == d.buf[i+2] {
				same++
			}
		}
		g.Close()
		t.Logf("DXGI ile GDI piksel uyumu: %%%d", same*100/total)
		if same*100/total < 80 {
			t.Fatalf("DXGI görüntüsü GDI'dan çok farklı (%%%d)", same*100/total)
		}
	}
	// Hız: 60 yakalama
	start := time.Now()
	for i := 0; i < 60; i++ {
		if _, err := d.Capture(); err != nil {
			t.Fatal(err)
		}
	}
	dx := time.Since(start) / 60
	g, err := NewCapturer(mon.X, mon.Y, mon.W, mon.H)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	start = time.Now()
	for i := 0; i < 60; i++ {
		g.Capture()
	}
	gd := time.Since(start) / 60
	t.Logf("%dx%d: DXGI %v/kare, GDI %v/kare", mon.W, mon.H, dx, gd)
}
