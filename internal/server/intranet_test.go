package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/server"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestIntranetUsesOriginalBrowserProfileAndCookies(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("original"); err != nil || c.Value != "saved" {
			t.Error("missing original cookie")
		}
		if _, err := r.Cookie("spdhelper_session"); err == nil {
			t.Error("helper session leaked")
		}
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("X-Frame-Options", "DENY")
			http.SetCookie(w, &http.Cookie{Name: "changed", Value: "new", Path: "/"})
			_, _ = w.Write([]byte(`<html><head><script src="/static/app.js"></script></head></html>`))
			return
		}
		if c, err := r.Cookie("changed"); err != nil || c.Value != "new" {
			t.Error("updated upstream cookie missing")
		}
		if r.URL.Path != "/static/app.js" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		_, _ = w.Write([]byte("original script"))
	}))
	defer upstream.Close()
	config := testConfig(t, upstream.URL)
	store, err := session.New(config.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Tag: "test-tag", LoginResult: []byte(`{"data":{"userId":"123","ename":"Example"}}`), ExpiresAt: time.Now().Add(time.Hour), Cookies: []spd.SavedCookie{{URL: upstream.URL, Cookie: &http.Cookie{Name: "original", Value: "saved", Path: "/"}}}})
	if err != nil {
		t.Fatal(err)
	}
	handler := server.New(config, store)
	request := func(path, referer string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "http://helper.test"+path, nil)
		if authenticated {
			req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
		}
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	if w := request("/spd-intranet", "", false); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := request("/spd-intranet", "", true)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `localStorage.setItem("gyqx.spdherpuser"`) || !strings.Contains(body, `test-tag`) || strings.Index(body, "localStorage") > strings.Index(body, "/static/app.js") {
		t.Fatalf("invalid entry: %d %s", w.Code, body)
	}
	if w.Header().Get("Set-Cookie") != "" || w.Header().Get("X-Frame-Options") != "" {
		t.Fatal("unexpected upstream headers")
	}
	w = request("/static/app.js", "http://helper.test/spd-intranet", true)
	if w.Code != 200 || w.Body.String() != "original script" {
		t.Fatalf("asset: %d %s", w.Code, w.Body.String())
	}
	if w := request("/static/app.js", "", true); w.Code != 404 {
		t.Fatal(w.Code)
	}
}
