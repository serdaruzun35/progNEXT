package client

// Panoyla dosya kopyalama (Ctrl+C / Ctrl+V):
//
//   Bu bilgisayar → uzak: Gezgin'de dosyalar Ctrl+C ile kopyalanır, uzak ekran penceresinde
//   Ctrl+V'ye basılır. Görüntüleyici tuşu tutar, dosyaları uzakta geçici bir klasöre yükler,
//   uzak panoya o dosyaları koyar ve ardından Ctrl+V'yi gönderir; uzak Gezgin yapıştırır.
//
//   Uzak → bu bilgisayar: uzak ekranda Ctrl+C ile dosyalar kopyalanır. Ajan listeyi bildirir,
//   görüntüleyici dosyaları yerelde geçici klasöre indirir ve yerel panoya koyar; bu
//   bilgisayarda Gezgin'de Ctrl+V ile yapıştırılır.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"prognext/internal/filexfer"
	"prognext/internal/proto"
	"prognext/internal/win"
)

// MaxClipPull uzakta kopyalanan dosyaların kendiliğinden indirileceği en büyük toplam boyut.
const MaxClipPull = 2 << 30

type clipState struct {
	endMu      sync.Mutex
	endWaiters map[uint32]chan error

	pasting   atomic.Bool
	pasteMu   sync.Mutex
	lastSeq   uint32   // en son uzağa yüklenen yerel pano sırası
	lastDir   string   // ... yüklendiği uzak klasör
	lastRoots []string // ... kök adları

	pullMu     sync.Mutex
	pullCancel context.CancelFunc
}

// signalEnd, bir indirme için bekleyen varsa sonucu ona iletir (true döner).
func (v *Viewer) signalEnd(xfer uint32, err error) bool {
	v.clip.endMu.Lock()
	ch := v.clip.endWaiters[xfer]
	delete(v.clip.endWaiters, xfer)
	v.clip.endMu.Unlock()
	if ch == nil {
		return false
	}
	ch <- err
	return true
}

// downloadWait uzak dosyayı yerel yola indirir ve bitene kadar bekler.
func (v *Viewer) downloadWait(ctx context.Context, remote, local string, size int64, progress func(done, total int64)) error {
	id := v.nextXfer.Add(1)
	ch := make(chan error, 1)
	v.clip.endMu.Lock()
	if v.clip.endWaiters == nil {
		v.clip.endWaiters = map[uint32]chan error{}
	}
	v.clip.endWaiters[id] = ch
	v.clip.endMu.Unlock()
	if _, err := v.recv.Begin(id, local, size, 0, progress); err != nil {
		v.signalEnd(id, nil)
		return err
	}
	if err := v.sendJSON(proto.TFileGet, proto.FileGet{Xfer: id, Path: remote}); err != nil {
		v.recv.Cancel(id)
		v.signalEnd(id, nil)
		return err
	}
	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		v.recv.Cancel(id)
		v.sendJSON(proto.TFileCancel, proto.FileCancel{Xfer: id})
		v.signalEnd(id, nil)
		return ctx.Err()
	}
}

func (v *Viewer) toast(state, text string, done, total int64) {
	m := uiMsg{"t": "cliptoast", "state": state, "text": text}
	if total > 0 {
		m["pct"] = int(done * 100 / total)
	}
	v.toUI(m)
}

func humanSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	case n < 1<<30:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
}

func itemsText(roots []string) string {
	if len(roots) == 1 {
		return "“" + roots[0] + "”"
	}
	return fmt.Sprintf("%d öğe", len(roots))
}

// localClipRoot uzaktan kopyalanan dosyaların yerelde tutulduğu klasör.
func localClipRoot() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "ProgNEXT", "pano")
}

// cleanLocalClip bir günden eski geçici pano klasörlerini siler.
func cleanLocalClip(except string) {
	des, _ := os.ReadDir(localClipRoot())
	for _, d := range des {
		p := filepath.Join(localClipRoot(), d.Name())
		if p == except {
			continue
		}
		if info, err := d.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			os.RemoveAll(p)
		}
	}
}

// pullClip uzakta Ctrl+C ile kopyalanan dosyaları indirip yerel panoya koyar.
func (v *Viewer) pullClip(c proto.ClipFiles) {
	if v.opt.NoClipFiles || !v.perms.Files {
		return
	}
	// Aynı bilgisayara bağlanıldığında kendi indirdiğimiz dosyalar geri bildirilir: yok say (döngü olmasın)
	own := strings.ToLower(filepath.Clean(localClipRoot()) + string(filepath.Separator))
	mine := len(c.Files) > 0
	for _, f := range c.Files {
		if !strings.HasPrefix(strings.ToLower(f.Path), own) {
			mine = false
			break
		}
	}
	if mine {
		return
	}
	if c.Total > MaxClipPull {
		v.toast("error", fmt.Sprintf("Uzakta kopyalanan %s çok büyük (%s). Büyük aktarımlar için Dosyalar panelini kullanın.", itemsText(c.Roots), humanSize(c.Total)), 0, 0)
		return
	}
	// Yeni bir kopyalama öncekini iptal eder
	ctx, cancel := context.WithCancel(v.ctx)
	v.clip.pullMu.Lock()
	if v.clip.pullCancel != nil {
		v.clip.pullCancel()
	}
	v.clip.pullCancel = cancel
	v.clip.pullMu.Unlock()
	defer cancel()

	dir := filepath.Join(localClipRoot(), fmt.Sprintf("%d-%d", time.Now().UnixNano(), c.ID))
	if err := os.MkdirAll(dir, 0700); err != nil {
		v.toast("error", "Geçici klasör oluşturulamadı: "+err.Error(), 0, 0)
		return
	}
	cleanLocalClip(dir)
	label := itemsText(c.Roots)
	var doneBytes int64
	v.toast("run", "Uzaktan kopyalanıyor: "+label+" ("+humanSize(c.Total)+")", 0, c.Total)
	var last time.Time
	for _, f := range c.Files {
		if !filexfer.SafeRel(f.Rel) {
			continue
		}
		dst := filepath.Join(dir, f.Rel)
		if f.Dir {
			os.MkdirAll(dst, 0755)
			continue
		}
		base := doneBytes
		err := v.downloadWait(ctx, f.Path, dst, f.Size, func(done, _ int64) {
			if time.Since(last) > 200*time.Millisecond {
				last = time.Now()
				v.toast("run", "Uzaktan kopyalanıyor: "+label, base+done, c.Total)
			}
		})
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				v.toast("error", "Kopyalanamadı ("+f.Rel+"): "+err.Error(), 0, 0)
			}
			os.RemoveAll(dir)
			return
		}
		doneBytes += f.Size
	}
	var paths []string
	for _, r := range c.Roots {
		if filexfer.SafeRel(r) {
			paths = append(paths, filepath.Join(dir, r))
		}
	}
	if err := win.SetClipboardFiles(paths); err != nil {
		v.toast("error", "Yerel panoya konulamadı: "+err.Error(), 0, 0)
		return
	}
	v.clipSeq.Store(win.ClipboardSeq())
	msg := label + " bu bilgisayarın panosuna kopyalandı. Gezgin'de Ctrl+V ile yapıştırın."
	if c.Truncated {
		msg += fmt.Sprintf(" (Çok fazla öğe: ilk %d tanesi alındı.)", filexfer.MaxClipItems)
	}
	v.toast("done", msg, 0, 0)
}

// pasteToRemote Ctrl+V'de çağrılır: yerel panoda dosya varsa önce uzağa yükleyip uzak panoya
// koyar, ardından arayüze "pasteReady" der (arayüz Ctrl+V tuşlarını gönderir).
func (v *Viewer) pasteToRemote() {
	ready := func() { v.toUI(uiMsg{"t": "pasteReady"}) }
	if !v.clipOn.Load() || v.opt.NoClipFiles || !v.perms.Files || !win.ClipboardHasFiles() {
		ready()
		return
	}
	if !v.clip.pasting.CompareAndSwap(false, true) {
		return // önceki yapıştırma sürüyor
	}
	defer v.clip.pasting.Store(false)

	seq := win.ClipboardSeq()
	v.clip.pasteMu.Lock()
	lastSeq, lastDir, lastRoots := v.clip.lastSeq, v.clip.lastDir, v.clip.lastRoots
	v.clip.pasteMu.Unlock()

	setRemote := func(dir string, roots []string) error {
		id := v.nextXfer.Add(1) | 1<<30
		r := v.request(id, func() error { return v.sendJSON(proto.TClipSet, proto.ClipSet{Req: id, Dir: dir, Roots: roots}) })
		if !r.OK {
			return errors.New(r.Error)
		}
		return nil
	}

	// Aynı kopyalama ikinci kez yapıştırılıyorsa yeniden yükleme
	if seq == lastSeq && lastDir != "" {
		if err := setRemote(lastDir, lastRoots); err == nil {
			ready()
			return
		}
	}

	paths, err := win.ClipboardFiles()
	if err != nil || len(paths) == 0 {
		ready()
		return
	}
	roots, files, total, trunc := filexfer.WalkClip(paths)
	if len(files) == 0 {
		ready()
		return
	}
	fail := func(e string) {
		v.toast("error", "Yapıştırılamadı: "+e, 0, 0)
		v.toUI(uiMsg{"t": "pasteFailed"})
	}

	pid := v.nextXfer.Add(1) | 1<<30
	r := v.request(pid, func() error { return v.sendJSON(proto.TClipPrepare, proto.ClipPrepare{Req: pid}) })
	if !r.OK || r.Path == "" {
		fail(r.Error)
		return
	}
	dir := r.Path
	label := itemsText(roots)
	v.toast("run", "Uzak bilgisayara kopyalanıyor: "+label+" ("+humanSize(total)+")", 0, total)
	var doneBytes int64
	var last time.Time
	for _, f := range files {
		remote := dir + `\` + strings.ReplaceAll(f.Rel, "/", `\`)
		if f.Dir {
			id := v.nextXfer.Add(1) | 1<<30
			r := v.request(id, func() error {
				return v.sendJSON(proto.TFileOp, proto.FileOp{Req: id, Op: "mkdir", Path: remote})
			})
			if !r.OK {
				fail(r.Error)
				return
			}
			continue
		}
		base := doneBytes
		err := v.uploadWait(v.nextXfer.Add(1), f.Path, remote, 0, func(done, _ int64) {
			if time.Since(last) > 200*time.Millisecond {
				last = time.Now()
				v.toast("run", "Uzak bilgisayara kopyalanıyor: "+label, base+done, total)
			}
		})
		if err != nil {
			fail(f.Rel + ": " + err.Error())
			return
		}
		doneBytes += f.Size
	}
	if err := setRemote(dir, roots); err != nil {
		fail(err.Error())
		return
	}
	v.clip.pasteMu.Lock()
	v.clip.lastSeq, v.clip.lastDir, v.clip.lastRoots = seq, dir, roots
	v.clip.pasteMu.Unlock()
	msg := label + " uzak bilgisayara yapıştırılıyor."
	if trunc {
		msg += fmt.Sprintf(" (Çok fazla öğe: ilk %d tanesi gönderildi.)", filexfer.MaxClipItems)
	}
	v.toast("done", msg, 0, 0)
	ready()
}
