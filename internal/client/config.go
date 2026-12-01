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
	Server     string            `json:"server"`
	Pin        string            `json:"pin"`
	Token      string            `json:"token,omitempty"`
	Username   string            `json:"username,omitempty"`
	ClientName string            `json:"client_name,omitempty"`
	Confirm    bool              `json:"confirm"` // gelen bağlantılar için onay iste (kurulumsuz mod)
	Recent     []Recent          `json:"recent"`
	KnownPeers map[string][]byte `json:"known_peers"` // ID -> ajan kimlik anahtarı

	mu   sync.Mutex
	path string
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
	c.Recent, c.KnownPeers = n.Recent, n.KnownPeers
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
