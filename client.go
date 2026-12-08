// Package veeamspc is a small client for the Veeam Service Provider Console
// (VSPC) REST API.
//
// The typed operations live in the generated subpackage vspc/api; this package
// adds API-key authentication, http.Client injection, timeouts, typed errors
// and the /proxy/{uid}/{product}/... passthrough to products behind a
// management agent (for example VBR).
package veeamspc

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Cenvora/veeam-spc-go/vspc/api"
)

const (
	// APIPath is appended to the base URL for the typed REST API.
	APIPath = "/api/v3"

	defaultTimeout   = 30 * time.Second
	defaultUserAgent = "veeam-spc-go"
)

// secret holds the API key. It never prints itself, so the key cannot leak
// through %v, %+v, %#v or slog.
type secret string

func (secret) String() string                 { return "[REDACTED]" }
func (secret) GoString() string               { return "[REDACTED]" }
func (secret) LogValue() slog.Value           { return slog.StringValue("[REDACTED]") }
func (s secret) MarshalText() ([]byte, error) { return []byte("[REDACTED]"), nil }

// Client talks to one VSPC server.
type Client struct {
	base      *url.URL // scheme://host[:port][/prefix], no trailing slash
	key       secret
	hc        *http.Client
	userAgent string
	timeout   time.Duration
	api       *api.ClientWithResponses
}

// Option configures New.
type Option func(*Client)

// WithHTTPClient makes the client use hc as is. WithTimeout is then ignored:
// the caller owns the transport, TLS settings and any overall timeout.
func WithHTTPClient(hc *http.Client) Option { return func(c *Client) { c.hc = hc } }

// WithTimeout sets how long to wait for response headers (and to dial) on the
// default http.Client. It is not a total deadline, so large proxy downloads
// are not cut off; use the request context for that. Default 30s.
func WithTimeout(d time.Duration) Option { return func(c *Client) { c.timeout = d } }

// WithUserAgent overrides the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// New returns a Client. baseURL is the VSPC server root, for example
// "https://vspc.example.test:1280" (no /api/v3 suffix; one is tolerated).
// The API key is sent only in the Authorization header.
func New(baseURL, apiKey string, opts ...Option) (*Client, error) {
	if apiKey == "" {
		return nil, errors.New("veeamspc: empty API key")
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return nil, errors.New("veeamspc: invalid base URL") // do not echo it: may hold credentials
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("veeamspc: base URL must be http(s)://host[:port]")
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), APIPath)

	c := &Client{base: u, key: secret(apiKey), userAgent: defaultUserAgent, timeout: defaultTimeout}
	for _, o := range opts {
		o(c)
	}
	if c.hc == nil {
		c.hc = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: c.timeout}).DialContext,
			TLSHandshakeTimeout:   c.timeout,
			ResponseHeaderTimeout: c.timeout,
			MaxIdleConns:          10,
			IdleConnTimeout:       90 * time.Second,
		}}
	}
	gen, err := api.NewClientWithResponses(c.base.String()+APIPath,
		api.WithHTTPClient(c.hc),
		api.WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
			c.authorize(r)
			return nil
		}))
	if err != nil {
		return nil, err
	}
	c.api = gen
	return c, nil
}

// API returns the generated client for every typed operation. Requests are
// authenticated; check the status of each response yourself, or use the
// helpers on Client which return *Error.
func (c *Client) API() *api.ClientWithResponses { return c.api }

// String and GoString never include the key.
func (c *Client) String() string {
	return "veeamspc.Client{" + c.base.Redacted() + ", key: [REDACTED]}"
}
func (c *Client) GoString() string { return c.String() }

func (c *Client) authorize(r *http.Request) {
	r.Header.Set("Authorization", "Bearer "+string(c.key))
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", c.userAgent)
	}
}

// About returns the server's About information. It doubles as a connection
// and credential test: a wrong key yields an *Error with IsUnauthorized true.
func (c *Client) About(ctx context.Context) (*api.About, error) {
	resp, err := c.api.GetAboutInformationWithResponse(ctx, &api.GetAboutInformationParams{})
	if err != nil {
		return nil, wrapTransport(err)
	}
	if resp.StatusCode() != http.StatusOK {
		return nil, newError(resp.HTTPResponse, resp.Body)
	}
	if resp.JSON200 == nil {
		return nil, newError(resp.HTTPResponse, resp.Body)
	}
	return &resp.JSON200.Data, nil
}

// ManagementAgents lists management agents. params may be nil.
func (c *Client) ManagementAgents(ctx context.Context, params *api.GetManagementAgentsParams) ([]api.ManagementAgent, error) {
	if params == nil {
		params = &api.GetManagementAgentsParams{}
	}
	resp, err := c.api.GetManagementAgentsWithResponse(ctx, params)
	if err != nil {
		return nil, wrapTransport(err)
	}
	if resp.StatusCode() != http.StatusOK || resp.JSON200 == nil {
		return nil, newError(resp.HTTPResponse, resp.Body)
	}
	return resp.JSON200.Data, nil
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
	c.authorize(req)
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
