package veeamspc_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	veeamspc "github.com/Cenvora/veeam-spc-go"
	_ "github.com/Cenvora/veeam-spc-go/vspc/all"
)

func TestCallRoutesByVersion(t *testing.T) {
	for _, v := range []string{"3.6.2", "3.7"} {
		var got string
		c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("X-Client-Version") + " " + r.URL.RequestURI()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[]}`))
		}, veeamspc.WithAPIVersion(v))
		res, err := c.Call(context.Background(), "GetCompanies", veeamspc.Params{"limit": 5})
		if err != nil || res.Status != 200 {
			t.Fatalf("%s: %v %v", v, res, err)
		}
		if want := v + " /api/v3/organizations/companies?limit=5"; got != want {
			t.Errorf("got %q want %q", got, want)
		}
		if _, ok := res.Data.(map[string]any)["data"]; !ok {
			t.Error("data not decoded")
		}
	}
}

func TestCallErrors(t *testing.T) {
	c := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"message":"nope"}`))
	})
	_, err := c.Call(context.Background(), "GetCompany", "00000000-0000-4000-8000-000000000002", nil)
	var e *veeamspc.Error
	if !errors.As(err, &e) || !e.IsNotFound() {
		t.Fatalf("want 404 *Error, got %v", err)
	}
	if _, err = c.Call(context.Background(), "NoSuchOp"); err == nil || !strings.Contains(err.Error(), "no operation") {
		t.Errorf("unknown op: %v", err)
	}
	if _, err = c.Call(context.Background(), "GetCompanies", veeamspc.Params{"bogus": 1}); err == nil {
		t.Error("unknown query parameter should be rejected")
	}
}
