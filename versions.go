package veeamspc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// SupportedVersions lists the REST API versions that have a generated
// sub-package, oldest first. The sub-package for a version is vspc/v<x_y_z>
// (3.6.1 -> vspc/v3_6_1).
var SupportedVersions = []string{"3.5.1", "3.6", "3.6.1", "3.6.2", "3.7"}

// LatestVersion is the default API version.
const LatestVersion = "3.7"

// serverToAPI maps a console release to the REST API version it serves.
var serverToAPI = []struct{ server, api string }{
	{"8.1", "3.5.1"}, {"9.0", "3.6"}, {"9.1", "3.6.1"}, {"9.2", "3.6.2"}, {"9.3", "3.7"},
}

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
	rep := parseVersion(serverVersion)
	if rep == nil {
		return "", errors.New("veeamspc: unreadable server version")
	}
	match := ""
	for _, e := range serverToAPI {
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
	a, err := c.about(ctx, SupportedVersions[0])
	if err != nil {
		return "", "", err
	}
	if a.ServerVersion == "" {
		return "", "", errors.New("veeamspc: console did not report a server version")
	}
	v, err := APIVersionForServer(a.ServerVersion)
	if err != nil {
		return "", a.ServerVersion, err
	}
	if err := c.SetVersion(v); err != nil {
		return "", a.ServerVersion, err
	}
	return v, a.ServerVersion, nil
}
