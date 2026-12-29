package server_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/server"
	"nimaime/spdhelper/internal/session"
)

func TestAuthenticationLifecycle(t *testing.T) {
	var expired, offline, renewable atomic.Bool
	var validations, logins atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if ua := r.UserAgent(); !strings.Contains(ua, " Chrome/") || !strings.HasSuffix(ua, ".0.0.0 Safari/537.36") {
			t.Errorf("SPD 请求的默认 User-Agent 不符合 Chrome 格式: %q", ua)
		}
		switch r.URL.Path {
		case "/check":
			http.SetCookie(w, &http.Cookie{Name: "platform", Value: "platform-cookie", Path: "/"})
			fmt.Fprint(w, `{"data":{"salt":"test-salt","randomCode":12345}}`)
		case "/login":
			logins.Add(1)
			if renewable.Load() {
				expired.Store(false)
			}
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			sum := sha256.Sum256([]byte("test-passwordtest-salt"))
			if p["hash"] != hex.EncodeToString(sum[:]) || p["rcode"] != float64(12345) || r.Header.Get("X-JS-LICENSE") != "login" || r.Header.Get("project-code") != "herp" {
				t.Error("登录协议不一致")
			}
			if c, e := r.Cookie("platform"); e != nil || c.Value != "platform-cookie" {
				t.Error("丢失 salt 阶段 Cookie")
			}
			// Scoped cookies must survive a server restart as well as the initial login.
			http.SetCookie(w, &http.Cookie{Name: "spd", Value: "scoped-cookie", Path: "/validate"})
			fmt.Fprint(w, `{"tag":"sensitive-upstream-tag","data":{"ename":"SPD管理员","userTag":{"originOrgName":"SPD运营中心","originOrgId":"h00a2org-11899"}}}`)
		case "/validate":
			validations.Add(1)
			if offline.Load() {
				w.WriteHeader(503)
				return
			}
			if expired.Load() {
				fmt.Fprint(w, `{"code":401,"data":null}`)
				return
			}
			if r.Header.Get("X-US") != "sensitive-upstream-tag" || r.Header.Get("X-APP-CODE") != "gyqx.spdherp" {
				t.Error("丢失鉴权参数")
			}
			authority, e := base64.StdEncoding.DecodeString(r.Header.Get("X-AUTHORITY"))
			if e != nil || !strings.HasPrefix(string(authority), ",") {
				t.Error("X-AUTHORITY 格式不一致")
			}
			if c, e := r.Cookie("spd"); e != nil || c.Value != "scoped-cookie" {
				t.Error("丢失路径限定 Cookie")
			}
			fmt.Fprint(w, `{"code":200,"data":[]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	c := testConfig(t, upstream.URL)
	store, e := session.New(c.Server.DataDir)
	if e != nil {
		t.Fatal(e)
	}
	app := httptest.NewServer(server.New(c, store))
	defer app.Close()
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar}
	res, e := browser.Post(app.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"test-password"}`))
	if e != nil {
		t.Fatal(e)
	}
	if res.StatusCode != 200 {
		t.Fatalf("登录返回 %d", res.StatusCode)
	}
	var user map[string]any
	_ = json.NewDecoder(res.Body).Decode(&user)
	res.Body.Close()
	if user["username"] != "admin" || user["display_name"] != "SPD管理员" || user["tag"] != nil || user["password"] != nil {
		t.Fatal("返回用户名错误或泄漏 token")
	}
	if user["origin_org_name"] != "SPD运营中心" || user["origin_org_id"] != "h00a2org-11899" {
		t.Fatal("返回所属科室信息错误")
	}
	cookies := res.Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].MaxAge < 1 {
		t.Fatal("登录 Cookie 属性错误")
	}
	savedCookie := cookies[0]
	files, _ := filepath.Glob(filepath.Join(c.Server.DataDir, "*.session"))
	if len(files) != 1 {
		t.Fatal("未持久化会话")
	}
	raw, _ := os.ReadFile(files[0])
	if strings.Contains(string(raw), "sensitive-upstream-tag") || strings.Contains(string(raw), "test-password") {
		t.Fatal("敏感信息未加密")
	}
	// Reload from the same directory to simulate a process restart.
	restarted, e := session.New(c.Server.DataDir)
	if e != nil {
		t.Fatal(e)
	}
	if password, err := restarted.Password("admin"); err != nil || password != "test-password" {
		t.Fatal("未能恢复加密凭据")
	}
	credentialFiles, _ := filepath.Glob(filepath.Join(c.Server.DataDir, "*.credential"))
	if len(credentialFiles) != 1 {
		t.Fatal("未持久化账号凭据")
	}
	rawCredentials, _ := os.ReadFile(credentialFiles[0])
	if strings.Contains(string(rawCredentials), "test-password") {
		t.Fatal("密码未加密")
	}
	restoredApp := httptest.NewServer(server.New(c, restarted))
	defer restoredApp.Close()
	app = restoredApp
	get := func(want int) {
		t.Helper()
		res, e := browser.Get(app.URL + "/api/auth/me")
		if e != nil {
			t.Fatal(e)
		}
		if want == 200 {
			var restoredUser map[string]any
			if err := json.NewDecoder(res.Body).Decode(&restoredUser); err != nil || restoredUser["display_name"] != "SPD管理员" {
				t.Fatalf("restored display name: %v, error: %v", restoredUser["display_name"], err)
			}
			if restoredUser["origin_org_name"] != "SPD运营中心" || restoredUser["origin_org_id"] != "h00a2org-11899" {
				t.Fatal("恢复会话时所属科室信息错误")
			}
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("me: got %d want %d", res.StatusCode, want)
		}
	}
	get(200)
	offline.Store(true)
	get(502)
	offline.Store(false)
	get(200)
	renewable.Store(true)
	expired.Store(true)
	get(200)
	renewable.Store(false)
	expired.Store(true)
	get(401)
	expired.Store(false)
	get(401)
	if validations.Load() != 9 || logins.Load() != 3 {
		t.Fatalf("恢复时未重新鉴权: %d", validations.Load())
	}
	// The revoked cookie cannot be replayed even if the upstream session is valid again.
	req, _ := http.NewRequest("GET", app.URL+"/api/auth/me", nil)
	req.AddCookie(savedCookie)
	replay, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	replay.Body.Close()
	if replay.StatusCode != 401 {
		t.Fatal("已撤销 Cookie 仍可使用")
	}
	// Explicit logout also revokes the persisted session, not just the browser cookie.
	res, e = browser.Post(app.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"test-password"}`))
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("重新登录失败: %d", res.StatusCode)
	}
	savedCookie = res.Cookies()[0]
	res, e = browser.Post(app.URL+"/api/auth/logout", "application/json", strings.NewReader(`{}`))
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("退出失败")
	}
	get(401)
	req, _ = http.NewRequest("GET", app.URL+"/api/auth/me", nil)
	req.AddCookie(savedCookie)
	replay, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	replay.Body.Close()
	if replay.StatusCode != 401 {
		t.Fatal("退出后 Cookie 可重放")
	}
}

func TestRejectInvalidCredentials(t *testing.T) {
	for _, tc := range []struct{ name, check, login string }{
		{"missing salt", `{"data":{}}`, `{}`},
		{"missing tag", `{"data":{"salt":"salt","randomCode":"abc"}}`, `{"success":false,"message":"wrong password"}`},
		{"empty tag", `{"data":{"salt":"salt","randomCode":"abc"}}`, `{"tag":""}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/check" {
					fmt.Fprint(w, tc.check)
				} else {
					fmt.Fprint(w, tc.login)
				}
			}))
			defer upstream.Close()
			c := testConfig(t, upstream.URL)
			store, e := session.New(c.Server.DataDir)
			if e != nil {
				t.Fatal(e)
			}
			app := httptest.NewServer(server.New(c, store))
			defer app.Close()
			res, e := http.Post(app.URL+"/api/auth/login", "application/json", strings.NewReader(`{"username":"admin","password":"wrong"}`))
			if e != nil {
				t.Fatal(e)
			}
			defer res.Body.Close()
			if res.StatusCode != 401 || len(res.Cookies()) != 0 {
				t.Fatal("错误凭据创建了登录 Cookie")
			}
			files, _ := filepath.Glob(filepath.Join(c.Server.DataDir, "*.session"))
			if len(files) != 0 {
				t.Fatal("错误凭据创建了会话文件")
			}
		})
	}
}

func testConfig(t *testing.T, base string) config.Config {
	t.Helper()
	var c config.Config
	c.Server.Listen = ":0"
	c.Server.SessionHours = 24
	c.Server.DataDir = t.TempDir()
	c.SPD.BaseURL = base
	c.SPD.CheckPath = "/check"
	c.SPD.LoginPath = "/login"
	c.SPD.ValidatePath = "/validate"
	c.SPD.ValidateMethod = "POST"
	c.SPD.TimeoutSeconds = 2
	c.SPD.AppCode = "gyqx.spdherp"
	c.SPD.ProjectCode = "herp"
	c.SPD.AuthFailureCodes = []string{"401", "403"}
	return c
}

func TestRejectUnsafeRequestsAndHideFiles(t *testing.T) {
	c := testConfig(t, "http://127.0.0.1:1")
	store, e := session.New(c.Server.DataDir)
	if e != nil {
		t.Fatal(e)
	}
	handler := server.New(c, store)
	for _, tc := range []struct {
		method, path, origin, body string
		status                     int
	}{
		{"POST", "/api/auth/login", "http://evil.example", `{}`, 403},
		{"POST", "/api/auth/login", "", `{"username":"","password":""}`, 400},
		{"GET", "/config.json", "", "", 404},
		{"GET", "/reference/login.py", "", "", 404},
		{"GET", "/data/session.key", "", "", 404},
		{"GET", "/api/auth/me", "", "", 401},
		{"GET", "/", "", "", 200},
		{"GET", "/favicon.png", "", "", 200},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Errorf("%s: got %d want %d", tc.path, w.Code, tc.status)
		}
	}
}

func TestMobileAndOriginalAPIRefresh(t *testing.T) {
	var logins, traceRequests, proxyRequests atomic.Int32
	var rejectTrace, rejectProxy atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/check":
			fmt.Fprint(w, `{"data":{"salt":"salt","randomCode":1}}`)
			return
		case "/login":
			var input map[string]any
			_ = json.NewDecoder(r.Body).Decode(&input)
			hash := sha256.Sum256([]byte("test-passwordsalt"))
			if input["userLoginCode"] != "alice" || input["hash"] != hex.EncodeToString(hash[:]) {
				t.Error("refresh did not use the user's original credentials")
			}
			generation := logins.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "spd", Value: fmt.Sprint(generation), Path: "/"})
			fmt.Fprintf(w, `{"tag":"tag-%d","data":{"ename":"Alice"}}`, generation)
			return
		}
		current := fmt.Sprint(logins.Load())
		cookie, err := r.Cookie("spd")
		if err != nil || cookie.Value != current || r.Header.Get("X-US") != "tag-"+current {
			fmt.Fprint(w, `{"code":401,"data":null}`)
			return
		}
		switch r.URL.Path {
		case "/validate":
			fmt.Fprint(w, `{"code":0,"data":[]}`)
		case "/spdHERPService/stockPile/epcTracability":
			traceRequests.Add(1)
			if rejectTrace.Swap(false) {
				fmt.Fprint(w, `{"code":401,"data":null}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"useStatus":"未消耗","stocName":"示例库房","traceablityNodes":[]}}`)
		case "/spdHERPService/example":
			proxyRequests.Add(1)
			var input map[string]any
			if json.NewDecoder(r.Body).Decode(&input) != nil || input["value"] != "test" {
				t.Error("original proxy retry lost request body")
			}
			if rejectProxy.Swap(false) {
				w.WriteHeader(401)
				fmt.Fprint(w, `{"code":401}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":"ok"}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	c := testConfig(t, upstream.URL)
	store, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	app := server.New(c, store)
	request := func(method, path, body, token, cookie string, proxy bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://helper.test"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: cookie})
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if proxy {
			r.Header.Set("Referer", "http://helper.test/spd-intranet")
			r.Header.Set("X-US", "stale")
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	w := request("POST", "/api/auth/login", `{"username":"alice","password":"test-password"}`, "", "", false)
	if w.Code != 200 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	cookie := w.Result().Cookies()[0].Value
	w = request("POST", "/api/epc/pair", "{}", "", cookie, false)
	var pairing struct{ Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &pairing) != nil || pairing.Token == "" {
		t.Fatal("missing mobile token")
	}
	rejectTrace.Store(true)
	w = request("GET", "/api/epc/trace?epc=E123456789012345", "", "", cookie, false)
	if w.Code != 200 || logins.Load() != 2 || traceRequests.Load() != 2 {
		t.Fatalf("business retry: %d %s; logins=%d", w.Code, w.Body, logins.Load())
	}
	rejectProxy.Store(true)
	w = request("POST", "/spdHERPService/example", `{"value":"test"}`, "", cookie, true)
	if w.Code != 200 || logins.Load() != 3 || proxyRequests.Load() != 2 {
		t.Fatalf("proxy retry: %d %s; logins=%d", w.Code, w.Body, logins.Load())
	}
	w = request("POST", "/api/auth/logout", "{}", "", cookie, false)
	if w.Code != 200 {
		t.Fatal("logout failed")
	}
	restarted, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	app = server.New(c, restarted)
	w = request("POST", "/api/epc/scan", `{"epc":"E123456789012345"}`, pairing.Token, "", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"success":true`) || logins.Load() != 4 {
		t.Fatalf("mobile login after restart and logout: %d %s; logins=%d", w.Code, w.Body, logins.Load())
	}
	w = request("GET", "/api/auth/me", "", "", cookie, false)
	if w.Code != 401 {
		t.Fatal("logout browser cookie became valid again")
	}
}
