package spd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"nimaime/spdhelper/internal/config"
)

const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/159.0.0.0 Safari/537.36"

var ErrAuth = errors.New("SPD 鉴权失败")
var ErrUnavailable = errors.New("SPD 服务不可用或响应不符合预期")

type Session struct {
	Username      string          `json:"username"`
	DisplayName   string          `json:"display_name"`
	OriginOrgName string          `json:"origin_org_name"`
	OriginOrgID   string          `json:"origin_org_id"`
	Tag           string          `json:"tag"`
	AuthVersion   int64           `json:"auth_version,omitempty"`
	LoginResult   json.RawMessage `json:"login_result"`
	Cookies       []SavedCookie   `json:"cookies"`
	ExpiresAt     time.Time       `json:"expires_at"`
}

func (s *Session) LoadLoginProfile() {
	var result struct {
		Data struct {
			Ename   string `json:"ename"`
			UserTag struct {
				OriginOrgName string `json:"originOrgName"`
				OriginOrgID   string `json:"originOrgId"`
			} `json:"userTag"`
		} `json:"data"`
	}
	if json.Unmarshal(s.LoginResult, &result) != nil {
		return
	}
	if strings.TrimSpace(result.Data.Ename) != "" {
		s.DisplayName = result.Data.Ename
	}
	s.OriginOrgName = strings.TrimSpace(result.Data.UserTag.OriginOrgName)
	s.OriginOrgID = result.Data.UserTag.OriginOrgID
}

type Client struct {
	Config       config.Config
	Password     func(username string) (string, error)
	authMu       sync.Mutex
	accounts     map[string]Session
	accountLocks sync.Map
}

type SavedCookie struct {
	URL    string       `json:"url"`
	Cookie *http.Cookie `json:"cookie"`
}
type persistentJar struct {
	http.CookieJar
	saved []SavedCookie
}

func (j *persistentJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	j.CookieJar.SetCookies(u, cookies)
	for _, cookie := range cookies {
		copyCookie := *cookie
		if copyCookie.Path == "" {
			p := u.Path
			last := strings.LastIndex(p, "/")
			copyCookie.Path = "/"
			if last > 0 {
				copyCookie.Path = p[:last]
			}
		}
		if copyCookie.MaxAge > 0 {
			copyCookie.Expires = time.Now().Add(time.Duration(copyCookie.MaxAge) * time.Second)
			copyCookie.MaxAge = 0
		}
		domain := copyCookie.Domain
		if domain == "" {
			domain = u.Hostname()
		}
		filtered := j.saved[:0]
		for _, old := range j.saved {
			oldURL, _ := url.Parse(old.URL)
			oldDomain := old.Cookie.Domain
			if oldDomain == "" {
				oldDomain = oldURL.Hostname()
			}
			if !(old.Cookie.Name == copyCookie.Name && old.Cookie.Path == copyCookie.Path && oldDomain == domain) {
				filtered = append(filtered, old)
			}
		}
		j.saved = filtered
		if copyCookie.MaxAge >= 0 && (copyCookie.Expires.IsZero() || copyCookie.Expires.After(time.Now())) {
			j.saved = append(j.saved, SavedCookie{URL: u.String(), Cookie: &copyCookie})
		}
	}
}

func newPersistentJar(cookies []SavedCookie) *persistentJar {
	baseJar, _ := cookiejar.New(nil)
	jar := &persistentJar{CookieJar: baseJar}
	for _, saved := range cookies {
		u, e := url.Parse(saved.URL)
		if e == nil && saved.Cookie != nil {
			jar.SetCookies(u, []*http.Cookie{saved.Cookie})
		}
	}
	return jar
}

func (c *Client) httpClient(s *Session) *http.Client {
	var cookies []SavedCookie
	if s != nil {
		cookies = s.Cookies
	}
	jar := newPersistentJar(cookies)
	return &http.Client{Timeout: time.Duration(c.Config.SPD.TimeoutSeconds) * time.Second, Jar: jar, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
}

// DoJSON is the shared entry point for future explicitly implemented SPD APIs.
// It refreshes X-AUTHORITY for every request and never exposes credentials to the browser.
func (c *Client) do(ctx context.Context, h *http.Client, method, path string, payload any, tag string, login bool) (map[string]json.RawMessage, json.RawMessage, error) {
	var body io.Reader
	if payload != nil {
		b, e := json.Marshal(payload)
		if e != nil {
			return nil, nil, e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, c.Config.SPD.BaseURL+path, body)
	if e != nil {
		return nil, nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", DefaultUserAgent)
	if login {
		req.Header.Set("X-JS-LICENSE", "login")
		req.Header.Set("project-code", c.Config.SPD.ProjectCode)
	}
	if tag != "" {
		req.Header.Set("X-US", tag)
		req.Header.Set("X-APP-CODE", c.Config.SPD.AppCode)
		req.Header.Set("X-AUTHORITY", base64.StdEncoding.EncodeToString([]byte(","+strconv.FormatInt(time.Now().UnixMilli(), 10))))
	}
	res, e := h.Do(req)
	if e != nil {
		return nil, nil, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 302 || res.StatusCode == 303 {
		return nil, nil, ErrAuth
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, nil, ErrUnavailable
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 8*1024*1024+1))
	if e != nil || len(b) > 8*1024*1024 {
		return nil, nil, ErrUnavailable
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil || obj == nil {
		return nil, nil, ErrUnavailable
	}
	if c.authFailureCode(obj) {
		return nil, nil, ErrAuth
	}
	for _, key := range []string{"success", "isSuccess"} {
		if string(obj[key]) == "false" {
			if login {
				return nil, nil, ErrAuth
			}
			return nil, nil, ErrUnavailable
		}
	}
	return obj, b, nil
}

func (c *Client) loginOnce(ctx context.Context, username, password string) (*Session, error) {
	h := c.httpClient(nil)
	obj, _, e := c.do(ctx, h, "POST", c.Config.SPD.CheckPath, map[string]string{"userLoginCode": username}, "", false)
	if e != nil {
		return nil, e
	}
	var data struct {
		Salt       string          `json:"salt"`
		RandomCode json.RawMessage `json:"randomCode"`
	}
	if json.Unmarshal(obj["data"], &data) != nil || data.Salt == "" {
		return nil, ErrAuth
	}
	hash := sha256.Sum256([]byte(password + data.Salt))
	if len(data.RandomCode) == 0 {
		return nil, ErrUnavailable
	}
	obj, raw, e := c.do(ctx, h, "POST", c.Config.SPD.LoginPath, map[string]any{"userLoginCode": username, "hash": hex.EncodeToString(hash[:]), "rcode": data.RandomCode}, "", true)
	if e != nil {
		return nil, e
	}
	var tag string
	if json.Unmarshal(obj["tag"], &tag) != nil || strings.TrimSpace(tag) == "" {
		return nil, ErrAuth
	}
	s := &Session{Username: username, DisplayName: username, Tag: tag, AuthVersion: time.Now().UnixNano(), LoginResult: raw, ExpiresAt: time.Now().Add(time.Duration(c.Config.Server.SessionHours) * time.Hour)}
	s.LoadLoginProfile()
	s.Cookies = h.Jar.(*persistentJar).saved
	if e = c.validateOnce(ctx, s); e != nil {
		return nil, e
	}
	return s, nil
}

func (c *Client) validateOnce(ctx context.Context, s *Session) error {
	obj, e := c.doJSONOnce(ctx, s, c.Config.SPD.ValidateMethod, c.Config.SPD.ValidatePath, nil)
	if e != nil {
		return e
	}
	// A documented department-list response contains data. An empty list is valid.
	if data, ok := obj["data"]; !ok || string(data) == "null" {
		return fmt.Errorf("%w: 科室验证接口缺少 data", ErrUnavailable)
	}
	for _, key := range []string{"code", "status"} {
		if raw, ok := obj[key]; ok {
			v := strings.Trim(string(raw), "\"")
			if v != "0" && v != "200" && v != "1" && v != "true" {
				return ErrUnavailable
			}
		}
	}
	return nil
}

func (c *Client) doJSONOnce(ctx context.Context, s *Session, method, path string, payload any) (map[string]json.RawMessage, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return nil, ErrUnavailable
	}
	h := c.httpClient(s)
	obj, _, e := c.do(ctx, h, method, path, payload, s.Tag, false)
	if e == nil {
		s.Cookies = h.Jar.(*persistentJar).saved
	}
	return obj, e
}

// HasRole looks up the signed-in account's current SPD role assignments.
func (c *Client) HasRole(ctx context.Context, s *Session, roleID string) bool {
	var login struct {
		Data struct {
			UserID string `json:"userId"`
		} `json:"data"`
	}
	if json.Unmarshal(s.LoginResult, &login) != nil || login.Data.UserID == "" {
		return false
	}
	path := "/spdHERPService/applyMgr/purchaseAudit/getUserRoleId?userId=" + url.QueryEscape(login.Data.UserID)
	result, err := c.doJSONOnce(ctx, s, http.MethodGet, path, nil)
	if err != nil || (string(result["code"]) != "0" && string(result["code"]) != `"0"`) {
		return false
	}
	var roles []string
	if json.Unmarshal(result["data"], &roles) == nil {
		return slices.Contains(roles, roleID)
	}
	var ids string
	if json.Unmarshal(result["data"], &ids) != nil {
		return false
	}
	for _, id := range strings.Split(ids, ",") {
		if strings.TrimSpace(id) == roleID {
			return true
		}
	}
	return false
}

// BrowserProfile mirrors the original SPA's persisted user object.
func (s *Session) BrowserProfile() (json.RawMessage, error) {
	var result struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(s.LoginResult, &result); err != nil {
		return nil, err
	}
	if result.Data == nil {
		return nil, ErrUnavailable
	}
	tag, err := json.Marshal(s.Tag)
	if err != nil {
		return nil, err
	}
	result.Data["xus"] = tag
	return json.Marshal(result.Data)
}

func (c *Client) BrowserClient(s *Session) *http.Client {
	return c.httpClient(s)
}

func (c *Client) SaveBrowserCookies(s *Session, h *http.Client) {
	s.Cookies = h.Jar.(*persistentJar).saved
}

// Login authenticates and retains the latest upstream session for this account.
func (c *Client) Login(ctx context.Context, username, password string) (*Session, error) {
	unlock := c.lockAccount(username)
	defer unlock()
	return c.loginAccount(ctx, username, password)
}

func (c *Client) loginAccount(ctx context.Context, username, password string) (*Session, error) {
	login, err := c.loginOnce(ctx, username, password)
	if err == nil {
		c.authMu.Lock()
		defer c.authMu.Unlock()
		if c.accounts == nil {
			c.accounts = make(map[string]Session)
		}
		c.accounts[username] = *login
	}
	return login, err
}

func (c *Client) savedPassword(username string) (string, error) {
	if c.Password == nil || username == "" {
		return "", ErrAuth
	}
	password, err := c.Password(username)
	if err != nil || password == "" {
		return "", ErrAuth
	}
	return password, nil
}

// AccountSession reuses saved credentials for a configured job or authenticated mobile account.
func (c *Client) AccountSession(ctx context.Context, username string) (*Session, error) {
	unlock := c.lockAccount(username)
	defer unlock()
	password, err := c.savedPassword(username)
	if err != nil {
		return nil, err
	}
	if cached, ok := c.cachedAccount(username); ok && cached.ExpiresAt.After(time.Now()) {
		return &cached, nil
	}
	return c.loginAccount(ctx, username, password)
}

// Refresh obtains a fresh upstream session, retaining the helper session's own expiry.
func (c *Client) Refresh(ctx context.Context, login *Session) error {
	unlock := c.lockAccount(login.Username)
	defer unlock()
	password, err := c.savedPassword(login.Username)
	if err != nil {
		return err
	}
	expires := login.ExpiresAt
	if cached, ok := c.cachedAccount(login.Username); ok && cached.AuthVersion > login.AuthVersion && cached.ExpiresAt.After(time.Now()) {
		*login = cached
	} else {
		fresh, err := c.loginAccount(ctx, login.Username, password)
		if err != nil {
			return err
		}
		*login = *fresh
	}
	login.ExpiresAt = expires
	return nil
}

func (c *Client) remember(login *Session) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if cached, ok := c.accounts[login.Username]; ok && cached.AuthVersion == login.AuthVersion {
		cached.Cookies = login.Cookies
		c.accounts[login.Username] = cached
	}
}

func (c *Client) Validate(ctx context.Context, login *Session) error {
	c.useLatest(login)
	err := c.validateOnce(ctx, login)
	if errors.Is(err, ErrAuth) {
		if err = c.Refresh(ctx, login); err != nil {
			return err
		}
		// The refresh login procedure already validates the newly obtained credentials.
		err = c.validateOnce(ctx, login)
	}
	if err == nil {
		c.remember(login)
	}
	return err
}

func (c *Client) DoJSON(ctx context.Context, login *Session, method, path string, payload any) (map[string]json.RawMessage, error) {
	c.useLatest(login)
	result, err := c.doJSONOnce(ctx, login, method, path, payload)
	if errors.Is(err, ErrAuth) {
		if err = c.Refresh(ctx, login); err != nil {
			return nil, err
		}
		result, err = c.doJSONOnce(ctx, login, method, path, payload)
	}
	if err == nil {
		c.remember(login)
	}
	return result, err
}

func (c *Client) authFailureCode(obj map[string]json.RawMessage) bool {
	for _, key := range []string{"code", "status"} {
		value := strings.Trim(string(obj[key]), "\"")
		for _, code := range c.Config.SPD.AuthFailureCodes {
			if value == code {
				return true
			}
		}
	}
	return false
}

func (c *Client) useLatest(login *Session) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	if cached, ok := c.accounts[login.Username]; ok && cached.AuthVersion > login.AuthVersion && cached.ExpiresAt.After(time.Now()) {
		expires := login.ExpiresAt
		*login = cached
		login.ExpiresAt = expires
	}
}

func (c *Client) lockAccount(username string) func() {
	value, _ := c.accountLocks.LoadOrStore(username, &sync.Mutex{})
	lock := value.(*sync.Mutex)
	lock.Lock()
	return lock.Unlock
}

func (c *Client) cachedAccount(username string) (Session, bool) {
	c.authMu.Lock()
	defer c.authMu.Unlock()
	value, ok := c.accounts[username]
	return value, ok
}
