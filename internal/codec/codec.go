// Package codec, ardışık ekran görüntülerinde değişen bölgeleri bulup JPEG olarak kodlar.
package codec

import (
	"bytes"
	"image"
	"image/jpeg"
	"runtime"
	"sync"

	"prognext/internal/proto"
)

const TileSize = 64
const maxRunTiles = 8 // yan yana değişen karolar en çok bu kadar birleştirilir

type Encoder struct {
	Quality int
	prev    []byte
	w, h    int
}

type rect struct{ x, y, w, h int }

// Reset bir sonraki karenin tamamının gönderilmesini sağlar.
func (e *Encoder) Reset() { e.prev = nil }

// Encode BGRA (satır = w*4) kareyi alır, değişen bölgeleri JPEG karolar olarak döndürür.
// Hiç değişiklik yoksa boş dilim döner.
func (e *Encoder) Encode(bgra []byte, w, h int) []proto.Tile {
	full := e.prev == nil || e.w != w || e.h != h
	stride := w * 4
	var rects []rect
	for ty := 0; ty < h; ty += TileSize {
		th := min(TileSize, h-ty)
		run := -1
		for tx := 0; tx < w; tx += TileSize {
			tw := min(TileSize, w-tx)
			changed := full
			if !changed {
				for y := ty; y < ty+th; y++ {
					o := y*stride + tx*4
					if !bytes.Equal(bgra[o:o+tw*4], e.prev[o:o+tw*4]) {
						changed = true
						break
					}
				}
			}
			if changed {
				if run >= 0 && rects[run].w < maxRunTiles*TileSize {
					rects[run].w += tw
				} else {
					rects = append(rects, rect{tx, ty, tw, th})
					run = len(rects) - 1
				}
			} else {
				run = -1
			}
		}
	}
	if len(rects) == 0 {
		return nil
	}
	q := e.Quality
	if q <= 0 {
		q = 70
	}
	tiles := make([]proto.Tile, len(rects))
	var wg sync.WaitGroup
	jobs := make(chan int)
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf bytes.Buffer
			img := &image.RGBA{}
			for idx := range jobs {
				r := rects[idx]
				if cap(img.Pix) < r.w*r.h*4 {
					img.Pix = make([]byte, r.w*r.h*4)
				}
				img.Pix = img.Pix[:r.w*r.h*4]
				img.Stride = r.w * 4
				img.Rect = image.Rect(0, 0, r.w, r.h)
				for y := 0; y < r.h; y++ {
					src := bgra[(r.y+y)*stride+r.x*4 : (r.y+y)*stride+(r.x+r.w)*4]
					dst := img.Pix[y*r.w*4 : (y+1)*r.w*4]
					for i := 0; i < len(src); i += 4 {
						dst[i] = src[i+2]
						dst[i+1] = src[i+1]
						dst[i+2] = src[i]
						dst[i+3] = 255
					}
				}
				buf.Reset()
				jpeg.Encode(&buf, img, &jpeg.Options{Quality: q})
				tiles[idx] = proto.Tile{X: r.x, Y: r.y, W: r.w, H: r.h, JPEG: append([]byte(nil), buf.Bytes()...)}
			}
		}()
	}
	for i := range rects {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	if len(e.prev) != len(bgra) {
		e.prev = make([]byte, len(bgra))
	}
	copy(e.prev, bgra)
	e.w, e.h = w, h
	return tiles
}
