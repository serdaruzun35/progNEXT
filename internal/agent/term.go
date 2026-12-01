package agent

// Uzak terminal: karşı taraf bu bilgisayarda Komut İstemi veya PowerShell çalıştırır.
// Gözetimsiz serviste (SYSTEM) komutlar SYSTEM olarak değil, oturum açmış kullanıcı olarak çalışır.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"

	"prognext/internal/proto"
	"prognext/internal/win"
)

type terminal struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser
}

type terminals struct {
	mu sync.Mutex
	m  map[uint32]*terminal
}

func shellCommand(shell string) (string, []string) {
	if shell == "cmd" {
		return `C:\Windows\System32\cmd.exe`, []string{"/Q", "/K", "chcp 65001>nul"}
	}
	return `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, []string{"-NoLogo", "-NoProfile", "-NoExit", "-Command",
		"[Console]::OutputEncoding=[Text.Encoding]::UTF8; [Console]::InputEncoding=[Text.Encoding]::UTF8; $OutputEncoding=[Text.Encoding]::UTF8"}
}

func (s *session) termOpen(o proto.TermOpen) {
	fail := func(err error) {
		s.sendJSON(proto.TTermEvent, proto.TermEvent{ID: o.ID, Error: err.Error()})
	}
	exe, args := shellCommand(o.Shell)
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 /*CREATE_NO_WINDOW*/}
	user := ""
	if s.service {
		// SYSTEM yerine bu Windows oturumundaki kullanıcı olarak çalıştır
		tok, err := win.SessionUserToken(win.CurrentSession())
		if err != nil {
			fail(errors.New("oturum açmış kullanıcı yok; terminal yalnızca bir kullanıcı oturum açtığında kullanılabilir"))
			return
		}
		defer tok.Close()
		dup, err := duplicateToken(tok)
		if err != nil {
			fail(err)
			return
		}
		cmd.SysProcAttr.Token = syscall.Token(dup)
		if env, err := win.UserEnvironment(tok); err == nil {
			cmd.Env = env
		}
		if dir, err := tok.GetUserProfileDirectory(); err == nil {
			cmd.Dir = dir
		}
		if u, err := tok.GetTokenUser(); err == nil {
			if a, d, _, err := u.User.Sid.LookupAccount(""); err == nil {
				user = d + `\` + a
			}
		}
		defer windows.CloseHandle(windows.Handle(dup))
	} else if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
		if u, err := os.Hostname(); err == nil {
			user = os.Getenv("USERNAME") + "@" + u
		}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fail(err)
		return
	}
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		fail(fmt.Errorf("terminal başlatılamadı: %w", err))
		return
	}
	s.terms.mu.Lock()
	if s.terms.m == nil {
		s.terms.m = map[uint32]*terminal{}
	}
	s.terms.m[o.ID] = &terminal{cmd: cmd, stdin: stdin}
	s.terms.mu.Unlock()
	s.sendJSON(proto.TTermEvent, proto.TermEvent{ID: o.ID, Opened: true, User: user})

	go func() {
		buf := make([]byte, 16<<10)
		for {
			n, err := pr.Read(buf)
			if n > 0 {
				out := make([]byte, 1+4+n)
				out[0] = proto.TTermOut
				binary.LittleEndian.PutUint32(out[1:], o.ID)
				copy(out[5:], buf[:n])
				if s.send(out) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		cmd.Wait()
		pw.Close()
		s.terms.mu.Lock()
		delete(s.terms.m, o.ID)
		s.terms.mu.Unlock()
		s.sendJSON(proto.TTermEvent, proto.TermEvent{ID: o.ID, Exited: true})
	}()
}

func (s *session) termInput(in proto.TermInput) {
	s.terms.mu.Lock()
	t := s.terms.m[in.ID]
	s.terms.mu.Unlock()
	if t != nil {
		io.WriteString(t.stdin, in.Data)
	}
}

// termClose terminali ve başlattığı tüm alt süreçleri sonlandırır.
func (s *session) termClose(id uint32) {
	s.terms.mu.Lock()
	t := s.terms.m[id]
	delete(s.terms.m, id)
	s.terms.mu.Unlock()
	if t == nil || t.cmd.Process == nil {
		return
	}
	t.stdin.Close()
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(t.cmd.Process.Pid))
	kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if kill.Run() != nil {
		t.cmd.Process.Kill()
	}
}

func (s *session) termCloseAll() {
	s.terms.mu.Lock()
	ids := make([]uint32, 0, len(s.terms.m))
	for id := range s.terms.m {
		ids = append(ids, id)
	}
	s.terms.mu.Unlock()
	for _, id := range ids {
		s.termClose(id)
	}
}

// duplicateToken işlem başlatmaya uygun birincil belirteç kopyası üretir.
func duplicateToken(t windows.Token) (windows.Token, error) {
	var d windows.Token
	err := windows.DuplicateTokenEx(t, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &d)
	return d, err
}
