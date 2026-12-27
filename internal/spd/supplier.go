package spd

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

const SupplierAppCode = "gyqx.spdhdi"

type SupplierSession struct {
	Tag      string          `json:"tag,omitempty"`
	FrameTag string          `json:"frame_tag,omitempty"`
	Profile  json.RawMessage `json:"profile,omitempty"`
	Cookies  []SavedCookie   `json:"cookies,omitempty"`
}

// Keep the original frame identity stable when the upstream tag rotates.
// Authorize always uses the current upstream tag.
func (s *SupplierSession) BrowserTag() string {
	if s.FrameTag != "" {
		return s.FrameTag
	}
	return s.Tag
}

func (s *SupplierSession) UserCode() string {
	var profile struct {
		UserCode string `json:"userCode"`
	}
	if json.Unmarshal(s.Profile, &profile) != nil {
		return ""
	}
	return profile.UserCode
}

// Parse only a successful platform login response. Never persist request
// bodies, the captcha, or the SPA's client-side remembered password.
func SupplierLogin(body []byte) *SupplierSession {
	var result struct {
		Code json.RawMessage            `json:"code"`
		Tag  string                     `json:"tag"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &result) != nil || (string(result.Code) != "0" && string(result.Code) != `"0"`) ||
		strings.TrimSpace(result.Tag) == "" || result.Data == nil {
		return nil
	}
	for key := range result.Data {
		switch strings.ToLower(key) {
		case "password", "pwd", "passwd", "hash", "salt", "randomcode", "rcode", "xus":
			delete(result.Data, key)
		}
	}
	profile, err := json.Marshal(result.Data)
	if err != nil {
		return nil
	}
	return &SupplierSession{Tag: result.Tag, Profile: profile}
}

func (s *SupplierSession) SetCookies(u *url.URL, cookies []*http.Cookie) {
	jar := newPersistentJar(s.Cookies)
	// A request query can contain user data and is irrelevant to cookie scope.
	jar.SetCookies(&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}, cookies)
	s.Cookies = jar.saved
}

// The original SPA computes X-JS-HASH for each POST before the URL is proxied.
func (s *SupplierSession) Authorize(req *http.Request) {
	req.Header.Del("Cookie")
	req.Header.Del("X-US")
	req.Header.Del("X-APP-CODE")
	req.Header.Del("X-AUTHORITY")
	for _, cookie := range newPersistentJar(s.Cookies).Cookies(req.URL) {
		req.AddCookie(cookie)
	}
	if s.Tag != "" {
		req.Header.Set("X-US", s.Tag)
		req.Header.Set("X-APP-CODE", SupplierAppCode)
	}
}
