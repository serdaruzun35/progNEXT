package client

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"prognext/internal/proto"
	"prognext/internal/update"
)

// updState ana penceredeki güncelleme durumu.
type updState struct {
	mu      sync.Mutex
	m       *update.Manifest
	newer   bool
	err     string
	busy    bool
	checked time.Time
}

// updateLoop sunucuda yeni sürüm olup olmadığını düzenli denetler.
func (h *Home) updateLoop() {
	time.Sleep(3 * time.Second)
	for {
		h.checkUpdate()
		time.Sleep(30 * time.Minute)
	}
}

func (h *Home) checkUpdate() { h.checkUpdateEx(false) }

// checkUpdateEx manual=true: kullanıcı "Güncellemeleri denetle"ye bastı (ayar kapalı olsa da denetle).
func (h *Home) checkUpdateEx(manual bool) {
	h.Cfg.Reload()
	if h.Cfg.Server == "" || !update.Enabled() {
		return
	}
	if h.Cfg.Opt.NoUpdateCheck && !manual {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	m, newer, err := update.Check(ctx, h.srv())
	h.upd.mu.Lock()
	defer h.upd.mu.Unlock()
	h.upd.checked = time.Now()
	h.upd.m, h.upd.newer, h.upd.err = m, newer, ""
	if err != nil {
		h.upd.err = err.Error()
		log.Printf("güncelleme denetimi: %v", err)
	}
	if err == nil && newer && !manual {
		go h.autoUpdate()
	}
}

func (h *Home) updateInfo() map[string]any {
	h.upd.mu.Lock()
	defer h.upd.mu.Unlock()
	out := map[string]any{"current": proto.Version, "available": h.upd.newer, "busy": h.upd.busy, "error": h.upd.err, "enabled": update.Enabled()}
	if h.upd.m != nil {
		out["version"] = h.upd.m.Version
	}
	return out
}

// exeWritable programın bulunduğu klasöre yazılabiliyor mu (Program Files ise hayır).
func exeWritable() (string, bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", false
	}
	f, err := os.CreateTemp(filepath.Dir(exe), ".pn-yazma-*")
	if err != nil {
		return exe, false
	}
	f.Close()
	os.Remove(f.Name())
	return exe, true
}

// apiUpdate yeni sürümü indirir, doğrular, programı değiştirir ve yeniden başlatır.
func (h *Home) apiUpdate(w http.ResponseWriter, r *http.Request) {
	ver, exe, err := h.performUpdate(r.Context())
	if err != nil {
		jsonErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "version": ver})
	if h.Restart != nil {
		go func() {
			time.Sleep(300 * time.Millisecond) // yanıt gitsin
			h.Restart(exe)
		}()
	}
}

// performUpdate yeni sürümü indirir, doğrular ve programı değiştirir (yeniden başlatmaz).
func (h *Home) performUpdate(ctx context.Context) (string, string, error) {
	h.upd.mu.Lock()
	m, newer, busy := h.upd.m, h.upd.newer, h.upd.busy
	if !busy && m != nil && newer {
		h.upd.busy = true
	}
	h.upd.mu.Unlock()
	if busy {
		return "", "", errors.New("güncelleme zaten sürüyor")
	}
	if m == nil || !newer {
		return "", "", errors.New("yeni sürüm yok")
	}
	done := func(err error) {
		h.upd.mu.Lock()
		h.upd.busy = false
		if err != nil {
			h.upd.err = err.Error()
		}
		h.upd.mu.Unlock()
	}
	exe, ok := exeWritable()
	if !ok {
		err := errors.New("program yazılamayan bir klasörde (" + filepath.Dir(exe) + "); ProgNEXT.exe'yi masaüstü gibi bir yere kopyalayıp oradan çalıştırın. Gözetimsiz servis kendini ayrıca günceller.")
		done(err)
		return "", "", err
	}
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "ProgNEXT", "guncelleme")
	newExe, err := update.Download(ctx, h.srv(), m, dir)
	if err == nil {
		err = update.Replace(exe, newExe)
	}
	if err != nil {
		done(err)
		return "", "", err
	}
	log.Printf("güncellendi: %s -> %s", proto.Version, m.Version)
	return m.Version, exe, nil
}

// autoUpdate Ayarlar → Genel → "Otomatik güncelleme" açıksa yeni sürümü kendiliğinden kurar.
func (h *Home) autoUpdate() {
	h.Cfg.Reload()
	if !h.Cfg.Opt.AutoUpdate {
		return
	}
	h.mu.Lock()
	active := len(h.sessions) > 0
	h.mu.Unlock()
	if active { // bu bilgisayara bağlı biri varken yeniden başlatma
		return
	}
	_, exe, err := h.performUpdate(context.Background())
	if err != nil {
		log.Printf("otomatik güncelleme: %v", err)
		return
	}
	if h.Restart != nil {
		h.Restart(exe)
	}
}
