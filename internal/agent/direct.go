package agent

// Doğrudan (P2P) bağlantı: ajan bir TCP portu dinler (varsayılan 21118). Sunucu, bağlanmak
// isteyen istemciye ajanın yerel adreslerini ve bir kerelik bir bilet verir; aynı bileti ajana da
// gönderir. İstemci önce doğrudan bağlanmayı dener; olmazsa (farklı ağ, güvenlik duvarı) röle
// kullanılır. Kimlik doğrulama ve uçtan uca şifreleme iki yolda da aynıdır; röle bağlantısı açık
// kalır ve oturumun bitişi / sunucu günlüğü onunla izlenir.

import (
	"context"
	"encoding/hex"
	"errors"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"prognext/internal/e2e"
	"prognext/internal/netx"
)

// DefaultDirectPort doğrudan bağlantı için denenen ilk port.
const DefaultDirectPort = 21118

// DirectListener doğrudan bağlantıları kabul eder ve bilete göre bekleyen oturuma teslim eder.
type DirectListener struct {
	ln      net.Listener
	Port    int
	mu      sync.Mutex
	waiters map[string]chan *netx.MsgConn
}

// ListenDirect portu (doluysa sonraki 10 portu) dinlemeye başlar.
func ListenDirect(port int) (*DirectListener, error) {
	if port <= 0 {
		port = DefaultDirectPort
	}
	var ln net.Listener
	var err error
	for p := port; p < port+10; p++ {
		if ln, err = net.Listen("tcp", ":"+strconv.Itoa(p)); err == nil {
			break
		}
	}
	if err != nil {
		return nil, err
	}
	d := &DirectListener{ln: ln, Port: ln.Addr().(*net.TCPAddr).Port, waiters: map[string]chan *netx.MsgConn{}}
	go d.acceptLoop()
	log.Printf("doğrudan bağlantı portu: %d", d.Port)
	return d, nil
}

func (d *DirectListener) Close() { d.ln.Close() }

func (d *DirectListener) acceptLoop() {
	for {
		c, err := d.ln.Accept()
		if err != nil {
			return
		}
		go d.handshake(c)
	}
}

// handshake ilk çerçevedeki bileti denetler; bekleyen oturum varsa "OK" yazıp teslim eder.
func (d *DirectListener) handshake(c net.Conn) {
	mc := netx.NewMsgConn(c)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := mc.ReadMsg(ctx)
	if err != nil || len(b) <= len(netx.DirectMagic) || string(b[:len(netx.DirectMagic)]) != netx.DirectMagic {
		c.Close()
		return
	}
	ticket := string(b[len(netx.DirectMagic):])
	d.mu.Lock()
	ch := d.waiters[ticket]
	delete(d.waiters, ticket) // bilet tek kullanımlık
	d.mu.Unlock()
	if ch == nil {
		c.Close()
		return
	}
	if err := mc.WriteMsg(ctx, []byte("OK")); err != nil {
		c.Close()
		return
	}
	select {
	case ch <- mc:
	default:
		c.Close()
	}
}

// Expect bilet için gelecek doğrudan bağlantıyı bekleyen kanalı açar; ttl sonunda bilet silinir.
func (d *DirectListener) Expect(ticket string, ttl time.Duration) <-chan *netx.MsgConn {
	ch := make(chan *netx.MsgConn, 1)
	d.mu.Lock()
	d.waiters[ticket] = ch
	d.mu.Unlock()
	time.AfterFunc(ttl, func() { d.Forget(ticket) })
	return ch
}

// Forget bileti iptal eder.
func (d *DirectListener) Forget(ticket string) {
	d.mu.Lock()
	delete(d.waiters, ticket)
	d.mu.Unlock()
}

// Candidates bu bilgisayarın yerel IPv4 adresleri + port (sunucuya bildirilir).
func (d *DirectListener) Candidates() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || ip.IsLinkLocalUnicast() {
				continue
			}
			out = append(out, net.JoinHostPort(ip.String(), strconv.Itoa(d.Port)))
			if len(out) >= 8 {
				return out
			}
		}
	}
	return out
}

// ---- Oturum taşıyıcısı: röle ve doğrudan bağlantıdan hangisinden ilk mesaj gelirse ----

// SessionConn oturumun taşıyıcısı (e2e.Transport + Close).
type SessionConn interface {
	e2e.Transport
	Close() error
}

// firstWins istemcinin ilk mesajı (e2e merhabası) hangi bağlantıdan gelirse oturumu ona bağlar.
// Doğrudan yol seçilirse röle açık tutulur; röle kapanınca (istemci ayrıldı / sunucu kesti)
// oturum da kapanır.
type firstWins struct {
	base   context.Context // oturum boyunca geçerli bağlam (röle izleme için)
	relay  *netx.Conn
	direct <-chan *netx.MsgConn
	forget func()
	cur    SessionConn
	Direct bool
	onLost func()
}

func newFirstWins(base context.Context, relay *netx.Conn, direct <-chan *netx.MsgConn, forget func(), onLost func()) *firstWins {
	return &firstWins{base: base, relay: relay, direct: direct, forget: forget, onLost: onLost}
}

func (f *firstWins) ReadMsg(ctx context.Context) ([]byte, error) {
	if f.cur != nil {
		return f.cur.ReadMsg(ctx)
	}
	type rr struct {
		b   []byte
		err error
	}
	relayFirst := make(chan rr, 1)
	go func() {
		b, err := f.relay.ReadMsg(f.base)
		relayFirst <- rr{b, err}
	}()
	select {
	case r := <-relayFirst:
		f.forget()
		f.cur = f.relay
		return r.b, r.err
	case mc := <-f.direct:
		// Doğrudan yol: röle okuma süredursun; röle kapanırsa oturumu bitir
		f.cur, f.Direct = mc, true
		go func() {
			r := <-relayFirst
			if r.err == nil {
				// istemci röleden de mesaj gönderdiyse beklenmedik: yok say, okumaya devam et
				for {
					if _, err := f.relay.ReadMsg(f.base); err != nil {
						break
					}
				}
			}
			mc.Close()
			if f.onLost != nil {
				f.onLost()
			}
		}()
		return mc.ReadMsg(ctx)
	case <-ctx.Done():
		f.forget()
		return nil, ctx.Err()
	}
}

func (f *firstWins) WriteMsg(ctx context.Context, b []byte) error {
	if f.cur == nil {
		return errors.New("taşıyıcı henüz seçilmedi")
	}
	return f.cur.WriteMsg(ctx, b)
}

func (f *firstWins) Close() error {
	if f.cur != nil && f.cur != SessionConn(f.relay) {
		f.cur.Close()
	}
	f.forget()
	return f.relay.Close()
}

// sessionTransport gelen istek için taşıyıcıyı hazırlar: doğrudan bağlantı mümkünse firstWins.
func sessionTransport(ctx context.Context, relay *netx.Conn, in Incoming, onLost func()) SessionConn {
	if in.Direct == nil || in.DirectToken == "" {
		return relay
	}
	ch := in.Direct.Expect(in.DirectToken, 30*time.Second)
	return newFirstWins(ctx, relay, ch, func() { in.Direct.Forget(in.DirectToken) }, onLost)
}

// ---- Servis köprüsü: doğrudan bağlantı servise gelir, oturum yardımcı süreçte çalışır ----

const bridgeMagic = "PNBRIDGE1:"

type bridge struct{ addr, token string }

// startBridge servis tarafında röleyi açar, taşıyıcıyı (röle / doğrudan) hazırlar ve yardımcının
// bağlanacağı 127.0.0.1 portunu dinler; bağlantı gelince mesajları iki yöne aktarır.
func startBridge(ctx context.Context, in Incoming) (*bridge, error) {
	cfg, err := LoadConfig(ServiceConfigPath())
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := &bridge{addr: ln.Addr().String(), token: hex.EncodeToString(e2e.RandomBytes(16))}
	go func() {
		defer ln.Close()
		bctx, cancel := context.WithCancel(ctx)
		defer cancel()
		relay, err := DialRelay(bctx, cfg, in.Session, in.Token)
		if err != nil {
			log.Printf("köprü rölesi: %v", err)
			return
		}
		tr := sessionTransport(bctx, relay, in, cancel)
		defer tr.Close()
		ln.(*net.TCPListener).SetDeadline(time.Now().Add(60 * time.Second))
		var hc *netx.MsgConn
		for hc == nil {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mc := netx.NewMsgConn(c)
			hctx, hcancel := context.WithTimeout(bctx, 5*time.Second)
			m, err := mc.ReadMsg(hctx)
			hcancel()
			if err != nil || string(m) != bridgeMagic+b.token {
				c.Close()
				continue
			}
			hc = mc
		}
		defer hc.Close()
		go func() {
			for {
				m, err := hc.ReadMsg(bctx)
				if err != nil || tr.WriteMsg(bctx, m) != nil {
					cancel()
					return
				}
			}
		}()
		for {
			m, err := tr.ReadMsg(bctx)
			if err != nil || hc.WriteMsg(bctx, m) != nil {
				cancel()
				return
			}
		}
	}()
	return b, nil
}

// dialBridge yardımcı süreçte servisin yerel köprüsüne bağlanır.
func dialBridge(ctx context.Context, addr, token string) (*netx.MsgConn, error) {
	var d net.Dialer
	dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := d.DialContext(dctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	mc := netx.NewMsgConn(c)
	if err := mc.WriteMsg(dctx, []byte(bridgeMagic+token)); err != nil {
		c.Close()
		return nil, err
	}
	return mc, nil
}
