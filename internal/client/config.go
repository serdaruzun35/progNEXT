package client

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"prognext/internal/netx"
)

type Recent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Last int64  `json:"last"`
}

// Config istemci ayarları (%APPDATA%\ProgNEXT\istemci.json).
type Config struct {
	Server          string            `json:"server"`
	Pin             string            `json:"pin"`
	Token           string            `json:"token,omitempty"`
	Username        string            `json:"username,omitempty"`
	ClientName      string            `json:"client_name,omitempty"`
	LicenseAccepted string            `json:"license_accepted,omitempty"` // EULA onayı: zaman ve sözleşme sürümü
	Confirm         bool              `json:"confirm"`                    // gelen bağlantılar için onay iste (kurulumsuz mod)
	FPS             int               `json:"fps"`                        // uzak ekran kare hızı; 0 = bağlantı hızına göre otomatik
	Proxy           string            `json:"proxy,omitempty"`            // socks5://… veya http://…; boşsa doğrudan
	Opt             Options           `json:"options"`
	Recent          []Recent          `json:"recent"`
	KnownPeers      map[string][]byte `json:"known_peers"` // ID -> ajan kimlik anahtarı

	mu   sync.Mutex
	path string
}

// Options istemci tarafı tercihler (RustDesk: Ayarlar → Genel / Görüntüle).
// Sıfır değerler varsayılan davranıştır.
type Options struct {
	Theme         string `json:"theme,omitempty"`           // "" (sisteme uy) | "light" | "dark"
	Codec         string `json:"codec,omitempty"`           // görüntü kodlayıcı: "" (otomatik: H.264 varsa) | "h264" | "jpeg"
	NoP2P         bool   `json:"no_p2p,omitempty"`          // giden bağlantılarda doğrudan (P2P) yolu deneme, hep röle
	Lang          string `json:"lang,omitempty"`            // "" (Windows diline uy) | "tr" | "en"
	NoUpdateCheck bool   `json:"no_update_check,omitempty"` // başlangıçta güncelleme denetleme
	AutoUpdate    bool   `json:"auto_update,omitempty"`     // yeni sürümü sormadan kur
	KeepAwake     bool   `json:"keep_awake,omitempty"`      // giden oturum süresince ekran açık kalsın
	NoClipSync    bool   `json:"no_clip_sync,omitempty"`    // oturumlar panoyu kapalı başlasın

	ViewStyle   string `json:"view_style,omitempty"`   // "" (uyarlanabilir/sığdır) | "actual" (orijinal ölçek)
	ScrollStyle string `json:"scroll_style,omitempty"` // "" (otomatik kaydır) | "edge" (kaydırma kenarı) | "bars" (kaydırma çubuğu)
	Quality     int    `json:"quality,omitempty"`      // 0 = dengeli (65)

	ViewOnly     bool `json:"view_only,omitempty"`     // görünüm modu: girdi gönderme
	HideCursor   bool `json:"hide_cursor,omitempty"`   // uzaktaki fare imlecini gösterme
	ReverseWheel bool `json:"reverse_wheel,omitempty"` // ters fare tekerleği
	SwapButtons  bool `json:"swap_buttons,omitempty"`  // sol-sağ fare tuşlarını değiştir
	NoClipFiles  bool `json:"no_clip_files,omitempty"` // Ctrl+C/Ctrl+V ile dosya kopyalama kapalı
	LockAfter    bool `json:"lock_after,omitempty"`    // bağlantı bitince uzak bilgisayarı kilitle
	ShowStats    bool `json:"show_stats,omitempty"`    // kalite monitörünü göster

	RecordOutgoing bool   `json:"record_outgoing,omitempty"`  // giden oturumları otomatik kaydet
	RecordKeepDays int    `json:"record_keep_days,omitempty"` // oturum kayıtlarını N gün sonra sil (0 = silme)
	RecordDir      string `json:"record_dir,omitempty"`       // kayıt klasörü (boşsa Videolar\ProgNEXT)
}

// QualityValue JPEG kalitesi (10..95).
func (o Options) QualityValue() int {
	if o.Quality < 10 || o.Quality > 95 {
		return 65
	}
	return o.Quality
}

// DefaultServer / DefaultPin derleme sırasında gömülebilir (toolsuild.ps1 + varsayilan-sunucu.json).
// Kullanıcı Ayarlar'da sunucu girmemişse bunlar kullanılır; böylece istemci kurulur kurulmaz bağlanır.
var (
	DefaultServer = ""
	DefaultPin    = ""
)

func ConfigPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "ProgNEXT", "istemci.json")
}

func LoadConfig() *Config {
	c := &Config{path: ConfigPath(), KnownPeers: map[string][]byte{}}
	if b, err := os.ReadFile(c.path); err == nil {
		json.Unmarshal(b, c)
	}
	if c.KnownPeers == nil {
		c.KnownPeers = map[string][]byte{}
	}
	if c.ClientName == "" {
		c.ClientName, _ = os.Hostname()
	}
	if c.Server == "" && DefaultServer != "" {
		c.Server, c.Pin = DefaultServer, netx.NormalizeFP(DefaultPin)
	}
	return c
}

// Reload diskteki son hali okur (başka süreçlerin yazdıklarını görmek için).
func (c *Config) Reload() {
	n := LoadConfig()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Server, c.Pin, c.Token, c.Username, c.ClientName, c.Confirm = n.Server, n.Pin, n.Token, n.Username, n.ClientName, n.Confirm
	c.Recent, c.KnownPeers, c.FPS = n.Recent, n.KnownPeers, n.FPS
	c.Proxy, c.Opt = n.Proxy, n.Opt
}

func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	os.MkdirAll(filepath.Dir(c.path), 0700)
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

// Update değişikliği diskteki en güncel hal üzerine uygular ve kaydeder.
func (c *Config) Update(f func(c *Config)) error {
	c.Reload()
	c.mu.Lock()
	f(c)
	c.mu.Unlock()
	return c.Save()
}

func (c *Config) AddRecent(id, name string) {
	c.Update(func(c *Config) {
		out := []Recent{{ID: id, Name: name, Last: time.Now().Unix()}}
		for _, r := range c.Recent {
			if r.ID != id {
				out = append(out, r)
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Last > out[j].Last })
		if len(out) > 20 {
			out = out[:20]
		}
		c.Recent = out
	})
}
