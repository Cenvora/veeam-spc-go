package veeamspc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// authenticator supplies the bearer token for a request.
type authenticator interface {
	token(ctx context.Context) (secret, error)
}

type staticToken string

func (s staticToken) token(context.Context) (secret, error) { return secret(s), nil }

// passwordAuth implements the OAuth2 password grant with refresh, like the
// Python SDK: the token is renewed 30 s before it expires, first with the
// refresh token and, if that fails, again with the password.
type passwordAuth struct {
	username string
	password secret
	c        *Client
	now      func() time.Time

	mu      sync.Mutex
	access  secret
	refresh secret
	expires time.Time
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
}

func (p *passwordAuth) token(ctx context.Context) (secret, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.access != "" && p.now().Before(p.expires) {
		return p.access, nil
	}
	if p.refresh != "" {
		form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {string(p.refresh)}}
		if err := p.issue(ctx, form); err == nil {
			return p.access, nil
		}
		// refresh rejected or failed: fall back to the password
	}
	form := url.Values{"grant_type": {"password"}, "username": {p.username}, "password": {string(p.password)}}
	if err := p.issue(ctx, form); err != nil {
		return "", err
	}
	return p.access, nil
}

// issue posts to /api/v3/token. Credentials are only in the form body.
func (p *passwordAuth) issue(ctx context.Context, form url.Values) error {
	p.access, p.refresh, p.expires = "", "", time.Time{}
	u := *p.c.base
	u.Path += APIPath + "/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Client-Version", p.c.Version())
	req.Header.Set("User-Agent", p.c.userAgent)
	resp, err := p.c.hc.Do(req)
	if err != nil {
		return wrapTransport(err)
	}
	if err := CheckResponse(resp); err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return wrapTransport(err)
	}
	var tr tokenResponse
	if err := json.Unmarshal(b, &tr); err != nil || tr.AccessToken == "" || tr.ExpiresIn <= 0 {
		return errors.New("veeamspc: token response not understood")
	}
	p.access, p.refresh = secret(tr.AccessToken), secret(tr.RefreshToken)
	p.expires = p.now().Add(time.Duration(tr.ExpiresIn-30) * time.Second)
	return nil
}
