package contenttype

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestContentTypeValidation(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		expectNext  bool
		expectCode  int
	}{
		{"allowed application/json", "application/json", `{"test": "data"}`, true, http.StatusOK},
		{"allowed application/x-www-form-urlencoded", "application/x-www-form-urlencoded", "key=value", true, http.StatusOK},
		{"allowed multipart/form-data", "multipart/form-data", "form data", true, http.StatusOK},
		{"allowed with charset parameter", "application/json; charset=utf-8", `{"test": "data"}`, true, http.StatusOK},
		{"allowed with boundary parameter", "multipart/form-data; boundary=----WebKitFormBoundary", "form data", true, http.StatusOK},
		{"allowed case insensitive", "APPLICATION/JSON", `{"test": "data"}`, true, http.StatusOK},
		{"allowed with spaces", " application/json ", `{"test": "data"}`, true, http.StatusOK},
		{"disallowed text/plain", "text/plain", "plain text", false, http.StatusUnsupportedMediaType},
		{"disallowed application/xml", "application/xml", "data", false, http.StatusUnsupportedMediaType},
		{"no content-type header", "", "some data", false, http.StatusUnsupportedMediaType},
		{"empty body skipped", "text/plain", "", true, http.StatusOK},
		{"json with complex parameters", "application/json; charset=utf-8; boundary=something", "data", true, http.StatusOK},
		{"form with boundary and charset", "multipart/form-data; boundary=----WebKit; charset=utf-8", "data", true, http.StatusOK},
		{"invalid type with valid parameters", "text/plain; charset=utf-8", "data", false, http.StatusUnsupportedMediaType},
	}

	middleware := New()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var req *http.Request
			if tt.body != "" {
				req = httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(tt.body))
			} else {
				req = httptest.NewRequest(http.MethodPost, "/test", nil)
			}
			if tt.contentType != "" {
				req.Header.Set(httpx.HeaderContentType, tt.contentType)
			}

			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
			zhtest.AssertWith(t, rr).Status(tt.expectCode)
		})
	}
}

func TestContentTypeCustomConfig(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		expectNext  bool
		expectCode  int
	}{
		{"custom allowed text/plain", "text/plain", true, http.StatusOK},
		{"custom allowed application/xml", "application/xml", true, http.StatusOK},
		{"custom disallowed application/json", "application/json", false, http.StatusUnsupportedMediaType},
	}

	middleware := New(Config{ContentTypes: []string{"text/plain", "application/xml"}})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("test data"))
			req.Header.Set(httpx.HeaderContentType, tt.contentType)
			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
			zhtest.AssertWith(t, rr).Status(tt.expectCode)
		})
	}
}

func TestContentTypeWildcardPatterns(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		allowed     []string
		expectNext  bool
	}{
		{"type wildcard accepts json", "application/json", []string{"application/*"}, true},
		{"type wildcard accepts xml", "application/xml", []string{"application/*"}, true},
		{"type wildcard rejects text", "text/plain", []string{"application/*"}, false},
		{"suffix wildcard accepts vendor json", "application/vnd.api+json", []string{"application/*+json"}, true},
		{"suffix wildcard rejects plain json", "application/json", []string{"application/*+json"}, false},
		{"suffix wildcard rejects xml", "application/xml", []string{"application/*+json"}, false},
		{"full wildcard accepts anything", "text/plain", []string{"*/*"}, true},
		{"subtype wildcard only", "text/plain", []string{"text/*"}, true},
		{"subtype wildcard rejects application", "application/json", []string{"text/*"}, false},
		{"wildcard content type rejected", "*/*", []string{"*/*"}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New(Config{ContentTypes: tt.allowed})
			req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("data"))
			req.Header.Set(httpx.HeaderContentType, tt.contentType)
			rr := httptest.NewRecorder()
			nextCalled := false
			middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
		})
	}
}

func TestContentTypeExcludedPaths(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		expectNext bool
		expectCode int
	}{
		{"excluded exact path /health", "/health", true, http.StatusOK},
		{"excluded exact path /api/upload", "/api/upload", true, http.StatusOK},
		{"excluded prefix /webhooks/", "/webhooks/", true, http.StatusOK},
		{"excluded prefix /webhooks/github", "/webhooks/github", true, http.StatusOK},
		{"not excluded /api/users", "/api/users", false, http.StatusUnsupportedMediaType},
	}

	middleware := New(Config{
		ContentTypes:  []string{"application/json"},
		ExcludedPaths: []string{"/health", "/webhooks/", "/api/upload"},
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader("test data"))
			req.Header.Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
			zhtest.AssertWith(t, rr).Status(tt.expectCode)
		})
	}
}

func TestContentTypeHTTPMethods(t *testing.T) {
	middleware := New()
	methods := []string{http.MethodPost, http.MethodPut, http.MethodPatch}
	for _, method := range methods {
		t.Run(method, func(t *testing.T) {
			req := httptest.NewRequest(method, "/test", strings.NewReader(`{"test": "data"}`))
			req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertTrue(t, nextCalled)
			zhtest.AssertWith(t, rr).Status(http.StatusOK)
		})
	}
}

func TestContentTypeGETRequests(t *testing.T) {
	middleware := New()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderContentType, httpx.MIMETextPlain)
	rr := httptest.NewRecorder()
	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})
	middleware(next).ServeHTTP(rr, req)

	zhtest.AssertTrue(t, nextCalled)
	zhtest.AssertWith(t, rr).Status(http.StatusOK)
}

func TestContentTypeConfigFallbacks(t *testing.T) {
	t.Run("empty config", func(t *testing.T) {
		middleware := New(Config{ContentTypes: []string{}})
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("test"))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		rr := httptest.NewRecorder()
		nextCalled := false
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nextCalled = true
		})
		middleware(next).ServeHTTP(rr, req)

		zhtest.AssertFalse(t, nextCalled)
		zhtest.AssertWith(t, rr).Status(http.StatusUnsupportedMediaType)
	})

	t.Run("nil config", func(t *testing.T) {
		middleware := New(Config{ContentTypes: nil})
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(`{"test": "data"}`))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		rr := httptest.NewRecorder()
		nextCalled := false
		next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nextCalled = true
			w.WriteHeader(http.StatusOK)
		})
		middleware(next).ServeHTTP(rr, req)

		zhtest.AssertTrue(t, nextCalled)
		zhtest.AssertWith(t, rr).Status(http.StatusOK)
	})

	t.Run("nil excluded paths fallback", func(t *testing.T) {
		middleware := New(Config{
			ContentTypes:  []string{httpx.MIMEApplicationJSON},
			ExcludedPaths: nil,
		})
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("test"))
		req.Header.Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		rr := httptest.NewRecorder()
		called := false
		middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		})).ServeHTTP(rr, req)

		zhtest.AssertFalse(t, called)
		zhtest.AssertEqual(t, http.StatusUnsupportedMediaType, rr.Code)
	})
}

func TestContentTypeIncludedPaths(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		expectNext bool
		expectCode int
	}{
		{"allowed exact /api", "/api", false, http.StatusUnsupportedMediaType},
		{"allowed prefix /api/", "/api/users", false, http.StatusUnsupportedMediaType},
		{"allowed exact /upload", "/upload", false, http.StatusUnsupportedMediaType},
		{"not allowed /other", "/other", true, http.StatusOK},
		{"not allowed /health", "/health", true, http.StatusOK},
	}

	middleware := New(Config{
		ContentTypes:  []string{httpx.MIMEApplicationJSON},
		IncludedPaths: []string{"/api/", "/api", "/upload"},
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.path, strings.NewReader("test data"))
			req.Header.Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
			zhtest.AssertWith(t, rr).Status(tt.expectCode)
		})
	}
}

func TestContentType_RejectionListsAllTypes(t *testing.T) {
	middleware := New()
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("data"))
	req.Header.Set(httpx.HeaderContentType, "application/octet-stream")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnsupportedMediaType, rr.Code)
	zhtest.AssertWith(t, rr).HeaderNotExists(httpx.HeaderAcceptPost)

	var body map[string]any
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	zhtest.AssertEqual(t, []any{
		"application/json",
		"application/x-www-form-urlencoded",
		"multipart/form-data",
	}, body["supportedTypes"])
}

func TestContentTypeBothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			ContentTypes:  []string{httpx.MIMEApplicationJSON},
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}
