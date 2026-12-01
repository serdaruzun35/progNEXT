package netx

// Doğrudan (P2P) bağlantı taşıyıcısı: TCP üzerinde uzunluk önekli mesajlar. Üzerinde aynı uçtan
// uca şifreli kanal (e2e) çalışır; sunucu yalnızca kimliği ve bir kerelik bileti dağıtır.

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

// MaxDirectMsg doğrudan bağlantıda tek mesajın üst sınırı.
const MaxDirectMsg = 32 << 20

// DirectMagic doğrudan bağlantıda istemcinin ilk çerçevesinin öneki (ardından bilet gelir).
const DirectMagic = "PNDIRECT1:"

// MsgConn TCP üzerinde mesaj çerçeveleme (u32 LE uzunluk + veri).
type MsgConn struct {
	C   net.Conn
	wmu sync.Mutex
	rmu sync.Mutex
}

func NewMsgConn(c net.Conn) *MsgConn {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
		tc.SetKeepAlive(true)
		tc.SetKeepAlivePeriod(15 * time.Second)
	}
	return &MsgConn{C: c}
}

// ReadMsg bir mesaj okur; ctx bitince bağlantı kapanır.
func (m *MsgConn) ReadMsg(ctx context.Context) ([]byte, error) {
	m.rmu.Lock()
	defer m.rmu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	m.C.SetReadDeadline(time.Time{}) // önceki iptalin bıraktığı süre sınırını kaldır
	stop := context.AfterFunc(ctx, func() { m.C.SetReadDeadline(time.Unix(1, 0)) })
	defer stop()
	var hdr [4]byte
	if _, err := io.ReadFull(m.C, hdr[:]); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	n := binary.LittleEndian.Uint32(hdr[:])
	if n > MaxDirectMsg {
		m.C.Close()
		return nil, errors.New("doğrudan bağlantı: mesaj çok büyük")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(m.C, b); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	return b, nil
}

// WriteMsg bir mesaj yazar (eşzamanlı çağrılar sıraya girer).
func (m *MsgConn) WriteMsg(ctx context.Context, b []byte) error {
	if len(b) > MaxDirectMsg {
		return errors.New("doğrudan bağlantı: mesaj çok büyük")
	}
	m.wmu.Lock()
	defer m.wmu.Unlock()
	if dl, ok := ctx.Deadline(); ok {
		m.C.SetWriteDeadline(dl)
	} else {
		m.C.SetWriteDeadline(time.Now().Add(60 * time.Second))
	}
	buf := make([]byte, 4+len(b))
	binary.LittleEndian.PutUint32(buf, uint32(len(b)))
	copy(buf[4:], b)
	_, err := m.C.Write(buf)
	return err
}

func (m *MsgConn) Close() error { return m.C.Close() }

// DialDirect adaylara (host:port) aynı anda bağlanmayı dener, ilk başarılı bağlantıda bileti
// gönderir ve ajanın onayını (OK) bekler. Hiçbiri olmazsa hata döner.
func DialDirect(ctx context.Context, candidates []string, ticket string, timeout time.Duration) (*MsgConn, string, error) {
	if len(candidates) == 0 {
		return nil, "", errors.New("aday adres yok")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type res struct {
		c    *MsgConn
		addr string
	}
	won := make(chan res, len(candidates))
	var wg sync.WaitGroup
	for _, a := range candidates {
		wg.Add(1)
		go func(addr string) {
			defer wg.Done()
			var d net.Dialer
			nc, err := d.DialContext(ctx, "tcp", addr)
			if err != nil {
				return
			}
			mc := NewMsgConn(nc)
			if err := mc.WriteMsg(ctx, []byte(DirectMagic+ticket)); err != nil {
				nc.Close()
				return
			}
			ok, err := mc.ReadMsg(ctx)
			if err != nil || string(ok) != "OK" {
				nc.Close()
				return
			}
			select {
			case won <- res{mc, addr}:
			default:
				nc.Close()
			}
		}(a)
	}
	go func() { wg.Wait(); close(won) }()
	select {
	case r, ok := <-won:
		if !ok {
			return nil, "", errors.New("doğrudan bağlantı kurulamadı")
		}
		cancel() // diğer denemeleri durdur
		// geç kalan başarılı bağlantıları kapat
		go func() {
			for x := range won {
				x.c.Close()
			}
		}()
		return r.c, r.addr, nil
	case <-ctx.Done():
		go func() {
			for x := range won {
				x.c.Close()
			}
		}()
		return nil, "", errors.New("doğrudan bağlantı zaman aşımı")
	}
}
