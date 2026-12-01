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
}

// Agent sunucuya kalıcı bağlı kalır ve gelen istekleri Handle'a iletir.
type Agent struct {
	Cfg     *Config
	Service bool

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
	srv := netx.Server{Addr: a.Cfg.Server, Pin: a.Cfg.Pin, Proxy: a.Cfg.Proxy}
	dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	conn, err := srv.Dial(dctx, srvproto.PathDevice, nil, nil)
	cancel()
	if err != nil {
		return err
	}
	c := conn.C
	defer c.CloseNow()

	var ch srvproto.Msg
	if err := wsjson.Read(ctx, c, &ch); err != nil {
		return err
	}
	if ch.Type != "challenge" {
		return fmt.Errorf("beklenmeyen sunucu mesajı: %s", ch.Type)
	}
	host, _ := os.Hostname()
	key := a.Cfg.Key()
	hello := srvproto.Msg{
		Type:     "hello",
		PubKey:   key.Public().(ed25519.PublicKey),
		Sig:      ed25519.Sign(key, append([]byte(srvproto.DeviceSigPrefix), ch.Nonce...)),
		ID:       a.Cfg.ID,
		Hostname: host,
		OS:       osVersion(),
		Version:  proto.Version,
		Service:  a.Service,
	}
	if err := wsjson.Write(ctx, c, hello); err != nil {
		return err
	}
	var reg srvproto.Msg
	if err := wsjson.Read(ctx, c, &reg); err != nil {
		return err
	}
	if reg.Type == "error" {
		return errors.New(reg.Error)
	}
	if reg.Type != "registered" || reg.ID == "" {
		return errors.New("kayıt başarısız")
	}
	if a.Cfg.ID != reg.ID {
		a.Cfg.ID = reg.ID
		a.Cfg.Save()
	}
	log.Printf("sunucuya bağlandı, ID %s", reg.ID)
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
		in := Incoming{Session: m.Session, Token: m.Token, ClientIP: m.ClientIP, ClientName: m.ClientName, ClientUser: m.ClientUser}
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
