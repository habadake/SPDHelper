package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

type supplierTransport func(*http.Request) (*http.Response, error)

func (fn supplierTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestSupplierSessionLifecycle(t *testing.T) {
	dir := t.TempDir()
	store, err := session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	parent := &spd.Session{Username: "helper", Tag: "intranet-only", ExpiresAt: time.Now().Add(time.Hour)}
	create := func() string {
		id, err := store.Create(parent)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id, other := create(), create()
	var calls int
	const tag = "supplier-test-tag"
	const loginBody = `{"code":"0","tag":"supplier-test-tag","data":{"userCode":"supplier","userId":"1","pwd":"excluded","corpId":"2"}}`
	transport := supplierTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "spdhw.cmic.com.cn" ||
			r.Header.Get("X-Supplier-Frame") != "" || r.Header.Get("X-AUTHORITY") != "" ||
			r.Header.Get("Authorization") != "" || strings.Contains(r.Header.Get("Cookie"), cookieName) {
			t.Fatal("wrong target or helper credentials exposed")
		}
		w := httptest.NewRecorder()
		switch r.URL.Path {
		case "/spdhdi/":
			if r.UserAgent() != spd.DefaultUserAgent {
				t.Errorf("unexpected default User-Agent: %q", r.UserAgent())
			}
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<html><head></head><body>original</body></html>")
		case supplierLoginPath + "captcha":
			if r.UserAgent() != "TestBrowser/1.0" {
				t.Errorf("browser User-Agent changed: %q", r.UserAgent())
			}
			if r.URL.RawQuery != "0.123" {
				t.Error("missing captcha query")
			}
			http.SetCookie(w, &http.Cookie{Name: "verCodeKey", Value: "captcha-key", Secure: true, Path: "/platformService/"})
		case supplierLoginPath + "login":
			if c, e := r.Cookie("verCodeKey"); e != nil || c.Value != "captcha-key" {
				t.Error("missing captcha cookie")
			}
			if r.Header.Get("X-JS-HASH") != "request-hash" || r.Header.Get("X-US") != "" {
				t.Error("incorrect login headers")
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) == "bad" {
				io.WriteString(w, `{"code":-111,"tag":"rejected","data":{}}`)
				break
			}
			http.SetCookie(w, &http.Cookie{Name: "platform", Value: "supplier-cookie", Path: "/", HttpOnly: true, Secure: true})
			io.WriteString(w, loginBody)
		case "/spdHDIService/list", supplierLoginPath + "exit":
			c, err := r.Cookie("platform")
			if r.Header.Get("X-US") != tag || r.Header.Get("X-APP-CODE") != "gyqx.spdhdi" ||
				err != nil || c.Value != "supplier-cookie" {
				t.Fatal("missing supplier auth or wrong cookie scope")
			}
			if _, err := r.Cookie("verCodeKey"); err == nil && r.URL.Path == "/spdHDIService/list" {
				t.Fatal("captcha cookie outside platform path")
			}
			if r.URL.RawQuery == "expired" {
				w.WriteHeader(401)
			}
		default:
			t.Fatalf("unexpected supplier path %q", r.URL.Path)
		}
		res := w.Result()
		res.Request = r
		return res, nil
	})
	p := supplierProxy{store: store, client: &http.Client{Transport: transport}}
	entry := func(owner string) string {
		r := httptest.NewRequest("GET", "/spd-supplier", nil)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: owner})
		w := httptest.NewRecorder()
		p.entry(w, r)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox allow-scripts") ||
			strings.Contains(w.Body.String(), parent.Tag) || strings.Contains(w.Body.String(), owner) {
			t.Fatal("invalid frame")
		}
		return w.Body.String()
	}
	match := regexp.MustCompile(`"ticket":"([^"]+)"`).FindStringSubmatch(entry(id))
	if match == nil {
		t.Fatal("missing ticket")
	}
	ticket := match[1]
	api := func(method, resource, body, xus string, status int) string {
		r := httptest.NewRequest(method, "/spd-supplier/api"+resource, strings.NewReader(body))
		r.Header.Set("Origin", "null")
		r.Header.Set("User-Agent", "TestBrowser/1.0")
		r.Header.Set("X-Supplier-Frame", ticket)
		r.Header.Set("X-US", xus)
		r.Header.Set("X-JS-HASH", "request-hash")
		r.Header.Set("X-AUTHORITY", "intranet")
		r.Header.Set("Authorization", "not-for-supplier")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: other})
		w := httptest.NewRecorder()
		p.api(w, r)
		if w.Code != status || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s: status %d", resource, w.Code)
		}
		return w.Body.String()
	}
	api("OPTIONS", supplierLoginPath+"captcha", "", "", 204)
	api("GET", "/api/auth/me", "", "", 404)
	api("GET", "/platformService/../api/auth/me", "", "", 404)
	original := ticket
	ticket = "broken"
	api("GET", "/spdHDIService/list", "", "", 401)
	ticket = original
	if calls != 1 {
		t.Fatal("unauthorized request reached upstream")
	}
	api("GET", supplierLoginPath+"captcha?0.123", "", "", 200)
	api("POST", supplierLoginPath+"login", "bad", "", 200)
	if v, _ := store.Supplier(id); v.Tag != "" {
		t.Fatal("accepted failed login")
	}
	if body := api("POST", supplierLoginPath+"login", "request-only", "", 200); body != loginBody {
		t.Fatal("changed login response")
	}
	if err = store.Update(id, parent); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, id+".session"))
	if err != nil || bytes.Contains(raw, []byte(tag)) || bytes.Contains(raw, []byte("supplier-cookie")) {
		t.Fatal("unencrypted session")
	}
	p.store, err = session.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.store.Supplier(id)
	if err != nil || v.Tag != tag || !json.Valid(v.Profile) || !bytes.Contains(v.Profile, []byte("supplier")) || bytes.Contains(v.Profile, []byte("excluded")) {
		t.Fatal("invalid stored profile")
	}
	if !strings.Contains(entry(id), tag) || strings.Contains(entry(other), tag) {
		t.Fatal("supplier session not isolated")
	}
	api("GET", "/spdHDIService/list", "", "stale-tag", 401)
	api("GET", "/spdHDIService/list", "", tag, 200)
	api("GET", supplierLoginPath+"exit", "", tag, 200)
	if v, _ := p.store.Supplier(id); v.Tag != "" || len(v.Cookies) != 0 {
		t.Fatal("exit did not clear supplier")
	}
	api("GET", supplierLoginPath+"captcha?0.123", "", "", 200)
	api("POST", supplierLoginPath+"login", "request-only", "", 200)
	api("GET", "/spdHDIService/list?expired", "", tag, 401)
	if v, _ := p.store.Supplier(id); v.Tag != "" || len(v.Cookies) != 0 {
		t.Fatal("expired supplier session retained")
	}
	if v, e := p.store.Get(id); e != nil || v.Tag != parent.Tag {
		t.Fatal("intranet affected")
	}
	p.store.Delete(id)
	api("GET", supplierLoginPath+"captcha?0.123", "", "", 401)
}
