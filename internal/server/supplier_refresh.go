package server

import (
	"errors"
	"net/http"
	"strings"

	"nimaime/spdhelper/internal/spd"
)

// do is shared by the frame and server-side supplier requests. A transport
// failure or business error is never sufficient reason to repeat a write.
func (p *supplierProxy) do(id string, req *http.Request, login *spd.SupplierSession, client *http.Client) (*http.Response, error) {
	if req.URL.Scheme != "https" || "https://"+req.URL.Host != supplierOrigin || req.URL.User != nil {
		return nil, spd.ErrUnavailable
	}
	canRefresh := login.CanRefresh(p.account) && !strings.HasPrefix(req.URL.Path, supplierLoginPath)
	if canRefresh {
		if err := spd.PrepareReplay(req); err != nil {
			return nil, err
		}
	}
	login.Authorize(req)
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if canRefresh && res.StatusCode == http.StatusUnauthorized {
		res.Body.Close()
		fresh, err := p.refresh(id, req, login)
		if errors.Is(err, spd.ErrAuth) {
			// Return the original authentication status to the login screen.
			res.Body = http.NoBody
			res.ContentLength = 0
			return res, nil
		}
		if err != nil {
			return nil, err
		}
		*login = *fresh
		retry := req.Clone(req.Context())
		if req.GetBody != nil {
			retry.Body, err = req.GetBody()
			if err != nil {
				return nil, err
			}
		} else if req.Body != nil && req.Body != http.NoBody {
			// A large stream was already consumed. Leave the renewed session
			// available and let the user retry the upload explicitly.
			return nil, spd.ErrUnavailable
		}
		login.Authorize(retry)
		res, err = client.Do(retry)
		if err != nil {
			return nil, err
		}
	}
	if err := p.saveResponse(id, login, res); err != nil {
		res.Body.Close()
		return nil, err
	}
	return res, nil
}

// Requests started together may all see 401. Only the first one needs to
// log in. An explicit logout or an account switch invalidates the whole group.
func (p *supplierProxy) refresh(id string, req *http.Request, previous *spd.SupplierSession) (*spd.SupplierSession, error) {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	current, err := p.store.Supplier(id)
	if err != nil || current.BrowserTag() != previous.BrowserTag() || !current.CanRefresh(p.account) {
		return nil, spd.ErrAuth
	}
	if current.Tag != previous.Tag {
		return current, nil
	}
	fresh, err := current.Refresh(req.Context(), p.client, p.account, req.UserAgent())
	if err != nil {
		if errors.Is(err, spd.ErrAuth) {
			if clearErr := p.clear(id, current.Tag); clearErr != nil {
				return nil, clearErr
			}
		}
		return nil, err
	}
	saved := false
	err = p.store.UpdateSupplier(id, func(latest *spd.SupplierSession) {
		if latest.Tag == current.Tag && latest.BrowserTag() == current.BrowserTag() {
			*latest = *fresh
			saved = true
		}
	})
	if err != nil {
		return nil, err
	}
	if !saved {
		return nil, spd.ErrAuth
	}
	return fresh, nil
}
