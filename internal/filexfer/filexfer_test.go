package filexfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"prognext/internal/proto"
)

func TestSendReceiveResume(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "kaynak.bin")
	dst := filepath.Join(dir, "hedef.bin")
	data := make([]byte, ChunkSize*3+123)
	rand.Read(data)
	os.WriteFile(src, data, 0644)

	var r Receiver
	// İlk deneme: 1 parça sonra kesilir
	off, err := r.Begin(1, dst, int64(len(data)), 0, nil)
	if err != nil || off != 0 {
		t.Fatal(err, off)
	}
	n := 0
	end := SendFile(context.Background(), 1, src, 0, func(b []byte) error {
		n++
		if n > 1 {
			return os.ErrClosed
		}
		_, x, d, _ := proto.DecodeFileData(b[1:])
		return r.Data(1, x, d)
	}, nil)
	if end.Error == "" {
		t.Fatal("hata bekleniyordu")
	}
	r.Cancel(1)
	part := PartialSize(dst)
	if part != ChunkSize {
		t.Fatalf("yarım boyut %d", part)
	}
	// Devam
	off, err = r.Begin(2, dst, int64(len(data)), part, nil)
	if err != nil || off != part {
		t.Fatal(err, off)
	}
	end = SendFile(context.Background(), 2, src, off, func(b []byte) error {
		_, x, d, _ := proto.DecodeFileData(b[1:])
		return r.Data(2, x, d)
	}, nil)
	if end.Error != "" {
		t.Fatal(end.Error)
	}
	if err := r.End(end); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if !bytes.Equal(got, data) {
		t.Fatal("içerik farklı")
	}
}
