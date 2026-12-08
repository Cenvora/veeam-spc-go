package veeamspc_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	veeamspc "github.com/Cenvora/veeam-spc-go"
)

// Behaviours the Python SDK's test suite pins down.

func TestAPIVersionForServerShortAndOldForms(t *testing.T) {
	for in, want := range map[string]string{"9.3": "3.7", "9.2": "3.6.2", "9": "3.6", "9.4.0.1": "3.7"} {
		if got, err := veeamspc.APIVersionForServer(in); err != nil || got != want {
			t.Errorf("%s: got %q %v want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"8.0.0.1", "7.9"} {
		if _, err := veeamspc.APIVersionForServer(in); !errors.Is(err, veeamspc.ErrUnsupportedServer) {
			t.Errorf("%s: want ErrUnsupportedServer, got %v", in, err)
		}
	}
	for _, in := range []string{"", "unknown"} {
		if _, err := veeamspc.APIVersionForServer(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
	// narrowing to nothing supported
	if _, err := veeamspc.APIVersionForServerIn("9.2.0.32907", []string{}); !errors.Is(err, veeamspc.ErrUnsupportedServer) {
		t.Errorf("empty accept list: %v", err)
	}
	if v, err := veeamspc.APIVersionForServerIn("9.2.0.32907", []string{"3.5.1", "3.6"}); err != nil || v != "3.6" {
		t.Errorf("narrowed: %q %v", v, err)
	}
}

// Packaging a version without mapping the console release that serves it is
// silent (a newer console falls back to the newest mapped version), so check
// that every supported API version is the answer for some console.
func TestEverySupportedVersionIsReachableByDetection(t *testing.T) {
	reached := map[string]bool{}
	for _, s := range []string{"8.1", "9", "9.1", "9.2", "9.3"} {
		v, err := veeamspc.APIVersionForServer(s)
		if err != nil {
			t.Fatal(err)
		}
		reached[v] = true
	}
	for _, v := range veeamspc.SupportedVersions {
		if !reached[v] {
			t.Errorf("API %s is generated but no console release maps to it", v)
		}
	}
	if !slices.Equal(veeamspc.OldestFirst(veeamspc.SupportedVersions), veeamspc.SupportedVersions) {
		t.Error("SupportedVersions is not oldest first")
	}
}

func TestVersionOrderingEdges(t *testing.T) {
	if got := veeamspc.OldestFirst([]string{"3.6.1", "3.6", "", "nonsense", "3.10"}); strings.Join(got, ",") != "3.6,3.6.1,3.10" {
		t.Errorf("OldestFirst = %v", got)
	}
	if got := veeamspc.NewestFirst(nil); len(got) != 0 {
		t.Errorf("NewestFirst(nil) = %v", got)
	}
}

func TestHostNormalization(t *testing.T) {
	for _, suffix := range []string{"/", "/api/v3", "/api/v3/", "/api"} {
		var path string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			path = r.URL.Path
			fmt.Fprint(w, `{"data":{"serverVersion":"9.3.0.1"}}`)
		}))
		c, err := veeamspc.New(srv.URL+suffix, testKey)
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.About(context.Background())
		srv.Close()
		if err != nil || path != "/api/v3/about" {
			t.Errorf("suffix %q: path %q err %v", suffix, path, err)
		}
	}
}

func TestPasswordClientNeedsBothCredentials(t *testing.T) {
	if _, err := veeamspc.NewWithPassword("https://x.test", "admin", ""); err == nil {
		t.Error("missing password accepted")
	}
	if _, err := veeamspc.NewWithPassword("https://x.test", "", "pw"); err == nil {
		t.Error("missing username accepted")
	}
}

func TestDetectFailureLeavesVersionUnchanged(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }, veeamspc.WithAPIVersion("3.6"))
	if _, _, err := c.Detect(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if c.Version() != "3.6" {
		t.Errorf("version changed to %s on failed detect", c.Version())
	}
}
