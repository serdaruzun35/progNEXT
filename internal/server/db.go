package server

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type DB struct{ *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS devices(
  id TEXT PRIMARY KEY,
  pubkey BLOB UNIQUE NOT NULL,
  hostname TEXT NOT NULL DEFAULT '',
  os TEXT NOT NULL DEFAULT '',
  version TEXT NOT NULL DEFAULT '',
  alias TEXT NOT NULL DEFAULT '',
  grp TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  blocked INTEGER NOT NULL DEFAULT 0,
  service INTEGER NOT NULL DEFAULT 0,
  last_ip TEXT NOT NULL DEFAULT '',
  last_seen INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS users(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  username TEXT UNIQUE NOT NULL COLLATE NOCASE,
  pass_hash TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT 'user',
  disabled INTEGER NOT NULL DEFAULT 0,
  created INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tokens(
  hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  kind TEXT NOT NULL,
  expires INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS conn_log(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  started INTEGER NOT NULL,
  ended INTEGER NOT NULL DEFAULT 0,
  target_id TEXT NOT NULL,
  client_ip TEXT NOT NULL DEFAULT '',
  client_name TEXT NOT NULL DEFAULT '',
  client_user TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS conn_log_started ON conn_log(started);
CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

func OpenDB(path string) (*DB, error) {
	d, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(1)
	if _, err := d.Exec(schema); err != nil {
		return nil, err
	}
	if _, err := d.Exec(eventsSchema); err != nil {
		return nil, err
	}
	return &DB{d}, nil
}

func now() int64 { return time.Now().Unix() }

// ---- Cihazlar ----

type Device struct {
	ID       string `json:"id"`
	PubKey   []byte `json:"-"`
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Version  string `json:"version"`
	Alias    string `json:"alias"`
	Group    string `json:"group"`
	Note     string `json:"note"`
	Blocked  bool   `json:"blocked"`
	Service  bool   `json:"service"`
	LastIP   string `json:"last_ip"`
	LastSeen int64  `json:"last_seen"`
	Created  int64  `json:"created"`
	Online   bool   `json:"online"`
}

const devCols = `id,pubkey,hostname,os,version,alias,grp,note,blocked,service,last_ip,last_seen,created`

func scanDevice(r interface{ Scan(...any) error }) (*Device, error) {
	var d Device
	var bl, sv int
	err := r.Scan(&d.ID, &d.PubKey, &d.Hostname, &d.OS, &d.Version, &d.Alias, &d.Group, &d.Note, &bl, &sv, &d.LastIP, &d.LastSeen, &d.Created)
	d.Blocked, d.Service = bl != 0, sv != 0
	return &d, err
}

func (db *DB) DeviceByPubKey(pub []byte) (*Device, error) {
	d, err := scanDevice(db.QueryRow(`SELECT `+devCols+` FROM devices WHERE pubkey=?`, pub))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

func (db *DB) DeviceByID(id string) (*Device, error) {
	d, err := scanDevice(db.QueryRow(`SELECT `+devCols+` FROM devices WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return d, err
}

func (db *DB) Devices() ([]*Device, error) {
	rows, err := db.Query(`SELECT ` + devCols + ` FROM devices ORDER BY grp, alias, hostname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func randomID() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(900000000))
	return fmt.Sprintf("%09d", n.Int64()+100000000)
}

// RegisterDevice cihazı açık anahtarına göre bulur veya yeni ID ile oluşturur.
func (db *DB) RegisterDevice(pub []byte, hostname, osName, version, ip string, service bool) (*Device, error) {
	d, err := db.DeviceByPubKey(pub)
	if err != nil {
		return nil, err
	}
	sv := 0
	if service {
		sv = 1
	}
	if d == nil {
		for i := 0; i < 20; i++ {
			id := randomID()
			_, err = db.Exec(`INSERT INTO devices(id,pubkey,hostname,os,version,service,last_ip,last_seen,created) VALUES(?,?,?,?,?,?,?,?,?)`,
				id, pub, hostname, osName, version, sv, ip, now(), now())
			if err == nil {
				return db.DeviceByID(id)
			}
		}
		return nil, err
	}
	_, err = db.Exec(`UPDATE devices SET hostname=?,os=?,version=?,service=?,last_ip=?,last_seen=? WHERE id=?`,
		hostname, osName, version, sv, ip, now(), d.ID)
	if err != nil {
		return nil, err
	}
	return db.DeviceByID(d.ID)
}

func (db *DB) TouchDevice(id string) {
	db.Exec(`UPDATE devices SET last_seen=? WHERE id=?`, now(), id)
}

func (db *DB) UpdateDevice(id, alias, group, note string, blocked bool) error {
	b := 0
	if blocked {
		b = 1
	}
	_, err := db.Exec(`UPDATE devices SET alias=?,grp=?,note=?,blocked=? WHERE id=?`, alias, group, note, b, id)
	return err
}

// ChangeDeviceID cihazın ID'sini değiştirir; bağlantı kayıtları yeni ID'ye taşınır.
func (db *DB) ChangeDeviceID(oldID, newID string) error {
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM devices WHERE id=?`, newID).Scan(&n)
	if n > 0 {
		return errors.New("bu ID başka bir cihaz tarafından kullanılıyor")
	}
	if _, err := db.Exec(`UPDATE devices SET id=? WHERE id=?`, newID, oldID); err != nil {
		return err
	}
	db.Exec(`UPDATE conn_log SET target_id=? WHERE target_id=?`, newID, oldID)
	return nil
}

func (db *DB) DeleteDevice(id string) error {
	_, err := db.Exec(`DELETE FROM devices WHERE id=?`, id)
	return err
}

// ---- Kullanıcılar ----

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	PassHash string `json:"-"`
	Role     string `json:"role"` // admin | user
	Disabled bool   `json:"disabled"`
	Created  int64  `json:"created"`
}

func scanUser(r interface{ Scan(...any) error }) (*User, error) {
	var u User
	var dis int
	err := r.Scan(&u.ID, &u.Username, &u.PassHash, &u.Role, &dis, &u.Created)
	u.Disabled = dis != 0
	return &u, err
}

const userCols = `id,username,pass_hash,role,disabled,created`

func (db *DB) UserByName(name string) (*User, error) {
	u, err := scanUser(db.QueryRow(`SELECT `+userCols+` FROM users WHERE username=?`, name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func (db *DB) UserByID(id int64) (*User, error) {
	u, err := scanUser(db.QueryRow(`SELECT `+userCols+` FROM users WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

func (db *DB) Users() ([]*User, error) {
	rows, err := db.Query(`SELECT ` + userCols + ` FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (db *DB) UserCount() (n int, err error) {
	err = db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return
}

func hashPass(p string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(p), 12)
	return string(b), err
}

func CheckPass(u *User, p string) bool {
	return bcrypt.CompareHashAndPassword([]byte(u.PassHash), []byte(p)) == nil
}

func (db *DB) CreateUser(name, pass, role string) error {
	h, err := hashPass(pass)
	if err != nil {
		return err
	}
	_, err = db.Exec(`INSERT INTO users(username,pass_hash,role,created) VALUES(?,?,?,?)`, name, h, role, now())
	return err
}

func (db *DB) SetUserPassword(id int64, pass string) error {
	h, err := hashPass(pass)
	if err != nil {
		return err
	}
	_, err = db.Exec(`UPDATE users SET pass_hash=? WHERE id=?`, h, id)
	if err == nil {
		db.Exec(`DELETE FROM tokens WHERE user_id=?`, id)
	}
	return err
}

func (db *DB) UpdateUser(id int64, role string, disabled bool) error {
	d := 0
	if disabled {
		d = 1
		db.Exec(`DELETE FROM tokens WHERE user_id=?`, id)
	}
	_, err := db.Exec(`UPDATE users SET role=?,disabled=? WHERE id=?`, role, d, id)
	return err
}

func (db *DB) DeleteUser(id int64) error {
	db.Exec(`DELETE FROM tokens WHERE user_id=?`, id)
	_, err := db.Exec(`DELETE FROM users WHERE id=?`, id)
	return err
}

func (db *DB) AdminCount() (n int, err error) {
	err = db.QueryRow(`SELECT COUNT(*) FROM users WHERE role='admin' AND disabled=0`).Scan(&n)
	return
}

// ---- Belirteçler (oturum) ----

func tokenHash(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

func (db *DB) NewToken(userID int64, kind string, ttl time.Duration) (string, int64, error) {
	b := make([]byte, 32)
	rand.Read(b)
	t := hex.EncodeToString(b)
	exp := time.Now().Add(ttl).Unix()
	db.Exec(`DELETE FROM tokens WHERE expires<?`, now())
	_, err := db.Exec(`INSERT INTO tokens(hash,user_id,kind,expires) VALUES(?,?,?,?)`, tokenHash(t), userID, kind, exp)
	return t, exp, err
}

func (db *DB) TokenUser(t, kind string) (*User, error) {
	if t == "" {
		return nil, nil
	}
	var uid int64
	err := db.QueryRow(`SELECT user_id FROM tokens WHERE hash=? AND kind=? AND expires>?`, tokenHash(t), kind, now()).Scan(&uid)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u, err := db.UserByID(uid)
	if u != nil && u.Disabled {
		return nil, nil
	}
	return u, err
}

func (db *DB) DeleteToken(t string) {
	db.Exec(`DELETE FROM tokens WHERE hash=?`, tokenHash(t))
}

// ---- Bağlantı kayıtları ----

type ConnLog struct {
	ID         int64  `json:"id"`
	Started    int64  `json:"started"`
	Ended      int64  `json:"ended"`
	TargetID   string `json:"target_id"`
	ClientIP   string `json:"client_ip"`
	ClientName string `json:"client_name"`
	ClientUser string `json:"client_user"`
	Status     string `json:"status"`
	Error      string `json:"error"`
	TargetName string `json:"target_name"`
}

func (db *DB) LogStart(target, ip, name, user string) int64 {
	r, err := db.Exec(`INSERT INTO conn_log(started,target_id,client_ip,client_name,client_user,status) VALUES(?,?,?,?,?,?)`,
		now(), target, ip, name, user, "bağlanıyor")
	if err != nil {
		return 0
	}
	id, _ := r.LastInsertId()
	return id
}

func (db *DB) LogStatus(id int64, status, errText string) {
	db.Exec(`UPDATE conn_log SET status=?,error=? WHERE id=?`, status, errText, id)
}

func (db *DB) LogEnd(id int64) {
	db.Exec(`UPDATE conn_log SET ended=? WHERE id=?`, now(), id)
}

func (db *DB) Logs(limit int, target string) ([]*ConnLog, error) {
	q := `SELECT l.id,l.started,l.ended,l.target_id,l.client_ip,l.client_name,l.client_user,l.status,l.error,
	      COALESCE(NULLIF(d.alias,''),d.hostname,'') FROM conn_log l LEFT JOIN devices d ON d.id=l.target_id`
	args := []any{}
	if target != "" {
		q += ` WHERE l.target_id=?`
		args = append(args, target)
	}
	q += ` ORDER BY l.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*ConnLog
	for rows.Next() {
		var l ConnLog
		if err := rows.Scan(&l.ID, &l.Started, &l.Ended, &l.TargetID, &l.ClientIP, &l.ClientName, &l.ClientUser, &l.Status, &l.Error, &l.TargetName); err != nil {
			return nil, err
		}
		out = append(out, &l)
	}
	return out, rows.Err()
}

// ---- Ayarlar ----

func (db *DB) Setting(key, def string) string {
	var v string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v); err != nil {
		return def
	}
	return v
}

func (db *DB) SetSetting(key, value string) error {
	_, err := db.Exec(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
