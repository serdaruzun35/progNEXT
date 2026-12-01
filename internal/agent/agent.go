package agent

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"prognext/internal/netx"
	"prognext/internal/proto"
	"prognext/internal/srvproto"
)

// Incoming sunucudan gelen bağlantı isteği.
type Incoming struct {
	Session    string
	Token      string
	ClientIP   string
	ClientName string
	ClientUser string
	WTS        uint32 // istenen Windows oturumu (0 = etkin konsol)
	// Ctl bağlantı panelinden oturumu yönetmek için (yalnızca bu süreçte çalışan oturumlar)
	Ctl *Control `json:"-"`
	// Event oturum olayını (ör. dosya aktarımı) sunucunun panel günlüğüne bildirir; nil olabilir.
	Event func(kind, action, detail string) `json:"-"`
	// Doğrudan bağlantı bileti ve dinleyici (sunucu bilet verdiyse)
	DirectToken string          `json:"-"`
	Direct      *DirectListener `json:"-"`
}

// Agent sunucuya kalıcı bağlı kalır ve gelen istekleri Handle'a iletir.
type Agent struct {
	Cfg     *Config
	Service bool
	// Direct nil değilse doğrudan (P2P) bağlantılar kabul edilir; adresleri sunucuya bildirilir.
	Direct *DirectListener

	// Handle her gelen istek için ayrı goroutine'de çağrılır; kimlik doğrulama sonucunu
	// report ile (bir kez) sunucuya bildirir.
	Handle func(ctx context.Context, in Incoming, report func(ok bool, reason string))

	// OnStatus durum değişikliklerinde çağrılır.
	OnStatus func(id string, online bool, err error)

	mu   sync.Mutex
	last error
}

func (a *Agent) status(online bool, err error) {
	if a.OnStatus != nil {
		a.OnStatus(a.Cfg.ID, online, err)
	}
}

// Run bağlam iptal edilene kadar sunucuya bağlanmayı sürdürür.
func (a *Agent) Run(ctx context.Context) {
	backoff := time.Second
	for ctx.Err() == nil {
		if a.Cfg.Server == "" {
			a.status(false, errors.New("sunucu adresi ayarlanmadı"))
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}
		start := time.Now()
		err := a.once(ctx)
		if ctx.Err() != nil {
			return
		}
		a.status(false, err)
		log.Printf("sunucu bağlantısı kesildi: %v", err)
		if time.Since(start) > time.Minute {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (a *Agent) once(ctx context.Context) error {
	c, id, err := register(ctx, a.Cfg, a.Service, a.Direct)
	if err != nil {
		return err
	}
	defer c.CloseNow()
	if a.Cfg.ID != id {
		a.Cfg.ID = id
		a.Cfg.Save()
	}
	log.Printf("sunucuya bağlandı, ID %s", id)
	a.status(true, nil)

	var wmu sync.Mutex
	for {
		var m srvproto.Msg
		if err := wsjson.Read(ctx, c, &m); err != nil {
			return err
		}
		if m.Type != "incoming" {
			continue
		}
		in := Incoming{Session: m.Session, Token: m.Token, ClientIP: m.ClientIP, ClientName: m.ClientName, ClientUser: m.ClientUser, WTS: m.WTS}
		if a.Direct != nil && m.DirectToken != "" {
			in.Direct, in.DirectToken = a.Direct, m.DirectToken
		}
		go func() {
			var once sync.Once
			report := func(ok bool, reason string) {
				once.Do(func() {
					wmu.Lock()
					defer wmu.Unlock()
					wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
					defer cancel()
					wsjson.Write(wctx, c, srvproto.Msg{Type: "session_result", Session: in.Session, OK: ok, Error: reason})
				})
			}
			in.Event = func(kind, action, detail string) {
				wmu.Lock()
				defer wmu.Unlock()
				wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				wsjson.Write(wctx, c, srvproto.Msg{Type: "event", Session: in.Session, Kind: kind, Action: action, Detail: detail})
			}
			a.Handle(ctx, in, report)
		}()
	}
}

// DialRelay gelen istek için röle bağlantısını açar.
func DialRelay(ctx context.Context, cfg *Config, session, token string) (*netx.Conn, error) {
	srv := netx.Server{Addr: cfg.Server, Pin: cfg.Pin, Proxy: cfg.Proxy}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return srv.Dial(dctx, srvproto.PathRelay, url.Values{"session": {session}, "token": {token}}, nil)
}

// register sunucuya cihaz olarak bağlanır, imzayla kimliğini kanıtlar ve ID'yi alır.
func register(ctx context.Context, cfg *Config, service bool, direct *DirectListener) (*websocket.Conn, string, error) {
	srv := netx.Server{Addr: cfg.Server, Pin: cfg.Pin, Proxy: cfg.Proxy}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	conn, err := srv.Dial(dctx, srvproto.PathDevice, nil, nil)
	cancel()
	if err != nil {
		return nil, "", err
	}
	c := conn.C
	fail := func(err error) (*websocket.Conn, string, error) { c.CloseNow(); return nil, "", err }
	var ch srvproto.Msg
	if err := wsjson.Read(ctx, c, &ch); err != nil {
		return fail(err)
	}
	if ch.Type != "challenge" {
		return fail(fmt.Errorf("beklenmeyen sunucu mesajı: %s", ch.Type))
	}
	host, _ := os.Hostname()
	key := cfg.Key()
	hello := srvproto.Msg{
		Type:     "hello",
		PubKey:   key.Public().(ed25519.PublicKey),
		Sig:      ed25519.Sign(key, append([]byte(srvproto.DeviceSigPrefix), ch.Nonce...)),
		ID:       cfg.ID,
		Hostname: host,
		OS:       osVersion(),
		Version:  proto.Version,
		Service:  service,
	}
	if direct != nil {
		hello.Direct = direct.Candidates()
	}
	if err := wsjson.Write(ctx, c, hello); err != nil {
		return fail(err)
	}
	var reg srvproto.Msg
	if err := wsjson.Read(ctx, c, &reg); err != nil {
		return fail(err)
	}
	if reg.Type == "error" {
		return fail(errors.New(reg.Error))
	}
	if reg.Type != "registered" || reg.ID == "" {
		return fail(errors.New("kayıt başarısız"))
	}
	return c, reg.ID, nil
}

// ChangeID bu cihazın sunucudaki ID'sini değiştirir ve ayar dosyasına yazar
// (Ayarlar → Güvenlik → Kimlik → ID Değiştir). Açık ajan bağlantısı yeniden bağlanır.
func ChangeID(ctx context.Context, cfg *Config, service bool, newID string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c, _, err := register(ctx, cfg, service, nil)
	if err != nil {
		return err
	}
	defer c.Close(websocket.StatusNormalClosure, "")
	if err := wsjson.Write(ctx, c, srvproto.Msg{Type: "change_id", ID: newID}); err != nil {
		return err
	}
	for {
		var m srvproto.Msg
		if err := wsjson.Read(ctx, c, &m); err != nil {
			return err
		}
		switch m.Type {
		case "id_changed":
			cfg.ID = m.ID
			return cfg.Save()
		case "id_error":
			return errors.New(m.Error)
		}
	}
}
