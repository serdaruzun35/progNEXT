package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"prognext/internal/update"
)

// updateStore yönetim panelinden yüklenen güncelleme paketini tutar.
type updateStore struct {
	dir string
	mu  sync.Mutex
	m   *update.Manifest
	off int64
}

func (u *updateStore) path() string { return filepath.Join(u.dir, "paket.pnu") }

func (u *updateStore) load() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.m, u.off = nil, 0
	f, err := os.Open(u.path())
	if err != nil {
		return
	}
	defer f.Close()
	m, off, err := update.ReadPackage(f)
	if err != nil {
		log.Printf("güncelleme paketi okunamadı: %v", err)
		return
	}
	u.m, u.off = m, off
}

func (u *updateStore) current() (*update.Manifest, int64) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.m, u.off
}

// SetUpdateDir güncelleme paketlerinin saklanacağı klasörü ayarlar.
func (s *Server) SetUpdateDir(dir string) {
	os.MkdirAll(dir, 0700)
	s.upd = &updateStore{dir: dir}
	s.upd.load()
}

func (s *Server) autoUpdate() bool { return s.DB.Setting("auto_update", "1") == "1" }

func (s *Server) apiUpdateManifest(w http.ResponseWriter, r *http.Request) {
	if s.upd == nil {
		http.NotFound(w, r)
		return
	}
	m, _ := s.upd.current()
	if m == nil {
		http.NotFound(w, r)
		return
	}
	out := *m
	out.Auto = s.autoUpdate()
	writeJSON(w, out)
}

func (s *Server) apiUpdateDownload(w http.ResponseWriter, r *http.Request) {
	if s.upd == nil {
		http.NotFound(w, r)
		return
	}
	s.upd.mu.Lock() // yükleme sırasında dosya değişmesin
	defer s.upd.mu.Unlock()
	if s.upd.m == nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(s.upd.path())
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(s.upd.m.Size, 10))
	w.Header().Set("Content-Disposition", `attachment; filename="ProgNEXT.exe"`)
	io.Copy(w, io.NewSectionReader(f, s.upd.off, s.upd.m.Size))
}

func (s *Server) apiAdminUpdate(w http.ResponseWriter, r *http.Request, u *User) {
	if s.upd == nil {
		jsonErr(w, http.StatusNotFound, "güncelleme deposu yok")
		return
	}
	m, _ := s.upd.current()
	ds, _ := s.DB.Devices()
	versions := map[string]int{}
	for _, d := range ds {
		versions[d.Version]++
	}
	writeJSON(w, map[string]any{
		"manifest":        m,
		"auto":            s.autoUpdate(),
		"server_version":  s.Version,
		"signing_enabled": update.Enabled(),
		"versions":        versions,
	})
}

func (s *Server) apiAdminUpdateUpload(w http.ResponseWriter, r *http.Request, u *User) {
	if s.upd == nil {
		jsonErr(w, http.StatusNotFound, "güncelleme deposu yok")
		return
	}
	tmp := s.upd.path() + ".yukleniyor"
	f, err := os.Create(tmp)
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, err := io.Copy(f, http.MaxBytesReader(w, r.Body, update.MaxSize+(1<<20)))
	if err != nil {
		f.Close()
		os.Remove(tmp)
		jsonErr(w, http.StatusBadRequest, "yükleme başarısız: "+err.Error())
		return
	}
	m, off, err := update.ReadPackage(f)
	f.Close()
	if err == nil && off+m.Size != n {
		err = errors.New("paket boyutu manifestle uyuşmuyor")
	}
	if err == nil {
		// Program baytları manifestteki özetle uyuşmalı
		if rf, e := os.Open(tmp); e == nil {
			h := sha256.New()
			io.Copy(h, io.NewSectionReader(rf, off, m.Size))
			rf.Close()
			if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), m.SHA256) {
				err = errors.New("paket içeriği bozuk (SHA-256 uyuşmuyor)")
			}
		}
	}
	if err == nil && update.Enabled() {
		// Sunucu aynı derlemeden geliyorsa imzayı burada da doğrula (istemciler yine kendileri doğrular).
		err = m.Verify()
	}
	if err != nil {
		os.Remove(tmp)
		jsonErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.upd.mu.Lock()
	os.Remove(s.upd.path())
	err = os.Rename(tmp, s.upd.path())
	s.upd.mu.Unlock()
	if err != nil {
		jsonErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.upd.load()
	log.Printf("güncelleme yayımlandı: %s (%s)", m.Version, u.Username)
	writeJSON(w, map[string]any{"ok": true, "manifest": m})
}

func (s *Server) apiAdminUpdateDelete(w http.ResponseWriter, r *http.Request, u *User) {
	if s.upd == nil {
		jsonErr(w, http.StatusNotFound, "güncelleme deposu yok")
		return
	}
	s.upd.mu.Lock()
	os.Remove(s.upd.path())
	s.upd.mu.Unlock()
	s.upd.load()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) apiAdminUpdateAuto(w http.ResponseWriter, r *http.Request, u *User) {
	var in struct {
		Auto bool `json:"auto"`
	}
	if err := readJSON(r, &in); err != nil {
		jsonErr(w, http.StatusBadRequest, "geçersiz istek")
		return
	}
	v := "0"
	if in.Auto {
		v = "1"
	}
	s.DB.SetSetting("auto_update", v)
	writeJSON(w, map[string]bool{"ok": true})
}
