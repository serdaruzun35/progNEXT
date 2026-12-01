package codec

import (
	"bytes"
	"image/jpeg"
	"testing"
)

func TestEncodeDiff(t *testing.T) {
	w, h := 300, 200
	f := make([]byte, w*h*4)
	var e Encoder
	tiles := e.Encode(f, w, h)
	area := 0
	for _, tl := range tiles {
		area += tl.W * tl.H
		if _, err := jpeg.Decode(bytes.NewReader(tl.JPEG)); err != nil {
			t.Fatal(err)
		}
	}
	if area != w*h {
		t.Fatalf("ilk kare tam olmalı: %d != %d", area, w*h)
	}
	if got := e.Encode(f, w, h); len(got) != 0 {
		t.Fatalf("değişiklik yokken %d karo", len(got))
	}
	f[(150*w+250)*4] = 255
	got := e.Encode(f, w, h)
	if len(got) != 1 || got[0].X != 192 || got[0].Y != 128 || got[0].W != 64 || got[0].H != 64 {
		t.Fatalf("beklenmeyen karo: %+v", got)
	}
}
