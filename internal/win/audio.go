package win

// Bilgisayarda çalan sesin (hoparlöre giden karışımın) WASAPI geri döngü (loopback) ile
// yakalanması. Saf Go, CGO yok: COM arayüzleri sanal tablo üzerinden çağrılır.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modole32             = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = modole32.NewProc("CoInitializeEx")
	procCoUninitialize   = modole32.NewProc("CoUninitialize")
	procCoCreateInstance = modole32.NewProc("CoCreateInstance")
	procCoTaskMemFree    = modole32.NewProc("CoTaskMemFree")
)

var (
	clsidMMDeviceEnumerator = windows.GUID{Data1: 0xBCDE0395, Data2: 0xE52F, Data3: 0x467C, Data4: [8]byte{0x8E, 0x3D, 0xC4, 0x57, 0x92, 0x91, 0x69, 0x2E}}
	iidIMMDeviceEnumerator  = windows.GUID{Data1: 0xA95664D2, Data2: 0x9614, Data3: 0x4F35, Data4: [8]byte{0xA7, 0x46, 0xDE, 0x8D, 0xB6, 0x36, 0x17, 0xE6}}
	iidIAudioClient         = windows.GUID{Data1: 0x1CB9AD4C, Data2: 0xDBFA, Data3: 0x4C32, Data4: [8]byte{0xB1, 0x78, 0xC2, 0xF5, 0x68, 0xA7, 0x03, 0xB2}}
	iidIAudioCaptureClient  = windows.GUID{Data1: 0xC8ADBD64, Data2: 0xE71E, Data3: 0x48A0, Data4: [8]byte{0xA4, 0xDE, 0x18, 0x5C, 0x39, 0x5C, 0xD3, 0x17}}
)

const (
	clsctxAll               = 23
	audclntStreamLoopback   = 0x00020000
	audclntBufferSilent     = 0x2
	waveFormatPCM           = 1
	waveFormatIEEEFloat     = 3
	waveFormatExtensible    = 0xFFFE
	rpcEChangedMode         = 0x80010106
	sFalse                  = 1
	captureBuffer100ns      = 2_000_000 // 200 ms
	capturePoll             = 20 * time.Millisecond
	audioOutMaxRateForInput = 32000 // bunun üzerindeki örnekleme hızları ikiye bölünür (48k → 24k)
)

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

// comObj bir COM nesnesi; ilk alanı sanal tabloyu (işlev işaretçileri dizisi) gösterir.
type comObj struct{ vtbl *[256]uintptr }

func (o *comObj) call(idx int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[idx], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}

func (o *comObj) release() {
	if o != nil {
		o.call(2)
	}
}

func hr(r uintptr, what string) error {
	if int32(r) < 0 {
		return fmt.Errorf("%s: 0x%08X", what, uint32(r))
	}
	return nil
}

// AudioChunk yakalanan ses parçası: 16 bit işaretli, kanallar iç içe (interleaved).
type AudioChunk struct {
	Rate     int
	Channels int
	PCM      []int16
}

// CaptureAudio varsayılan hoparlöre giden sesi ctx bitene kadar yakalar ve her ~20 ms'de
// onChunk'ı çağırır (sessizlikte de sıfırlarla çağrılabilir; ses çalmıyorsa hiç çağrılmayabilir).
// En fazla 2 kanal, 48 kHz kaynaklar 24 kHz'e düşürülür (ağ trafiğini yarıya indirir).
func CaptureAudio(ctx context.Context, onChunk func(AudioChunk)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r, _, _ := procCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
	if int32(r) >= 0 {
		defer procCoUninitialize.Call()
	} else if uint32(r) != rpcEChangedMode {
		return hr(r, "CoInitializeEx")
	}

	var enum *comObj
	r, _, _ = procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)), 0, clsctxAll,
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)), uintptr(unsafe.Pointer(&enum)))
	if err := hr(r, "MMDeviceEnumerator"); err != nil {
		return err
	}
	defer enum.release()

	var dev *comObj
	if err := hr(enum.call(4, 0 /*eRender*/, 0 /*eConsole*/, uintptr(unsafe.Pointer(&dev))), "varsayılan ses aygıtı"); err != nil {
		return errors.New("bu bilgisayarda ses çıkış aygıtı bulunamadı")
	}
	defer dev.release()

	var client *comObj
	if err := hr(dev.call(3, uintptr(unsafe.Pointer(&iidIAudioClient)), clsctxAll, 0, uintptr(unsafe.Pointer(&client))), "IAudioClient"); err != nil {
		return err
	}
	defer client.release()

	var pwf *waveFormatEx
	if err := hr(client.call(8, uintptr(unsafe.Pointer(&pwf))), "GetMixFormat"); err != nil {
		return err
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(pwf)))
	wf := *pwf
	format := int(wf.FormatTag)
	if format == waveFormatExtensible && wf.CbSize >= 22 {
		// WAVEFORMATEXTENSIBLE: SubFormat GUID'in ilk 2 baytı biçim kodudur (PCM=1, float=3)
		format = int(*(*uint16)(unsafe.Add(unsafe.Pointer(pwf), 24)))
	}
	isFloat := format == waveFormatIEEEFloat && wf.BitsPerSample == 32
	isPCM16 := format == waveFormatPCM && wf.BitsPerSample == 16
	if !isFloat && !isPCM16 {
		return fmt.Errorf("desteklenmeyen ses biçimi (biçim %d, %d bit)", format, wf.BitsPerSample)
	}

	if err := hr(client.call(3, 0 /*shared*/, audclntStreamLoopback, captureBuffer100ns, 0, uintptr(unsafe.Pointer(pwf)), 0), "IAudioClient.Initialize"); err != nil {
		return err
	}
	var capture *comObj
	if err := hr(client.call(14, uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&capture))), "IAudioCaptureClient"); err != nil {
		return err
	}
	defer capture.release()
	if err := hr(client.call(10), "IAudioClient.Start"); err != nil {
		return err
	}
	defer client.call(11)

	inCh := int(wf.Channels)
	outCh := min(inCh, 2)
	rate := int(wf.SamplesPerSec)
	decim := 1
	if rate > audioOutMaxRateForInput {
		decim = 2
	}
	var carry []int16 // bölme için bir önceki paketten artan kare
	t := time.NewTicker(capturePoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
		var out []int16
		for {
			var n uint32
			if err := hr(capture.call(5, uintptr(unsafe.Pointer(&n))), "GetNextPacketSize"); err != nil {
				return err
			}
			if n == 0 {
				break
			}
			var data unsafe.Pointer
			var frames, flags uint32
			if err := hr(capture.call(3, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&frames)), uintptr(unsafe.Pointer(&flags)), 0, 0), "GetBuffer"); err != nil {
				return err
			}
			silent := flags&audclntBufferSilent != 0 || data == nil
			for f := 0; f < int(frames); f++ {
				for c := 0; c < outCh; c++ {
					var v int16
					if !silent {
						i := f*inCh + c
						if isFloat {
							x := *(*float32)(unsafe.Add(data, i*4))
							v = int16(math.Max(-1, math.Min(1, float64(x))) * 32767)
						} else {
							v = *(*int16)(unsafe.Add(data, i*2))
						}
					}
					carry = append(carry, v)
				}
			}
			capture.call(4, uintptr(frames))
		}
		if len(carry) == 0 {
			continue
		}
		if decim == 1 {
			out, carry = carry, nil
		} else {
			pairs := len(carry) / (2 * outCh)
			out = make([]int16, 0, pairs*outCh)
			for p := 0; p < pairs; p++ {
				for c := 0; c < outCh; c++ {
					a, b := int32(carry[p*2*outCh+c]), int32(carry[p*2*outCh+outCh+c])
					out = append(out, int16((a+b)/2))
				}
			}
			carry = append(carry[:0], carry[pairs*2*outCh:]...)
		}
		if len(out) > 0 {
			onChunk(AudioChunk{Rate: rate / decim, Channels: outCh, PCM: out})
		}
	}
}
