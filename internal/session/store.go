package session

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"nimaime/spdhelper/internal/spd"
)

var ErrMissing = errors.New("会话不存在或已过期")
var validID = regexp.MustCompile(`^[a-f0-9]{64}$`)

type Store struct {
	mu   sync.Mutex
	dir  string
	aead cipher.AEAD
}

// Keep supplier state out of spd.Client's account-wide intranet cache.
type record struct {
	spd.Session
	Supplier *spd.SupplierSession `json:"supplier,omitempty"`
}

func New(dir string) (*Store, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	keyPath := filepath.Join(dir, "session.key")
	key, e := os.ReadFile(keyPath)
	if os.IsNotExist(e) {
		key = make([]byte, 32)
		if _, e = rand.Read(key); e != nil {
			return nil, e
		}
		if e = os.WriteFile(keyPath, key, 0600); e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	aead, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	return &Store{dir: dir, aead: aead}, nil
}
func (s *Store) Create(value *spd.Session) (string, error) {
	id := make([]byte, 32)
	if _, e := rand.Read(id); e != nil {
		return "", e
	}
	token := hex.EncodeToString(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	return token, s.write(token, &record{Session: *value})
}
func (s *Store) write(id string, value *record) error {
	raw, e := json.Marshal(value)
	if e != nil {
		return e
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return e
	}
	encrypted := s.aead.Seal(nonce, nonce, raw, []byte(id))
	path := filepath.Join(s.dir, id+".session")
	// All store operations are serialized; the temporary file avoids partial writes.
	if e = os.WriteFile(path+".tmp", encrypted, 0600); e != nil {
		return e
	}
	return os.Rename(path+".tmp", path)
}
func (s *Store) Get(id string) (*spd.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.read(id)
	if err != nil {
		return nil, err
	}
	return &v.Session, nil
}

func (s *Store) read(id string) (*record, error) {
	if !validID.MatchString(id) {
		return nil, ErrMissing
	}
	path := filepath.Join(s.dir, id+".session")
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, ErrMissing
	}
	n := s.aead.NonceSize()
	if len(b) < n {
		return nil, ErrMissing
	}
	raw, e := s.aead.Open(nil, b[:n], b[n:], []byte(id))
	if e != nil {
		return nil, ErrMissing
	}
	var v record
	if json.Unmarshal(raw, &v) != nil || v.Tag == "" || !v.ExpiresAt.After(time.Now()) {
		_ = os.Remove(path)
		return nil, ErrMissing
	}
	if v.OriginOrgName == "" && v.OriginOrgID == "" {
		v.LoadLoginProfile()
	}
	return &v, nil
}
func (s *Store) Update(id string, v *spd.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.read(id)
	if err != nil {
		return err
	}
	current.Session = *v
	return s.write(id, current)
}
func (s *Store) Delete(id string) {
	if !validID.MatchString(id) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = os.Remove(filepath.Join(s.dir, id+".session"))
}
func (s *Store) Prune() {
	entries, _ := os.ReadDir(s.dir)
	for _, entry := range entries {
		name := entry.Name()
		if filepath.Ext(name) == ".session" {
			_, _ = s.Get(name[:len(name)-len(".session")])
		}
	}
}

type UserSession struct {
	ID    string
	Value *spd.Session
}

// ForUsername returns unexpired sessions for the requested account, newest first.
func (s *Store) ForUsername(username string) []UserSession {
	entries, _ := os.ReadDir(s.dir)
	var sessions []UserSession
	for _, entry := range entries {
		name := entry.Name()
		if filepath.Ext(name) != ".session" {
			continue
		}
		id := name[:len(name)-len(".session")]
		if value, err := s.Get(id); err == nil && value.Username == username {
			sessions = append(sessions, UserSession{ID: id, Value: value})
		}
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].Value.ExpiresAt.After(sessions[j].Value.ExpiresAt)
	})
	return sessions
}

type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func credentialFile(username string) string {
	digest := sha256.Sum256([]byte(username))
	return hex.EncodeToString(digest[:]) + ".credential"
}

// SaveCredentials retains the original password inside authenticated encryption.
func (s *Store) SaveCredentials(username, password string) error {
	raw, err := json.Marshal(Credentials{Username: username, Password: password})
	if err != nil {
		return err
	}
	name := credentialFile(username)
	nonce := make([]byte, s.aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	sealed := s.aead.Seal(nonce, nonce, raw, []byte(name))
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.dir, name)
	if err = os.WriteFile(path+".tmp", sealed, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (s *Store) Password(username string) (string, error) {
	name := credentialFile(username)
	s.mu.Lock()
	defer s.mu.Unlock()
	sealed, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return "", ErrMissing
	}
	n := s.aead.NonceSize()
	if len(sealed) < n {
		return "", ErrMissing
	}
	raw, err := s.aead.Open(nil, sealed[:n], sealed[n:], []byte(name))
	if err != nil {
		return "", ErrMissing
	}
	var credentials Credentials
	if json.Unmarshal(raw, &credentials) != nil || credentials.Username != username || credentials.Password == "" {
		return "", ErrMissing
	}
	return credentials.Password, nil
}
