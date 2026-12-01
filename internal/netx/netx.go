// Package netx, sunucuya TLS + WebSocket bağlantısı ve sertifika sabitlemeyi sağlar.
package netx

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// MaxMsg tek WebSocket mesajı için üst sınır.
const MaxMsg = 32 << 20

// CertFingerprint DER sertifikanın SHA-256 özeti (büyük harf hex, ':' ayrımsız).
func CertFingerprint(der []byte) string {
	s := sha256.Sum256(der)
	return strings.ToUpper(hex.EncodeToString(s[:]))
}

// NormalizeFP kullanıcının girdiği parmak izini (aralı/iki noktalı) sadeleştirir.
func NormalizeFP(fp string) string {
	r := strings.NewReplacer(":", "", " ", "", "-", "")
	return strings.ToUpper(r.Replace(strings.TrimSpace(fp)))
}

// UntrustedCertError sabitleme yokken doğrulanamayan sertifikayı bildirir.
type UntrustedCertError struct{ Fingerprint string }

func (e *UntrustedCertError) Error() string {
	return "sunucu sertifikası doğrulanamadı; parmak izi: " + e.Fingerprint
}

// TLSConfig: pin doluysa yalnızca o sertifika kabul edilir; boşsa normal CA doğrulaması.
func TLSConfig(host, pin string) *tls.Config {
	pin = NormalizeFP(pin)
	return &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // doğrulamayı aşağıda kendimiz yapıyoruz
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("sertifika yok")
			}
			fp := CertFingerprint(raw[0])
			if pin != "" {
				if fp != pin {
					return fmt.Errorf("sunucu sertifikası sabitlenmiş parmak iziyle uyuşmuyor (gelen %s)", fp)
				}
				return nil
			}
			certs := make([]*x509.Certificate, 0, len(raw))
			for _, r := range raw {
				c, err := x509.ParseCertificate(r)
				if err != nil {
					return err
				}
				certs = append(certs, c)
			}
			opts := x509.VerifyOptions{DNSName: host, Intermediates: x509.NewCertPool()}
			for _, c := range certs[1:] {
				opts.Intermediates.AddCert(c)
			}
			if _, err := certs[0].Verify(opts); err != nil {
				return &UntrustedCertError{Fingerprint: fp}
			}
			return nil
		},
	}
}

// Server sunucu adresi ("host:port") ve sabitlenmiş parmak izi.
type Server struct {
	Addr string
	Pin  string
}

func (s Server) host() string {
	h := s.Addr
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.HasSuffix(h, "]") {
		h = h[:i]
	}
	return strings.Trim(h, "[]")
}

func (s Server) addr() string {
	if !strings.Contains(s.Addr, ":") {
		return s.Addr + ":8443"
	}
	return s.Addr
}

// HTTPClient sabitlemeli HTTP istemcisi.
func (s Server) HTTPClient() *http.Client {
	return &http.Client{
		Timeout:   20 * time.Second,
		Transport: &http.Transport{TLSClientConfig: TLSConfig(s.host(), s.Pin), Proxy: http.ProxyFromEnvironment},
	}
}

// URL https adresi üretir.
func (s Server) URL(path string, q url.Values) string {
	u := url.URL{Scheme: "https", Host: s.addr(), Path: path}
	if q != nil {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// Dial sunucuya WebSocket bağlantısı açar.
func (s Server) Dial(ctx context.Context, path string, q url.Values, header http.Header) (*Conn, error) {
	u := url.URL{Scheme: "wss", Host: s.addr(), Path: path}
	if q != nil {
		u.RawQuery = q.Encode()
	}
	c, resp, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
		HTTPClient: s.HTTPClient(),
		HTTPHeader: header,
	})
	if err != nil {
		var ue *UntrustedCertError
		if errors.As(err, &ue) {
			return nil, ue
		}
		if resp != nil && resp.StatusCode >= 400 {
			return nil, fmt.Errorf("sunucu yanıtı %d: %s", resp.StatusCode, resp.Header.Get("X-Hata"))
		}
		return nil, err
	}
	c.SetReadLimit(MaxMsg)
	return &Conn{C: c}, nil
}

// Conn, e2e.Transport arayüzünü uygulayan WebSocket sarmalayıcı.
type Conn struct{ C *websocket.Conn }

func (c *Conn) ReadMsg(ctx context.Context) ([]byte, error) {
	_, b, err := c.C.Read(ctx)
	return b, err
}

func (c *Conn) WriteMsg(ctx context.Context, b []byte) error {
	return c.C.Write(ctx, websocket.MessageBinary, b)
}

func (c *Conn) Close() error { return c.C.Close(websocket.StatusNormalClosure, "") }

// Wrap mevcut bir websocket.Conn'u sarar.
func Wrap(c *websocket.Conn) *Conn {
	c.SetReadLimit(MaxMsg)
	return &Conn{C: c}
}
