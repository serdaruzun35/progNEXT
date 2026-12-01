// ikon: ProgNEXT logosunu (assets/logo.svg ile aynı geometri) çizer, Windows ikon ve sürüm
// kaynağı (.syso) üretir; Go derleyicisi bunu exe'ye otomatik gömer.
//
//	go run ./tools/ikon <sürüm>
//
// Üretilenler: cmd/prognext/rsrc_windows_amd64.syso, cmd/server/rsrc_windows_amd64.syso,
// assets/logo-256.png
package main

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
	"golang.org/x/image/vector"
)

const size = 256
const s = float32(size) / 96 // logo 96×96 birimde tasarlandı

var (
	blue  = color.RGBA{0x1F, 0x6F, 0xEB, 0xFF}
	white = color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
	teal  = color.RGBA{0x7E, 0xE8, 0xD9, 0xFF}
)

type canvas struct{ img *image.RGBA }

func (c canvas) fill(col color.Color, build func(z *vector.Rasterizer)) {
	z := vector.NewRasterizer(size, size)
	build(z)
	z.Draw(c.img, c.img.Bounds(), image.NewUniform(col), image.Point{})
}

// roundRect logo birimleriyle yuvarlatılmış dikdörtgen yolu ekler.
func roundRect(z *vector.Rasterizer, x0, y0, x1, y1, r float32) {
	x0, y0, x1, y1, r = x0*s, y0*s, x1*s, y1*s, r*s
	const k = 0.5523 // çeyrek daire için kübik Bézier katsayısı
	z.MoveTo(x0+r, y0)
	z.LineTo(x1-r, y0)
	z.CubeTo(x1-r+r*k, y0, x1, y0+r-r*k, x1, y0+r)
	z.LineTo(x1, y1-r)
	z.CubeTo(x1, y1-r+r*k, x1-r+r*k, y1, x1-r, y1)
	z.LineTo(x0+r, y1)
	z.CubeTo(x0+r-r*k, y1, x0, y1-r+r*k, x0, y1-r)
	z.LineTo(x0, y0+r)
	z.CubeTo(x0, y0+r-r*k, x0+r-r*k, y0, x0+r, y0)
	z.ClosePath()
}

func circle(z *vector.Rasterizer, cx, cy, r float32) { roundRect(z, cx-r, cy-r, cx+r, cy+r, r) }

// stroke yuvarlak uçlu, yuvarlak birleşimli kalın çizgi (logo birimleriyle).
func (c canvas) stroke(col color.Color, w float32, pts ...[2]float32) {
	h := w / 2
	for i := 0; i+1 < len(pts); i++ {
		a, b := pts[i], pts[i+1]
		dx, dy := b[0]-a[0], b[1]-a[1]
		l := float32(math.Hypot(float64(dx), float64(dy)))
		nx, ny := -dy/l*h, dx/l*h
		c.fill(col, func(z *vector.Rasterizer) {
			z.MoveTo((a[0]+nx)*s, (a[1]+ny)*s)
			z.LineTo((b[0]+nx)*s, (b[1]+ny)*s)
			z.LineTo((b[0]-nx)*s, (b[1]-ny)*s)
			z.LineTo((a[0]-nx)*s, (a[1]-ny)*s)
			z.ClosePath()
		})
	}
	for _, p := range pts {
		c.fill(col, func(z *vector.Rasterizer) { circle(z, p[0], p[1], h) })
	}
}

func drawLogo() *image.RGBA {
	c := canvas{image.NewRGBA(image.Rect(0, 0, size, size))}
	c.fill(blue, func(z *vector.Rasterizer) { roundRect(z, 0, 0, 96, 96, 22) })
	// Ekran çerçevesi: 18,20 60×40 rx5, çizgi 5 → dış kutu beyaz, iç kutu mavi
	c.fill(white, func(z *vector.Rasterizer) { roundRect(z, 15.5, 17.5, 80.5, 62.5, 7.5) })
	c.fill(blue, func(z *vector.Rasterizer) { roundRect(z, 20.5, 22.5, 75.5, 57.5, 2.5) })
	// Ayak
	c.stroke(white, 5, [2]float32{40, 68}, [2]float32{56, 68})
	c.stroke(white, 5, [2]float32{48, 60}, [2]float32{48, 68})
	// İleri oklar
	c.stroke(teal, 4.5, [2]float32{36, 31}, [2]float32{46, 40}, [2]float32{36, 49})
	c.stroke(teal, 4.5, [2]float32{48, 31}, [2]float32{58, 40}, [2]float32{48, 49})
	return c.img
}

func main() {
	ver := "0.0.0"
	if len(os.Args) > 1 {
		ver = os.Args[1]
	}
	img := drawLogo()
	if f, err := os.Create(filepath.Join("assets", "logo-256.png")); err == nil {
		png.Encode(f, img)
		f.Close()
	}
	icon, err := winres.NewIconFromResizedImage(img, []int{256, 64, 48, 32, 24, 16})
	if err != nil {
		log.Fatal(err)
	}
	for _, t := range []struct{ dir, desc, file string }{
		{"cmd/prognext", "ProgNEXT uzak masaüstü", "ProgNEXT.exe"},
		{"cmd/server", "ProgNEXT sunucu", "ProgNEXTSunucu.exe"},
		{"cmd/quicksupport", "ProgNEXT Quick Support", "ProgNEXT-QuickSupport.exe"},
	} {
		var rs winres.ResourceSet
		rs.SetIcon(winres.ID(1), icon) // WebView2 penceresi de 1 numaralı ikonu kullanır
		var vi version.Info
		vi.SetFileVersion(ver)
		vi.SetProductVersion(ver)
		vi.Set(0, version.ProductName, "ProgNEXT")
		vi.Set(0, version.FileDescription, t.desc)
		vi.Set(0, version.OriginalFilename, t.file)
		rs.SetVersionInfo(vi)
		f, err := os.Create(filepath.Join(t.dir, "rsrc_windows_amd64.syso"))
		if err != nil {
			log.Fatal(err)
		}
		if err := rs.WriteObject(f, winres.ArchAMD64); err != nil {
			log.Fatal(err)
		}
		f.Close()
	}
	_ = draw.Src
}
