//go:build windows

package win

import (
	"unsafe"
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseMove       = 0x0001
	mouseLeftDown   = 0x0002
	mouseLeftUp     = 0x0004
	mouseRightDown  = 0x0008
	mouseRightUp    = 0x0010
	mouseMiddleDown = 0x0020
	mouseMiddleUp   = 0x0040
	mouseWheel      = 0x0800
	mouseHWheel     = 0x1000
	mouseVirtualDsk = 0x4000
	mouseAbsolute   = 0x8000

	keyExtended = 0x0001
	keyUp       = 0x0002
	keyScancode = 0x0008
)

// INPUT yapısı (64 bit): tip(4) + hizalama(4) + birlik(32)
type input struct {
	Type uint32
	_    uint32
	U    [32]byte
}

type mouseInput struct {
	Dx, Dy    int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	Extra     uintptr
}

type keybdInput struct {
	Vk    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	Extra uintptr
}

func sendInputs(in []input) {
	if len(in) == 0 {
		return
	}
	pSendInput.Call(uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
}

func mouseIn(dx, dy int32, data uint32, flags uint32) input {
	var i input
	i.Type = inputMouse
	*(*mouseInput)(unsafe.Pointer(&i.U[0])) = mouseInput{Dx: dx, Dy: dy, MouseData: data, Flags: flags}
	return i
}

func keyIn(vk, scan uint16, flags uint32) input {
	var i input
	i.Type = inputKeyboard
	*(*keybdInput)(unsafe.Pointer(&i.U[0])) = keybdInput{Vk: vk, Scan: scan, Flags: flags}
	return i
}

// Mouse durumu; düğme değişimlerini hesaplamak için önceki durumu tutar.
type Mouse struct{ buttons int }

// Apply sanal masaüstü koordinatındaki (vx,vy) konuma taşır, düğme ve tekerlek olaylarını gönderir.
func (m *Mouse) Apply(vx, vy, buttons, wheelY, wheelX int) {
	sx, sy, sw, sh := VirtualScreen()
	if sw <= 1 || sh <= 1 {
		return
	}
	ax := int32(((vx - sx) * 65535) / (sw - 1))
	ay := int32(((vy - sy) * 65535) / (sh - 1))
	ins := []input{mouseIn(ax, ay, 0, mouseMove|mouseAbsolute|mouseVirtualDsk)}
	changed := buttons ^ m.buttons
	type bt struct {
		bit      int
		down, up uint32
	}
	for _, b := range []bt{{1, mouseLeftDown, mouseLeftUp}, {2, mouseRightDown, mouseRightUp}, {4, mouseMiddleDown, mouseMiddleUp}} {
		if changed&b.bit != 0 {
			f := b.up
			if buttons&b.bit != 0 {
				f = b.down
			}
			ins = append(ins, mouseIn(0, 0, 0, f))
		}
	}
	m.buttons = buttons
	if wheelY != 0 {
		ins = append(ins, mouseIn(0, 0, uint32(int32(wheelY)), mouseWheel))
	}
	if wheelX != 0 {
		ins = append(ins, mouseIn(0, 0, uint32(int32(wheelX)), mouseHWheel))
	}
	sendInputs(ins)
}

// ReleaseAll basılı kalan düğmeleri bırakır (oturum biterken).
func (m *Mouse) ReleaseAll() {
	if m.buttons != 0 {
		x, y, _ := CursorPos()
		m.Apply(x, y, 0, 0, 0)
	}
}

type scan struct {
	sc  uint16
	ext bool
	vk  uint16 // tarama kodu yerine sanal tuş kullanılacaksa
}

// KeyboardEvent.code -> PC/AT set-1 tarama kodu
var codeMap = map[string]scan{
	"Escape": {sc: 0x01}, "Digit1": {sc: 0x02}, "Digit2": {sc: 0x03}, "Digit3": {sc: 0x04}, "Digit4": {sc: 0x05},
	"Digit5": {sc: 0x06}, "Digit6": {sc: 0x07}, "Digit7": {sc: 0x08}, "Digit8": {sc: 0x09}, "Digit9": {sc: 0x0A},
	"Digit0": {sc: 0x0B}, "Minus": {sc: 0x0C}, "Equal": {sc: 0x0D}, "Backspace": {sc: 0x0E}, "Tab": {sc: 0x0F},
	"KeyQ": {sc: 0x10}, "KeyW": {sc: 0x11}, "KeyE": {sc: 0x12}, "KeyR": {sc: 0x13}, "KeyT": {sc: 0x14},
	"KeyY": {sc: 0x15}, "KeyU": {sc: 0x16}, "KeyI": {sc: 0x17}, "KeyO": {sc: 0x18}, "KeyP": {sc: 0x19},
	"BracketLeft": {sc: 0x1A}, "BracketRight": {sc: 0x1B}, "Enter": {sc: 0x1C}, "ControlLeft": {sc: 0x1D},
	"KeyA": {sc: 0x1E}, "KeyS": {sc: 0x1F}, "KeyD": {sc: 0x20}, "KeyF": {sc: 0x21}, "KeyG": {sc: 0x22},
	"KeyH": {sc: 0x23}, "KeyJ": {sc: 0x24}, "KeyK": {sc: 0x25}, "KeyL": {sc: 0x26}, "Semicolon": {sc: 0x27},
	"Quote": {sc: 0x28}, "Backquote": {sc: 0x29}, "ShiftLeft": {sc: 0x2A}, "Backslash": {sc: 0x2B},
	"KeyZ": {sc: 0x2C}, "KeyX": {sc: 0x2D}, "KeyC": {sc: 0x2E}, "KeyV": {sc: 0x2F}, "KeyB": {sc: 0x30},
	"KeyN": {sc: 0x31}, "KeyM": {sc: 0x32}, "Comma": {sc: 0x33}, "Period": {sc: 0x34}, "Slash": {sc: 0x35},
	"ShiftRight": {sc: 0x36}, "NumpadMultiply": {sc: 0x37}, "AltLeft": {sc: 0x38}, "Space": {sc: 0x39},
	"CapsLock": {sc: 0x3A}, "F1": {sc: 0x3B}, "F2": {sc: 0x3C}, "F3": {sc: 0x3D}, "F4": {sc: 0x3E},
	"F5": {sc: 0x3F}, "F6": {sc: 0x40}, "F7": {sc: 0x41}, "F8": {sc: 0x42}, "F9": {sc: 0x43}, "F10": {sc: 0x44},
	"NumLock": {sc: 0x45, vk: 0x90}, "ScrollLock": {sc: 0x46}, "Numpad7": {sc: 0x47}, "Numpad8": {sc: 0x48},
	"Numpad9": {sc: 0x49}, "NumpadSubtract": {sc: 0x4A}, "Numpad4": {sc: 0x4B}, "Numpad5": {sc: 0x4C},
	"Numpad6": {sc: 0x4D}, "NumpadAdd": {sc: 0x4E}, "Numpad1": {sc: 0x4F}, "Numpad2": {sc: 0x50},
	"Numpad3": {sc: 0x51}, "Numpad0": {sc: 0x52}, "NumpadDecimal": {sc: 0x53}, "IntlBackslash": {sc: 0x56},
	"F11": {sc: 0x57}, "F12": {sc: 0x58}, "IntlRo": {sc: 0x73}, "IntlYen": {sc: 0x7D},
	"NumpadEnter": {sc: 0x1C, ext: true}, "ControlRight": {sc: 0x1D, ext: true}, "NumpadDivide": {sc: 0x35, ext: true},
	"PrintScreen": {sc: 0x37, ext: true}, "AltRight": {sc: 0x38, ext: true}, "Pause": {vk: 0x13},
	"Home": {sc: 0x47, ext: true}, "ArrowUp": {sc: 0x48, ext: true}, "PageUp": {sc: 0x49, ext: true},
	"ArrowLeft": {sc: 0x4B, ext: true}, "ArrowRight": {sc: 0x4D, ext: true}, "End": {sc: 0x4F, ext: true},
	"ArrowDown": {sc: 0x50, ext: true}, "PageDown": {sc: 0x51, ext: true}, "Insert": {sc: 0x52, ext: true},
	"Delete": {sc: 0x53, ext: true}, "MetaLeft": {sc: 0x5B, ext: true}, "MetaRight": {sc: 0x5C, ext: true},
	"ContextMenu": {sc: 0x5D, ext: true}, "OSLeft": {sc: 0x5B, ext: true}, "OSRight": {sc: 0x5C, ext: true},
	"F13": {sc: 0x64}, "F14": {sc: 0x65}, "F15": {sc: 0x66},
	"AudioVolumeMute": {vk: 0xAD}, "AudioVolumeDown": {vk: 0xAE}, "AudioVolumeUp": {vk: 0xAF},
	"MediaTrackNext": {vk: 0xB0}, "MediaTrackPrevious": {vk: 0xB1}, "MediaStop": {vk: 0xB2}, "MediaPlayPause": {vk: 0xB3},
}

// Keyboard basılı tuşları izler; oturum sonunda bırakılabilsin diye.
type Keyboard struct{ down map[string]bool }

// Key bir tuş olayı gönderir. Bilinmeyen kodlar yok sayılır.
func (k *Keyboard) Key(code string, down bool) {
	s, ok := codeMap[code]
	if !ok {
		return
	}
	if k.down == nil {
		k.down = map[string]bool{}
	}
	if down {
		k.down[code] = true
	} else {
		delete(k.down, code)
	}
	var flags uint32
	if !down {
		flags |= keyUp
	}
	if s.vk != 0 {
		sc, _, _ := pMapVirtualKeyW.Call(uintptr(s.vk), 0)
		sendInputs([]input{keyIn(s.vk, uint16(sc), flags)})
		return
	}
	flags |= keyScancode
	if s.ext {
		flags |= keyExtended
	}
	sendInputs([]input{keyIn(0, s.sc, flags)})
}

// ReleaseAll basılı tuşları bırakır.
func (k *Keyboard) ReleaseAll() {
	for c := range k.down {
		k.Key(c, false)
	}
}
