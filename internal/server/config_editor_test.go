package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
	"nimaime/spdhelper/internal/update"
)

func TestConfigEditor(t *testing.T) {
	original, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "custom.json")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	editor := configEditor{path: path, save: func(_ context.Context, _ config.Config, persist func() error) (reloadResult, error) {
		return reloadResult{}, persist()
	}, requireSession: func(w http.ResponseWriter, r *http.Request) bool {
		if _, err := r.Cookie(cookieName); err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}}
	request := func(method, site, revision string, signedIn bool, body []byte, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://helper.example:8080/api/settings/config", bytes.NewReader(body))
		r.RemoteAddr = "192.0.2.10:54321"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", revision)
		r.Header.Set("Sec-Fetch-Site", site)
		if signedIn {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: "test"})
		}
		w := httptest.NewRecorder()
		editor.serve(w, r)
		if w.Code != want {
			t.Fatalf("%s returned %d, want %d: %s", method, w.Code, want, w.Body)
		}
		return w
	}
	request("GET", "cross-site", "", true, nil, 403)
	request("GET", "same-origin", "", false, nil, 401)
	read := request("GET", "same-origin", "", true, nil, 200)
	var loaded struct {
		Content  string
		Revision string
	}
	if err := json.Unmarshal(read.Body.Bytes(), &loaded); err != nil || loaded.Content != string(original) || loaded.Revision == "" {
		t.Fatalf("configuration did not round-trip: %v", err)
	}

	updated := bytes.Replace(original, []byte(":8080"), []byte(":8081"), 1)
	request("PUT", "same-site", loaded.Revision, true, updated, 403)
	request("PUT", "same-origin", loaded.Revision, false, updated, 401)
	request("PUT", "same-origin", loaded.Revision, true, []byte(`{"spd":{}}`), 400)
	request("PUT", "same-origin", loaded.Revision, true, updated, 200)
	request("PUT", "same-origin", loaded.Revision, true, original, 409)
	saved, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(saved, updated) {
		t.Fatalf("expected saved configuration on disk: %v", err)
	}
}

func TestConfigSaveReloadsRunningServer(t *testing.T) {
	var roleRevoked atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/spdHERPService/applyMgr/purchaseAudit/getUserRoleId" {
			if r.Method != http.MethodGet || r.URL.Query().Get("userId") != "operator-id" || r.Header.Get("X-US") != "test-token" {
				t.Error("role lookup did not use the signed-in SPD account")
			}
			if roleRevoked.Load() {
				_, _ = fmt.Fprint(w, `{"code":0,"data":"role-0003580,role-000123"}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"code":0,"data":["role-000358"]}`)
			return
		}
		if r.URL.Path == "/updated-validation" && r.Method != http.MethodGet {
			t.Errorf("updated validation used %s", r.Method)
		}
		_, _ = fmt.Fprint(w, `{"data":[]}`)
	}))
	defer upstream.Close()
	raw, err := os.ReadFile("../../config.example.json")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	c, err := config.Parse(path, raw)
	if err != nil {
		t.Fatal(err)
	}
	c.SPD.BaseURL = upstream.URL
	toJSON := func(c config.Config) []byte {
		t.Helper()
		b, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	raw = toJSON(c)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Username: "operator", Tag: "test-token", LoginResult: json.RawMessage(`{"data":{"userId":"operator-id"}}`), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	db, err := materials.Open(c)
	if err != nil {
		t.Fatal(err)
	}
	server := NewWithConfigFile(c, store, &update.Manager{}, path, func(string, func() error) (string, error) {
		return "", fmt.Errorf("address already in use")
	}, db)
	defer server.Close()

	startupRequest := func(remote, site, token, body string, want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", "http://localhost:8080/api/settings/autostart", bytes.NewBufferString(body))
		req.RemoteAddr = remote
		req.Header.Set("Sec-Fetch-Site", site)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: cookieName, Value: token})
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("autostart PUT returned %d, want %d: %s", w.Code, want, w.Body)
		}
	}
	startupRequest("192.0.2.10:12345", "same-origin", id, `{"enabled":true}`, 403)
	startupRequest("127.0.0.1:12345", "same-site", id, `{"enabled":true}`, 403)
	startupRequest("127.0.0.1:12345", "same-origin", "", `{"enabled":true}`, 401)
	startupRequest("127.0.0.1:12345", "same-origin", id, `{"enabled":true,"path":"other.exe"}`, 400)

	put := func(next config.Config, revision string, want int) {
		t.Helper()
		req := httptest.NewRequest("PUT", "http://helper.example:8080/api/settings/config", bytes.NewReader(toJSON(next)))
		req.RemoteAddr = "192.0.2.10:12345"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", revision)
		req.Header.Set("Origin", "http://helper.example:8080")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("PUT returned %d, want %d: %s", w.Code, want, w.Body)
		}
	}

	next := c
	next.Server.Listen = ":8888"
	put(next, configRevision(raw), 422)
	disk, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(disk, raw) || server.Config.Server.Listen != c.Server.Listen {
		t.Fatalf("failed rebind changed the configuration: %v", err)
	}

	next = c
	next.GitHubRepositoryURL = "https://github.com/example/helper"
	next.Database.QueryTimeoutSeconds = 61
	next.SPD.ValidateMethod, next.SPD.ValidatePath = "GET", "/updated-validation"
	put(next, configRevision(raw), 200)

	disk, err = os.ReadFile(path)
	if err != nil || !bytes.Equal(disk, toJSON(next)) {
		t.Fatalf("saved configuration did not reach disk: %v", err)
	}
	if server.Store != store || server.Materials.(*materials.Service).QueryTimeout != 61*time.Second ||
		server.SPD.Config.SPD.ValidatePath != "/updated-validation" {
		t.Fatal("live dependencies did not reload or the existing store was replaced")
	}
	version := httptest.NewRecorder()
	server.ServeHTTP(version, httptest.NewRequest("GET", "/api/version", nil))
	if !bytes.Contains(version.Body.Bytes(), []byte(`"configured":true`)) {
		t.Fatalf("update settings did not reload: %s", version.Body)
	}
	me := httptest.NewRequest("GET", "/api/auth/me", nil)
	me.AddCookie(&http.Cookie{Name: cookieName, Value: id})
	user := httptest.NewRecorder()
	server.ServeHTTP(user, me)
	if user.Code != 200 {
		t.Fatalf("session no longer works: %d %s", user.Code, user.Body)
	}
	if !bytes.Contains(user.Body.Bytes(), []byte(`"can_manage_application":true`)) {
		t.Fatalf("information officer controls are unavailable: %s", user.Body)
	}

	roleRevoked.Store(true)
	user = httptest.NewRecorder()
	server.ServeHTTP(user, me)
	if user.Code != 200 || !bytes.Contains(user.Body.Bytes(), []byte(`"can_manage_application":false`)) {
		t.Fatalf("revoked role still shows management controls: %d %s", user.Code, user.Body)
	}
	for _, endpoint := range []struct{ method, path string }{
		{"GET", "/api/settings/config"},
		{"GET", "/api/update/check"},
		{"POST", "/api/update/install"},
		{"POST", "/api/update/upload"},
	} {
		req := httptest.NewRequest(endpoint.method, "http://helper.example:8080"+endpoint.path, nil)
		req.RemoteAddr = "192.0.2.10:12345"
		req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Errorf("%s %s with revoked role: got %d, want 403", endpoint.method, endpoint.path, w.Code)
		}
	}
	put(next, configRevision(disk), 403)
}
