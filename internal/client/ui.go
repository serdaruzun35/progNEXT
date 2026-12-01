package client

import (
	"context"
	"embed"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/coder/websocket"
	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"

	"prognext/internal/e2e"
	"prognext/internal/win"
)

//go:embed web
var webFS embed.FS

// Serve yerel arayüz sunucusunu 127.0.0.1 üzerinde rastgele portta ve gizli yol önekiyle başlatır.
// Dönen adres, gizli öneki içeren temel URL'dir (sonunda / ile).
func Serve(h http.Handler) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	secret := hex.EncodeToString(e2e.RandomBytes(16))
	prefix := "/s/" + secret
	host := ln.Addr().String()
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// DNS yeniden bağlama ve başka yerel süreçlere karşı: Host ve gizli önek denetimi
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.StripPrefix(prefix, h).ServeHTTP(w, r)
	})
	go http.Serve(ln, wrapped)
	return "http://" + host + prefix + "/", nil
}

func staticFiles() http.Handler {
	sub, _ := fs.Sub(webFS, "web")
	return http.FileServer(http.FS(sub))
}

// OpenWindow WebView2 penceresi açar ve kapanana kadar bekler.
// WebView2 yoksa varsayılan tarayıcıda açar ve ok=false döner.
func OpenWindow(title, url string, w, h uint, onClose func()) bool {
	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "ProgNEXT", "WebView2")
	wv := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     os.Getenv("PROGNEXT_DEBUG") != "",
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  title,
			Width:  w,
			Height: h,
			IconId: 1,
			Center: true,
		},
	})
	if wv == nil {
		OpenBrowser(url)
		return false
	}
	defer wv.Destroy()
	wv.Bind("pencereBasligi", func(t string) { wv.SetTitle(t) })
	wv.Bind("tamEkran", func() bool { return win.ToggleFullscreen(uintptr(wv.Window())) })
	wv.Navigate(url)
	wv.Run()
	if onClose != nil {
		onClose()
	}
	return true
}

// OpenBrowser varsayılan tarayıcıda açar.
func OpenBrowser(url string) {
	verb, _ := windows.UTF16PtrFromString("open")
	u, _ := windows.UTF16PtrFromString(url)
	windows.ShellExecute(0, verb, u, nil, nil, windows.SW_SHOWNORMAL)
}

// ViewerHandler görüntüleyici arayüzünü ve köprü websocket'ini sunar.
func ViewerHandler(v *Viewer) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", staticFiles())
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{r.Host}})
		if err != nil {
			return
		}
		c.SetReadLimit(1 << 20)
		v.uiMu.Lock()
		if v.ui != nil {
			v.ui.CloseNow()
		}
		v.ui = c
		early := v.early
		v.early = nil
		for _, b := range early {
			c.Write(r.Context(), websocket.MessageText, b)
		}
		v.uiMu.Unlock()
		v.toUI(uiMsg{"t": "hello", "id": v.TargetID})
		ctx := context.Background()
		for {
			_, b, err := c.Read(ctx)
			if err != nil {
				v.uiMu.Lock()
				if v.ui == c {
					v.ui = nil
				}
				v.uiMu.Unlock()
				return
			}
			var cmd uiCmd
			if json.Unmarshal(b, &cmd) == nil {
				v.handleUI(cmd)
			}
		}
	})
	return mux
}
