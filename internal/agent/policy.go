package agent

import (
	"net"
	"strings"
)

// Policy bu bilgisayara gelen bağlantılar için güvenlik ayarları (RustDesk: Ayarlar → Güvenlik).
// Sıfır değerler en serbest/varsayılan davranıştır; böylece eski ayar dosyaları aynen çalışır.
type Policy struct {
	// İzinler
	NoInput     bool `json:"no_input,omitempty"`     // klavye ve fare
	NoClipboard bool `json:"no_clipboard,omitempty"` // kopyalanan veri (metin ve dosya)
	NoFiles     bool `json:"no_files,omitempty"`     // dosya transferi
	NoRestart   bool `json:"no_restart,omitempty"`   // uzaktan yeniden başlatma
	NoRecord    bool `json:"no_record,omitempty"`    // karşı tarafın oturumu kaydetmesi
	NoBlock     bool `json:"no_block,omitempty"`     // karşı tarafın yerel klavye/fareyi engellemesi
	NoPrivacy   bool `json:"no_privacy,omitempty"`   // gizlilik modu (ekranı karartma)
	NoTerminal  bool `json:"no_terminal,omitempty"`  // uzak terminal
	NoAudio     bool `json:"no_audio,omitempty"`     // bilgisayarın sesini karşıya aktarma
	NoDXGI      bool `json:"no_dxgi,omitempty"`      // ekranı DirectX yerine GDI ile yakala
	NoDirect    bool `json:"no_direct,omitempty"`    // doğrudan (P2P) bağlantıları kabul etme
	AllowRDP    bool `json:"allow_rdp,omitempty"`    // RDP oturumlarına bağlanmaya izin ver (gözetimsiz servis)

	RecordIncoming bool `json:"record_incoming,omitempty"` // gelen oturumları bu bilgisayarda kaydet
	TwoFA          bool `json:"two_fa,omitempty"`          // iki faktörlü doğrulama açık (sır ayrı saklanır)

	// Parola: "both" (varsayılan), "temp" (yalnız tek seferlik), "perm" (yalnız kalıcı)
	PassMode    string `json:"pass_mode,omitempty"`
	TempLen     int    `json:"temp_len,omitempty"`     // 6, 8 (varsayılan) veya 10
	TempNumeric bool   `json:"temp_numeric,omitempty"` // tek seferlik parola yalnız rakam

	// Güvenlik
	IPWhitelist []string `json:"ip_whitelist,omitempty"` // boşsa herkes; IP veya CIDR
	IdleMinutes int      `json:"idle_minutes,omitempty"` // etkinlik yoksa oturumu kapat (0 = kapalı)
	KeepAwake   bool     `json:"keep_awake,omitempty"`   // gelen oturum süresince ekran açık kalsın
}

// Normalize geçersiz değerleri varsayılana çeker.
func (p *Policy) Normalize() {
	switch p.PassMode {
	case "temp", "perm":
	default:
		p.PassMode = "both"
	}
	switch p.TempLen {
	case 6, 8, 10:
	default:
		p.TempLen = 8
	}
	if p.IdleMinutes < 0 || p.IdleMinutes > 24*60 {
		p.IdleMinutes = 0
	}
	var ips []string
	for _, s := range p.IPWhitelist {
		if s = strings.TrimSpace(s); s != "" {
			ips = append(ips, s)
		}
	}
	p.IPWhitelist = ips
}

// IPAllowed istemci IP'sinin beyaz listeye uyup uymadığını söyler (liste boşsa her IP).
func (p *Policy) IPAllowed(ip string) bool {
	if len(p.IPWhitelist) == 0 {
		return true
	}
	addr := net.ParseIP(strings.Trim(ip, "[]"))
	if addr == nil {
		return false
	}
	for _, e := range p.IPWhitelist {
		if strings.Contains(e, "/") {
			if _, n, err := net.ParseCIDR(e); err == nil && n.Contains(addr) {
				return true
			}
		} else if a := net.ParseIP(e); a != nil && a.Equal(addr) {
			return true
		}
	}
	return false
}

// ValidWhitelistEntry ayar ekranında girilen bir satırı denetler.
func ValidWhitelistEntry(s string) bool {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "/") {
		_, _, err := net.ParseCIDR(s)
		return err == nil
	}
	return net.ParseIP(s) != nil
}

// CredsFor politikaya göre kabul edilecek parolaları seçer.
func CredsFor(p Policy, temp, perm []Cred) []Cred {
	p.Normalize()
	switch p.PassMode {
	case "temp":
		return temp
	case "perm":
		return perm
	}
	return append(append([]Cred{}, temp...), perm...)
}
