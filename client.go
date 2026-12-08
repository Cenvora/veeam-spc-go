// Package veeamspc is a smart client for the Veeam Service Provider Console
// (VSPC) REST API.
//
// It owns one shared http.Client (connection reuse, timeouts, TLS options),
// authentication (API key, or username/password with OAuth2 refresh) and the
// X-Client-Version header, and routes typed calls to the generated per-version
// sub-packages (vspc/v3_5_1 ... vspc/v3_7). Import the sub-package(s) you need
// (or vspc/all) and obtain a typed client with Typed or the package's New.
// It also provides the /proxy/{uid}/{product}/... passthrough to products
// behind a management agent (for example VBR).
package veeamspc

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// APIPath is appended to the base URL for the typed REST API.
	APIPath = "/api/v3"

	defaultTimeout   = 30 * time.Second
	defaultUserAgent = "veeam-spc-go"
)

// secret holds credentials. It never prints itself, so they cannot leak
// through %v, %+v, %#v or slog.
type secret string

func (secret) String() string                 { return "[REDACTED]" }
func (secret) GoString() string               { return "[REDACTED]" }
func (secret) LogValue() slog.Value           { return slog.StringValue("[REDACTED]") }
func (s secret) MarshalText() ([]byte, error) { return []byte("[REDACTED]"), nil }

// Client talks to one VSPC server. It is safe for concurrent use.
type Client struct {
	base      *url.URL // scheme://host[:port][/prefix], no trailing slash
	auth      authenticator
	hc        *http.Client
	ownsHC    bool
	userAgent string
	timeout   time.Duration
	tlsCfg    *tls.Config // set by the TLS options; nil = defaults
	optErr    error

	mu      sync.Mutex
	version string         // API version sent as X-Client-Version
	typed   map[string]any // cached typed clients by API version
}

// Option configures New.
type Option func(*Client)

// WithHTTPClient makes the client use hc as is. WithTimeout and the TLS
// options (WithInsecureSkipVerify, WithRootCAs, WithPinnedCertSHA256) are then
// not allowed: the caller owns the transport, TLS settings and any overall
// timeout.
func WithHTTPClient(hc *http.Client) Option { return func(c *Client) { c.hc = hc } }

// WithTimeout sets how long to wait for response headers (and to dial) on the
// default http.Client. It is not a total deadline, so large proxy downloads
// are not cut off; use the request context for that. Default 30s.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithUserAgent overrides the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// WithAPIVersion selects the REST API version declared in X-Client-Version and
// used by Typed. It must be one of SupportedVersions. Default: LatestVersion.
// Use Detect to pick it from the server instead.
func WithAPIVersion(v string) Option {
	return func(c *Client) {
		if !isSupported(v) {
			c.fail(errors.New("veeamspc: unsupported API version " + v))
			return
		}
		c.version = v
	}
}

func (c *Client) fail(err error) {
	if c.optErr == nil {
		c.optErr = err
	}
}

// New returns a Client authenticated with an API key (a permanent token),
// which is sent as "Authorization: Bearer <key>". baseURL is the VSPC server
// root, for example "https://vspc.example.test:1280" (no /api/v3 suffix; one is
// tolerated).
func New(baseURL, apiKey string, opts ...Option) (*Client, error) {
	if apiKey == "" {
		return nil, errors.New("veeamspc: empty API key")
	}
	return build(baseURL, staticToken(apiKey), opts)
}

// NewWithPassword returns a Client that logs in with the OAuth2 password grant
// (POST /api/v3/token), refreshes the access token before it expires and falls
// back to the password if the refresh token is rejected.
func NewWithPassword(baseURL, username, password string, opts ...Option) (*Client, error) {
	if username == "" || password == "" {
		return nil, errors.New("veeamspc: username and password are required")
	}
	return build(baseURL, &passwordAuth{username: username, password: secret(password), now: time.Now}, opts)
}

func build(baseURL string, a authenticator, opts []Option) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return nil, errors.New("veeamspc: invalid base URL") // do not echo it: may hold credentials
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("veeamspc: base URL must be http(s)://host[:port]")
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), APIPath)
	u.Path = strings.TrimSuffix(u.Path, "/api") // tolerated like /api/v3

	c := &Client{
		base: u, auth: a, userAgent: defaultUserAgent, timeout: defaultTimeout,
		version: LatestVersion, typed: map[string]any{},
	}
	for _, o := range opts {
		o(c)
	}
	if c.optErr != nil {
		return nil, c.optErr
	}
	if c.hc != nil && c.tlsCfg != nil {
		return nil, errors.New("veeamspc: TLS options cannot be combined with WithHTTPClient; configure TLS on your client")
	}
	if c.hc == nil {
		c.ownsHC = true
		c.hc = &http.Client{
			// never follow redirects: a redirect could replay a request body
			// (a password grant, a log export) to another host
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: c.timeout}).DialContext,
				TLSClientConfig:       c.tlsConfig(),
				TLSHandshakeTimeout:   c.timeout,
				ResponseHeaderTimeout: c.timeout,
				MaxIdleConns:          10,
				IdleConnTimeout:       90 * time.Second,
			}}
	}
	if pa, ok := a.(*passwordAuth); ok {
		pa.c = c
	}
	return c, nil
}

// Close releases idle connections held by the shared http.Client.
func (c *Client) Close() { c.hc.CloseIdleConnections() }

// HTTPClient returns the shared http.Client. Requests made with it are NOT
// authenticated.
func (c *Client) HTTPClient() *http.Client { return c.hc }

// Version is the API version currently declared in X-Client-Version.
func (c *Client) Version() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.version
}

// SetVersion changes the declared API version. Typed clients already obtained
// keep the version they were built for.
func (c *Client) SetVersion(v string) error {
	if !isSupported(v) {
		return errors.New("veeamspc: unsupported API version " + v)
	}
	c.mu.Lock()
	c.version = v
	c.mu.Unlock()
	return nil
}

// String and GoString never include credentials.
func (c *Client) String() string {
	return "veeamspc.Client{" + c.base.Redacted() + ", credentials: [REDACTED]}"
}
func (c *Client) GoString() string { return c.String() }

// authorize sets credentials and the User-Agent on r.
func (c *Client) authorize(ctx context.Context, r *http.Request) error {
	tok, err := c.auth.token(ctx)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+string(tok))
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", c.userAgent)
	}
	return nil
}

// Proxy sends a request through /proxy/{agentUID}/{product}/{path} to a
// product behind a management agent, for example product "vbr" and path
// "api/v1/exportlogs". The caller must close the returned body. A non-2xx
// status is NOT turned into an error here, because proxied products return
// their own error bodies; call CheckResponse if you want an *Error.
// header may be nil. For product "vbr" an x-api-version header is only sent if
// you set it in header.
func (c *Client) Proxy(ctx context.Context, method, agentUID, product, path string, body io.Reader, header http.Header) (*http.Response, error) {
	if agentUID == "" || product == "" || strings.ContainsAny(agentUID+product, "/?#\\") || agentUID == ".." || product == ".." {
		return nil, errors.New("veeamspc: invalid agent UID or product")
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == ".." {
			return nil, errors.New("veeamspc: proxy path must not contain ..")
		}
	}
	u := *c.base
	u.Path = c.base.Path + "/proxy/" + url.PathEscape(agentUID) + "/" + url.PathEscape(product) + "/" + strings.TrimLeft(path, "/")
	u.RawPath = ""
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for k, vs := range header {
		if strings.EqualFold(k, "Authorization") {
			continue // the key is managed by the client
		}
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if err := c.authorize(ctx, req); err != nil {
		return nil, err
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, wrapTransport(err)
	}
	return resp, nil
}

// ExportVBRLogs starts a log export on VBR 13 through the proxy
// (POST /proxy/{agentUID}/vbr/api/v1/exportlogs). body is the JSON request
// document defined by the VBR REST API; apiVersion is the VBR x-api-version
// (for example "1.3-rev1", or "" to omit). Non-2xx statuses are returned as
// *Error and the body is closed.
func (c *Client) ExportVBRLogs(ctx context.Context, agentUID, apiVersion string, body io.Reader) (*http.Response, error) {
	h := http.Header{"Content-Type": {"application/json"}, "Accept": {"application/json"}}
	if apiVersion != "" {
		h.Set("x-api-version", apiVersion)
	}
	resp, err := c.Proxy(ctx, http.MethodPost, agentUID, "vbr", "api/v1/exportlogs", body, h)
	if err != nil {
		return nil, err
	}
	if err := CheckResponse(resp); err != nil {
		return nil, err
	}
	return resp, nil
}
