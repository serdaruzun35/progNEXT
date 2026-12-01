package totp

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

// RFC 6238 Ek B test vektörleri (SHA-1, anahtar "12345678901234567890"), son 6 hane.
func TestRFC6238(t *testing.T) {
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))
	for ts, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		got, err := Code(secret, time.Unix(ts, 0))
		if err != nil || got != want {
			t.Fatalf("%d: %s, beklenen %s (%v)", ts, got, want, err)
		}
	}
}

func TestVerify(t *testing.T) {
	s := NewSecret()
	now := time.Now()
	c, _ := Code(s, now)
	prev, _ := Code(s, now.Add(-30*time.Second))
	old, _ := Code(s, now.Add(-120*time.Second))
	if !Verify(s, c, now) || !Verify(s, prev, now) || !Verify(s, " "+c[:3]+" "+c[3:], now) {
		t.Fatal("geçerli kod reddedildi")
	}
	if old != c && Verify(s, old, now) {
		t.Fatal("eski kod kabul edildi")
	}
	if Verify(s, "12345", now) {
		t.Fatal("kısa kod kabul edildi")
	}
	if u := URI(s, "PC-1"); !strings.HasPrefix(u, "otpauth://totp/ProgNEXT:PC-1?") || !strings.Contains(u, "secret="+s) {
		t.Fatal(u)
	}
}
