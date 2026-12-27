package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"nimaime/spdhelper/internal/spd"
)

func TestRejectTamperedAndExpiredSessions(t *testing.T) {
	store, e := New(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	id, e := store.Create(&spd.Session{Username: "admin", Tag: "secret", ExpiresAt: time.Now().Add(time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(store.dir, id+".session")
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	b[len(b)-1] ^= 1
	if e = os.WriteFile(path, b, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = store.Get(id); e == nil {
		t.Fatal("篡改密文被接受")
	}
	id, e = store.Create(&spd.Session{Username: "admin", Tag: "secret", ExpiresAt: time.Now().Add(-time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = store.Get(id); e == nil {
		t.Fatal("过期会话被接受")
	}
	if _, e = store.Get("../session.key"); e == nil {
		t.Fatal("非法会话 ID 被接受")
	}
}
