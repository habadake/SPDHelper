package spd

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type browserTransport struct {
	client *Client
	login  *Session
}

func (c *Client) BrowserTransport(login *Session) http.RoundTripper {
	return &browserTransport{client: c, login: login}
}

type replayBody struct {
	io.Reader
	io.Closer
}

// PrepareReplay buffers ordinary API calls for a single authentication retry.
// A large stream stays intact and must not be automatically replayed.
func PrepareReplay(req *http.Request) error {
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		const maxReplay = 32 << 20
		body, err := io.ReadAll(io.LimitReader(req.Body, maxReplay+1))
		if err != nil {
			req.Body.Close()
			return err
		}
		if len(body) <= maxReplay {
			req.Body.Close()
			req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
			req.Body, _ = req.GetBody()
		} else {
			req.Body = replayBody{Reader: io.MultiReader(bytes.NewReader(body), req.Body), Closer: req.Body}
		}
	}
	return nil
}

func (t *browserTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.client.useLatest(t.login)
	if err := PrepareReplay(req); err != nil {
		return nil, err
	}
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		if err := t.client.Validate(req.Context(), t.login); err != nil {
			req.Body.Close()
			return nil, err
		}
	}
	response, err := t.send(req)
	if err != nil || !t.client.browserAuthFailure(response) {
		return response, err
	}
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		return response, nil
	}
	if err := t.client.Refresh(req.Context(), t.login); err != nil {
		return response, nil
	}
	response.Body.Close()
	retry := req.Clone(req.Context())
	if req.GetBody != nil {
		retry.Body, err = req.GetBody()
		if err != nil {
			return nil, err
		}
	}
	return t.send(retry)
}

func (t *browserTransport) send(req *http.Request) (*http.Response, error) {
	client := t.client.httpClient(t.login)
	if req.UserAgent() == "" {
		req.Header.Set("User-Agent", DefaultUserAgent)
	}
	req.Header.Del("Cookie")
	for _, cookie := range client.Jar.Cookies(req.URL) {
		req.AddCookie(cookie)
	}
	if req.Header.Get("X-US") != "" || strings.Contains(req.URL.Path, "Service/") {
		req.Header.Set("X-US", t.login.Tag)
		req.Header.Set("X-APP-CODE", t.client.Config.SPD.AppCode)
		req.Header.Set("X-AUTHORITY", base64.StdEncoding.EncodeToString([]byte(","+strconv.FormatInt(time.Now().UnixMilli(), 10))))
	}
	response, err := http.DefaultTransport.RoundTrip(req)
	if err == nil {
		if cookies := response.Cookies(); len(cookies) > 0 {
			client.Jar.SetCookies(req.URL, cookies)
			t.client.SaveBrowserCookies(t.login, client)
			t.client.remember(t.login)
		}
	}
	return response, err
}

func (c *Client) browserAuthFailure(response *http.Response) bool {
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusFound, http.StatusSeeOther:
		return true
	}
	if !strings.Contains(response.Header.Get("Content-Type"), "json") {
		return false
	}
	const maxJSON = 8 << 20
	body, err := io.ReadAll(io.LimitReader(response.Body, maxJSON+1))
	if err != nil || len(body) > maxJSON {
		response.Body = replayBody{Reader: io.MultiReader(bytes.NewReader(body), response.Body), Closer: response.Body}
		return false
	}
	response.Body.Close()
	response.Body = io.NopCloser(bytes.NewReader(body))
	var result map[string]json.RawMessage
	return json.Unmarshal(body, &result) == nil && c.authFailureCode(result)
}
