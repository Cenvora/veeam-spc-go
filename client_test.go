package veeamspc_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	veeamspc "github.com/Cenvora/veeam-spc-go"
)

const testKey = "test-key-not-real"
const agent = "00000000-0000-4000-8000-000000000001"

func newClient(t *testing.T, h http.HandlerFunc, opts ...veeamspc.Option) *veeamspc.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := veeamspc.New(srv.URL, testKey, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAbout(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/about" || r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("bad request %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		if strings.Contains(r.URL.RawQuery, testKey) {
			t.Error("key leaked into query")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":{"serverVersion":"9.3.0.1"}}`)
	})
	a, err := c.About(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if a.ServerVersion == nil || *a.ServerVersion != "9.3.0.1" {
		t.Fatalf("got %+v", a)
	}
}

func TestAboutUnauthorized(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `{"errors":[{"message":"Invalid token"}]}`)
	})
	_, err := c.About(context.Background())
	var e *veeamspc.Error
	if !errors.As(err, &e) || !e.IsUnauthorized() || e.Message != "Invalid token" {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), testKey) {
		t.Fatal("key in error")
	}
}

func TestManagementAgents(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/infrastructure/managementAgents" {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"instanceUid":"`+agent+`","friendlyName":"agent-a"}]}`)
	})
	got, err := c.ManagementAgents(context.Background(), nil)
	if err != nil || len(got) != 1 || *got[0].FriendlyName != "agent-a" {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestExportVBRLogs(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.Path != "/proxy/"+agent+"/vbr/api/v1/exportlogs" ||
			r.Header.Get("x-api-version") != "1.3-rev1" || r.Header.Get("Authorization") != "Bearer "+testKey ||
			string(b) != `{"x":1}` {
			t.Errorf("bad proxy request %s %s %q", r.Method, r.URL.Path, b)
		}
		w.WriteHeader(201)
		fmt.Fprint(w, `{"id":"s1"}`)
	})
	resp, err := c.ExportVBRLogs(context.Background(), agent, "1.3-rev1", strings.NewReader(`{"x":1}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatal(resp.StatusCode)
	}
}

func TestProxyCannotOverrideAuthAndRejectsBadUID(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("auth overridden: %q", r.Header.Get("Authorization"))
		}
	})
	h := http.Header{"Authorization": {"Bearer evil"}}
	resp, err := c.Proxy(context.Background(), "GET", agent, "vbr", "x", nil, h)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, bad := range []string{"", "..", "a/b", "a?b"} {
		if _, err := c.Proxy(context.Background(), "GET", bad, "vbr", "x", nil, nil); err == nil {
			t.Errorf("accepted uid %q", bad)
		}
	}
}

func TestProxyErrorFromVBR(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `{"message":"bad request body"}`)
	})
	_, err := c.ExportVBRLogs(context.Background(), agent, "", strings.NewReader("{}"))
	var e *veeamspc.Error
	if !errors.As(err, &e) || e.StatusCode != 400 || e.Message != "bad request body" {
		t.Fatalf("got %v", err)
	}
}

func TestHTTPClientInjectionAndTimeout(t *testing.T) {
	var used bool
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		used = true
		return nil, errors.New("boom")
	})}
	c := newClient(t, func(http.ResponseWriter, *http.Request) {}, veeamspc.WithHTTPClient(hc))
	_, err := c.About(context.Background())
	var te *veeamspc.TransportError
	if !used || !errors.As(err, &te) {
		t.Fatalf("used=%v err=%v", used, err)
	}

	slow := newClient(t, func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) },
		veeamspc.WithTimeout(50*time.Millisecond))
	_, err = slow.About(context.Background())
	if !errors.As(err, &te) || !te.IsTimeout() {
		t.Fatalf("want timeout, got %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestKeyNeverPrinted(t *testing.T) {
	c := newClient(t, func(http.ResponseWriter, *http.Request) {})
	for _, s := range []string{fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c)} {
		if strings.Contains(s, testKey) {
			t.Fatalf("key printed: %s", s)
		}
	}
	var sb strings.Builder
	slog.New(slog.NewTextHandler(&sb, nil)).Info("x", "client", c)
	if strings.Contains(sb.String(), testKey) {
		t.Fatal("key logged")
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := veeamspc.New("https://x.test", ""); err == nil {
		t.Error("empty key accepted")
	}
	if _, err := veeamspc.New("ftp://x.test", "k"); err == nil {
		t.Error("bad scheme accepted")
	}
	// a trailing /api/v3 is tolerated
	if _, err := veeamspc.New("https://x.test/api/v3/", "k"); err != nil {
		t.Error(err)
	}
}
