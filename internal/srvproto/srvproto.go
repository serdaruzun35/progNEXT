// Package srvproto, ajan/istemci ile sunucu arasındaki (şifresiz kısım, TLS içinde) JSON mesajları.
package srvproto

const (
	PathDevice  = "/ws/device"  // ajan kalıcı kontrol bağlantısı
	PathConnect = "/ws/connect" // istemci: ?target=ID
	PathRelay   = "/ws/relay"   // ajan: ?session=..&token=..

	PathClientLogin = "/api/client/login"
	PathClientBook  = "/api/client/book"
)

// DeviceSigPrefix, kayıt sırasında imzalanan nonce'un önüne eklenir.
const DeviceSigPrefix = "UE1-dev"

type Msg struct {
	Type string `json:"type"`

	// challenge
	Nonce []byte `json:"nonce,omitempty"`

	// hello
	PubKey   []byte `json:"pubkey,omitempty"`
	Sig      []byte `json:"sig,omitempty"`
	ID       string `json:"id,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	OS       string `json:"os,omitempty"`
	Version  string `json:"version,omitempty"`
	Service  bool   `json:"service,omitempty"`

	// incoming / session_result
	Session    string `json:"session,omitempty"`
	Token      string `json:"token,omitempty"`
	ClientIP   string `json:"client_ip,omitempty"`
	ClientName string `json:"client_name,omitempty"`
	ClientUser string `json:"client_user,omitempty"`
	WTS        uint32 `json:"wts,omitempty"` // istenen Windows oturumu (RDP); 0 = konsol
	OK         bool   `json:"ok,omitempty"`
	Error      string `json:"error,omitempty"`

	// Doğrudan (P2P) bağlantı: hello'da ajanın yerel adresleri; incoming / peer'de bir kerelik bilet
	Direct      []string `json:"direct,omitempty"`
	DirectToken string   `json:"direct_token,omitempty"`

	// event: oturum sırasında olan, panel günlüğüne yazılacak olay (ör. dosya aktarımı)
	Kind   string `json:"kind,omitempty"`
	Action string `json:"action,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// BookEntry istemci adres defteri satırı.
type BookEntry struct {
	ID       string `json:"id"`
	Alias    string `json:"alias"`
	Hostname string `json:"hostname"`
	Group    string `json:"group"`
	Online   bool   `json:"online"`
	LastSeen int64  `json:"last_seen"`
}
