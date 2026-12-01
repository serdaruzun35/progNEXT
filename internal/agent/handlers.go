package agent

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"

	"prognext/internal/win"
)

// Lockout art arda hatalı parola denemelerinde geçici kilit uygular.
type Lockout struct {
	mu    sync.Mutex
	fails []time.Time
	until time.Time
}

func (l *Lockout) Locked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return time.Now().Before(l.until)
}

func (l *Lockout) Fail() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	keep := l.fails[:0]
	for _, t := range l.fails {
		if now.Sub(t) < 10*time.Minute {
			keep = append(keep, t)
		}
	}
	l.fails = append(keep, now)
	if len(l.fails) >= 5 {
		l.until = now.Add(5 * time.Minute)
		l.fails = nil
		log.Printf("çok fazla hatalı parola; bağlantılar 5 dakika reddedilecek")
	}
}

func (l *Lockout) Success() {
	l.mu.Lock()
	l.fails = nil
	l.mu.Unlock()
}

// InProcessHandler oturumu bu süreç içinde çalıştırır (kurulumsuz mod).
// onStart oturum doğrulanınca (iptal işleviyle), onEnd oturum bitince çağrılır.
// tempCreds geçerli tek seferlik parolayı verir; kalıcı parola ve güvenlik ayarları her
// bağlantıda ayar dosyasından yeniden okunur (Ayarlar'daki değişiklikler hemen geçerli olur).
func InProcessHandler(cfg *Config, lock *Lockout, tempCreds func() []Cred, confirm func(Incoming) bool,
	onStart func(in Incoming, cancel context.CancelFunc), onEnd func(in Incoming)) func(context.Context, Incoming, func(bool, string)) {
	return func(ctx context.Context, in Incoming, report func(bool, string)) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		in.Ctl = NewControl(cancel)
		if lock.Locked() {
			report(false, "çok fazla hatalı deneme, geçici kilit")
			return
		}
		relay, err := DialRelay(ctx, cfg, in.Session, in.Token)
		if err != nil {
			report(false, "röle: "+err.Error())
			return
		}
		conn := sessionTransport(ctx, relay, in, cancel)
		pol, perm, secret := cfg.Policy, cfg.Creds(), cfg.TOTPSecret
		if fresh, err := LoadConfig(cfg.Path()); err == nil {
			pol, perm, secret = fresh.Policy, fresh.Creds(), fresh.TOTPSecret
		}
		if !pol.TwoFA {
			secret = ""
		}
		started := false
		err = RunSession(ctx, conn, cfg.Key(), SessionOpts{
			Creds:      CredsFor(pol, tempCreds(), perm),
			Policy:     pol,
			TOTPSecret: secret,
			In:         in,
			Confirm:    confirm,
			OnAuth: func(ok bool, reason string) {
				report(ok, reason)
				if ok {
					lock.Success()
					started = true
					if onStart != nil {
						onStart(in, cancel)
					}
				} else if reason == "parola hatalı" || reason == "2FA kodu hatalı" {
					lock.Fail()
				}
			},
		})
		if started && onEnd != nil {
			onEnd(in)
		}
		_ = err
	}
}

// ServiceHandler, SYSTEM servisinden etkin konsol oturumunda yardımcı süreç başlatır.
func ServiceHandler(lock *Lockout) func(context.Context, Incoming, func(bool, string)) {
	return func(ctx context.Context, in Incoming, report func(bool, string)) {
		if lock.Locked() {
			report(false, "çok fazla hatalı deneme, geçici kilit")
			return
		}
		sess := win.ActiveConsoleSession()
		// RDP oturumu istendiyse ve ayarlarda izin varsa o oturumda başlat
		if in.WTS != 0 && in.WTS != sess {
			if cfg, err := LoadConfig(ServiceConfigPath()); err == nil && cfg.Policy.AllowRDP {
				for _, si := range win.ListSessions() {
					if si.ID == in.WTS && si.Active {
						sess = in.WTS
					}
				}
			}
		}
		if sess == 0xFFFFFFFF {
			report(false, "etkin oturum yok")
			return
		}
		exe, _ := os.Executable()
		runDir := filepath.Join(ProgramDataDir(), "calisma")
		os.MkdirAll(runDir, 0700)
		result := filepath.Join(runDir, in.Session+".sonuc")
		os.Remove(result)
		defer os.Remove(result)

		args := fmt.Sprintf(`helper --session %s --token %s --result "%s" --client "%s" --ip %s`,
			in.Session, in.Token, result, sanitizeArg(in.ClientName), sanitizeArg(in.ClientIP))
		// Doğrudan bağlantı mümkünse röleyi servis açar ve yardımcıya yerel köprüyle bağlar
		if in.Direct != nil && in.DirectToken != "" {
			if b, err := startBridge(ctx, in); err == nil {
				args += fmt.Sprintf(` --bridge %s --bridge-token %s`, b.addr, b.token)
			} else {
				log.Printf("köprü kurulamadı, yardımcı röleye bağlanacak: %v", err)
			}
		}
		pi, err := win.StartInSession(sess, exe, args)
		if err != nil {
			log.Printf("yardımcı başlatılamadı: %v", err)
			report(false, "yardımcı süreç başlatılamadı")
			return
		}
		defer windows.CloseHandle(pi.Process)

		reported := false
		evFile := result + ".olay"
		defer os.Remove(evFile)
		var evOff int64
		forward := func() { // yardımcının yazdığı olay satırlarını (tür \t eylem \t ayrıntı) sunucuya ilet
			b, err := os.ReadFile(evFile)
			if err != nil || int64(len(b)) <= evOff {
				return
			}
			chunk := b[evOff:]
			last := strings.LastIndexByte(string(chunk), '\n')
			if last < 0 {
				return
			}
			evOff += int64(last + 1)
			for _, line := range strings.Split(string(chunk[:last]), "\n") {
				if f := strings.SplitN(line, "\t", 3); len(f) == 3 && in.Event != nil {
					in.Event(f[0], f[1], f[2])
				}
			}
		}
		defer forward()
		for {
			ev, _ := windows.WaitForSingleObject(pi.Process, 200)
			forward()
			if !reported {
				if b, err := os.ReadFile(result); err == nil && len(b) > 0 {
					reported = true
					r := strings.TrimSpace(string(b))
					if r == "ok" {
						lock.Success()
						report(true, "")
					} else {
						r = strings.TrimPrefix(r, "fail:")
						if r == "parola hatalı" || r == "2FA kodu hatalı" {
							lock.Fail()
						}
						report(false, r)
					}
				}
			}
			if ev == windows.WAIT_OBJECT_0 {
				break
			}
			if ctx.Err() != nil {
				windows.TerminateProcess(pi.Process, 1)
				break
			}
		}
		if !reported {
			report(false, "yardımcı süreç sonlandı")
		}
	}
}

func sanitizeArg(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r < 32 {
			return -1
		}
		return r
	}, s)
	if s == "" {
		return "-"
	}
	return s
}

// RunHelper servis tarafından başlatılan yardımcı sürecin ana işlevi.
func RunHelper(session, token, resultFile, clientName, clientIP, bridge, bridgeToken string) error {
	win.SetDPIAware()
	cfg, err := LoadConfig(ServiceConfigPath())
	if err != nil {
		return err
	}
	writeResult := func(s string) { os.WriteFile(resultFile, []byte(s), 0600) }
	ctx := context.Background()
	var conn SessionConn
	if bridge != "" {
		mc, err := dialBridge(ctx, bridge, bridgeToken)
		if err != nil {
			writeResult("fail:köprü: " + err.Error())
			return err
		}
		conn = mc
	} else {
		rc, err := DialRelay(ctx, cfg, session, token)
		if err != nil {
			writeResult("fail:röle: " + err.Error())
			return err
		}
		conn = rc
	}
	return RunSession(ctx, conn, cfg.Key(), SessionOpts{
		Creds:      CredsFor(cfg.Policy, nil, cfg.Creds()), // serviste tek seferlik parola yok
		Policy:     cfg.Policy,
		TOTPSecret: map[bool]string{true: cfg.TOTPSecret}[cfg.Policy.TwoFA],
		Service:    true,
		In: Incoming{Session: session, ClientName: clientName, ClientIP: clientIP,
			Event: func(kind, action, detail string) { appendEvent(resultFile+".olay", kind, action, detail) }},
		OnAuth: func(ok bool, reason string) {
			if ok {
				writeResult("ok")
			} else {
				writeResult("fail:" + reason)
			}
		},
	})
}

var evFileMu sync.Mutex

// appendEvent yardımcı süreçte olayı servisin okuyacağı dosyaya ekler.
func appendEvent(path, kind, action, detail string) {
	clean := func(s string) string { return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s) }
	evFileMu.Lock()
	defer evFileMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(clean(kind) + "\t" + clean(action) + "\t" + clean(detail) + "\n")
}
