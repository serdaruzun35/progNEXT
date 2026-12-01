package win

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Panoya konan dosya listesini Windows'un kendi okuyucusu (PowerShell / .NET) görebiliyor mu.
// Gerçek panoyu değiştirir: yalnızca PROGNEXT_PANO_TEST=1 iken çalışır.
func TestClipboardFilesInterop(t *testing.T) {
	if os.Getenv("PROGNEXT_PANO_TEST") != "1" {
		t.Skip("PROGNEXT_PANO_TEST=1 değil")
	}
	prev, _ := ClipboardText()
	defer func() {
		if prev != "" {
			SetClipboardText(prev)
		}
	}()
	d := t.TempDir()
	a, b := filepath.Join(d, "a.txt"), filepath.Join(d, "Klasör B")
	os.WriteFile(a, []byte("x"), 0644)
	os.Mkdir(b, 0755)
	if err := SetClipboardFiles([]string{a, b}); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("powershell", "-NoProfile", "-STA", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.Clipboard]::GetFileDropList() | % { $_ }; [System.Windows.Forms.Clipboard]::GetData('Preferred DropEffect').ReadByte()").Output()
	if err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(string(out), "\r", "")
	t.Logf("Windows okudu:\n%s", s)
	if !strings.Contains(s, a) || !strings.Contains(s, b) || !strings.HasSuffix(strings.TrimSpace(s), "1") {
		t.Fatal("Windows pano dosya listesini veya 'kopyala' işaretini okuyamadı")
	}
}
