package rec

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRecordAVI(t *testing.T) {
	p := filepath.Join(t.TempDir(), "kayit.avi")
	r := Start(p)
	w, h := 320, 200
	pix := make([]byte, w*h*4)
	for i := range pix {
		pix[i] = byte(i)
	}
	r.SetBGRA(pix, w, h)
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	time.Sleep(450 * time.Millisecond)
	r.DrawJPEG(w, h, 64, 64, b.Bytes())
	time.Sleep(450 * time.Millisecond)
	out, err := r.Stop()
	if err != nil || out != p {
		t.Fatal(out, err)
	}
	d, _ := os.ReadFile(p)
	if string(d[0:4]) != "RIFF" || string(d[8:12]) != "AVI " || int(binary.LittleEndian.Uint32(d[4:]))+8 != len(d) {
		t.Fatal("RIFF başlığı hatalı")
	}
	frames := binary.LittleEndian.Uint32(d[12+12+8+16:])
	if frames < 3 || frames > 6 {
		t.Fatalf("kare sayısı %d", frames)
	}
	if !bytes.Contains(d, []byte("idx1")) || !bytes.Contains(d, []byte("MJPG")) {
		t.Fatal("dizin / kodlayıcı yok")
	}
	// İlk karenin geçerli JPEG olduğunu doğrula
	i := bytes.Index(d, []byte("00dc"))
	n := binary.LittleEndian.Uint32(d[i+4:])
	if _, err := jpeg.Decode(bytes.NewReader(d[i+8 : i+8+int(n)])); err != nil {
		t.Fatal("kare çözülemedi:", err)
	}
	t.Logf("%d kare, %d bayt", frames, len(d))
	if out := os.Getenv("PROGNEXT_AVI_OUT"); out != "" { // elle oynatma denemesi için kopya
		os.WriteFile(out, d, 0644)
	}
}
