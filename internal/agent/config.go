package agent

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"prognext/internal/e2e"
	"prognext/internal/proto"
)

// Config ajan ayarları (kimlik anahtarı, sunucu, kalıcı parola).
type Config struct {
	Server   string `json:"server"`
	Pin      string `json:"pin"`
	ID       string `json:"id"`
	Identity []byte `json:"identity"` // Ed25519 özel anahtar (64 bayt)

	// Kalıcı parola: parolanın kendisi saklanmaz, Argon2id anahtarı saklanır.
	PermSalt []byte `json:"perm_salt,omitempty"`
	PermKey  []byte `json:"perm_key,omitempty"`

	// Gelen bağlantılar için güvenlik ayarları
	Policy Policy `json:"policy"`

	// İki faktörlü doğrulama (TOTP) sırrı, base32. Durum dosyasına yazılmaz.
	TOTPSecret string `json:"totp_secret,omitempty"`

	// Bağlantı için vekil sunucu (socks5://… veya http://…); boşsa doğrudan
	Proxy string `json:"proxy,omitempty"`

	path string
	mu   sync.Mutex
}

func LoadConfig(path string) (*Config, error) {
	c := &Config{path: path}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(b, c); err != nil {
			return nil, err
		}
	}
	if len(c.Identity) != ed25519.PrivateKeySize {
		_, priv, err := ed25519.GenerateKey(nil)
		if err != nil {
			return nil, err
		}
		c.Identity = priv
		c.ID = ""
		if err := c.Save(); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *Config) Path() string { return c.path }

func (c *Config) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(c.path), 0700); err != nil {
		return err
	}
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

func (c *Config) Key() ed25519.PrivateKey { return ed25519.PrivateKey(c.Identity) }

// SetPermanentPassword kalıcı parolayı ayarlar; boş ise kaldırır.
func (c *Config) SetPermanentPassword(pw string) {
	if pw == "" {
		c.PermSalt, c.PermKey = nil, nil
		return
	}
	c.PermSalt = e2e.RandomBytes(16)
	c.PermKey = e2e.PasswordKey(pw, c.PermSalt, e2e.ArgonT, e2e.ArgonM, e2e.ArgonP)
}

// Cred bir kabul edilen parola (tuz + türetilmiş anahtar).
type Cred struct {
	Salt []byte
	Key  []byte
}

// TempCred geçici parola için kimlik bilgisi üretir.
func TempCred(pw string) Cred {
	salt := e2e.RandomBytes(16)
	return Cred{Salt: salt, Key: e2e.PasswordKey(pw, salt, e2e.ArgonT, e2e.ArgonM, e2e.ArgonP)}
}

func (c *Config) Creds() []Cred {
	if len(c.PermKey) == 0 {
		return nil
	}
	return []Cred{{Salt: c.PermSalt, Key: c.PermKey}}
}

// ---- Yollar ----

func ProgramDataDir() string {
	pd := os.Getenv("ProgramData")
	if pd == "" {
		pd = `C:\ProgramData`
	}
	return filepath.Join(pd, "ProgNEXT", "Ajan")
}

// ServiceConfigPath gözetimsiz (servis) modun ayar dosyası.
func ServiceConfigPath() string { return filepath.Join(ProgramDataDir(), "ajan.json") }

// StatusDir herkesin okuyabildiği (yalnızca SYSTEM/yöneticilerin yazabildiği) durum klasörü.
func StatusDir() string { return filepath.Join(filepath.Dir(ProgramDataDir()), "Durum") }

// StatusPath servis durumunun (ID, bağlantı) herkesçe okunabilir dosyası.
func StatusPath() string { return filepath.Join(StatusDir(), "durum.json") }

// UserConfigPath kurulumsuz (geçici) modun ayar dosyası.
func UserConfigPath() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "ProgNEXT", "ajan.json")
}

// Status servis tarafından yazılan durum.
type Status struct {
	ID      string  `json:"id"`
	Server  string  `json:"server"`
	Online  bool    `json:"online"`
	Error   string  `json:"error,omitempty"`
	HasPerm bool    `json:"has_perm"`
	Policy  *Policy `json:"policy,omitempty"`
	Version string  `json:"version"`
	PID     int     `json:"pid"`
}

func ReadStatus() (*Status, error) {
	b, err := os.ReadFile(StatusPath())
	if err != nil {
		return nil, err
	}
	var s Status
	return &s, json.Unmarshal(b, &s)
}

func WriteStatus(s Status) {
	s.PID = os.Getpid()
	s.Version = proto.Version
	b, _ := json.MarshalIndent(s, "", "  ")
	os.MkdirAll(StatusDir(), 0755)
	os.WriteFile(StatusPath()+".tmp", b, 0644)
	os.Rename(StatusPath()+".tmp", StatusPath())
}
