package server

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"prognext/internal/e2e"
	"prognext/internal/srvproto"
)

type deviceConn struct {
	id   string
	conn *websocket.Conn
	send chan srvproto.Msg
	done chan struct{}
	// doğrudan (P2P) bağlantı adayları: ajanın bildirdiği yerel adresler + sunucunun gördüğü IP
	direct []string
}

type pending struct {
	token  string
	target string
	logID  int64
	agent  chan *websocket.Conn
	// panel günlükleri için bağlanan taraf
	ip, client, user string
}

type Server struct {
	DB          *DB
	Fingerprint string
	Version     string

	mu       sync.Mutex
	online   map[string]*deviceConn
	sessions map[string]*pending

	limiter *limiter
	upd     *updateStore
}

func New(db *DB, fp, version string) *Server {
	s := &Server{
		DB:          db,
		Fingerprint: fp,
		Version:     version,
		online:      map[string]*deviceConn{},
		sessions:    map[string]*pending{},
		limiter:     newLimiter(),
	}
	go s.retentionLoop()
	return s
}

func (s *Server) IsOnline(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.online[id]
	return ok
}

func (s *Server) OnlineCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.online)
}

// Kick bir cihazın bağlantısını keser (engelleme/silme sonrası).
func (s *Server) Kick(id string) {
	s.mu.Lock()
	d := s.online[id]
	s.mu.Unlock()
	if d != nil {
		d.conn.Close(websocket.StatusPolicyViolation, "cihaz engellendi veya silindi")
	}
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func httpErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("X-Hata", msg)
	http.Error(w, msg, code)
}

// ---- Ajan kontrol bağlantısı ----

func (s *Server) handleDevice(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.allow("dev:"+ip, 30, time.Minute) {
		httpErr(w, http.StatusTooManyRequests, "çok fazla istek")
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(64 << 10)
	defer c.CloseNow()
	ctx := r.Context()

	nonce := e2e.RandomBytes(32)
	hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := wsjson.Write(hctx, c, srvproto.Msg{Type: "challenge", Nonce: nonce}); err != nil {
		return
	}
	var hello srvproto.Msg
	if err := wsjson.Read(hctx, c, &hello); err != nil || hello.Type != "hello" {
		return
	}
	if len(hello.PubKey) != ed25519.PublicKeySize ||
		!ed25519.Verify(hello.PubKey, append([]byte(srvproto.DeviceSigPrefix), nonce...), hello.Sig) {
		wsjson.Write(hctx, c, srvproto.Msg{Type: "error", Error: "imza geçersiz"})
		return
	}
	dev, err := s.DB.RegisterDevice(hello.PubKey, trim(hello.Hostname, 64), trim(hello.OS, 64), trim(hello.Version, 32), ip, hello.Service)
	if err != nil {
		log.Printf("cihaz kaydı hatası: %v", err)
		wsjson.Write(hctx, c, srvproto.Msg{Type: "error", Error: "sunucu hatası"})
		return
	}
	if dev.Blocked {
		wsjson.Write(hctx, c, srvproto.Msg{Type: "error", Error: "bu cihaz sunucuda engellendi"})
		return
	}
	if err := wsjson.Write(hctx, c, srvproto.Msg{Type: "registered", ID: dev.ID}); err != nil {
		return
	}

	dc := &deviceConn{id: dev.ID, conn: c, send: make(chan srvproto.Msg, 16), done: make(chan struct{}), direct: directCandidates(hello.Direct, ip)}
	s.mu.Lock()
	if old := s.online[dev.ID]; old != nil {
		old.conn.Close(websocket.StatusGoingAway, "başka bağlantı açıldı")
	}
	s.online[dev.ID] = dc
	s.mu.Unlock()
	log.Printf("cihaz çevrimiçi: %s (%s) %s", dev.ID, dev.Hostname, ip)

	defer func() {
		s.mu.Lock()
		if s.online[dev.ID] == dc {
			delete(s.online, dev.ID)
		}
		s.mu.Unlock()
		close(dc.done)
		s.DB.TouchDevice(dev.ID)
		log.Printf("cihaz çevrimdışı: %s", dev.ID)
	}()

	// Yazıcı + ping
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-dc.done:
				return
			case m := <-dc.send:
				wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				err := wsjson.Write(wctx, c, m)
				cancel()
				if err != nil {
					c.CloseNow()
					return
				}
			case <-t.C:
				pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
				err := c.Ping(pctx)
				cancel()
				if err != nil {
					c.CloseNow()
					return
				}
				s.DB.TouchDevice(dev.ID)
			}
		}
	}()

	for {
		var m srvproto.Msg
		if err := wsjson.Read(ctx, c, &m); err != nil {
			return
		}
		switch m.Type {
		case "change_id":
			reply := srvproto.Msg{Type: "id_changed", ID: m.ID}
			oldID := dev.ID
			if err := s.changeID(dev, dc, m.ID); err != nil {
				reply = srvproto.Msg{Type: "id_error", Error: err.Error()}
			} else {
				log.Printf("cihaz ID değişti: %s -> %s", oldID, m.ID)
			}
			select {
			case dc.send <- reply:
			case <-time.After(5 * time.Second):
			}
		case "session_result":
			s.mu.Lock()
			p := s.sessions[m.Session]
			s.mu.Unlock()
			if p != nil && p.target == dev.ID {
				if m.OK {
					s.DB.LogStatus(p.logID, "bağlandı", "")
				} else {
					s.DB.LogStatus(p.logID, "reddedildi", trim(m.Error, 200))
					if a := alarmFor(m.Error); a != "" {
						s.DB.AddEvent("alarm", dev.ID, peerName(p), p.ip, a, m.Error)
					}
				}
			}
		case "event":
			s.mu.Lock()
			p := s.sessions[m.Session]
			s.mu.Unlock()
			if p != nil && p.target == dev.ID && (m.Kind == "file") {
				s.DB.AddEvent(m.Kind, dev.ID, peerName(p), p.ip, trim(m.Action, 128), trim(m.Detail, 1000))
			}
		}
	}
}

// ---- İstemci bağlantısı ----

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	return ""
}

func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !s.limiter.allow("con:"+ip, 30, time.Minute) {
		httpErr(w, http.StatusTooManyRequests, "çok fazla bağlantı denemesi")
		return
	}
	target := strings.ReplaceAll(r.URL.Query().Get("target"), " ", "")
	user, _ := s.DB.TokenUser(bearer(r), "client")
	if user == nil && s.DB.Setting("require_login", "0") == "1" {
		httpErr(w, http.StatusUnauthorized, "bu sunucu bağlanmak için oturum açmayı gerektiriyor")
		return
	}
	dev, err := s.DB.DeviceByID(target)
	if err != nil || dev == nil {
		httpErr(w, http.StatusNotFound, "cihaz bulunamadı")
		return
	}
	if dev.Blocked {
		s.DB.AddEvent("alarm", dev.ID, trim(r.Header.Get("X-Client-Name"), 64), ip, "Engelli cihaza bağlanma denemesi", "")
		httpErr(w, http.StatusForbidden, "cihaz engelli")
		return
	}
	s.mu.Lock()
	dc := s.online[dev.ID]
	s.mu.Unlock()
	if dc == nil {
		httpErr(w, http.StatusServiceUnavailable, "cihaz çevrimdışı")
		return
	}
	username := ""
	if user != nil {
		username = user.Username
	}
	clientName := trim(r.Header.Get("X-Client-Name"), 64)

	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 30)
	defer c.CloseNow()
	ctx := r.Context()

	sid := hex.EncodeToString(e2e.RandomBytes(16))
	p := &pending{
		token:  hex.EncodeToString(e2e.RandomBytes(16)),
		target: dev.ID,
		agent:  make(chan *websocket.Conn, 1),
		ip:     ip, client: clientName, user: username,
	}
	p.logID = s.DB.LogStart(dev.ID, ip, clientName, username)
	s.mu.Lock()
	s.sessions[sid] = p
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.sessions, sid)
		s.mu.Unlock()
		s.DB.LogEnd(p.logID)
	}()

	// İstemci doğrudan bağlantıyı destekliyor ve ajan adres bildirdiyse bir kerelik bilet
	directToken := ""
	if r.URL.Query().Get("p2p") == "1" && len(dc.direct) > 0 {
		directToken = hex.EncodeToString(e2e.RandomBytes(16))
	}
	select {
	case dc.send <- srvproto.Msg{Type: "incoming", Session: sid, Token: p.token, ClientIP: ip, ClientName: clientName, ClientUser: username, WTS: wtsParam(r), DirectToken: directToken}:
	case <-time.After(5 * time.Second):
		s.DB.LogStatus(p.logID, "hata", "cihaza ulaşılamadı")
		c.Close(websocket.StatusTryAgainLater, "cihaza ulaşılamadı")
		return
	}

	var ac *websocket.Conn
	select {
	case ac = <-p.agent:
	case <-time.After(25 * time.Second):
		s.DB.LogStatus(p.logID, "hata", "cihaz yanıt vermedi")
		c.Close(websocket.StatusTryAgainLater, "cihaz yanıt vermedi")
		return
	case <-ctx.Done():
		return
	}
	defer ac.CloseNow()

	pm := srvproto.Msg{Type: "peer", PubKey: dev.PubKey, Hostname: dev.Hostname, ID: dev.ID}
	if directToken != "" {
		pm.Direct, pm.DirectToken = dc.direct, directToken
	}
	peer, _ := json.Marshal(pm)
	if err := c.Write(ctx, websocket.MessageText, peer); err != nil {
		return
	}
	pipe(ctx, c, ac)
}

func (s *Server) handleRelay(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.mu.Lock()
	p := s.sessions[q.Get("session")]
	s.mu.Unlock()
	if p == nil || p.token != q.Get("token") {
		httpErr(w, http.StatusNotFound, "oturum bulunamadı")
		return
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(1 << 30)
	select {
	case p.agent <- c:
	default:
		c.Close(websocket.StatusPolicyViolation, "oturum zaten bağlı")
		return
	}
	// Bağlantı ele geçirildi (hijack); ömrünü handleConnect'teki pipe yönetir.
}

// pipe iki websocket arasında mesajları taşır; biri kapanınca ikisini de kapatır.
func pipe(ctx context.Context, a, b *websocket.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cp := func(dst, src *websocket.Conn) {
		defer cancel()
		for {
			typ, rd, err := src.Reader(ctx)
			if err != nil {
				return
			}
			wr, err := dst.Writer(ctx, typ)
			if err != nil {
				return
			}
			if _, err := copyBuf(wr, rd); err != nil {
				return
			}
			if err := wr.Close(); err != nil {
				return
			}
		}
	}
	go cp(a, b)
	go cp(b, a)
	<-ctx.Done()
	a.Close(websocket.StatusNormalClosure, "")
	b.Close(websocket.StatusNormalClosure, "")
}

func trim(s string, n int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > n {
		return string([]rune(s)[:n])
	}
	return s
}

// ---- Basit hız sınırlayıcı ----

type limiter struct {
	mu sync.Mutex
	m  map[string][]time.Time
}

func newLimiter() *limiter { return &limiter{m: map[string][]time.Time{}} }

func (l *limiter) allow(key string, max int, per time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	nowT := time.Now()
	ts := l.m[key]
	keep := ts[:0]
	for _, t := range ts {
		if nowT.Sub(t) < per {
			keep = append(keep, t)
		}
	}
	if len(keep) >= max {
		l.m[key] = keep
		return false
	}
	l.m[key] = append(keep, nowT)
	if len(l.m) > 10000 {
		l.m = map[string][]time.Time{}
	}
	return true
}

// count, son "per" süresindeki deneme sayısı (kaydetmeden).
func (l *limiter) count(key string, per time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, t := range l.m[key] {
		if time.Since(t) < per {
			n++
		}
	}
	return n
}

var errUnauthorized = errors.New("yetkisiz")

// ValidDeviceID özel ID kuralları: 6-16 karakter, harf/rakam/_/-, harf veya rakamla başlar.
func ValidDeviceID(id string) bool {
	if len(id) < 6 || len(id) > 16 {
		return false
	}
	for i, r := range id {
		ok := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (i > 0 && (r == '_' || r == '-'))
		if !ok {
			return false
		}
	}
	return true
}

// changeID bağlı cihazın ID'sini değiştirir (Ayarlar → Güvenlik → Kimlik → ID Değiştir).
func (s *Server) changeID(dev *Device, dc *deviceConn, newID string) error {
	if !ValidDeviceID(newID) {
		return errors.New("ID 6-16 karakter olmalı; harf, rakam, _ ve - kullanılabilir")
	}
	if newID == dev.ID {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.DB.ChangeDeviceID(dev.ID, newID); err != nil {
		return err
	}
	if s.online[dev.ID] == dc {
		delete(s.online, dev.ID)
	}
	s.online[newID] = dc
	dc.id, dev.ID = newID, newID
	return nil
}

// wtsParam istemcinin istediği Windows oturum numarası (?wts=).
func wtsParam(r *http.Request) uint32 {
	n, err := strconv.ParseUint(r.URL.Query().Get("wts"), 10, 32)
	if err != nil {
		return 0
	}
	return uint32(n)
}

// alarmFor reddedilen bağlantının güvenlik uyarısı olup olmadığını söyler.
func alarmFor(reason string) string {
	r := strings.ToLower(reason)
	switch {
	case strings.Contains(r, "parola hatalı"):
		return "Hatalı cihaz parolası"
	case strings.Contains(r, "2fa"):
		return "Hatalı iki faktörlü doğrulama kodu"
	case strings.Contains(r, "ip izinli değil"):
		return "İzinsiz IP adresinden bağlantı"
	case strings.Contains(r, "geçici kilit"):
		return "Çok fazla hatalı deneme (kilit)"
	}
	return ""
}

func peerName(p *pending) string {
	n := p.client
	if p.user != "" {
		if n != "" {
			n += " / "
		}
		n += p.user
	}
	return n
}

// directCandidates ajanın bildirdiği adresleri doğrular (en fazla 8, host:port) ve sunucunun
// gördüğü (genel) IP'yi aynı portla sona ekler (port yönlendirmesi yapılmışsa işe yarar).
func directCandidates(list []string, seenIP string) []string {
	var out []string
	port := ""
	for _, a := range list {
		h, p, err := net.SplitHostPort(a)
		if err != nil || net.ParseIP(h) == nil || len(out) >= 8 {
			continue
		}
		if n, err := strconv.Atoi(p); err != nil || n <= 0 || n > 65535 {
			continue
		}
		if port == "" {
			port = p
		}
		out = append(out, net.JoinHostPort(h, p))
	}
	if port != "" && net.ParseIP(seenIP) != nil {
		pub := net.JoinHostPort(seenIP, port)
		if !slices.Contains(out, pub) {
			out = append(out, pub)
		}
	}
	return out
}
