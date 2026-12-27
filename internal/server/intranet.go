package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

const intranetPath = "/spd-intranet"

// Root-relative assets and service URLs in the original SPA are forwarded only
// for requests originating from its embedded page or its static assets.
func intranetRequest(r *http.Request) bool {
	ref, err := url.Parse(r.Referer())
	return err == nil && strings.EqualFold(ref.Host, r.Host) &&
		(ref.Path == intranetPath || strings.HasPrefix(ref.Path, "/static/"))
}

func (s *Server) intranet(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		http.Error(w, "请先登录 SPD 助手", http.StatusUnauthorized)
		return
	}
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		http.Error(w, "登录已过期，请重新登录", http.StatusUnauthorized)
		return
	}
	target, err := url.Parse(s.Config.SPD.BaseURL)
	if err != nil || target.Host == "" {
		http.Error(w, "SPD 地址配置无效", http.StatusBadGateway)
		return
	}
	entry := r.URL.Path == intranetPath
	proxy := &httputil.ReverseProxy{
		Transport: s.SPD.BrowserTransport(login),
		Rewrite: func(p *httputil.ProxyRequest) {
			if entry {
				p.Out.URL.Path = "/"
				p.Out.URL.RawPath = ""
			}
			p.SetURL(target)
			p.Out.Header.Del("Cookie")
			p.Out.Header.Del("Accept-Encoding")
			if entry {
				p.Out.Header.Del("If-None-Match")
				p.Out.Header.Del("If-Modified-Since")
			}
			if p.Out.Header.Get("Origin") != "" {
				p.Out.Header.Set("Origin", target.Scheme+"://"+target.Host)
			}
			p.Out.Header.Del("Referer")
		},
		ModifyResponse: func(res *http.Response) error {
			if err := s.Store.Update(cookie.Value, login); err != nil {
				return err
			}
			res.Header.Del("Set-Cookie")
			if location := res.Header.Get("Location"); location != "" {
				if u, err := res.Request.URL.Parse(location); err == nil && u.Host == target.Host {
					res.Header.Set("Location", u.RequestURI())
				}
			}
			if entry && strings.Contains(res.Header.Get("Content-Type"), "text/html") {
				profile, err := login.BrowserProfile()
				if err != nil {
					return err
				}
				key, _ := json.Marshal(s.Config.SPD.AppCode + "user")
				// JSON encoding escapes HTML-sensitive characters before embedding.
				value, _ := json.Marshal(string(profile))
				body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
				res.Body.Close()
				if err != nil {
					return err
				}
				script := []byte("<script>localStorage.setItem(" + string(key) + "," + string(value) + ");</script>")
				index := bytes.Index(bytes.ToLower(body), []byte("<head>"))
				if index < 0 {
					return io.ErrUnexpectedEOF
				}
				index += len("<head>")
				body = bytes.Join([][]byte{body[:index], script, body[index:]}, nil)
				res.Body = io.NopCloser(bytes.NewReader(body))
				res.ContentLength = int64(len(body))
				res.Header.Del("Content-Length")
				res.Header.Del("ETag")
			}
			res.Header.Del("X-Frame-Options")
			res.Header.Set("Content-Security-Policy", "frame-ancestors 'self'")
			return nil
		},
	}
	w.Header().Del("Content-Security-Policy")
	proxy.ServeHTTP(w, r)
}
