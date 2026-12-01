package client

// Bu bilgisayara gelen oturumlar: bağlantı panelinden yönetim (ses, uzaktan kontrol) ve
// geçmiş kaydı (kim, ne zaman, ne kadar süre bağlandı). ProgNEXT ve Quick Support ortak kullanır.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// MarshalJSON oturumu panel için güncel ses / kontrol durumuyla birlikte verir.
func (s *inSession) MarshalJSON() ([]byte, error) {
	type plain inSession
	out := struct {
		*plain
		NoAudio   bool `json:"no_audio"`
		NoInput   bool `json:"no_input"`
		NoRecord  bool `json:"no_record"`
		Recording bool `json:"recording"`
	}{plain: (*plain)(s)}
	if c := s.In.Ctl; c != nil {
		out.NoAudio, out.NoInput, out.NoRecord, out.Recording = c.NoAudio.Load(), c.NoInput.Load(), c.NoRecord.Load(), c.Recording.Load()
	}
	return json.Marshal(out)
}

// controlSession panelden gelen isteği uygular: {session, no_audio, no_input, disconnect}.
func controlSession(s *inSession, noAudio, noInput, noRecord *bool, disconnect bool) {
	if s == nil {
		return
	}
	if disconnect {
		s.cancel()
		return
	}
	if c := s.In.Ctl; c != nil {
		a, i, r := c.NoAudio.Load(), c.NoInput.Load(), c.NoRecord.Load()
		if noAudio != nil {
			a = *noAudio
		}
		if noInput != nil {
			i = *noInput
		}
		if noRecord != nil {
			r = *noRecord
		}
		c.Set(a, i, r)
	}
}

type controlReq struct {
	Session    string `json:"session"`
	NoAudio    *bool  `json:"no_audio"`
	NoInput    *bool  `json:"no_input"`
	NoRecord   *bool  `json:"no_record"`
	Disconnect bool   `json:"disconnect"`
}

// ConnLog geçmişteki bir gelen bağlantı.
type ConnLog struct {
	Name  string `json:"name"`
	User  string `json:"user,omitempty"`
	IP    string `json:"ip"`
	Start int64  `json:"start"`
	End   int64  `json:"end"`
}

const maxConnLog = 100

// connLogDays bu bilgisayardaki bağlantı geçmişinin saklama süresi (KVKK: gereğinden uzun tutulmaz).
const connLogDays = 180

var connLogMu sync.Mutex

func connLogPath(name string) string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "ProgNEXT", name)
}

// LoadConnLog en yeni başta olmak üzere geçmişi okur.
func LoadConnLog(path string) []ConnLog {
	connLogMu.Lock()
	defer connLogMu.Unlock()
	var l []ConnLog
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &l)
	}
	cut := time.Now().AddDate(0, 0, -connLogDays).Unix()
	out := []ConnLog{}
	for _, e := range l {
		if e.End >= cut {
			out = append(out, e)
		}
	}
	return out
}

// AddConnLog biten oturumu geçmişin başına ekler.
func AddConnLog(path string, s *inSession) {
	e := ConnLog{Name: s.In.ClientName, User: s.In.ClientUser, IP: s.In.ClientIP, Start: s.Started, End: time.Now().Unix()}
	l := LoadConnLog(path)
	connLogMu.Lock()
	defer connLogMu.Unlock()
	l = append([]ConnLog{e}, l...)
	if len(l) > maxConnLog {
		l = l[:maxConnLog]
	}
	os.MkdirAll(filepath.Dir(path), 0o700)
	if b, err := json.MarshalIndent(l, "", "  "); err == nil {
		os.WriteFile(path, b, 0o600)
	}
}

// ClearConnLog geçmişi siler.
func ClearConnLog(path string) {
	connLogMu.Lock()
	defer connLogMu.Unlock()
	os.Remove(path)
}
