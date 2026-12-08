package veeamspc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

func isSupported(v string) bool {
	for _, s := range SupportedVersions {
		if s == v {
			return true
		}
	}
	return false
}

// ErrUnsupportedServer is returned by Detect when the console is older than
// every supported release.
var ErrUnsupportedServer = errors.New("veeamspc: console version is older than any supported release")

// APIVersionForServer maps a console version such as "9.2.0.32907" to the API
// version to speak to it. A console newer than any known release maps to the
// newest API version (VSPC keeps older X-Client-Version values working); an
// older one returns ErrUnsupportedServer.
func APIVersionForServer(serverVersion string) (string, error) {
	return APIVersionForServerIn(serverVersion, nil)
}

// APIVersionForServerIn is APIVersionForServer restricted to the API versions
// in accept (nil means every supported version), for callers that can only
// handle some of them. If none of the accepted versions fits, it returns
// ErrUnsupportedServer.
func APIVersionForServerIn(serverVersion string, accept []string) (string, error) {
	rep := parseVersion(serverVersion)
	if rep == nil {
		return "", errors.New("veeamspc: unreadable server version")
	}
	match := ""
	for _, e := range serverToAPI {
		if accept != nil && !slices.Contains(accept, e.api) {
			continue
		}
		if compare(rep, parseVersion(e.server)) >= 0 {
			match = e.api
		}
	}
	if match == "" {
		return "", ErrUnsupportedServer
	}
	return match, nil
}

func parseVersion(s string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimSpace(s), ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// compare compares a to b on b's components only (9.2.0.32907 vs 9.2).
func compare(a, b []int) int {
	for i := range b {
		av := 0
		if i < len(a) {
			av = a[i]
		}
		if av != b[i] {
			if av < b[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Doer is the HTTP transport handed to a version package. *http.Client
// implements it.
type Doer interface {
	Do(*http.Request) (*http.Response, error)
}

// EditorFunc authenticates a request and adds X-Client-Version.
type EditorFunc func(ctx context.Context, req *http.Request) error

// Factory builds the generated *ClientWithResponses of one API version.
type Factory func(server string, doer Doer, editor EditorFunc) (any, error)

var (
	regMu    sync.RWMutex
	registry = map[string]Factory{}
)

// RegisterVersion is called by the generated sub-packages from init; it is not
// for application code.
func RegisterVersion(version string, f Factory) {
	regMu.Lock()
	registry[version] = f
	regMu.Unlock()
}

// TypedFor returns the generated client for the given API version, sharing
// this client's connections and credentials and declaring that version in
// X-Client-Version. T is the version package's *ClientWithResponses. The
// version package must be imported (or vspc/all).
func TypedFor[T any](c *Client, version string) (T, error) {
	var zero T
	v, err := c.typedFor(version)
	if err != nil {
		return zero, err
	}
	t, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("veeamspc: API version %s client is %T, not %T", version, v, zero)
	}
	return t, nil
}

// Typed is TypedFor with the client's current Version.
func Typed[T any](c *Client) (T, error) { return TypedFor[T](c, c.Version()) }

func (c *Client) typedFor(version string) (any, error) {
	if !isSupported(version) {
		return nil, errors.New("veeamspc: unsupported API version " + version)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.typed[version]; ok {
		return v, nil
	}
	regMu.RLock()
	f := registry[version]
	regMu.RUnlock()
	if f == nil {
		return nil, fmt.Errorf("veeamspc: API version %s is not linked in; import the vspc/%s package or vspc/all", version, pkgName(version))
	}
	v, err := f(c.base.String()+APIPath, c.hc, func(ctx context.Context, r *http.Request) error {
		if err := c.authorize(ctx, r); err != nil {
			return err
		}
		if r.Header.Get("X-Client-Version") == "" {
			r.Header.Set("X-Client-Version", version)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	c.typed[version] = v
	return v, nil
}

func pkgName(version string) string { return "v" + strings.ReplaceAll(version, ".", "_") }

// Detect reads the console version from GET /api/v3/about, maps it to an API
// version, selects it (SetVersion) and returns both. Like the Python SDK it
// declares the oldest supported version for this call, which any console
// accepts. Resolve once and store the result: re-detecting on every start
// would silently move a deployment to a newer API after a console upgrade.
func (c *Client) Detect(ctx context.Context) (apiVersion, serverVersion string, err error) {
	sv, err := c.ServerVersion(ctx)
	if err != nil {
		return "", "", err
	}
	v, err := APIVersionForServer(sv)
	if err != nil {
		return "", sv, err
	}
	if err := c.SetVersion(v); err != nil {
		return "", sv, err
	}
	return v, sv, nil
}

// OldestFirst returns the versions ordered oldest to newest by comparing the
// numbers, not the strings ("3.6" < "3.6.1" < "3.10"), dropping any that are
// not dotted numbers.
func OldestFirst(versions []string) []string {
	var out []string
	for _, v := range versions {
		if parseVersion(v) != nil {
			out = append(out, v)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return cmpPadded(parseVersion(a), parseVersion(b)) })
	return out
}

// NewestFirst is OldestFirst reversed.
func NewestFirst(versions []string) []string {
	out := OldestFirst(versions)
	slices.Reverse(out)
	return out
}

// cmpPadded compares two versions, treating missing components as 0.
func cmpPadded(a, b []int) int {
	for i := 0; i < max(len(a), len(b)); i++ {
		var x, y int
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// ServerVersion returns the console's own version (for example
// "9.2.0.32907") from GET /api/v3/about without changing the client's API
// version. It declares the oldest supported API version for the call, which any
// console accepts.
func (c *Client) ServerVersion(ctx context.Context) (string, error) {
	a, err := c.about(ctx, SupportedVersions[0])
	if err != nil {
		return "", err
	}
	if a.ServerVersion == "" {
		return "", errors.New("veeamspc: console did not report a server version")
	}
	return a.ServerVersion, nil
}

// Connect checks the credentials now instead of on the first request: it logs
// in for a password client (a bad password fails here) and is a no-op for an
// API key, whose validity is only known to the server (use About to test it).
func (c *Client) Connect(ctx context.Context) error {
	_, err := c.auth.token(ctx)
	return err
}
