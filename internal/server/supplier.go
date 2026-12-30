package server

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"sync"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

const (
	supplierOrigin    = spd.SupplierOrigin
	supplierAPIPrefix = "/spd-supplier/api/"
	supplierLoginPath = spd.SupplierLoginPath
)

//go:embed supplier_frame.js
var supplierFrameJS string

type supplierProxy struct {
	store     *session.Store
	client    *http.Client
	account   config.SupplierAccount
	refreshMu sync.Mutex
}

// Construct a new request to the fixed supplier origin. In particular, never
// forward the helper cookie, the sandbox ticket, or intranet headers.
func (p *supplierProxy) request(r *http.Request, resource, id string, login *spd.SupplierSession) (*http.Response, error) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, supplierOrigin, r.Body)
	if err != nil {
		return nil, err
	}
	req.URL.Path = resource
	if login != nil && resource != "/spdhdi/" {
		req.URL.RawPath = strings.TrimPrefix(r.URL.EscapedPath(), strings.TrimSuffix(supplierAPIPrefix, "/"))
		req.URL.RawQuery = r.URL.RawQuery
	}
	req.ContentLength = r.ContentLength
	req.Header.Set("User-Agent", spd.DefaultUserAgent)
	for _, name := range []string{"User-Agent", "Accept", "Accept-Language", "Content-Type", "X-JS-HASH", "X-Requested-With"} {
		if value := r.Header.Get(name); value != "" {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("Referer", supplierOrigin+"/spdhdi/")
	if r.Method != http.MethodGet {
		req.Header.Set("Origin", supplierOrigin)
	}
	if login != nil {
		return p.do(id, req, login, p.client)
	}
	return p.client.Do(req)
}

func supplierError(w http.ResponseWriter) {
	http.Error(w, "暂时无法加载 SPD 供应商平台，请检查网络后重新打开标签页。", http.StatusBadGateway)
}

func (p *supplierProxy) entry(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		http.Error(w, "请先登录 SPD 助手", http.StatusUnauthorized)
		return
	}
	login, err := p.store.Supplier(c.Value)
	if err != nil {
		http.Error(w, "登录已过期，请重新登录", http.StatusUnauthorized)
		return
	}
	res, err := p.request(r, "/spdhdi/", c.Value, login)
	if err != nil {
		supplierError(w)
		return
	}
	defer res.Body.Close()
	const maxHTML = 1 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, maxHTML+1))
	head := bytes.Index(bytes.ToLower(body), []byte("<head>"))
	if err != nil || res.StatusCode != 200 || head < 0 || len(body) > maxHTML {
		supplierError(w)
		return
	}
	ticket, err := p.store.SupplierTicket(c.Value)
	if err != nil {
		supplierError(w)
		return
	}
	seed, err := json.Marshal(map[string]any{"ticket": ticket, "appCode": spd.SupplierAppCode, "profile": login.Profile, "tag": login.BrowserTag()})
	if err != nil {
		supplierError(w)
		return
	}
	// Apply the sandbox on the response so direct navigations are isolated too.
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-downloads allow-modals; default-src 'none'; script-src 'self' 'unsafe-inline' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self'; font-src 'self' data:; frame-ancestors 'self'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	head += len("<head>")
	w.Write(body[:head])
	io.WriteString(w, "<script>("+supplierFrameJS+")("+string(seed)+");</script>")
	w.Write(body[head:])
}

var supplierAsset = regexp.MustCompile(`^/spdhdi/static/[a-zA-Z0-9_./-]+\.(js|css|woff2?|ttf|eot|svg|png|jpe?g|gif|ico|webp)$`)

// Public versioned assets have no session data. Fonts need CORS because the
// embedded application runs under an opaque origin.
func (p *supplierProxy) asset(w http.ResponseWriter, r *http.Request) {
	if !supplierAsset.MatchString(r.URL.Path) || path.Clean(r.URL.Path) != r.URL.Path {
		http.NotFound(w, r)
		return
	}
	res, err := p.request(r, r.URL.Path, "", nil)
	if err != nil {
		supplierError(w)
		return
	}
	defer res.Body.Close()
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	if res.StatusCode == 200 {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	copySupplierResponse(w, res)
}

func copySupplierResponse(w http.ResponseWriter, res *http.Response) {
	for _, key := range []string{"Content-Type", "Content-Disposition"} {
		if val := res.Header.Get(key); val != "" {
			w.Header().Set(key, val)
		}
	}
	w.WriteHeader(res.StatusCode)
	io.Copy(w, res.Body)
}

func supplierResource(resource string) bool {
	if strings.ContainsAny(resource, "\\%") || path.Clean(resource) != strings.TrimSuffix(resource, "/") {
		return false
	}
	for _, prefix := range []string{"/platformService/", "/spdHDIService/", "/mdqcService/", "/spdDataService/", "/spdHERPService/", "/unitPackageService/", "/upload/", "/mdqcWEBService/"} {
		if strings.HasPrefix(resource, prefix) {
			return true
		}
	}
	return false
}

func (p *supplierProxy) api(w http.ResponseWriter, r *http.Request) {
	resource := strings.TrimPrefix(r.URL.Path, strings.TrimSuffix(supplierAPIPrefix, "/"))
	if !supplierResource(resource) || r.Header.Get("Origin") != "null" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "null")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition")
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Supplier-Frame, X-US, X-APP-CODE, X-JS-HASH, X-Requested-With")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, PATCH")
		w.Header().Set("Access-Control-Max-Age", "600")
		w.WriteHeader(204)
		return
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
	default:
		w.WriteHeader(405)
		return
	}
	id, err := p.store.SupplierID(r.Header.Get("X-Supplier-Frame"))
	if err != nil {
		w.WriteHeader(401)
		return
	}
	login, err := p.store.Supplier(id)
	if err != nil {
		w.WriteHeader(401)
		return
	}
	if r.Header.Get("X-US") != login.BrowserTag() {
		w.WriteHeader(401)
		return
	}
	res, err := p.request(r, resource, id, login)
	if err != nil {
		if resource == supplierLoginPath+"exit" {
			_ = p.clear(id, login.Tag)
		}
		supplierError(w)
		return
	}
	defer res.Body.Close()
	copySupplierResponse(w, res)
}

func (p *supplierProxy) saveResponse(id string, login *spd.SupplierSession, res *http.Response) error {
	var fresh *spd.SupplierSession
	if res.Request.URL.Path == supplierLoginPath+"login" && res.Request.Method == http.MethodPost && res.StatusCode == 200 {
		const limit = 2 << 20
		body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
		if err != nil || len(body) > limit {
			return spd.ErrUnavailable
		}
		fresh = spd.SupplierLogin(body)
		res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(body))
	}
	return p.record(id, login, res, fresh)
}

func (p *supplierProxy) clear(id, tag string) error {
	return p.store.UpdateSupplier(id, func(current *spd.SupplierSession) {
		if current.Tag == tag {
			*current = spd.SupplierSession{}
		}
	})
}

func (p *supplierProxy) record(id string, previous *spd.SupplierSession, res *http.Response, fresh *spd.SupplierSession) error {
	u := res.Request.URL
	cookies := res.Cookies()
	if u.Path == supplierLoginPath+"exit" || res.StatusCode == 401 {
		return p.clear(id, previous.Tag)
	}
	if fresh == nil && len(cookies) == 0 {
		return nil
	}
	return p.store.UpdateSupplier(id, func(current *spd.SupplierSession) {
		if current.Tag != previous.Tag {
			return
		}
		if fresh != nil {
			current.Tag = fresh.Tag
			current.FrameTag = ""
			current.Profile = fresh.Profile
		}
		current.SetCookies(u, cookies)
	})
}
