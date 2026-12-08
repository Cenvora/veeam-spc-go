package veeamspc_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	veeamspc "github.com/Cenvora/veeam-spc-go"
	"github.com/Cenvora/veeam-spc-go/vspc/v3_6_2"
	"github.com/Cenvora/veeam-spc-go/vspc/v3_7"
)

func TestAPIVersionForServer(t *testing.T) {
	for in, want := range map[string]string{
		"8.1.0.1": "3.5.1", "9.0.0.4": "3.6", "9.1.0.1": "3.6.1",
		"9.2.0.32907": "3.6.2", "9.3.0.1": "3.7", "10.0.0.1": "3.7",
	} {
		got, err := veeamspc.APIVersionForServer(in)
		if err != nil || got != want {
			t.Errorf("%s: got %q %v want %q", in, got, err, want)
		}
	}
	if _, err := veeamspc.APIVersionForServer("8.0.1.1"); !errors.Is(err, veeamspc.ErrUnsupportedServer) {
		t.Errorf("old server: %v", err)
	}
	if _, err := veeamspc.APIVersionForServer("junk"); err == nil {
		t.Error("junk accepted")
	}
}

func TestDetectAndRouting(t *testing.T) {
	var aboutVer, otherVer string
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/about" {
			if aboutVer == "" {
				aboutVer = r.Header.Get("X-Client-Version")
			}
			otherVer = r.Header.Get("X-Client-Version")
			fmt.Fprint(w, `{"data":{"serverVersion":"9.2.0.32907"}}`)
			return
		}
		otherVer = r.Header.Get("X-Client-Version")
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			t.Errorf("typed client not authorised")
		}
		fmt.Fprint(w, `{"data":{}}`)
	})
	api, srv, err := c.Detect(context.Background())
	if err != nil || api != "3.6.2" || srv != "9.2.0.32907" || c.Version() != "3.6.2" {
		t.Fatalf("detect %q %q %v", api, srv, err)
	}
	if aboutVer != "3.5.1" {
		t.Errorf("about declared %q", aboutVer)
	}
	tc, err := veeamspc.Typed[*v3_6_2.ClientWithResponses](c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tc.GetAboutInformationWithResponse(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if otherVer != "3.6.2" {
		t.Errorf("typed declared %q", otherVer)
	}
	// a T that does not match the selected version is an error, not a panic
	if _, err := veeamspc.Typed[*v3_7.ClientWithResponses](c); err == nil {
		t.Error("type mismatch accepted")
	}
	again, _ := veeamspc.TypedFor[*v3_6_2.ClientWithResponses](c, "3.6.2")
	if again != tc {
		t.Error("typed client not cached")
	}
	if n, err := v3_7.New(c); err != nil || n == nil {
		t.Fatal(err)
	}
	if _, err := veeamspc.TypedFor[*v3_7.ClientWithResponses](c, "9.9"); err == nil {
		t.Error("unsupported version accepted")
	}
}

func TestDetectUnsupported(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"serverVersion":"7.0.0.1"}}`)
	})
	if _, _, err := c.Detect(context.Background()); !errors.Is(err, veeamspc.ErrUnsupportedServer) {
		t.Fatalf("got %v", err)
	}
}

func TestWithAPIVersion(t *testing.T) {
	if _, err := veeamspc.New("https://x.test", "k", veeamspc.WithAPIVersion("1.0")); err == nil {
		t.Error("bad version accepted")
	}
	c, err := veeamspc.New("https://x.test", "k", veeamspc.WithAPIVersion("3.6"))
	if err != nil || c.Version() != "3.6" {
		t.Fatal(err)
	}
}

func TestPasswordAuth(t *testing.T) {
	const pw = "pw-not-real"
	var grants, auths []string
	var failRefresh atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v3/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		g := r.PostForm.Get("grant_type")
		grants = append(grants, g)
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("content type %q", r.Header.Get("Content-Type"))
		}
		if g == "password" && (r.PostForm.Get("username") != "u" || r.PostForm.Get("password") != pw) {
			w.WriteHeader(400)
			return
		}
		if g == "refresh_token" && failRefresh.Load() {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		// expires_in 30 is already inside the 30 s renewal margin: renewed on every call
		fmt.Fprintf(w, `{"access_token":"tok%d","refresh_token":"ref%d","expires_in":30}`, len(grants), len(grants))
	})
	mux.HandleFunc("/api/v3/about", func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Get("Authorization"))
		fmt.Fprint(w, `{"data":{"serverVersion":"9.3.0.1"}}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := veeamspc.NewWithPassword(srv.URL, "u", pw)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if i == 2 {
			failRefresh.Store(true)
		}
		if _, err := c.About(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(grants, ","); got != "password,refresh_token,refresh_token,password" {
		t.Errorf("grants %s", got)
	}
	if len(auths) != 3 || auths[0] != "Bearer tok1" || auths[1] != "Bearer tok2" || auths[2] != "Bearer tok4" {
		t.Errorf("auths %v", auths)
	}
	if strings.Contains(fmt.Sprintf("%v %#v", c, c), pw) {
		t.Error("password printed")
	}

	bad, _ := veeamspc.NewWithPassword(srv.URL, "u", "wrong")
	_, err = bad.About(context.Background())
	if err == nil || strings.Contains(err.Error(), "wrong") {
		t.Errorf("bad login err=%v", err)
	}
}

func tlsServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{"serverVersion":"9.3.0.1"}}`)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestTLSOptions(t *testing.T) {
	s := tlsServer(t)
	try := func(opts ...veeamspc.Option) error {
		c, err := veeamspc.New(s.URL, testKey, opts...)
		if err != nil {
			return err
		}
		defer c.Close()
		_, err = c.About(context.Background())
		return err
	}
	if err := try(); err == nil {
		t.Error("self-signed accepted by default")
	}
	if err := try(veeamspc.WithInsecureSkipVerify()); err != nil {
		t.Errorf("skip verify: %v", err)
	}
	cert := s.Certificate()
	pemBytes := []byte("-----BEGIN CERTIFICATE-----\n" + base64.StdEncoding.EncodeToString(cert.Raw) + "\n-----END CERTIFICATE-----\n")
	if err := try(veeamspc.WithRootCAs(pemBytes)); err != nil {
		t.Errorf("root CA: %v", err)
	}
	if err := try(veeamspc.WithRootCAs([]byte("nope"))); err == nil {
		t.Error("bad PEM accepted")
	}
	sum := sha256.Sum256(cert.Raw)
	fp := hex.EncodeToString(sum[:])
	if err := try(veeamspc.WithPinnedCertSHA256(fp)); err != nil {
		t.Errorf("pin: %v", err)
	}
	if err := try(veeamspc.WithPinnedCertSHA256(strings.ToUpper(fp[:2]) + ":" + fp[2:])); err != nil {
		t.Errorf("pin with colon: %v", err)
	}
	if err := try(veeamspc.WithPinnedCertSHA256(strings.Repeat("00", 32))); err == nil {
		t.Error("wrong pin accepted")
	}
	if err := try(veeamspc.WithPinnedCertSHA256("abcd")); err == nil {
		t.Error("short pin accepted")
	}
	if err := try(veeamspc.WithInsecureSkipVerify(), veeamspc.WithHTTPClient(http.DefaultClient)); err == nil {
		t.Error("TLS option with WithHTTPClient accepted")
	}
}

func TestTypedClientSharesTLS(t *testing.T) {
	s := tlsServer(t)
	c, err := veeamspc.New(s.URL, testKey, veeamspc.WithInsecureSkipVerify())
	if err != nil {
		t.Fatal(err)
	}
	tc, err := v3_7.New(c)
	if err != nil {
		t.Fatal(err)
	}
	r, err := tc.GetAboutInformationWithResponse(context.Background(), nil)
	if err != nil || r.StatusCode() != 200 {
		t.Fatalf("%v", err)
	}
}

func TestNoRedirectsAndProxyDotDot(t *testing.T) {
	var hits atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer other.Close()
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})
	if _, err := c.Proxy(context.Background(), "POST", agent, "vbr", "x", strings.NewReader("{}"), nil); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 0 {
		t.Error("redirect followed")
	}
	if _, err := c.Proxy(context.Background(), "GET", agent, "vbr", "a/../../b", nil, nil); err == nil {
		t.Error(".. accepted")
	}
}
