package server

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestFavoriteOrderPreservesExistingMembership(t *testing.T) {
	var cfg config.Config
	cfg.Server.DataDir = t.TempDir()
	db, err := sql.Open("sqlite", filepath.Join(cfg.Server.DataDir, "user-preferences.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
CREATE TABLE page_favorites (
	username TEXT NOT NULL,
	page_id TEXT NOT NULL,
	PRIMARY KEY (username, page_id)
);
INSERT INTO page_favorites VALUES ('alice', 'dept'), ('alice', 'stop'), ('bob', 'dept'), ('bob', 'stop');`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	store, err := session.New(cfg.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(username string) string {
		t.Helper()
		token, err := store.Create(&spd.Session{Username: username, Tag: "test-token", ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	alice, bob := signIn("alice"), signIn("bob")
	handler := New(cfg, store)
	request := func(token, method, suffix, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/favorites"+suffix, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: cookieName, Value: token})
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, req.URL.Path, res.Code, status, res.Body)
		}
		return strings.TrimSpace(res.Body.String())
	}
	assertOrder := func(token, want string) {
		t.Helper()
		if got := request(token, http.MethodGet, "", "", http.StatusOK); got != want {
			t.Fatalf("favorite order = %s, want %s", got, want)
		}
	}

	assertOrder(alice, `["dept","stop"]`)
	request(alice, http.MethodPut, "", `["stop","dept","epc"]`, http.StatusOK)
	handler = New(cfg, store)
	assertOrder(alice, `["stop","dept"]`)
	assertOrder(bob, `["dept","stop"]`)

	request(alice, http.MethodDelete, "/stop", "", http.StatusOK)
	request(alice, http.MethodPut, "/stop", "", http.StatusOK)
	assertOrder(alice, `["dept","stop"]`)
	request(alice, http.MethodPut, "", `["stop","stop"]`, http.StatusBadRequest)
	assertOrder(alice, `["dept","stop"]`)
}
