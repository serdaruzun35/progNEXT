// Package proto, uçtan uca şifreli oturum içinde taşınan mesaj tiplerini tanımlar.
// Her mesaj: 1 bayt tip + gövde. Kontrol mesajlarının gövdesi JSON, video ve dosya
// verisi ikili (binary) gövdedir.
package proto

import (
	"encoding/binary"
	"encoding/json"
	"errors"
)

// Version derleme sırasında -ldflags "-X prognext/internal/proto.Version=x.y.z" ile ayarlanır.
var Version = "0.0.0-gelistirme"

// Mesaj tipleri
const (
	// JSON gövdeli
	TAuthChallenge byte = 1  // ajan -> istemci
	TAuthResponse  byte = 2  // istemci -> ajan
	TAuthResult    byte = 3  // ajan -> istemci
	TMouse         byte = 10 // istemci -> ajan
	TKey           byte = 11 // istemci -> ajan
	TSettings      byte = 12 // istemci -> ajan (monitör, kalite, fps)
	TFrameAck      byte = 13 // istemci -> ajan
	TCtrlAltDel    byte = 14 // istemci -> ajan
	TRefresh       byte = 15 // istemci -> ajan (tam kare iste)
	TBlockInput    byte = 16 // istemci -> ajan: uzak kullanıcının klavye/faresini engelle/aç
	TRestart       byte = 17 // istemci -> ajan: uzak bilgisayarı yeniden başlat
	TAuth2FA       byte = 18 // ajan -> istemci: iki faktörlü doğrulama kodu iste
	TAuth2FACode   byte = 19 // istemci -> ajan: 6 haneli kod
	TClipText      byte = 20 // iki yönlü
	TClipFiles     byte = 21 // ajan -> istemci: uzakta Ctrl+C ile dosya kopyalandı
	TClipPrepare   byte = 22 // istemci -> ajan: yapıştırılacak dosyalar için geçici klasör iste
	TClipSet       byte = 23 // istemci -> ajan: yüklenen dosyaları uzak panoya koy
	TFileList      byte = 30 // istemci -> ajan
	TFileListResp  byte = 31 // ajan -> istemci
	TFileGet       byte = 32 // istemci -> ajan (indirme başlat)
	TFilePut       byte = 33 // istemci -> ajan (yükleme başlat)
	TFileEnd       byte = 35 // iki yönlü (aktarım bitti)
	TFileResult    byte = 36 // iki yönlü (sonuç)
	TFileOp        byte = 37 // istemci -> ajan (mkdir, delete, rename)
	TFileCancel    byte = 38 // iki yönlü
	TInfo          byte = 40 // ajan -> istemci (ekranlar vb.)
	TStatus        byte = 41 // ajan -> istemci: oturum durumu (giriş engeli vb.)
	TPrivacy       byte = 42 // istemci -> ajan: gizlilik modu aç/kapat
	TAudioCtl      byte = 43 // istemci -> ajan: uzak bilgisayarın sesini gönder / gönderme
	TRecordNotice  byte = 44 // istemci -> ajan: oturumu kaydetmeye başladım / bıraktım (karşı taraf bilgilendirilir)
	TTermOpen      byte = 60 // istemci -> ajan: terminal aç
	TTermInput     byte = 61 // istemci -> ajan: terminale satır gönder
	TTermClose     byte = 62 // istemci -> ajan: terminali kapat
	TTermEvent     byte = 63 // ajan -> istemci: terminal açıldı / kapandı / hata
	TSessions      byte = 64 // ajan -> istemci: bilgisayardaki Windows oturumları (RDP dahil)
	TBye           byte = 50 // iki yönlü

	// İkili gövdeli
	TVideo     byte = 100 // ajan -> istemci
	TFileData  byte = 101 // iki yönlü: xfer u32 | offset u64 | veri
	TTermOut   byte = 102 // ajan -> istemci: terminal u32 | çıktı
	TAudio     byte = 103 // ajan -> istemci: hız u32 | kanal u8 | 16 bit PCM
	TVideoH264 byte = 104 // ajan -> istemci: seq u32 | w u16 | h u16 | cx i16 | cy i16 | bayrak u8 (1=anahtar) | H.264 Annex B
)

// IsJSON tip numarasının JSON gövdeli olup olmadığını söyler.
func IsJSON(t byte) bool { return t < 100 }

type AuthChallenge struct {
	Salts    [][]byte `json:"salts"`
	ArgonT   uint32   `json:"argon_t"`
	ArgonM   uint32   `json:"argon_m"` // KiB
	ArgonP   uint8    `json:"argon_p"`
	Hostname string   `json:"hostname"`
	Version  string   `json:"version"`
}

type AuthResponse struct {
	Proofs     [][]byte `json:"proofs"`
	ClientName string   `json:"client_name"`
	ClientUser string   `json:"client_user"`
}

type Screen struct {
	Index   int    `json:"index"`
	Name    string `json:"name"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	Primary bool   `json:"primary"`
}

type AuthResult struct {
	OK      bool     `json:"ok"`
	Error   string   `json:"error,omitempty"`
	Screens []Screen `json:"screens,omitempty"`
	Service bool     `json:"service"` // gözetimsiz (servis) modunda mı
	Perms   *Perms   `json:"perms,omitempty"`
}

// Perms karşı tarafın bu oturumda izin verdiği işlemler (nil = hepsi; eski ajanlar).
type Perms struct {
	Input      bool `json:"input"`
	Clipboard  bool `json:"clipboard"`
	Files      bool `json:"files"`
	Restart    bool `json:"restart"`
	Record     bool `json:"record"`
	BlockInput bool `json:"block_input"`
	Privacy    bool `json:"privacy"`
	Terminal   bool `json:"terminal"`
	Audio      bool `json:"audio"`
}

type Privacy struct {
	On bool `json:"on"`
}

type TermOpen struct {
	ID    uint32 `json:"id"`
	Shell string `json:"shell"` // "powershell" | "cmd"
}

type TermInput struct {
	ID   uint32 `json:"id"`
	Data string `json:"data"`
}

type TermClose struct {
	ID uint32 `json:"id"`
}

type TermEvent struct {
	ID     uint32 `json:"id"`
	Opened bool   `json:"opened,omitempty"`
	Exited bool   `json:"exited,omitempty"`
	User   string `json:"user,omitempty"`
	Error  string `json:"error,omitempty"`
}

// WinSession bir Windows oturumu (konsol veya RDP).
type WinSession struct {
	ID      uint32 `json:"id"`
	Name    string `json:"name"` // "Console", "RDP-Tcp#3"
	User    string `json:"user"`
	Current bool   `json:"current"`
}

type Sessions struct {
	List []WinSession `json:"list"`
}

type BlockInput struct {
	On bool `json:"on"`
}

// Status oturum sırasında ajandan gelen durum bildirimi.
type Status struct {
	BlockInput bool   `json:"block_input"`
	Privacy    bool   `json:"privacy"`
	Error      string `json:"error,omitempty"`
	// Karşı taraftaki kişinin bu oturum için kapattıkları (Quick Support / bağlantı paneli)
	HostNoAudio  bool `json:"host_no_audio,omitempty"`
	HostNoInput  bool `json:"host_no_input,omitempty"`
	HostNoRecord bool `json:"host_no_record,omitempty"` // karşı taraf kayda izin vermiyor
}

type RecordNotice struct {
	On bool `json:"on"`
}

type AudioCtl struct {
	On bool `json:"on"`
}

// EncodeAudio ses parçası çerçevesi.
func EncodeAudio(rate, channels int, pcm []int16) []byte {
	out := make([]byte, 1+5+2*len(pcm))
	out[0] = TAudio
	binary.LittleEndian.PutUint32(out[1:], uint32(rate))
	out[5] = byte(channels)
	for i, v := range pcm {
		binary.LittleEndian.PutUint16(out[6+2*i:], uint16(v))
	}
	return out
}

type Auth2FACode struct {
	Code string `json:"code"`
}

type Info struct {
	Screens []Screen `json:"screens"`
	Desktop string   `json:"desktop"`           // Default / Winlogon
	Capture string   `json:"capture,omitempty"` // ekran yakalama yöntemi: DirectX | GDI
	Codec   string   `json:"codec,omitempty"`   // görüntü kodlayıcı: H.264 | JPEG
}

type Mouse struct {
	X       int `json:"x"` // monitöre göre piksel
	Y       int `json:"y"`
	Buttons int `json:"b"` // bit0 sol, bit1 sağ, bit2 orta
	WheelY  int `json:"wy,omitempty"`
	WheelX  int `json:"wx,omitempty"`
}

type Key struct {
	Code string `json:"code"` // KeyboardEvent.code
	Down bool   `json:"down"`
}

type Settings struct {
	Screen  int    `json:"screen"`
	Quality int    `json:"quality"`         // 10..95
	FPS     int    `json:"fps"`             // 1..30
	Codec   string `json:"codec,omitempty"` // "h264" (izleyici çözebiliyorsa) | "jpeg" / boş
}

type FrameAck struct {
	Seq uint32 `json:"seq"`
}

type ClipText struct {
	Text string `json:"text"`
}

type FileEntry struct {
	Name  string `json:"name"`
	Dir   bool   `json:"dir"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
}

// ClipFile panoya kopyalanmış bir öğe (klasörler açılmış, düz liste).
type ClipFile struct {
	Rel  string `json:"rel"`  // kök öğeye göre göreli yol ("Rapor\ocak.xlsx")
	Path string `json:"path"` // kaynaktaki tam yol
	Dir  bool   `json:"dir,omitempty"`
	Size int64  `json:"size,omitempty"`
}

type ClipFiles struct {
	ID        uint32     `json:"id"`
	Roots     []string   `json:"roots"` // en üstteki öğelerin adları
	Files     []ClipFile `json:"files"`
	Total     int64      `json:"total"`
	Truncated bool       `json:"truncated,omitempty"`
}

type ClipPrepare struct {
	Req uint32 `json:"req"`
}

type ClipSet struct {
	Req   uint32   `json:"req"`
	Dir   string   `json:"dir"`
	Roots []string `json:"roots"`
}

type FileList struct {
	Req  uint32 `json:"req"`
	Path string `json:"path"`
}

type FileListResp struct {
	Req     uint32      `json:"req"`
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
	Error   string      `json:"error,omitempty"`
}

type FileGet struct {
	Xfer   uint32 `json:"xfer"`
	Path   string `json:"path"`
	Offset int64  `json:"offset"`
}

type FilePut struct {
	Xfer   uint32 `json:"xfer"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	Offset int64  `json:"offset"` // devam ettirme için
}

type FileEnd struct {
	Xfer   uint32 `json:"xfer"`
	Size   int64  `json:"size"`
	SHA256 []byte `json:"sha256,omitempty"` // tüm dosyanın özeti
	Error  string `json:"error,omitempty"`
}

type FileResult struct {
	Xfer   uint32 `json:"xfer"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Offset int64  `json:"offset,omitempty"` // FilePut yanıtı: kaldığı yer
	Path   string `json:"path,omitempty"`   // ClipPrepare yanıtı: geçici klasör
}

type FileOp struct {
	Req  uint32 `json:"req"`
	Op   string `json:"op"` // mkdir | delete | rename
	Path string `json:"path"`
	To   string `json:"to,omitempty"`
}

type FileCancel struct {
	Xfer uint32 `json:"xfer"`
}

type Bye struct {
	Reason  string `json:"reason,omitempty"`
	Lock    bool   `json:"lock,omitempty"`    // istemci: oturum bitince uzak bilgisayarı kilitle
	Restart bool   `json:"restart,omitempty"` // ajan: bilgisayar yeniden başlatılıyor
}

// Encode bir JSON mesajı çerçeveler.
func Encode(t byte, v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 1+len(b))
	out[0] = t
	copy(out[1:], b)
	return out, nil
}

// MustEncode hata vermeyecek tipler için.
func MustEncode(t byte, v any) []byte {
	b, err := Encode(t, v)
	if err != nil {
		panic(err)
	}
	return b
}

var ErrShort = errors.New("proto: kısa mesaj")

// Split tip ve gövdeyi ayırır.
func Split(msg []byte) (byte, []byte, error) {
	if len(msg) < 1 {
		return 0, nil, ErrShort
	}
	return msg[0], msg[1:], nil
}

// FileData çerçevesi
func EncodeFileData(xfer uint32, offset int64, data []byte) []byte {
	out := make([]byte, 1+4+8+len(data))
	out[0] = TFileData
	binary.LittleEndian.PutUint32(out[1:], xfer)
	binary.LittleEndian.PutUint64(out[5:], uint64(offset))
	copy(out[13:], data)
	return out
}

func DecodeFileData(body []byte) (xfer uint32, offset int64, data []byte, err error) {
	if len(body) < 12 {
		return 0, 0, nil, ErrShort
	}
	return binary.LittleEndian.Uint32(body), int64(binary.LittleEndian.Uint64(body[4:])), body[12:], nil
}

// Video çerçevesi:
//
//	seq u32 | ekranW u16 | ekranH u16 | imleçX i16 | imleçY i16 | karoSayısı u16 |
//	her karo: x u16 | y u16 | w u16 | h u16 | len u32 | jpeg
const VideoHeaderLen = 4 + 2 + 2 + 2 + 2 + 2
const TileHeaderLen = 2 + 2 + 2 + 2 + 4

type Tile struct {
	X, Y, W, H int
	JPEG       []byte
}

func EncodeVideo(seq uint32, sw, sh, cx, cy int, tiles []Tile) []byte {
	n := 1 + VideoHeaderLen
	for _, t := range tiles {
		n += TileHeaderLen + len(t.JPEG)
	}
	out := make([]byte, n)
	out[0] = TVideo
	p := out[1:]
	le := binary.LittleEndian
	le.PutUint32(p[0:], seq)
	le.PutUint16(p[4:], uint16(sw))
	le.PutUint16(p[6:], uint16(sh))
	le.PutUint16(p[8:], uint16(int16(cx)))
	le.PutUint16(p[10:], uint16(int16(cy)))
	le.PutUint16(p[12:], uint16(len(tiles)))
	off := VideoHeaderLen
	for _, t := range tiles {
		le.PutUint16(p[off:], uint16(t.X))
		le.PutUint16(p[off+2:], uint16(t.Y))
		le.PutUint16(p[off+4:], uint16(t.W))
		le.PutUint16(p[off+6:], uint16(t.H))
		le.PutUint32(p[off+8:], uint32(len(t.JPEG)))
		off += TileHeaderLen
		copy(p[off:], t.JPEG)
		off += len(t.JPEG)
	}
	return out
}

type VideoHeader struct {
	Seq       uint32
	SW, SH    int
	CX, CY    int
	TileCount int
}

func DecodeVideoHeader(body []byte) (VideoHeader, error) {
	if len(body) < VideoHeaderLen {
		return VideoHeader{}, ErrShort
	}
	le := binary.LittleEndian
	return VideoHeader{
		Seq:       le.Uint32(body),
		SW:        int(le.Uint16(body[4:])),
		SH:        int(le.Uint16(body[6:])),
		CX:        int(int16(le.Uint16(body[8:]))),
		CY:        int(int16(le.Uint16(body[10:]))),
		TileCount: int(le.Uint16(body[12:])),
	}, nil
}

// H264HeaderLen TVideoH264 gövdesindeki başlık uzunluğu.
const H264HeaderLen = 4 + 2 + 2 + 2 + 2 + 1

// EncodeVideoH264 H.264 kare çerçevesi.
func EncodeVideoH264(seq uint32, w, h, cx, cy int, key bool, data []byte) []byte {
	out := make([]byte, 1+H264HeaderLen+len(data))
	out[0] = TVideoH264
	p := out[1:]
	le := binary.LittleEndian
	le.PutUint32(p[0:], seq)
	le.PutUint16(p[4:], uint16(w))
	le.PutUint16(p[6:], uint16(h))
	le.PutUint16(p[8:], uint16(int16(cx)))
	le.PutUint16(p[10:], uint16(int16(cy)))
	if key {
		p[12] = 1
	}
	copy(p[H264HeaderLen:], data)
	return out
}
