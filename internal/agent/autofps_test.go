package agent

import (
	"testing"
	"time"
)

// sim: belirli onay gecikmesi ve atlama oranıyla birkaç 2 sn'lik pencere çalıştırır.
func sim(c *fpsCtl, windows int, ack time.Duration, skipEvery int) {
	for w := 0; w < windows; w++ {
		c.mu.Lock()
		c.windowStart = time.Now().Add(-3 * time.Second)
		c.acks, c.ackSum = 10, 10*ack
		c.mu.Unlock()
		for i := 1; i <= 20; i++ {
			c.onTick(skipEvery > 0 && i%skipEvery == 0)
		}
	}
}

func TestAutoFPS(t *testing.T) {
	c := newFPSCtl()
	if c.current() != autoStartFPS {
		t.Fatal("başlangıç")
	}
	sim(c, 10, 40*time.Millisecond, 0) // hızlı hat
	if got := c.current(); got != autoMaxFPS {
		t.Fatalf("hızlı hatta %d, beklenen %d", got, autoMaxFPS)
	}
	sim(c, 10, 600*time.Millisecond, 2) // yavaş hat: gecikme + yarı kare atlanıyor
	if got := c.current(); got != autoMinFPS {
		t.Fatalf("yavaş hatta %d, beklenen %d", got, autoMinFPS)
	}
	sim(c, 3, 130*time.Millisecond, 0) // orta: yavaş yükselir
	if got := c.current(); got <= autoMinFPS || got > autoMinFPS+3 {
		t.Fatalf("orta hatta %d", got)
	}
	c.set(5) // elle
	sim(c, 5, 10*time.Millisecond, 0)
	if c.current() != 5 {
		t.Fatal("elle ayar korunmadı")
	}
	c.set(0)
	if c.current() != autoStartFPS {
		t.Fatal("otomatiğe dönüş")
	}
}
