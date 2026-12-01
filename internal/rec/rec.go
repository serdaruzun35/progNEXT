// Package rec, uzak oturumları MJPEG kodlu AVI dosyasına kaydeder (Windows Media Player,
// Filmler ve TV, VLC ile açılır). Sabit kare hızında yazar; ekran değişmezse son kare tekrarlanır.
package rec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"sync"
	"time"
)

// FPS kayıt kare hızı.
const FPS = 5

// aviWriter en basit AVI 1.0 (RIFF) yazıcısı: tek video akışı, MJPG, idx1 dizini.
type aviWriter struct {
	f      *os.File
	w, h   int
	frames []indexEntry
	moviAt int64 // 'movi' LIST boyut alanının konumu
	maxLen int
}

type indexEntry struct {
	off, size uint32
}

func le32(v uint32) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint32(b, v); return b }
func le16(v uint16) []byte { b := make([]byte, 2); binary.LittleEndian.PutUint16(b, v); return b }

func newAVI(path string, w, h int) (*aviWriter, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	a := &aviWriter{f: f, w: w, h: h}
	var b bytes.Buffer
	b.WriteString("RIFF")
	b.Write(le32(0)) // sonra doldurulur
	b.WriteString("AVI ")
	// hdrl
	b.WriteString("LIST")
	b.Write(le32(4 + 8 + 56 + 8 + 4 + 8 + 56 + 8 + 40))
	b.WriteString("hdrl")
	b.WriteString("avih")
	b.Write(le32(56))
	b.Write(le32(1000000 / FPS)) // mikrosaniye/kare
	b.Write(le32(0))             // azami bayt/sn
	b.Write(le32(0))             // hizalama
	b.Write(le32(0x10))          // AVIF_HASINDEX
	b.Write(le32(0))             // toplam kare (sonra)
	b.Write(le32(0))             // başlangıç karesi
	b.Write(le32(1))             // akış sayısı
	b.Write(le32(0))             // önerilen tampon
	b.Write(le32(uint32(w)))
	b.Write(le32(uint32(h)))
	b.Write(make([]byte, 16))
	// strl
	b.WriteString("LIST")
	b.Write(le32(4 + 8 + 56 + 8 + 40))
	b.WriteString("strl")
	b.WriteString("strh")
	b.Write(le32(56))
	b.WriteString("vids")
	b.WriteString("MJPG")
	b.Write(le32(0))          // bayraklar
	b.Write(le16(0))          // öncelik
	b.Write(le16(0))          // dil
	b.Write(le32(0))          // başlangıç kareleri
	b.Write(le32(1))          // ölçek
	b.Write(le32(FPS))        // oran (kare/sn = oran/ölçek)
	b.Write(le32(0))          // başlangıç
	b.Write(le32(0))          // uzunluk (sonra)
	b.Write(le32(0))          // önerilen tampon
	b.Write(le32(0xFFFFFFFF)) // kalite
	b.Write(le32(0))          // örnek boyutu
	b.Write(le16(0))          // rcFrame
	b.Write(le16(0))
	b.Write(le16(uint16(w)))
	b.Write(le16(uint16(h)))
	b.WriteString("strf")
	b.Write(le32(40))
	b.Write(le32(40))
	b.Write(le32(uint32(w)))
	b.Write(le32(uint32(h)))
	b.Write(le16(1))
	b.Write(le16(24))
	b.WriteString("MJPG")
	b.Write(le32(uint32(w * h * 3)))
	b.Write(make([]byte, 16))
	// movi
	b.WriteString("LIST")
	a.moviAt = int64(b.Len())
	b.Write(le32(0))
	b.WriteString("movi")
	if _, err := f.Write(b.Bytes()); err != nil {
		f.Close()
		return nil, err
	}
	return a, nil
}

func (a *aviWriter) frame(jpg []byte) error {
	pos, _ := a.f.Seek(0, 1)
	off := uint32(pos - a.moviAt - 4) // 'movi' etiketinin başından
	pad := len(jpg) & 1
	var b bytes.Buffer
	b.WriteString("00dc")
	b.Write(le32(uint32(len(jpg))))
	b.Write(jpg)
	if pad == 1 {
		b.WriteByte(0)
	}
	if _, err := a.f.Write(b.Bytes()); err != nil {
		return err
	}
	a.frames = append(a.frames, indexEntry{off, uint32(len(jpg))})
	if len(jpg) > a.maxLen {
		a.maxLen = len(jpg)
	}
	return nil
}

func (a *aviWriter) close() error {
	end, _ := a.f.Seek(0, 1)
	moviSize := uint32(end - a.moviAt - 4)
	var b bytes.Buffer
	b.WriteString("idx1")
	b.Write(le32(uint32(16 * len(a.frames))))
	for _, e := range a.frames {
		b.WriteString("00dc")
		b.Write(le32(0x10)) // AVIIF_KEYFRAME
		b.Write(le32(e.off))
		b.Write(le32(e.size))
	}
	a.f.Write(b.Bytes())
	total, _ := a.f.Seek(0, 1)
	n := uint32(len(a.frames))
	patch := func(at int64, v uint32) { a.f.WriteAt(le32(v), at) }
	patch(4, uint32(total-8))
	patch(a.moviAt, moviSize)
	// avih: RIFF(12) + LIST hdrl(12) + 'avih'(8) → dwTotalFrames +16
	patch(12+12+8+16, n)
	patch(12+12+8+28, uint32(a.maxLen))
	// strh: avih(56) + LIST strl(12) + 'strh'(8) → dwLength +32
	strh := int64(12 + 12 + 8 + 56 + 12 + 8)
	patch(strh+32, n)
	patch(strh+36, uint32(a.maxLen))
	return a.f.Close()
}

// Recorder ekran görüntüsünü tutar ve sabit hızda AVI'ye yazar.
type Recorder struct {
	Path    string
	mu      sync.Mutex
	canvas  *image.RGBA
	dirty   bool
	lastJPG []byte
	avi     *aviWriter
	stop    chan struct{}
	done    chan struct{}
	err     error
	started time.Time
}

// Start kaydı başlatır. Boyut ilk kareden alınır.
func Start(path string) *Recorder {
	r := &Recorder{Path: path, stop: make(chan struct{}), done: make(chan struct{}), started: time.Now()}
	go r.loop()
	return r
}

func (r *Recorder) ensure(w, h int) {
	if r.canvas == nil || r.canvas.Rect.Dx() != w || r.canvas.Rect.Dy() != h {
		r.canvas = image.NewRGBA(image.Rect(0, 0, w, h))
	}
}

// SetBGRA tam ekran görüntüsünü (BGRA, satır = w*4) kaydeder.
func (r *Recorder) SetBGRA(pix []byte, w, h int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensure(w, h)
	d := r.canvas.Pix
	for i := 0; i+3 < len(pix) && i+3 < len(d); i += 4 {
		d[i], d[i+1], d[i+2], d[i+3] = pix[i+2], pix[i+1], pix[i], 255
	}
	r.dirty = true
}

// DrawJPEG ekranın bir bölgesini (karo) günceller.
func (r *Recorder) DrawJPEG(sw, sh, x, y int, jpg []byte) {
	img, err := jpeg.Decode(bytes.NewReader(jpg))
	if err != nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensure(sw, sh)
	draw.Draw(r.canvas, img.Bounds().Add(image.Pt(x, y)), img, img.Bounds().Min, draw.Src)
	r.dirty = true
}

func (r *Recorder) tick() error {
	r.mu.Lock()
	if r.canvas == nil {
		r.mu.Unlock()
		return nil
	}
	w, h := r.canvas.Rect.Dx(), r.canvas.Rect.Dy()
	if r.avi != nil && (r.avi.w != w || r.avi.h != h) {
		// çözünürlük değişti: AVI tek boyut taşır, kareyi eski boyuta sığdırmadan atla
		r.mu.Unlock()
		return nil
	}
	if r.dirty || r.lastJPG == nil {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, r.canvas, &jpeg.Options{Quality: 70}); err != nil {
			r.mu.Unlock()
			return err
		}
		r.lastJPG, r.dirty = b.Bytes(), false
	}
	jpg := r.lastJPG
	r.mu.Unlock()
	if r.avi == nil {
		a, err := newAVI(r.Path, w, h)
		if err != nil {
			return err
		}
		r.avi = a
	}
	return r.avi.frame(jpg)
}

func (r *Recorder) loop() {
	defer close(r.done)
	t := time.NewTicker(time.Second / FPS)
	defer t.Stop()
	for {
		select {
		case <-r.stop:
			if r.avi != nil {
				if err := r.avi.close(); err != nil && r.err == nil {
					r.err = err
				}
			}
			return
		case <-t.C:
			if err := r.tick(); err != nil && r.err == nil {
				r.err = err
			}
		}
	}
}

// Stop kaydı bitirir; dosya yolunu (hiç kare yoksa "") ve hatayı döndürür.
func (r *Recorder) Stop() (string, error) {
	select {
	case <-r.stop:
	default:
		close(r.stop)
	}
	<-r.done
	if r.avi == nil {
		if r.err == nil {
			r.err = errors.New("kaydedilecek görüntü yok")
		}
		return "", r.err
	}
	return r.Path, r.err
}

// Duration kayıt süresi.
func (r *Recorder) Duration() time.Duration { return time.Since(r.started) }
