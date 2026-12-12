package tracer

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestTracerConfigWrapper_GetSpanName(t *testing.T) {
	tests := []struct {
		name      string
		formatter func(r *http.Request) string
		method    string
		path      string
		want      string
	}{
		{
			name:      "default formatter",
			formatter: nil,
			method:    "GET",
			path:      "/api/users",
			want:      "GET /api/users",
		},
		{
			name: "custom formatter",
			formatter: func(r *http.Request) string {
				return "custom:" + r.Method
			},
			method: "POST",
			path:   "/api/items",
			want:   "custom:POST",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{SpanNameFormatter: tt.formatter}
			wrapper := cfg.Wrap()
			req := httptest.NewRequest(tt.method, tt.path, nil)
			got := wrapper.GetSpanName(req)
			zhtest.AssertEqual(t, tt.want, got)
		})
	}
}

func TestDefaultSpanNameFormatter(t *testing.T) {
	req := httptest.NewRequest("GET", "/test/path", nil)
	got := DefaultSpanNameFormatter(req)
	want := "GET /test/path"
	zhtest.AssertEqual(t, want, got)
}

func TestDefaultTracerConfig(t *testing.T) {
	zhtest.AssertNotNil(t, DefaultConfig().ExcludedPaths)
	zhtest.AssertEqual(t, 0, len(DefaultConfig().ExcludedPaths))
	zhtest.AssertNotNil(t, DefaultConfig().IncludedPaths)
	zhtest.AssertEqual(t, 0, len(DefaultConfig().IncludedPaths))
	zhtest.AssertNil(t, DefaultConfig().SpanNameFormatter)
}
