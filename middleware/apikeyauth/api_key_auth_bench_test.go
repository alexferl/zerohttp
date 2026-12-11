package apikeyauth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

func BenchmarkAPIKeyAuth(b *testing.B) {
	h := New(Config{
		Keys: []Key{{ID: "bench", Secret: "bench-secret"}},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderXAPIKey, "bench-secret")

	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), req)
	}
}
