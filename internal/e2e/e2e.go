// Package e2e, istemci ile ajan arasında uçtan uca şifreli kanal kurar.
// Sunucu yalnızca şifreli baytları aktarır; içeriği ve parolayı göremez.
//
// El sıkışma:
//
//	İ -> A : "UE1" | istemciEph(32)
//	A -> İ : ajanEph(32) | ajanKimlik(32, Ed25519) | imza(64)
//	imza = Ed25519(ajanKimlik, "UE1-hs" | istemciEph | ajanEph)
//	th   = SHA256("UE1" | istemciEph | ajanEph | ajanKimlik)
//	anahtarlar = HKDF-SHA256(X25519(eph), th, "c2a"/"a2c")
//
// Sonraki her mesaj ChaCha20-Poly1305 ile, 64 bit sayaçlı nonce ile şifrelenir.
package e2e

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/hkdf"
)

var magic = []byte("UE1")

// Transport, mesaj tabanlı (websocket gibi) bir taşıyıcı.
type Transport interface {
	ReadMsg(ctx context.Context) ([]byte, error)
	WriteMsg(ctx context.Context, b []byte) error
}

// Channel şifreli kanal.
type Channel struct {
	t        Transport
	send     cipherState
	recv     cipherState
	wmu      sync.Mutex
	TH       []byte            // el sıkışma özeti (parola kanıtında kullanılır)
	PeerKey  ed25519.PublicKey // ajan kimliği (istemci tarafında)
}

type cipherState struct {
	aead interface {
		Seal(dst, nonce, plaintext, additionalData []byte) []byte
		Open(dst, nonce, ciphertext, additionalData []byte) ([]byte, error)
		NonceSize() int
	}
	ctr uint64
}

func (c *cipherState) nonce() []byte {
	n := make([]byte, chacha20poly1305.NonceSize)
	binary.LittleEndian.PutUint64(n[4:], c.ctr)
	c.ctr++
	return n
}

func newKeyPair() (priv, pub []byte, err error) {
	priv = make([]byte, 32)
	if _, err = io.ReadFull(rand.Reader, priv); err != nil {
		return
	}
	pub, err = curve25519.X25519(priv, curve25519.Basepoint)
	return
}

func deriveKeys(shared, th []byte) (c2a, a2c []byte, err error) {
	c2a = make([]byte, 32)
	a2c = make([]byte, 32)
	if _, err = io.ReadFull(hkdf.New(sha256.New, shared, th, []byte("c2a")), c2a); err != nil {
		return
	}
	_, err = io.ReadFull(hkdf.New(sha256.New, shared, th, []byte("a2c")), a2c)
	return
}

func transcript(ce, ae, id []byte) []byte {
	h := sha256.New()
	h.Write(magic)
	h.Write(ce)
	h.Write(ae)
	h.Write(id)
	return h.Sum(nil)
}

func sigMsg(ce, ae []byte) []byte {
	return bytes.Join([][]byte{[]byte("UE1-hs"), ce, ae}, nil)
}

// ClientHandshake istemci tarafı. expectKey boş değilse ajanın kimliği bununla eşleşmeli.
func ClientHandshake(ctx context.Context, t Transport, expectKey ed25519.PublicKey) (*Channel, error) {
	priv, pub, err := newKeyPair()
	if err != nil {
		return nil, err
	}
	if err := t.WriteMsg(ctx, append(append([]byte{}, magic...), pub...)); err != nil {
		return nil, err
	}
	m, err := t.ReadMsg(ctx)
	if err != nil {
		return nil, err
	}
	if len(m) != 32+32+64 {
		return nil, errors.New("e2e: geçersiz el sıkışma yanıtı")
	}
	ae, id, sig := m[:32], m[32:64], m[64:]
	if len(expectKey) > 0 && !bytes.Equal(expectKey, id) {
		return nil, errors.New("e2e: karşı tarafın kimlik anahtarı beklenenle uyuşmuyor")
	}
	if !ed25519.Verify(ed25519.PublicKey(id), sigMsg(pub, ae), sig) {
		return nil, errors.New("e2e: imza doğrulanamadı")
	}
	shared, err := curve25519.X25519(priv, ae)
	if err != nil {
		return nil, err
	}
	th := transcript(pub, ae, id)
	c2a, a2c, err := deriveKeys(shared, th)
	if err != nil {
		return nil, err
	}
	return newChannel(t, c2a, a2c, th, ed25519.PublicKey(append([]byte{}, id...)))
}

// AgentHandshake ajan tarafı.
func AgentHandshake(ctx context.Context, t Transport, identity ed25519.PrivateKey) (*Channel, error) {
	m, err := t.ReadMsg(ctx)
	if err != nil {
		return nil, err
	}
	if len(m) != 3+32 || !bytes.Equal(m[:3], magic) {
		return nil, errors.New("e2e: geçersiz istemci merhabası")
	}
	ce := m[3:]
	priv, pub, err := newKeyPair()
	if err != nil {
		return nil, err
	}
	id := identity.Public().(ed25519.PublicKey)
	sig := ed25519.Sign(identity, sigMsg(ce, pub))
	if err := t.WriteMsg(ctx, bytes.Join([][]byte{pub, id, sig}, nil)); err != nil {
		return nil, err
	}
	shared, err := curve25519.X25519(priv, ce)
	if err != nil {
		return nil, err
	}
	th := transcript(ce, pub, id)
	c2a, a2c, err := deriveKeys(shared, th)
	if err != nil {
		return nil, err
	}
	return newChannel(t, a2c, c2a, th, nil)
}

func newChannel(t Transport, sendKey, recvKey, th []byte, peer ed25519.PublicKey) (*Channel, error) {
	s, err := chacha20poly1305.New(sendKey)
	if err != nil {
		return nil, err
	}
	r, err := chacha20poly1305.New(recvKey)
	if err != nil {
		return nil, err
	}
	return &Channel{t: t, send: cipherState{aead: s}, recv: cipherState{aead: r}, TH: th, PeerKey: peer}, nil
}

// Send düz metni şifreleyip gönderir (eşzamanlı çağrılabilir).
func (c *Channel) Send(ctx context.Context, plain []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	ct := c.send.aead.Seal(nil, c.send.nonce(), plain, nil)
	return c.t.WriteMsg(ctx, ct)
}

// Recv tek bir goroutine'den çağrılmalıdır.
func (c *Channel) Recv(ctx context.Context) ([]byte, error) {
	m, err := c.t.ReadMsg(ctx)
	if err != nil {
		return nil, err
	}
	pt, err := c.recv.aead.Open(nil, c.recv.nonce(), m, nil)
	if err != nil {
		return nil, fmt.Errorf("e2e: şifre çözülemedi: %w", err)
	}
	return pt, nil
}

// ---- Parola ----

// Argon2id parametreleri (ajan önerir, istemci üst sınır uygular).
const (
	ArgonT    = 3
	ArgonM    = 32 * 1024 // KiB
	ArgonP    = 1
	MaxArgonM = 256 * 1024
	MaxArgonT = 10
)

// PasswordKey parola + tuzdan anahtar türetir.
func PasswordKey(password string, salt []byte, t, m uint32, p uint8) []byte {
	return argon2.IDKey([]byte(password), salt, t, m, p, 32)
}

// Proof parola anahtarını oturuma bağlar; araya giren taraf başka oturumda kullanamaz.
func Proof(key, th []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte("UE1-auth"))
	h.Write(th)
	return h.Sum(nil)
}

func ProofEqual(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }

// RandomBytes kriptografik rastgele bayt.
func RandomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		panic(err)
	}
	return b
}

// Fingerprint bir Ed25519 açık anahtarının kısa gösterimi.
func Fingerprint(pub []byte) string {
	s := sha256.Sum256(pub)
	return fmt.Sprintf("%X", s[:8])
}
