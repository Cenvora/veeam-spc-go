package veeamspc_test

import (
	"context"
	"net/http"
	"testing"

	veeamspc "github.com/Cenvora/veeam-spc-go"
	"github.com/Cenvora/veeam-spc-go/vspc/v3_7"
)

func benchClient(b *testing.B) *veeamspc.Client {
	return newClient(b, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"instanceUid":"a","name":"x"}],"meta":{"pagingInfo":{"total":1}}}`))
	}, veeamspc.WithAPIVersion("3.7"))
}

func BenchmarkTyped(b *testing.B) {
	c := benchClient(b)
	t, _ := v3_7.New(c)
	b.ReportAllocs()
	for b.Loop() {
		_, _ = t.GetCompaniesWithResponse(context.Background(), &v3_7.GetCompaniesParams{})
	}
}

func BenchmarkCall(b *testing.B) {
	c := benchClient(b)
	b.ReportAllocs()
	for b.Loop() {
		_, _ = c.Call(context.Background(), "GetCompanies", veeamspc.Params{"limit": 100})
	}
}
