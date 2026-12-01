// Package update, imzalı güncelleme paketlerini (.pnu) üretir, doğrular, indirir ve uygular.
//
// Paket biçimi: "PNU1" | manifestUzunluğu u32 LE | manifest JSON | ProgNEXT.exe baytları
//
// Manifest, derleme makinesindeki Ed25519 özel anahtarıyla imzalanır. Açık anahtar
// derleme sırasında istemciye gömülür (PublicKeyHex). Sunucu anahtarı bilmez; sunucu
// ele geçirilse bile imzasız/değiştirilmiş program istemcilere kurulamaz.
package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"prognext/internal/netx"
	"prognext/internal/proto"
)

// PublicKeyHex derleme sırasında -ldflags ile gömülür. Boşsa güncelleme devre dışıdır.
var PublicKeyHex = ""

const (
	PathManifest = "/api/update/manifest"
	PathDownload = "/api/update/download"
	magic        = "PNU1"
	MaxSize      = 200 << 20
)

// Manifest bir sürümün imzalı tanımı.
type Manifest struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"` // exe'nin hex özeti
	Size    int64  `json:"size"`
	Created int64  `json:"created"`
	Sig     []byte `json:"sig"`
	// Sunucunun eklediği alan (imzaya dahil değil)
	Auto bool `json:"auto,omitempty"`
}

func (m *Manifest) message() []byte {
	return []byte(fmt.Sprintf("PNUPD1\n%s\n%s\n%d\n%d", m.Version, strings.ToLower(m.SHA256), m.Size, m.Created))
}

// Enabled bu derlemede güncelleme doğrulama anahtarı var mı.
func Enabled() bool { return len(publicKey()) == ed25519.PublicKeySize }

func publicKey() ed25519.PublicKey {
	b, err := hex.DecodeString(PublicKeyHex)
	if err != nil {
		return nil
	}
	return ed25519.PublicKey(b)
}

// Verify manifest imzasını gömülü açık anahtarla doğrular.
func (m *Manifest) Verify() error {
	pub := publicKey()
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("bu derleme güncelleme anahtarı içermiyor")
	}
	if !ed25519.Verify(pub, m.message(), m.Sig) {
		return errors.New("güncelleme imzası geçersiz")
	}
	return nil
}

// ---- Paket üretme (imzalama aracı) ----

// Sign exe dosyasından imzalı paket üretir.
func Sign(priv ed25519.PrivateKey, version, exePath, outPath string) (*Manifest, error) {
	exe, err := os.ReadFile(exePath)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(exe)
	m := &Manifest{Version: version, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(exe)), Created: time.Now().Unix()}
	m.Sig = ed25519.Sign(priv, m.message())
	mj, _ := json.Marshal(m)
	var buf bytes.Buffer
	buf.WriteString(magic)
	binary.Write(&buf, binary.LittleEndian, uint32(len(mj)))
	buf.Write(mj)
	buf.Write(exe)
	return m, os.WriteFile(outPath, buf.Bytes(), 0644)
}

// ReadPackage paketin manifestini ve exe'nin dosyadaki başlangıç konumunu okur.
func ReadPackage(r io.ReaderAt) (*Manifest, int64, error) {
	hdr := make([]byte, 8)
	if _, err := r.ReadAt(hdr, 0); err != nil {
		return nil, 0, errors.New("paket okunamadı")
	}
	if string(hdr[:4]) != magic {
		return nil, 0, errors.New("bu bir ProgNEXT güncelleme paketi (.pnu) değil")
	}
	n := binary.LittleEndian.Uint32(hdr[4:])
	if n == 0 || n > 64<<10 {
		return nil, 0, errors.New("geçersiz paket başlığı")
	}
	mj := make([]byte, n)
	if _, err := r.ReadAt(mj, 8); err != nil {
		return nil, 0, errors.New("paket okunamadı")
	}
	var m Manifest
	if err := json.Unmarshal(mj, &m); err != nil {
		return nil, 0, errors.New("paket manifesti bozuk")
	}
	return &m, 8 + int64(n), nil
}

// ---- Sürüm karşılaştırma ----

// Compare a<b → -1, a==b → 0, a>b → 1 ("1.2.10" > "1.2.9"). Sayısal olmayan ekler yok sayılır.
func Compare(a, b string) int {
	pa, pb := parts(a), parts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func parts(v string) [3]int {
	var out [3]int
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

// ---- İstemci tarafı ----

// Check sunucudaki yayımlanmış sürümü getirir ve imzasını doğrular.
// newer=true ise bu programdan daha yeni bir sürüm vardır.
func Check(ctx context.Context, srv netx.Server) (m *Manifest, newer bool, err error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL(PathManifest, nil), nil)
	resp, err := srv.HTTPClient().Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, nil // yayımlanmış sürüm yok
	}
	if resp.StatusCode != 200 {
		return nil, false, fmt.Errorf("sunucu yanıtı %d", resp.StatusCode)
	}
	m = &Manifest{}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(m); err != nil {
		return nil, false, err
	}
	if err := m.Verify(); err != nil {
		return nil, false, err
	}
	return m, Compare(m.Version, proto.Version) > 0, nil
}

// Download yeni exe'yi dir klasörüne indirir, boyut ve SHA-256'yı doğrular; dosya yolunu döndürür.
func Download(ctx context.Context, srv netx.Server, m *Manifest, dir string) (string, error) {
	if m.Size <= 0 || m.Size > MaxSize {
		return "", errors.New("geçersiz güncelleme boyutu")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL(PathDownload, nil), nil)
	cl := srv.HTTPClient()
	cl.Timeout = 0
	resp, err := cl.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("indirme başarısız: %d", resp.StatusCode)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "ProgNEXT-"+safeName(m.Version)+".exe")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, m.Size+1))
	f.Close()
	if err != nil {
		os.Remove(path)
		return "", err
	}
	if n != m.Size || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), m.SHA256) {
		os.Remove(path)
		return "", errors.New("indirilen dosya doğrulanamadı (boyut/SHA-256)")
	}
	return path, nil
}

func safeName(v string) string {
	return strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, v)
}

// Replace çalışan exe'yi yenisiyle değiştirir: eskisi ".eski" olarak yeniden adlandırılır
// (Windows çalışan exe'nin adının değiştirilmesine izin verir).
func Replace(target, newExe string) error {
	old := target + ".eski"
	os.Remove(old)
	if err := os.Rename(target, old); err != nil {
		return fmt.Errorf("mevcut program taşınamadı: %w", err)
	}
	if err := copyFile(newExe, target); err != nil {
		os.Rename(old, target) // geri al
		return fmt.Errorf("yeni program yazılamadı: %w", err)
	}
	os.Remove(newExe)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	return out.Close()
}

// CleanupOld önceki güncellemeden kalan ".eski" dosyasını silmeyi dener.
func CleanupOld() {
	if exe, err := os.Executable(); err == nil {
		os.Remove(exe + ".eski")
	}
}
