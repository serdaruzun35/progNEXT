package win

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"
)

// PROGNEXT_AUDIO_TEST=1 ile: 2 sn boyunca hoparlör sesini yakalar (ses çalmıyorsa parça gelmeyebilir).
func TestCaptureAudio(t *testing.T) {
	if os.Getenv("PROGNEXT_AUDIO_TEST") == "" {
		t.Skip("PROGNEXT_AUDIO_TEST ayarlı değil")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	// sınama sırasında bir sistem sesi çal
	go exec.Command("powershell", "-NoProfile", "-Command", `Start-Sleep -Milliseconds 500; (New-Object Media.SoundPlayer 'C:\Windows\Media\Alarm01.wav').PlaySync()`).Run()
	n, samples, peak := 0, 0, 0
	err := CaptureAudio(ctx, func(c AudioChunk) {
		n++
		samples += len(c.PCM)
		for _, v := range c.PCM {
			peak = max(peak, int(v), -int(v))
		}
		if n == 1 {
			t.Logf("hız %d, kanal %d", c.Rate, c.Channels)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d parça, %d örnek, tepe %d", n, samples, peak)
}
