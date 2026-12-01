//go:build windows

package win

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// StartInSession, SYSTEM olarak çalışan servisten, verilen oturumda (etkin konsol)
// SYSTEM belirteciyle yeni bir süreç başlatır. Böylece süreç kullanıcı masaüstünü,
// kilit ekranını ve UAC (Winlogon) masaüstünü görebilir.
func StartInSession(session uint32, exe string, args string) (*windows.ProcessInformation, error) {
	var cur windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(),
		windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY|windows.TOKEN_ADJUST_DEFAULT|windows.TOKEN_ADJUST_SESSIONID, &cur); err != nil {
		return nil, fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer cur.Close()

	var tok windows.Token
	if err := windows.DuplicateTokenEx(cur, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &tok); err != nil {
		return nil, fmt.Errorf("DuplicateTokenEx: %w", err)
	}
	defer tok.Close()

	if err := windows.SetTokenInformation(tok, windows.TokenSessionId, (*byte)(unsafe.Pointer(&session)), uint32(unsafe.Sizeof(session))); err != nil {
		return nil, fmt.Errorf("SetTokenInformation(SessionId): %w", err)
	}

	var env uintptr
	pCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&env)), uintptr(tok), 0)
	if env != 0 {
		defer pDestroyEnvironmentBlock.Call(env)
	}

	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	si := windows.StartupInfo{Desktop: desktop}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation

	cmd, _ := windows.UTF16PtrFromString(fmt.Sprintf(`"%s" %s`, exe, args))
	exeP, _ := windows.UTF16PtrFromString(exe)
	const CREATE_UNICODE_ENVIRONMENT = 0x00000400
	const CREATE_NO_WINDOW = 0x08000000
	err := windows.CreateProcessAsUser(tok, exeP, cmd, nil, nil, false,
		CREATE_UNICODE_ENVIRONMENT|CREATE_NO_WINDOW, (*uint16)(uptr(env)), nil, &si, &pi)
	if err != nil {
		return nil, fmt.Errorf("CreateProcessAsUser: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	return &pi, nil
}

// SessionUserToken verilen Windows oturumunda oturum açmış kullanıcının belirteci
// (SYSTEM olarak çalışırken; SeTcbPrivilege gerekir).
func SessionUserToken(session uint32) (windows.Token, error) {
	var t windows.Token
	if err := windows.WTSQueryUserToken(session, &t); err != nil {
		return 0, err
	}
	return t, nil
}

// SessionInfo bir Windows oturumu.
type SessionInfo struct {
	ID     uint32
	Name   string // "Console", "RDP-Tcp#3"
	User   string
	Active bool
}

// ListSessions kullanıcısı olan Windows oturumlarını listeler (konsol ve RDP).
func ListSessions() []SessionInfo {
	var p *windows.WTS_SESSION_INFO
	var n uint32
	if err := windows.WTSEnumerateSessions(0, 0, 1, &p, &n); err != nil {
		return nil
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(p)))
	var out []SessionInfo
	for _, si := range unsafe.Slice(p, n) {
		user := querySessionString(si.SessionID, 5 /*WTSUserName*/)
		if user == "" {
			continue
		}
		if dom := querySessionString(si.SessionID, 7 /*WTSDomainName*/); dom != "" {
			user = dom + `\` + user
		}
		out = append(out, SessionInfo{ID: si.SessionID, Name: windows.UTF16PtrToString(si.WindowStationName), User: user,
			Active: si.State == windows.WTSActive})
	}
	return out
}

var (
	pWTSQuerySessionInformationW = wtsapi32.NewProc("WTSQuerySessionInformationW")
	pWTSFreeMemory               = wtsapi32.NewProc("WTSFreeMemory")
)

func querySessionString(session uint32, class int) string {
	var buf *uint16
	var n uint32
	r, _, _ := pWTSQuerySessionInformationW.Call(0, uintptr(session), uintptr(class), uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == nil {
		return ""
	}
	defer pWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	return windows.UTF16PtrToString(buf)
}

// UserEnvironment kullanıcı belirteci için ortam değişkenlerini ("AD=değer") döndürür.
func UserEnvironment(tok windows.Token) ([]string, error) {
	var block uintptr
	if r, _, err := pCreateEnvironmentBlock.Call(uintptr(unsafe.Pointer(&block)), uintptr(tok), 0); r == 0 {
		return nil, err
	}
	defer pDestroyEnvironmentBlock.Call(block)
	var out []string
	for p := block; ; {
		s := windows.UTF16PtrToString((*uint16)(uptr(p)))
		if s == "" {
			break
		}
		out = append(out, s)
		p += uintptr(len(windows.StringToUTF16(s))) * 2
	}
	return out, nil
}
