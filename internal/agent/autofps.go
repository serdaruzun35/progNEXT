package agent

import (
	"sync"
	"time"
)

// fpsCtl kare hızını yönetir. Elle ayarlanmışsa o değeri, "otomatik"te (0) bağlantı hızına
// göre 2–30 arasında bir değeri kullanır.
//
// Otomatik mod iki ölçüye bakar (2 saniyelik pencerelerde):
//   - Onay gecikmesi: karenin gönderilmesinden istemcinin çizip onaylamasına kadar geçen süre.
//     Hat yavaşsa veya istemci yetişemiyorsa uzar.
//   - Atlanan kare oranı: önceki kareler onaylanmadığı için yakalanamayan karelerin oranı.
//
// Gecikme ya da atlama yüksekse hızı hemen düşürür (×0,7), hat rahatsa yavaşça yükseltir.
type fpsCtl struct {
	mu     sync.Mutex
	auto   bool
	manual int
	cur    float64
	sent   map[uint32]time.Time

	ticks, skipped int
	acks           int
	ackSum         time.Duration
	windowStart    time.Time
}

const (
	autoMinFPS   = 2
	autoMaxFPS   = 30
	autoStartFPS = 15
)

func newFPSCtl() *fpsCtl {
	return &fpsCtl{auto: true, cur: autoStartFPS, manual: autoStartFPS, sent: map[uint32]time.Time{}, windowStart: time.Now()}
}

// set 0 = otomatik, 1..30 = sabit.
func (c *fpsCtl) set(fps int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if fps <= 0 {
		if !c.auto {
			c.auto, c.cur = true, autoStartFPS
		}
		return
	}
	c.auto, c.manual = false, min(fps, autoMaxFPS)
}

// current şu an kullanılacak kare hızı.
func (c *fpsCtl) current() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.auto {
		return c.manual
	}
	return int(c.cur + 0.5)
}

func (c *fpsCtl) onSend(seq uint32) {
	c.mu.Lock()
	c.sent[seq] = time.Now()
	if len(c.sent) > 64 { // onaylanmayan eski kayıtları at
		for k, t := range c.sent {
			if time.Since(t) > 10*time.Second {
				delete(c.sent, k)
			}
		}
	}
	c.mu.Unlock()
}

func (c *fpsCtl) onAck(seq uint32) {
	c.mu.Lock()
	if t, ok := c.sent[seq]; ok {
		delete(c.sent, seq)
		c.acks++
		c.ackSum += time.Since(t)
	}
	c.mu.Unlock()
}

// onTick her yakalama zamanında çağrılır; skipped: önceki kareler beklendiği için atlandı.
func (c *fpsCtl) onTick(skipped bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ticks++
	if skipped {
		c.skipped++
	}
	if !c.auto || time.Since(c.windowStart) < 2*time.Second {
		return
	}
	c.adjust()
	c.ticks, c.skipped, c.acks, c.ackSum = 0, 0, 0, 0
	c.windowStart = time.Now()
}

// adjust kilit altında çağrılır.
func (c *fpsCtl) adjust() {
	if c.ticks == 0 {
		return
	}
	skipRatio := float64(c.skipped) / float64(c.ticks)
	var avg time.Duration
	if c.acks > 0 {
		avg = c.ackSum / time.Duration(c.acks)
	}
	switch {
	case skipRatio > 0.25 || avg > 250*time.Millisecond:
		c.cur *= 0.7
	case c.acks == 0:
		// ekran değişmiyor, bilgi yok: olduğu gibi kal
	case skipRatio < 0.05 && avg < 100*time.Millisecond:
		c.cur += 3
	case skipRatio < 0.10 && avg < 160*time.Millisecond:
		c.cur++
	}
	c.cur = max(autoMinFPS, min(autoMaxFPS, c.cur))
}
