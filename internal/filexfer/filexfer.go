// Package filexfer, parçalı ve kaldığı yerden devam ettirilebilir dosya aktarımı yardımcıları.
// Hem ajan hem istemci tarafında kullanılır.
package filexfer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"prognext/internal/proto"
)

const ChunkSize = 256 << 10
const PartSuffix = ".pnpart"

// ListDir klasör içeriğini listeler. Boş yol sürücüleri döndürür.
func ListDir(path string) ([]proto.FileEntry, error) {
	if path == "" {
		var out []proto.FileEntry
		for c := 'A'; c <= 'Z'; c++ {
			d := string(c) + `:\`
			if _, err := os.Stat(d); err == nil {
				out = append(out, proto.FileEntry{Name: d, Dir: true})
			}
		}
		return out, nil
	}
	des, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]proto.FileEntry, 0, len(des))
	for _, de := range des {
		info, err := de.Info()
		if err != nil {
			continue
		}
		e := proto.FileEntry{Name: de.Name(), Dir: de.IsDir(), MTime: info.ModTime().Unix()}
		if !e.Dir {
			e.Size = info.Size()
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// DoOp mkdir / delete / rename işlemlerini yapar.
func DoOp(op proto.FileOp) error {
	if op.Path == "" || !filepath.IsAbs(op.Path) {
		return errors.New("geçersiz yol")
	}
	switch op.Op {
	case "mkdir":
		return os.MkdirAll(op.Path, 0755)
	case "delete":
		if len(op.Path) <= 3 {
			return errors.New("sürücü kökü silinemez")
		}
		return os.RemoveAll(op.Path)
	case "rename":
		if op.To == "" || !filepath.IsAbs(op.To) {
			return errors.New("geçersiz hedef")
		}
		return os.Rename(op.Path, op.To)
	}
	return fmt.Errorf("bilinmeyen işlem: %s", op.Op)
}

// SendFile dosyayı offset'ten itibaren parçalar halinde gönderir ve FileEnd döndürür.
// send her parça için çağrılır (proto.EncodeFileData çerçevesi). progress isteğe bağlı.
func SendFile(ctx context.Context, xfer uint32, path string, offset int64, send func([]byte) error, progress func(done, total int64)) proto.FileEnd {
	end := proto.FileEnd{Xfer: xfer}
	f, err := os.Open(path)
	if err != nil {
		end.Error = err.Error()
		return end
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		end.Error = "dosya okunamadı"
		return end
	}
	size := st.Size()
	if offset < 0 || offset > size {
		offset = 0
	}
	h := sha256.New()
	if offset > 0 {
		if _, err := io.CopyN(h, f, offset); err != nil {
			end.Error = err.Error()
			return end
		}
	}
	buf := make([]byte, ChunkSize)
	pos := offset
	for {
		if ctx.Err() != nil {
			end.Error = "iptal edildi"
			return end
		}
		n, err := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if err := send(proto.EncodeFileData(xfer, pos, buf[:n])); err != nil {
				end.Error = err.Error()
				return end
			}
			pos += int64(n)
			if progress != nil {
				progress(pos, size)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			end.Error = err.Error()
			return end
		}
	}
	end.Size = pos
	end.SHA256 = h.Sum(nil)
	return end
}

// Receiver gelen dosyaları .pnpart geçici dosyasına yazar, bitince doğrulayıp yerine taşır.
type Receiver struct {
	mu    sync.Mutex
	files map[uint32]*recvFile
}

type recvFile struct {
	path  string
	f     *os.File
	pos   int64
	size  int64
	h     hash.Hash
	onPrg func(done, total int64)
}

// Begin aktarımı başlatır; devam edilecek gerçek konumu döndürür.
func (r *Receiver) Begin(xfer uint32, path string, size, offset int64, progress func(done, total int64)) (int64, error) {
	if path == "" || !filepath.IsAbs(path) {
		return 0, errors.New("geçersiz yol")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return 0, err
	}
	part := path + PartSuffix
	var f *os.File
	var err error
	h := sha256.New()
	if offset > 0 {
		if st, e := os.Stat(part); e == nil && st.Size() == offset {
			f, err = os.OpenFile(part, os.O_RDWR, 0644)
			if err == nil {
				if _, err = io.Copy(h, f); err != nil {
					f.Close()
					f = nil
				}
			}
		}
	}
	if f == nil {
		offset = 0
		h.Reset()
		f, err = os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0644)
		if err != nil {
			return 0, err
		}
	}
	r.mu.Lock()
	if r.files == nil {
		r.files = map[uint32]*recvFile{}
	}
	r.files[xfer] = &recvFile{path: path, f: f, pos: offset, size: size, h: h, onPrg: progress}
	r.mu.Unlock()
	return offset, nil
}

// PartialSize yarım kalmış aktarımın boyutu (yoksa 0).
func PartialSize(path string) int64 {
	if st, err := os.Stat(path + PartSuffix); err == nil {
		return st.Size()
	}
	return 0
}

func (r *Receiver) get(xfer uint32) *recvFile {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.files[xfer]
}

func (r *Receiver) Data(xfer uint32, offset int64, data []byte) error {
	rf := r.get(xfer)
	if rf == nil {
		return errors.New("bilinmeyen aktarım")
	}
	if offset != rf.pos {
		return fmt.Errorf("sıra dışı parça (%d != %d)", offset, rf.pos)
	}
	if _, err := rf.f.Write(data); err != nil {
		return err
	}
	rf.h.Write(data)
	rf.pos += int64(len(data))
	if rf.onPrg != nil {
		rf.onPrg(rf.pos, rf.size)
	}
	return nil
}

// End özeti doğrular ve dosyayı yerine taşır.
func (r *Receiver) End(end proto.FileEnd) error {
	rf := r.get(end.Xfer)
	if rf == nil {
		return errors.New("bilinmeyen aktarım")
	}
	r.mu.Lock()
	delete(r.files, end.Xfer)
	r.mu.Unlock()
	rf.f.Close()
	if end.Error != "" {
		return errors.New(end.Error) // .pnpart devam için bırakılır
	}
	if rf.pos != end.Size {
		return fmt.Errorf("boyut uyuşmuyor (%d != %d)", rf.pos, end.Size)
	}
	if sum := rf.h.Sum(nil); len(end.SHA256) > 0 && string(sum) != string(end.SHA256) {
		os.Remove(rf.path + PartSuffix)
		return errors.New("SHA-256 doğrulaması başarısız, dosya silindi")
	}
	os.Remove(rf.path)
	return os.Rename(rf.path+PartSuffix, rf.path)
}

// Cancel aktarımı durdurur (yarım dosya devam için kalır).
func (r *Receiver) Cancel(xfer uint32) {
	r.mu.Lock()
	rf := r.files[xfer]
	delete(r.files, xfer)
	r.mu.Unlock()
	if rf != nil {
		rf.f.Close()
	}
}

// CloseAll tüm açık aktarımları kapatır.
func (r *Receiver) CloseAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, rf := range r.files {
		rf.f.Close()
		delete(r.files, k)
	}
}

// MaxClipItems panodan aktarılacak en fazla öğe sayısı.
const MaxClipItems = 20000

// WalkClip panoya kopyalanmış yolları (dosya ve klasör) düz bir listeye açar.
func WalkClip(paths []string) (roots []string, files []proto.ClipFile, total int64, truncated bool) {
	for _, root := range paths {
		st, err := os.Stat(root)
		if err != nil {
			continue
		}
		base := filepath.Base(root)
		roots = append(roots, base)
		if !st.IsDir() {
			files = append(files, proto.ClipFile{Rel: base, Path: root, Size: st.Size()})
			total += st.Size()
			continue
		}
		files = append(files, proto.ClipFile{Rel: base, Path: root, Dir: true})
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil || p == root {
				return nil
			}
			if len(files) >= MaxClipItems {
				truncated = true
				return filepath.SkipAll
			}
			rel, _ := filepath.Rel(filepath.Dir(root), p)
			if info.IsDir() {
				files = append(files, proto.ClipFile{Rel: rel, Path: p, Dir: true})
			} else if info.Mode().IsRegular() {
				files = append(files, proto.ClipFile{Rel: rel, Path: p, Size: info.Size()})
				total += info.Size()
			}
			return nil
		})
	}
	return
}

// SafeRel göreli yolun hedef klasörün dışına çıkmadığını denetler.
func SafeRel(rel string) bool {
	if rel == "" || filepath.IsAbs(rel) || filepath.VolumeName(rel) != "" {
		return false
	}
	c := filepath.Clean(rel)
	return c != ".." && !strings.HasPrefix(c, ".."+string(filepath.Separator))
}
