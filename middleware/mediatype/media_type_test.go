package mediatype

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/negotiate"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestMediaTypeAcceptValidation(t *testing.T) {
	tests := []struct {
		name       string
		accept     string
		expectNext bool
		expectCode int
	}{
		{"allowed exact type", "application/vnd.api+json", true, http.StatusOK},
		{"allowed wildcard suffix", "application/custom+json", true, http.StatusOK},
		{"disallowed type", "text/plain", false, http.StatusNotAcceptable},
		{"disallowed xml", "application/xml", false, http.StatusNotAcceptable},
		{"*/* allowed", "*/*", true, http.StatusOK},
		{"no accept header", "", true, http.StatusOK},
		{"multiple with valid", "text/plain, application/vnd.api+json", true, http.StatusOK},
		{"multiple invalid", "text/plain, application/xml", false, http.StatusNotAcceptable},
		{"with q-value", "application/vnd.api+json;q=0.9", true, http.StatusOK},
		{"case insensitive", "APPLICATION/VND.API+JSON", true, http.StatusOK},
		{"whitespace trimmed", " application/vnd.api+json ", true, http.StatusOK},
		{"malformed accept header rejected", ";;;", false, http.StatusNotAcceptable},
		{"q=0 refused", "application/vnd.api+json;q=0", false, http.StatusNotAcceptable},
		{"q=0 wildcard refused", "*/*;q=0", false, http.StatusNotAcceptable},
		{"accept with charset", "application/vnd.api+json; charset=utf-8", true, http.StatusOK},
		{"empty accept list", ",,,", true, http.StatusOK},
	}

	middleware := New(Config{AllowedTypes: []string{"application/vnd.api+json", "application/*+json"}})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.accept != "" {
				req.Header.Set(httpx.HeaderAccept, tt.accept)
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

func TestMediaTypeQualityOrdering(t *testing.T) {
	middleware := New(Config{
		AllowedTypes:       []string{"application/json", "application/xml"},
		DefaultType:        "application/json",
		ResponseTypeHeader: "X-Media-Type",
	})

	tests := []struct {
		name         string
		accept       string
		expectHeader string
	}{
		{"highest quality wins", "application/xml;q=0.5, application/json;q=0.9", "application/json"},
		{"client order breaks ties", "application/xml, application/json", "application/xml"},
		{"q=0 exact type is skipped", "application/json;q=0, application/xml;q=0.5", "application/xml"},
		{"wildcard only uses default", "*/*", "application/json"},
		{"wildcard picks highest quality server type", "application/xml;q=0.5, */*;q=0.9", "application/json"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAccept, tt.accept)

			rr := httptest.NewRecorder()
			middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Status(http.StatusOK)
			zhtest.AssertWith(t, rr).Header("X-Media-Type", tt.expectHeader)
		})
	}
}

func TestMediaTypeWildcardNegotiatedTypeIsConcrete(t *testing.T) {
	middleware := New(Config{
		AllowedTypes:       []string{"application/json", "application/xml"},
		ResponseTypeHeader: "X-Media-Type",
	})

	for _, accept := range []string{"application/*", "text/*, */*"} {
		t.Run(accept, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAccept, accept)

			rr := httptest.NewRecorder()
			middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Status(http.StatusOK)
			zhtest.AssertWith(t, rr).Header("X-Media-Type", "application/json")
		})
	}
}

func TestMediaTypeWildcardPatternFallsBackToDefault(t *testing.T) {
	tests := []struct {
		name         string
		defaultType  string
		accept       string
		expectHeader string
	}{
		{"default names the representation", "application/vnd.api+json", "application/*", "application/vnd.api+json"},
		{"default not accepted by client", "application/vnd.api+json", "text/*", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New(Config{
				AllowedTypes:       []string{"application/*+json"},
				DefaultType:        tt.defaultType,
				ResponseTypeHeader: "X-Media-Type",
			})
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAccept, tt.accept)

			rr := httptest.NewRecorder()
			middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})).ServeHTTP(rr, req)

			if tt.expectHeader == "" {
				zhtest.AssertWith(t, rr).HeaderNotExists("X-Media-Type")
				return
			}
			zhtest.AssertWith(t, rr).Header("X-Media-Type", tt.expectHeader)
		})
	}
}

func TestMediaTypeEmptyAllowedTypesKeepsFeatures(t *testing.T) {
	newMiddleware := func(validate bool) func(http.Handler) http.Handler {
		return New(Config{
			AllowedTypes:        []string{},
			DefaultType:         "application/json",
			ValidateContentType: validate,
			ResponseTypeHeader:  "X-Media-Type",
		})
	}

	t.Run("response header still set", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/test", nil)
		rr := httptest.NewRecorder()
		newMiddleware(false)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			zhtest.AssertEqual(t, "application/json", r.Header.Get(httpx.HeaderAccept))
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)

		zhtest.AssertWith(t, rr).Status(http.StatusOK)
		zhtest.AssertWith(t, rr).Header("X-Media-Type", "application/json")
	})

	t.Run("any valid content type accepted", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("data"))
		req.Header.Set(httpx.HeaderContentType, "application/xml")
		rr := httptest.NewRecorder()
		newMiddleware(true)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})).ServeHTTP(rr, req)

		zhtest.AssertWith(t, rr).Status(http.StatusOK)
	})

	t.Run("missing content type rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader("data"))
		rr := httptest.NewRecorder()
		nextCalled := false
		newMiddleware(true)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nextCalled = true
		})).ServeHTTP(rr, req)

		zhtest.AssertFalse(t, nextCalled)
		zhtest.AssertWith(t, rr).Status(http.StatusUnsupportedMediaType)
	})
}

func TestMediaTypeContentTypeValidation(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		expectNext  bool
		expectCode  int
	}{
		{"allowed vendor type", "application/vnd.api+json", `{"test": "data"}`, true, http.StatusOK},
		{"allowed with suffix", "application/custom+json", `{"test": "data"}`, true, http.StatusOK},
		{"disallowed plain json", "application/json", `{"test": "data"}`, false, http.StatusUnsupportedMediaType},
		{"disallowed text", "text/plain", "plain text", false, http.StatusUnsupportedMediaType},
		{"empty body skipped", "text/plain", "", true, http.StatusOK},
		{"missing content type rejected", "", `{"test": "data"}`, false, http.StatusUnsupportedMediaType},
		{"malformed content type rejected", ";;;", `{"test": "data"}`, false, http.StatusUnsupportedMediaType},
		{"wildcard content type rejected", "*/*", `{"test": "data"}`, false, http.StatusUnsupportedMediaType},
		{"case insensitive", "APPLICATION/VND.API+JSON", `{"test": "data"}`, true, http.StatusOK},
		{"charset parameter", "application/vnd.api+json; charset=utf-8", `{"test": "data"}`, true, http.StatusOK},
		{"boundary parameter", "multipart/form-data; boundary=----WebKit", "form data", false, http.StatusUnsupportedMediaType},
		{"whitespace in content-type", " application/vnd.api+json ", `{"test": "data"}`, true, http.StatusOK},
	}

	middleware := New(Config{
		AllowedTypes:        []string{"application/vnd.api+json", "application/*+json"},
		ValidateContentType: true,
	})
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

func TestMediaTypeWildcardPatterns(t *testing.T) {
	tests := []struct {
		name       string
		accept     string
		expectNext bool
	}{
		{"exact match", "application/vnd.api+json", true},
		{"company wildcard", "application/vnd.company.resource+json", true},
		{"other company", "application/vnd.other+json", true},
		{"no match wrong suffix", "application/vnd.api+xml", false},
		{"no match wrong type", "text/plain", false},
	}

	middleware := New(Config{AllowedTypes: []string{"application/vnd.*+json"}})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAccept, tt.accept)

			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
		})
	}
}

func TestMediaTypeDefaultType(t *testing.T) {
	tests := []struct {
		name         string
		accept       string
		expectAccept string
	}{
		{"*/* gets default", "*/*", "application/vnd.api+json"},
		{"*/* with q gets default", "*/*;q=0.5", "application/vnd.api+json"},
		{"no accept gets default", "", "application/vnd.api+json"},
		{"specific accept preserved", "application/vnd.api.v2+json", "application/vnd.api.v2+json"},
		{"client preference preserved", "application/vnd.api.v2+json, */*;q=0.1", "application/vnd.api.v2+json, */*;q=0.1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New(Config{
				AllowedTypes: []string{"application/vnd.api+json", "application/vnd.api.v2+json"},
				DefaultType:  "application/vnd.api+json",
			})

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.accept != "" {
				req.Header.Set(httpx.HeaderAccept, tt.accept)
			}

			rr := httptest.NewRecorder()
			var receivedAccept string
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				receivedAccept = r.Header.Get(httpx.HeaderAccept)
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Status(http.StatusOK)
			zhtest.AssertEqual(t, tt.expectAccept, receivedAccept)
		})
	}
}

func TestMediaTypeNoValidation(t *testing.T) {
	middleware := New()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAccept, "text/plain")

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

func TestMediaTypeExcludedPaths(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		expectNext bool
	}{
		{"excluded /health", "/health", true},
		{"excluded prefix /public/", "/public/css", true},
		{"not excluded /api", "/api", false},
	}

	middleware := New(Config{
		AllowedTypes:  []string{"application/json"},
		ExcludedPaths: []string{"/health", "/public/"},
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set(httpx.HeaderAccept, "text/plain")

			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
		})
	}
}

func TestMediaTypeBothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			AllowedTypes:  []string{"application/json"},
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}

func TestMediaTypeInvalidDefaultTypePanics(t *testing.T) {
	for _, defaultType := range []string{"not a media type", "*/*", "application/*"} {
		t.Run(defaultType, func(t *testing.T) {
			zhtest.AssertPanic(t, func() {
				_ = New(Config{DefaultType: defaultType})
			})
		})
	}

	t.Run("default not allowed", func(t *testing.T) {
		zhtest.AssertPanic(t, func() {
			_ = New(Config{
				AllowedTypes: []string{"application/*+json"},
				DefaultType:  "application/xml",
			})
		})
	})
}

func TestSelectRepresentation(t *testing.T) {
	tests := []struct {
		name       string
		accept     string
		allowed    []string
		selected   string
		acceptable bool
	}{
		{"exact client type", "application/json", []string{"application/json", "application/xml"}, "application/json", true},
		{"client order breaks ties", "application/xml, application/json", []string{"application/json", "application/xml"}, "application/xml", true},
		{"quality wins over client order", "application/xml;q=0.5, application/json;q=0.9", []string{"application/xml", "application/json"}, "application/json", true},
		{"q=0 refuses the only type", "application/json;q=0", []string{"application/json"}, "", false},
		{"q=0 on wildcard refuses everything", "*/*;q=0", []string{"application/json"}, "", false},
		{"q=0 exact overrides wildcard", "application/json;q=0, */*", []string{"application/json"}, "", false},
		{"q=0 exact leaves other type", "application/json;q=0, */*", []string{"application/json", "application/xml"}, "application/xml", true},
		{"client wildcard selects concrete server type", "application/*", []string{"application/json", "application/xml"}, "application/json", true},
		{"full wildcard selects first server type", "*/*", []string{"application/json", "application/xml"}, "application/json", true},
		{"client suffix wildcard selects server type", "application/*+json", []string{"application/vnd.api+json"}, "application/vnd.api+json", true},
		{"server wildcard selects exact client type", "application/vnd.api+json", []string{"application/*+json"}, "application/vnd.api+json", true},
		{"server wildcard accepts client wildcard", "application/*", []string{"application/*+json"}, "", true},
		{"no intersection", "text/plain", []string{"application/json"}, "", false},
		{"malformed accept", ";;;", []string{"application/json"}, "", false},
		{"empty accept header refuses", "", []string{"application/json"}, "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := negotiate.ParseHeader(tt.accept)
			allowed := normalizePatterns(tt.allowed)
			selected, acceptable := selectRepresentation(entries, allowed)
			zhtest.AssertEqual(t, tt.acceptable, acceptable)
			zhtest.AssertEqual(t, tt.selected, selected)
			zhtest.AssertFalse(t, strings.Contains(selected, "*"))
		})
	}
}

// TestBidirectionalWildcard tests that client-side wildcards match server allowed types
func TestBidirectionalWildcard(t *testing.T) {
	tests := []struct {
		name       string
		accept     string
		expectNext bool
	}{
		{"client wildcard type/* matches json", "application/*", true},
		{"client wildcard type/* matches vendor", "application/vnd.api+json", true},
		{"client wildcard */* matches everything", "*/*", true},
		{"client suffix wildcard matches vendor json", "application/*+json", true},
		{"client suffix wildcard does not match xml", "application/*+xml", false},
		{"client exact match for plain json", "application/json", true}, // exact match in allowed types
		{"invalid wildcard dropped", "*", false},
	}

	middleware := New(Config{AllowedTypes: []string{"application/json", "application/vnd.api+json"}})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAccept, tt.accept)

			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
		})
	}
}

// TestSuffixWildcardPatterns tests patterns with wildcards in the suffix
func TestSuffixWildcardPatterns(t *testing.T) {
	tests := []struct {
		name       string
		accept     string
		expectNext bool
	}{
		{"wildcard suffix matches json", "application/vnd.discogs+json", true},
		{"wildcard suffix matches xml", "application/vnd.discogs+xml", true},
		{"no suffix does not match", "application/vnd.discogs", false},
		{"different prefix does not match", "application/other+json", false},
	}

	middleware := New(Config{AllowedTypes: []string{"application/vnd.discogs+*"}})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAccept, tt.accept)

			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
		})
	}
}

// TestContentTypeValidationChunked tests that chunked request bodies are validated
func TestContentTypeValidationChunked(t *testing.T) {
	middleware := New(Config{
		AllowedTypes:        []string{"application/json"},
		ValidateContentType: true,
	})

	// Create a request and force ContentLength = -1 to simulate chunked encoding
	req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(`{"test": "data"}`))
	req.ContentLength = -1                                     // simulate chunked: unknown length
	req.Header.Set(httpx.HeaderContentType, "application/xml") // disallowed type

	rr := httptest.NewRecorder()
	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})
	middleware(next).ServeHTTP(rr, req)

	zhtest.AssertFalse(t, nextCalled)
	zhtest.AssertWith(t, rr).Status(http.StatusUnsupportedMediaType)
}

func TestMediaTypeResponseTypeHeader(t *testing.T) {
	tests := []struct {
		name               string
		responseTypeHeader string
		responseTypeFunc   func(string) string
		defaultType        string
		accept             string
		expectHeader       string
		expectValue        string
	}{
		{name: "header with func returning custom value", responseTypeHeader: "X-Media-Type", responseTypeFunc: func(t string) string { return "v1" }, defaultType: "", accept: "application/json", expectHeader: "X-Media-Type", expectValue: "v1"},
		{name: "header reflects negotiated type from accept", responseTypeHeader: "X-Media-Type", responseTypeFunc: nil, defaultType: "application/json", accept: "application/json", expectHeader: "X-Media-Type", expectValue: "application/json"},
		{name: "header with func transforms negotiated type", responseTypeHeader: "X-Media-Type", responseTypeFunc: func(t string) string { return "custom.v2" }, defaultType: "application/json", accept: "application/json", expectHeader: "X-Media-Type", expectValue: "custom.v2"},
		{name: "no header when responseTypeHeader empty", responseTypeHeader: "", responseTypeFunc: nil, defaultType: "application/json", accept: "application/json", expectHeader: "", expectValue: ""},
		{name: "no header when nothing to negotiate and default empty", responseTypeHeader: "X-Media-Type", responseTypeFunc: nil, defaultType: "", accept: "", expectHeader: "", expectValue: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New(Config{
				AllowedTypes:       []string{"application/json"},
				DefaultType:        tt.defaultType,
				ResponseTypeHeader: tt.responseTypeHeader,
				ResponseTypeFunc:   tt.responseTypeFunc,
			})

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.accept != "" {
				req.Header.Set(httpx.HeaderAccept, tt.accept)
			}

			rr := httptest.NewRecorder()
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Status(http.StatusOK)
			if tt.expectHeader != "" {
				zhtest.AssertWith(t, rr).Header(tt.expectHeader, tt.expectValue)
			} else {
				zhtest.AssertWith(t, rr).HeaderNotExists("X-Media-Type")
			}
		})
	}
}

func TestMediaTypeResponseTypeHeaderWithWildcardAccept(t *testing.T) {
	middleware := New(Config{
		AllowedTypes:       []string{"application/json", "application/xml"},
		DefaultType:        "application/json",
		ResponseTypeHeader: "X-Response-Type",
	})

	tests := []struct {
		name         string
		accept       string
		expectHeader string
	}{
		{"*/* accept gets default", "*/*", "application/json"},
		{"no accept header gets default", "", "application/json"},
		{"specific accept returns matched type", "application/xml", "application/xml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.accept != "" {
				req.Header.Set(httpx.HeaderAccept, tt.accept)
			}

			rr := httptest.NewRecorder()
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Status(http.StatusOK)
			zhtest.AssertWith(t, rr).Header("X-Response-Type", tt.expectHeader)
		})
	}
}

func TestMediaTypeResponseTypeHeaderWithValidationFailure(t *testing.T) {
	// ResponseTypeHeader is only set when validation passes (or no validation needed)
	middleware := New(Config{
		AllowedTypes:       []string{"application/json"},
		ResponseTypeHeader: "X-Media-Type",
		ResponseTypeFunc:   func(t string) string { return "api.v1" },
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAccept, "text/plain")

	rr := httptest.NewRecorder()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("next should not be called when validation fails")
	})
	middleware(next).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusNotAcceptable)
	// Header is not set when validation fails (negotiated type is unknown)
	zhtest.AssertWith(t, rr).HeaderNotExists("X-Media-Type")
}

func TestMediaType_RejectionDoesNotSetAcceptHeader(t *testing.T) {
	middleware := New(Config{
		AllowedTypes: []string{"application/vnd.api+json"},
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("next should not be called when validation fails")
	}))

	// The client accepts JSON, so the 406 problem details are rendered as
	// JSON, but JSON is not one of the server's allowed representations.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderAccept, "application/json")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusNotAcceptable, rr.Code)
	zhtest.AssertWith(t, rr).HeaderNotExists(httpx.HeaderAccept)

	var body map[string]any
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	zhtest.AssertEqual(t, []any{"application/vnd.api+json"}, body["supportedTypes"])
}

func TestMediaType_UnsupportedContentTypeDoesNotSetAcceptHeader(t *testing.T) {
	middleware := New(Config{
		AllowedTypes:        []string{"application/json"},
		ValidateContentType: true,
	})
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("next should not be called when validation fails")
	}))

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("data"))
	req.Header.Set(httpx.HeaderContentType, "text/plain")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, http.StatusUnsupportedMediaType, rr.Code)
	zhtest.AssertWith(t, rr).HeaderNotExists(httpx.HeaderAccept)

	var body map[string]any
	zhtest.AssertNoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	zhtest.AssertEqual(t, []any{"application/json"}, body["supportedTypes"])
}

// TestSymmetricSuffixMatching tests that suffix matching is symmetric
func TestSymmetricSuffixMatching(t *testing.T) {
	tests := []struct {
		name       string
		middleware func(http.Handler) http.Handler
		accept     string
		expectNext bool
	}{
		// Pattern has no suffix, request has suffix - should NOT match
		{
			"json pattern does not match json+foo",
			New(Config{AllowedTypes: []string{"application/json"}}),
			"application/json+foo", false,
		},
		// Pattern has suffix, request has no suffix - should NOT match
		{
			"json+suffix pattern does not match json",
			New(Config{AllowedTypes: []string{"application/json+foo"}}),
			"application/json", false,
		},
		// Both have same suffix - should match
		{
			"json+suffix pattern matches json+suffix",
			New(Config{AllowedTypes: []string{"application/json+foo"}}),
			"application/json+foo", true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAccept, tt.accept)

			rr := httptest.NewRecorder()
			nextCalled := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextCalled = true
				w.WriteHeader(http.StatusOK)
			})
			tt.middleware(next).ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectNext, nextCalled)
		})
	}
}

func TestVendorShortType(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"vendor type with version", "application/vnd.vinystore.v1+json", "vinystore.v1"},
		{"different vendor", "application/vnd.discogs.v2+json", "discogs.v2"},
		{"no suffix", "application/vnd.api.v1", "api.v1"},
		{"non-vendor type returns as-is", "application/json", "application/json"},
		{"text plain returns as-is", "text/plain", "text/plain"},
		{"vendor with hyphenated name", "application/vnd.my-app.v3+json", "my-app.v3"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := VendorShortType(tt.input)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestVendorShortTypeIntegration(t *testing.T) {
	// Test that VendorShortType works as a ResponseTypeFunc
	middleware := New(Config{
		AllowedTypes:       []string{"application/vnd.app.v1+json"},
		DefaultType:        "application/vnd.app.v1+json",
		ResponseTypeHeader: "X-API-Version",
		ResponseTypeFunc:   VendorShortType,
	})

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAccept, "*/*")

	rr := httptest.NewRecorder()
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	middleware(next).ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Status(http.StatusOK)
	zhtest.AssertWith(t, rr).Header("X-API-Version", "app.v1")
}

// TestResponseTypeFuncReflectsNegotiatedVersion verifies that when a client
// requests a specific version (e.g., v2), the response header reflects that
// version, not the default (v1).
func TestResponseTypeFuncReflectsNegotiatedVersion(t *testing.T) {
	middleware := New(Config{
		AllowedTypes:       []string{"application/vnd.app.v1+json", "application/vnd.app.v2+json"},
		DefaultType:        "application/vnd.app.v1+json",
		ResponseTypeHeader: "X-API-Version",
		ResponseTypeFunc:   VendorShortType,
	})

	tests := []struct {
		name         string
		accept       string
		expectHeader string
	}{
		{"client requests v1", "application/vnd.app.v1+json", "app.v1"},
		{"client requests v2", "application/vnd.app.v2+json", "app.v2"},
		{"*/* gets default (v1)", "*/*", "app.v1"},
		{"no accept gets default (v1)", "", "app.v1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.accept != "" {
				req.Header.Set(httpx.HeaderAccept, tt.accept)
			}

			rr := httptest.NewRecorder()
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			})
			middleware(next).ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Status(http.StatusOK)
			zhtest.AssertWith(t, rr).Header("X-API-Version", tt.expectHeader)
		})
	}
}
