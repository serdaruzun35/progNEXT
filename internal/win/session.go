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
