package server

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestSupplierAutoRefresh(t *testing.T) {
	for _, mode := range []string{"concurrent", "bad-password", "wrong-account", "disabled", "exit", "logout-during-refresh", "retry-denied", "network", "forbidden"} {
		t.Run(mode, func(t *testing.T) {
			store, err := session.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			id, err := store.Create(&spd.Session{Tag: "intranet", ExpiresAt: time.Now().Add(time.Hour)})
			if err != nil {
				t.Fatal(err)
			}
			ticket, err := store.SupplierTicket(id)
			if err != nil {
				t.Fatal(err)
			}
			err = store.UpdateSupplier(id, func(s *spd.SupplierSession) {
				*s = *spd.SupplierLogin([]byte(`{"code":0,"tag":"first","data":{"userCode":"demo","userId":"123"}}`))
			})
			if err != nil {
				t.Fatal(err)
			}
			account := config.SupplierAccount{Username: "demo", Password: "Example9!"}
			if mode == "wrong-account" {
				account.Username = "someone-else"
			}
			if mode == "disabled" {
				account = config.SupplierAccount{}
			}
			var checks, logins, initial, retried atomic.Int32
			const requestBody = `{"ref":"abc","page":1}`
			waiting := make(chan struct{})
			transport := supplierTransport(func(r *http.Request) (*http.Response, error) {
				w := httptest.NewRecorder()
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				if strings.Contains(string(body), "Example9!") || r.Header.Get("X-Supplier-Frame") != "" || r.Header.Get("X-APP-CODE") != spd.SupplierAppCode {
					t.Error("incorrect credentials on request")
				}
				switch r.URL.Path {
				case supplierLoginPath + "login":
					logins.Add(1)
					if c, e := r.Cookie("step"); e != nil || c.Value != "challenge" {
						t.Error("challenge cookie lost")
					}
					// Independently generated with Node's crypto module and the test credentials.
					const want = "274defa90987ff90627bb535eb1ef373fd4d376bf372e52506b1a1f685d5c4c3"
					if r.Header.Get("X-JS-HASH") != want || fmt.Sprintf("%x", sha256.Sum256(append([]byte(r.URL.Path), body...))) != want {
						t.Error("login proof or signature mismatch")
					}
					if mode == "bad-password" {
						io.WriteString(w, `{"code":-111}`)
						break
					}
					if mode == "logout-during-refresh" {
						if err := store.UpdateSupplier(id, func(s *spd.SupplierSession) { *s = spd.SupplierSession{} }); err != nil {
							t.Error(err)
						}
					}
					http.SetCookie(w, &http.Cookie{Name: "supplier", Value: "new-cookie", Path: "/", Secure: true})
					io.WriteString(w, `{"code":0,"tag":"second","data":{"userCode":"demo","userId":"123"}}`)
				case "/spdHDIService/list", supplierLoginPath + "exit":
					if string(body) != requestBody || r.Header.Get("X-JS-HASH") != "original-hash" || r.URL.RawQuery != "q=1" {
						t.Error("request changed during replay")
					}
					if r.Header.Get("X-US") == "first" {
						if initial.Add(1) == 4 {
							close(waiting)
						}
						if mode == "concurrent" {
							select {
							case <-waiting:
							case <-time.After(4 * time.Second):
								t.Error("requests serialized")
							}
						}
						if mode == "network" {
							return nil, io.ErrUnexpectedEOF
						}
						if mode == "forbidden" {
							w.WriteHeader(403)
							break
						}
						w.WriteHeader(401)
						break
					}
					retried.Add(1)
					if c, e := r.Cookie("supplier"); e != nil || c.Value != "new-cookie" || r.Header.Get("X-US") != "second" {
						t.Error("did not use new session")
					}
					if mode == "retry-denied" {
						w.WriteHeader(401)
						break
					}
					io.WriteString(w, `{"ok":true}`)
				default:
					checks.Add(1)
					if !strings.HasPrefix(r.URL.Path, supplierLoginPath) || string(body) != `{"userLoginCode":"demo"}` || r.Header.Get("X-JS-HASH") != fmt.Sprintf("%x", sha256.Sum256(append([]byte(r.URL.Path), body...))) {
						t.Error("invalid re-login check")
					}
					http.SetCookie(w, &http.Cookie{Name: "step", Value: "challenge", Path: "/"})
					io.WriteString(w, `{"code":"0","data":{"salt":"my-salt","randomCode":"1234567890abcdef1234567890abcdef"}}`)
				}
				res := w.Result()
				res.Request = r
				return res, nil
			})
			p := supplierProxy{store: store, account: account, client: &http.Client{Transport: transport}}
			request := func(want int) {
				resource := "/spdHDIService/list"
				if mode == "exit" {
					resource = supplierLoginPath + "exit"
				}
				r := httptest.NewRequest("POST", "/spd-supplier/api"+resource+"?q=1", strings.NewReader(requestBody))
				r.Header.Set("Origin", "null")
				r.Header.Set("X-Supplier-Frame", ticket)
				r.Header.Set("X-US", "first")
				r.Header.Set("X-JS-HASH", "original-hash")
				w := httptest.NewRecorder()
				p.api(w, r)
				if w.Code != want || strings.Contains(w.Body.String(), "second") || w.Header().Get("Set-Cookie") != "" {
					t.Errorf("unexpected response %d; want %d", w.Code, want)
				}
			}
			var wantLogins, wantRetries int32
			var wantTag string
			switch mode {
			case "concurrent":
				var wg sync.WaitGroup
				for range 4 {
					wg.Add(1)
					go func() { defer wg.Done(); request(200) }()
				}
				wg.Wait()
				request(200) // subsequent XHR still carries the original frame identity
				wantLogins, wantRetries, wantTag = 1, 5, "second"
			case "network":
				request(502)
				wantTag = "first"
			case "forbidden":
				request(403)
				wantTag = "first"
			case "retry-denied":
				request(401)
				wantLogins, wantRetries = 1, 1
			case "bad-password", "logout-during-refresh":
				request(401)
				wantLogins = 1
			default:
				request(401)
			}
			if logins.Load() != wantLogins || checks.Load() != wantLogins || retried.Load() != wantRetries {
				t.Errorf("unexpected checks/logins/replays %d/%d/%d", checks.Load(), logins.Load(), retried.Load())
			}
			if s, err := store.Supplier(id); err != nil || s.Tag != wantTag {
				t.Error("wrong persisted session")
			}
		})
	}
}
