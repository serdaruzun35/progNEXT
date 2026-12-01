//go:build windows

package win

// H.264 kodlayıcı: Windows'un yerleşik Media Foundation H.264 kodlayıcısı (CMSH264EncoderMFT,
// eşzamanlı MFT). Girdi NV12, çıktı Annex B (başlangıç kodlu NAL birimleri). Düşük gecikme kipi
// açıktır: her kare için hemen bir çıktı üretir. Windows N sürümlerinde (Media Feature Pack yoksa)
// kodlayıcı bulunmaz; çağıran JPEG'e döner. Saf Go, CGO yok (COM sanal tablo çağrıları).

import (
	"errors"
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modmfplat                = windows.NewLazySystemDLL("mfplat.dll")
	procMFStartup            = modmfplat.NewProc("MFStartup")
	procMFShutdown           = modmfplat.NewProc("MFShutdown")
	procMFCreateMediaType    = modmfplat.NewProc("MFCreateMediaType")
	procMFCreateSample       = modmfplat.NewProc("MFCreateSample")
	procMFCreateMemoryBuffer = modmfplat.NewProc("MFCreateMemoryBuffer")
)

func guid(d1 uint32, d2, d3 uint16, d4 ...byte) windows.GUID {
	g := windows.GUID{Data1: d1, Data2: d2, Data3: d3}
	copy(g.Data4[:], d4)
	return g
}

var (
	clsidMSH264Encoder  = guid(0x6ca50344, 0x051a, 0x4ded, 0x97, 0x79, 0xa4, 0x33, 0x05, 0x16, 0x5e, 0x35)
	iidIMFTransform     = guid(0xbf94c121, 0x5b05, 0x4e6f, 0x80, 0x00, 0xba, 0x59, 0x89, 0x61, 0x41, 0x4d)
	iidICodecAPI        = guid(0x901db4c7, 0x31ce, 0x41a2, 0x85, 0xdc, 0x8f, 0xa0, 0xbf, 0x41, 0xb8, 0xda)
	mfMTMajorType       = guid(0x48eba18e, 0xf8c9, 0x4687, 0xbf, 0x11, 0x0a, 0x74, 0xc9, 0xf9, 0x6a, 0x8f)
	mfMTSubtype         = guid(0xf7e34c9a, 0x42e8, 0x4714, 0xb7, 0x4b, 0xcb, 0x29, 0xd7, 0x2c, 0x35, 0xe5)
	mfMediaTypeVideo    = guid(0x73646976, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71)
	mfVideoFormatH264   = guid(0x34363248, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71)
	mfVideoFormatNV12   = guid(0x3231564e, 0x0000, 0x0010, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71)
	mfMTFrameSize       = guid(0x1652c33d, 0xd6b2, 0x4012, 0xb8, 0x34, 0x72, 0x03, 0x08, 0x49, 0xa3, 0x7d)
	mfMTFrameRate       = guid(0xc459a2e8, 0x3d2c, 0x4e44, 0xb1, 0x32, 0xfe, 0xe5, 0x15, 0x6c, 0x7b, 0xb0)
	mfMTAvgBitrate      = guid(0x20332624, 0xfb0d, 0x4d9e, 0xbd, 0x0d, 0xcb, 0xf6, 0x78, 0x6c, 0x10, 0x2e)
	mfMTInterlaceMode   = guid(0xe2724bb8, 0xe676, 0x4806, 0xb4, 0xb2, 0xa8, 0xd6, 0xef, 0xb4, 0x4c, 0xcd)
	mfMTMpeg2Profile    = guid(0xad76a80b, 0x2d5c, 0x4e0b, 0xb3, 0x75, 0x64, 0xe5, 0x20, 0x13, 0x70, 0x36)
	mfMTPixelAspect     = guid(0xc6376a1e, 0x8d0a, 0x4027, 0xbe, 0x45, 0x6d, 0x9a, 0x0a, 0xd3, 0x9b, 0xb6)
	codecAPILowLatency  = guid(0x9c27891a, 0xed7a, 0x40e1, 0x88, 0xe8, 0xb2, 0x27, 0x27, 0xa0, 0x24, 0xee)
	codecAPIGOPSize     = guid(0x95f31b26, 0x95a4, 0x41aa, 0x93, 0x03, 0x24, 0x6a, 0x7f, 0xc6, 0xee, 0xf1)
	codecAPIForceKey    = guid(0x398c1b98, 0x8353, 0x475a, 0x9e, 0xf2, 0x8f, 0x26, 0x5d, 0x26, 0x03, 0x45)
	codecAPIMeanBitRate = guid(0xf7222374, 0x2144, 0x4815, 0xb5, 0x50, 0xa3, 0x7f, 0x8e, 0x12, 0xee, 0x52)
)

const (
	mfVersion             = 0x00020070
	mfEUnsupported        = 0xC00D6D60
	mfETransformNeedInput = 0xC00D6D72
	mfETransformStreamChg = 0xC00D6D61
	mftMsgBeginStreaming  = 0x10000000
	mftMsgStartOfStream   = 0x10000003
	mftMsgEndOfStream     = 0x10000002
	mftMsgDrain           = 0x00000001
	mftProvidesSamples    = 0x100
	h264ProfileBaseline   = 66
	vtUI4                 = 19
	vtBool                = 11
)

type mftOutputDataBuffer struct {
	StreamID uint32
	_        uint32
	Sample   *comObj
	Status   uint32
	_        uint32
	Events   *comObj
}

type mftOutputStreamInfo struct {
	Flags, Size, Alignment uint32
}

type variant struct {
	VT  uint16
	_   [3]uint16
	Val uint64
	_   uint64
}

// H264Encoder BGRA/NV12 kareleri H.264'e kodlar. Tek bir iş parçacığından kullanılmalıdır
// (NewH264Encoder iş parçacığını kilitlemez; çağıran runtime.LockOSThread yapmalıdır).
type H264Encoder struct {
	W, H     int
	fps      int
	mft      *comObj
	codecAPI *comObj
	provides bool
	outSize  uint32
	frame    int64
	nv12     []byte
	comInit  bool
}

// NewH264Encoder w×h (çift sayıya yuvarlanır) için kodlayıcı açar. bitrate bit/sn.
func NewH264Encoder(w, h, fps, bitrate int) (e *H264Encoder, err error) {
	if procMFStartup.Find() != nil {
		return nil, errors.New("Media Foundation yok")
	}
	w, h = w&^1, h&^1
	if fps <= 0 {
		fps = 30
	}
	e = &H264Encoder{W: w, H: h, fps: fps}
	r, _, _ := procCoInitializeEx.Call(0, 0)
	e.comInit = int32(r) >= 0
	self := e
	defer func() {
		if err != nil {
			self.Close()
			e = nil
		}
	}()
	if r, _, _ := procMFStartup.Call(mfVersion, 0); int32(r) < 0 {
		return nil, hr(r, "MFStartup")
	}
	if e.mft = findSyncH264Encoder(); e.mft == nil {
		if r, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMSH264Encoder)), 0, 1, /*CLSCTX_INPROC_SERVER*/
			uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&e.mft))); int32(r) < 0 {
			procMFShutdown.Call()
			e.mft = nil
			return nil, fmt.Errorf("H.264 kodlayıcı yok (Media Feature Pack gerekebilir): 0x%08X", uint32(r))
		}
	}
	// Düşük gecikme (MF_LOW_LATENCY) türlerden önce: kodlayıcı kare biriktirmesin
	var attrs *comObj
	if int32(e.mft.call(8, uintptr(unsafe.Pointer(&attrs)))) >= 0 && attrs != nil {
		setU32(attrs, &codecAPILowLatency, 1)
		attrs.release()
	}
	// Çıktı türü önce ayarlanmalı
	out, err := newMediaType()
	if err != nil {
		return nil, err
	}
	defer out.release()
	setGUID(out, &mfMTMajorType, &mfMediaTypeVideo)
	setGUID(out, &mfMTSubtype, &mfVideoFormatH264)
	setU32(out, &mfMTAvgBitrate, uint32(bitrate))
	setU64(out, &mfMTFrameSize, uint64(w)<<32|uint64(h))
	setU64(out, &mfMTFrameRate, uint64(fps)<<32|1)
	setU64(out, &mfMTPixelAspect, 1<<32|1)
	setU32(out, &mfMTInterlaceMode, 2) // progressive
	setU32(out, &mfMTMpeg2Profile, h264ProfileBaseline)
	if err := hr(e.mft.call(16, 0, uintptr(unsafe.Pointer(out)), 0), "SetOutputType"); err != nil {
		return nil, err
	}
	in, err := newMediaType()
	if err != nil {
		return nil, err
	}
	defer in.release()
	setGUID(in, &mfMTMajorType, &mfMediaTypeVideo)
	setGUID(in, &mfMTSubtype, &mfVideoFormatNV12)
	setU64(in, &mfMTFrameSize, uint64(w)<<32|uint64(h))
	setU64(in, &mfMTFrameRate, uint64(fps)<<32|1)
	setU64(in, &mfMTPixelAspect, 1<<32|1)
	setU32(in, &mfMTInterlaceMode, 2)
	if err := hr(e.mft.call(15, 0, uintptr(unsafe.Pointer(in)), 0), "SetInputType"); err != nil {
		return nil, err
	}
	// Düşük gecikme, uzun GOP (anahtar kare yalnızca istenince)
	if r := e.mft.call(0, uintptr(unsafe.Pointer(&iidICodecAPI)), uintptr(unsafe.Pointer(&e.codecAPI))); int32(r) >= 0 {
		e.setCodec(&codecAPILowLatency, vtBool, 0xFFFF)
		e.setCodec(&codecAPIGOPSize, vtUI4, uint64(fps*60))
	}
	var si mftOutputStreamInfo
	e.mft.call(7, 0, uintptr(unsafe.Pointer(&si)))
	e.provides = si.Flags&mftProvidesSamples != 0
	e.outSize = max(si.Size, uint32(w*h))
	e.mft.call(23, mftMsgBeginStreaming, 0)
	e.mft.call(23, mftMsgStartOfStream, 0)
	e.nv12 = make([]byte, w*h*3/2)
	return e, nil
}

func (e *H264Encoder) setCodec(api *windows.GUID, vt uint16, val uint64) {
	if e.codecAPI == nil {
		return
	}
	v := variant{VT: vt, Val: val}
	e.codecAPI.call(9, uintptr(unsafe.Pointer(api)), uintptr(unsafe.Pointer(&v)))
}

// SetBitrate ortalama bit hızını değiştirir (bit/sn).
func (e *H264Encoder) SetBitrate(bps int) { e.setCodec(&codecAPIMeanBitRate, vtUI4, uint64(bps)) }

func newMediaType() (*comObj, error) {
	var t *comObj
	r, _, _ := procMFCreateMediaType.Call(uintptr(unsafe.Pointer(&t)))
	return t, hr(r, "MFCreateMediaType")
}

func setGUID(a *comObj, key, val *windows.GUID) {
	a.call(24, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(val)))
}
func setU32(a *comObj, key *windows.GUID, v uint32) {
	a.call(21, uintptr(unsafe.Pointer(key)), uintptr(v))
}
func setU64(a *comObj, key *windows.GUID, v uint64) {
	a.call(22, uintptr(unsafe.Pointer(key)), uintptr(v))
}

// EncodeBGRA BGRA kareyi (satır = srcW*4) kodlar. key true ise anahtar kare zorlanır.
// Dönen Annex B verisi bir sonraki çağrıya kadar geçerlidir; isKey çıktıda IDR olup olmadığıdır.
func (e *H264Encoder) EncodeBGRA(bgra []byte, srcW int, key bool) (out []byte, isKey bool, err error) {
	BGRAToNV12(e.nv12, bgra, srcW, e.W, e.H)
	return e.EncodeNV12(e.nv12, key)
}

// EncodeNV12 NV12 kareyi kodlar.
func (e *H264Encoder) EncodeNV12(nv12 []byte, key bool) (out []byte, isKey bool, err error) {
	if key {
		e.setCodec(&codecAPIForceKey, vtUI4, 1)
	}
	var buf *comObj
	if r, _, _ := procMFCreateMemoryBuffer.Call(uintptr(len(nv12)), uintptr(unsafe.Pointer(&buf))); int32(r) < 0 {
		return nil, false, hr(r, "MFCreateMemoryBuffer")
	}
	defer buf.release()
	var p unsafe.Pointer
	var maxLen, curLen uint32
	if err := hr(buf.call(3, uintptr(unsafe.Pointer(&p)), uintptr(unsafe.Pointer(&maxLen)), uintptr(unsafe.Pointer(&curLen))), "Lock"); err != nil {
		return nil, false, err
	}
	copy(unsafe.Slice((*byte)(p), len(nv12)), nv12)
	buf.call(4)
	buf.call(6, uintptr(len(nv12)))
	var sample *comObj
	if r, _, _ := procMFCreateSample.Call(uintptr(unsafe.Pointer(&sample))); int32(r) < 0 {
		return nil, false, hr(r, "MFCreateSample")
	}
	defer sample.release()
	sample.call(42, uintptr(unsafe.Pointer(buf)))
	dur := int64(10_000_000 / e.fps)
	sample.call(36, uintptr(e.frame*dur))
	sample.call(38, uintptr(dur))
	e.frame++
	if err := hr(e.mft.call(24, 0, uintptr(unsafe.Pointer(sample)), 0), "ProcessInput"); err != nil {
		return nil, false, err
	}
	var result []byte
	for {
		db := mftOutputDataBuffer{}
		var own *comObj
		if !e.provides {
			var ob *comObj
			if r, _, _ := procMFCreateMemoryBuffer.Call(uintptr(e.outSize), uintptr(unsafe.Pointer(&ob))); int32(r) < 0 {
				return nil, false, hr(r, "MFCreateMemoryBuffer")
			}
			if r, _, _ := procMFCreateSample.Call(uintptr(unsafe.Pointer(&own))); int32(r) < 0 {
				ob.release()
				return nil, false, hr(r, "MFCreateSample")
			}
			own.call(42, uintptr(unsafe.Pointer(ob)))
			ob.release()
			db.Sample = own
		}
		var status uint32
		r := e.mft.call(25, 0, 1, uintptr(unsafe.Pointer(&db)), uintptr(unsafe.Pointer(&status)))
		if uint32(r) == mfETransformNeedInput {
			if own != nil {
				own.release()
			}
			break
		}
		if int32(r) < 0 {
			if own != nil {
				own.release()
			}
			return nil, false, hr(r, "ProcessOutput")
		}
		if db.Sample != nil {
			var cb *comObj
			if int32(db.Sample.call(41, uintptr(unsafe.Pointer(&cb)))) >= 0 {
				var dp unsafe.Pointer
				var ml, cl uint32
				if int32(cb.call(3, uintptr(unsafe.Pointer(&dp)), uintptr(unsafe.Pointer(&ml)), uintptr(unsafe.Pointer(&cl)))) >= 0 {
					result = append(result, unsafe.Slice((*byte)(dp), cl)...)
					cb.call(4)
				}
				cb.release()
			}
			db.Sample.release()
		}
		if db.Events != nil {
			db.Events.release()
		}
	}
	return result, hasIDR(result), nil
}

// hasIDR Annex B akışında IDR (tür 5) NAL birimi var mı.
func hasIDR(b []byte) bool {
	for i := 0; i+3 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if b[i+3]&0x1F == 5 {
				return true
			}
			i += 2
		}
	}
	return false
}

// Close kodlayıcıyı kapatır.
func (e *H264Encoder) Close() {
	if e.codecAPI != nil {
		e.codecAPI.release()
		e.codecAPI = nil
	}
	if e.mft != nil {
		e.mft.call(23, mftMsgEndOfStream, 0)
		e.mft.release()
		e.mft = nil
		procMFShutdown.Call()
	}
	if e.comInit {
		procCoUninitialize.Call()
		e.comInit = false
	}
}

// BGRAToNV12 BGRA görüntüyü (satır = srcW*4) w×h NV12'ye dönüştürür (BT.601, sınırlı aralık).
func BGRAToNV12(dst, src []byte, srcW, w, h int) {
	ySize := w * h
	uv := dst[ySize:]
	stride := srcW * 4
	for y := 0; y < h; y += 2 {
		r0 := src[y*stride:]
		r1 := src[(y+1)*stride:]
		d0 := dst[y*w:]
		d1 := dst[(y+1)*w:]
		u := uv[(y/2)*w:]
		for x := 0; x < w; x += 2 {
			i := x * 4
			b00, g00, r00 := int32(r0[i]), int32(r0[i+1]), int32(r0[i+2])
			b01, g01, r01 := int32(r0[i+4]), int32(r0[i+5]), int32(r0[i+6])
			b10, g10, r10 := int32(r1[i]), int32(r1[i+1]), int32(r1[i+2])
			b11, g11, r11 := int32(r1[i+4]), int32(r1[i+5]), int32(r1[i+6])
			d0[x] = byte((66*r00 + 129*g00 + 25*b00 + 128 + 4096) >> 8)
			d0[x+1] = byte((66*r01 + 129*g01 + 25*b01 + 128 + 4096) >> 8)
			d1[x] = byte((66*r10 + 129*g10 + 25*b10 + 128 + 4096) >> 8)
			d1[x+1] = byte((66*r11 + 129*g11 + 25*b11 + 128 + 4096) >> 8)
			rr := (r00 + r01 + r10 + r11) >> 2
			gg := (g00 + g01 + g10 + g11) >> 2
			bb := (b00 + b01 + b10 + b11) >> 2
			u[x] = byte((-38*rr - 74*gg + 112*bb + 128 + 32768) >> 8)
			u[x+1] = byte((112*rr - 94*gg - 18*bb + 128 + 32768) >> 8)
		}
	}
}

var _ = runtime.LockOSThread

var (
	procMFTEnumEx           = modmfplat.NewProc("MFTEnumEx")
	mftCategoryVideoEncoder = guid(0xf79eac7d, 0xe545, 0x4387, 0xbd, 0xee, 0xd6, 0x47, 0xd7, 0xbd, 0xe4, 0x2a)
)

type mftRegisterTypeInfo struct {
	Major, Sub windows.GUID
}

// findSyncH264Encoder kayıtlı eşzamanlı (yazılım) H.264 kodlayıcıyı bulur ve oluşturur.
func findSyncH264Encoder() *comObj {
	if procMFTEnumEx.Find() != nil {
		return nil
	}
	out := mftRegisterTypeInfo{Major: mfMediaTypeVideo, Sub: mfVideoFormatH264}
	var arr **comObj
	var n uint32
	const flags = 0x1 | 0x10 | 0x40 // SYNCMFT | LOCALMFT | SORTANDFILTER
	cat := mftCategoryVideoEncoder
	r, _, _ := procMFTEnumEx.Call(uintptr(unsafe.Pointer(&cat)), flags, 0, uintptr(unsafe.Pointer(&out)),
		uintptr(unsafe.Pointer(&arr)), uintptr(unsafe.Pointer(&n)))
	if int32(r) < 0 || n == 0 || arr == nil {
		return nil
	}
	list := unsafe.Slice(arr, n)
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(arr)))
	var mft *comObj
	for _, a := range list {
		if mft == nil {
			var t *comObj
			if int32(a.call(33, uintptr(unsafe.Pointer(&iidIMFTransform)), uintptr(unsafe.Pointer(&t)))) >= 0 {
				mft = t
			}
		}
		a.release()
	}
	return mft
}
