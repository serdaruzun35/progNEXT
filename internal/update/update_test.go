package update

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestSignVerify(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	old := PublicKeyHex
	defer func() { PublicKeyHex = old }()
	PublicKeyHex = hex.EncodeToString(pub)

	dir := t.TempDir()
	exe := filepath.Join(dir, "a.exe")
	os.WriteFile(exe, []byte("MZ sahte program"), 0644)
	pkg := filepath.Join(dir, "a.pnu")
	if _, err := Sign(priv, "1.2.3", exe, pkg); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(pkg)
	defer f.Close()
	m, off, err := ReadPackage(f)
	if err != nil || m.Version != "1.2.3" || m.Size != 16 {
		t.Fatal(err, m)
	}
	buf := make([]byte, m.Size)
	f.ReadAt(buf, off)
	if string(buf) != "MZ sahte program" {
		t.Fatal("exe konumu yanlış")
	}
	if err := m.Verify(); err != nil {
		t.Fatal(err)
	}
	m.Version = "9.9.9"
	if m.Verify() == nil {
		t.Fatal("değiştirilmiş manifest kabul edildi")
	}
	m.Version = "1.2.3"
	other, _, _ := ed25519.GenerateKey(nil)
	PublicKeyHex = hex.EncodeToString(other)
	if m.Verify() == nil {
		t.Fatal("başka anahtar kabul edildi")
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.10", "1.2.9", 1}, {"0.2.0", "0.2.0", 0}, {"0.1.9", "0.2.0", -1},
		{"0.2.0", "0.0.0-gelistirme", 1}, {"v1.0.0", "1.0.0", 0},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s,%s)=%d", c.a, c.b, got)
		}
	}
}
