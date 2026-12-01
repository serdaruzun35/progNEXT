package client

// Giden oturum kaydı (Ayarlar → Genel → Kaydediliyor, uzak ekranda Kayıt düğmesi).

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"time"

	"prognext/internal/proto"
	"prognext/internal/rec"
)

// OutgoingRecordDir giden oturum kayıtlarının klasörü.
func OutgoingRecordDir(o Options) string {
	if o.RecordDir != "" {
		return o.RecordDir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Videos", "ProgNEXT")
}

func (v *Viewer) recorder() *rec.Recorder {
	v.recMu.Lock()
	defer v.recMu.Unlock()
	return v.rec
}

func (v *Viewer) startRecording() {
	v.recMu.Lock()
	defer v.recMu.Unlock()
	if v.rec != nil {
		return
	}
	if v.hostNoRecord {
		v.toast("error", "Karşı taraf oturumun kaydedilmesine izin vermiyor.", 0, 0)
		return
	}
	dir := OutgoingRecordDir(v.opt)
	if err := os.MkdirAll(dir, 0755); err != nil {
		v.toast("error", "Kayıt klasörü oluşturulamadı: "+err.Error(), 0, 0)
		return
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, firstNonEmpty(v.peerName, v.TargetID))
	v.rec = rec.Start(filepath.Join(dir, time.Now().Format("2006-01-02_15-04-05")+"_"+name+".avi"))
	go v.sendSettings() // kayıt JPEG karelerinden yapılır: H.264 kullanılıyorsa JPEG'e geç
	v.toUI(uiMsg{"t": "rec", "on": true})
	// karşı taraf bilgilendirilir: ekranında "Oturum kaydediliyor" bandı çıkar
	v.sendJSON(proto.TRecordNotice, proto.RecordNotice{On: true})
	// ilk karenin tamamı gelsin
	v.sendJSON(proto.TRefresh, struct{}{})
}

func (v *Viewer) stopRecording() {
	v.recMu.Lock()
	r := v.rec
	v.rec = nil
	v.recMu.Unlock()
	if r == nil {
		return
	}
	v.sendJSON(proto.TRecordNotice, proto.RecordNotice{On: false})
	go v.sendSettings() // kayıt bitti: tercih edilen kodlayıcıya dön
	v.toUI(uiMsg{"t": "rec", "on": false})
	path, err := r.Stop()
	if err != nil {
		v.toast("error", "Kayıt kaydedilemedi: "+err.Error(), 0, 0)
		return
	}
	v.toast("done", "Oturum kaydedildi: "+path, 0, 0)
}

// recordTiles video mesajındaki JPEG karoları kayıt görüntüsüne işler.
func recordTiles(r *rec.Recorder, body []byte) {
	h, err := proto.DecodeVideoHeader(body)
	if err != nil {
		return
	}
	off := proto.VideoHeaderLen
	for i := 0; i < h.TileCount && off+proto.TileHeaderLen <= len(body); i++ {
		x := int(binary.LittleEndian.Uint16(body[off:]))
		y := int(binary.LittleEndian.Uint16(body[off+2:]))
		n := int(binary.LittleEndian.Uint32(body[off+8:]))
		off += proto.TileHeaderLen
		if off+n > len(body) {
			return
		}
		r.DrawJPEG(h.SW, h.SH, x, y, body[off:off+n])
		off += n
	}
}

// recordPruneLoop Ayarlar → Kaydediliyor → "Kayıtları … gün sonra sil" seçiliyse eski oturum
// kayıtlarını (giden ve bu kullanıcının gelen kayıtları) açılışta ve günde bir siler.
func (h *Home) recordPruneLoop() {
	for {
		h.Cfg.Reload()
		if days := h.Cfg.Opt.RecordKeepDays; days > 0 {
			cut := time.Now().AddDate(0, 0, -days)
			for _, dir := range []string{OutgoingRecordDir(h.Cfg.Opt), incomingRecordDir(false)} {
				ents, _ := os.ReadDir(dir)
				for _, e := range ents {
					if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".avi") {
						continue
					}
					if fi, err := e.Info(); err == nil && fi.ModTime().Before(cut) {
						os.Remove(filepath.Join(dir, e.Name()))
					}
				}
			}
		}
		time.Sleep(24 * time.Hour)
	}
}
