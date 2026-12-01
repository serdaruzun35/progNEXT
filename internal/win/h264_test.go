package win

import (
	"os"
	"runtime"
	"testing"
	"time"
)

// H.264 kodlayıcı: ekran görüntüsünü kodlar; ilk kare IDR olmalı, sonraki küçük değişiklikler
// küçük olmalı. Boyutlar ve süreler günlüğe yazılır. PROGNEXT_H264_DUMP=dosya ile akış yazılır.
func TestH264Encoder(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var mon Monitor
	for _, m := range Monitors() {
		if m.Primary {
			mon = m
		}
	}
	if mon.W == 0 {
		t.Skip("monitör yok")
	}
	e, err := NewH264Encoder(mon.W, mon.H, 30, 4_000_000)
	if err != nil {
		t.Skipf("H.264 kodlayıcı yok: %v", err)
	}
	defer e.Close()
	g, err := NewCapturer(mon.X, mon.Y, mon.W, mon.H)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	pix, _ := g.Capture()
	var stream []byte
	start := time.Now()
	out, key, err := e.EncodeBGRA(pix, mon.W, true)
	if err != nil {
		t.Fatal(err)
	}
	first := time.Since(start)
	if len(out) == 0 || !key {
		t.Fatalf("ilk kare boş veya IDR değil (len %d, key %v)", len(out), key)
	}
	stream = append(stream, out...)
	var framed []byte // PROGNEXT_H264_FRAMES: [uzunluk u32][anahtar u8][veri]… (tarayıcı çözme sınaması için)
	addFrame := func(b []byte, k bool) {
		n := len(b)
		kb := byte(0)
		if k {
			kb = 1
		}
		framed = append(framed, byte(n), byte(n>>8), byte(n>>16), byte(n>>24), kb)
		framed = append(framed, b...)
	}
	addFrame(out, true)
	total, frames := 0, 0
	start = time.Now()
	for i := 0; i < 30; i++ {
		// küçük bir değişiklik: sol üstte bir kare çiz
		for y := 0; y < 32; y++ {
			for x := 0; x < 32; x++ {
				o := (y*mon.W + x + i*8) * 4
				pix[o], pix[o+1], pix[o+2] = 255, byte(i*8), 0
			}
		}
		out, _, err := e.EncodeBGRA(pix, mon.W, false)
		if err != nil {
			t.Fatal(err)
		}
		total += len(out)
		frames++
		stream = append(stream, out...)
		addFrame(out, false)
	}
	per := time.Since(start) / time.Duration(frames)
	t.Logf("%dx%d: ilk (IDR) kare %d bayt %v; sonraki %d kare ortalama %d bayt, %v/kare",
		e.W, e.H, len(stream)-total, first, frames, total/frames, per)
	if f := os.Getenv("PROGNEXT_H264_DUMP"); f != "" {
		os.WriteFile(f, stream, 0o644)
	}
	if f := os.Getenv("PROGNEXT_H264_FRAMES"); f != "" {
		os.WriteFile(f, framed, 0o644)
	}
}
