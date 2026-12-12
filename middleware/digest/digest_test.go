package digest

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"net/http"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func sha256Value(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "sha-256=:" + base64.StdEncoding.EncodeToString(sum[:]) + ":"
}

func sha512Value(body string) string {
	sum := sha512.Sum512([]byte(body))
	return "sha-512=:" + base64.StdEncoding.EncodeToString(sum[:]) + ":"
}

func TestDigest_Default(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("hello")
	zhtest.AssertWith(t, w).Header(httpx.HeaderContentDigest, sha256Value("hello"))
	zhtest.AssertWith(t, w).Header(httpx.HeaderReprDigest, sha256Value("hello"))
}

func TestDigest_MultipleAlgorithms(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Algorithms: []Algorithm{SHA256, SHA512},
	}), handler, req)

	expected := sha256Value("hello") + ", " + sha512Value("hello")
	zhtest.AssertWith(t, w).Header(httpx.HeaderContentDigest, expected)
	zhtest.AssertWith(t, w).Header(httpx.HeaderReprDigest, expected)
}

func TestDigest_ContentOnly(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Fields: []Field{ContentDigest},
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderExists(httpx.HeaderContentDigest)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderReprDigest)
}

func TestDigest_ReprOnly(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		Fields: []Field{ReprDigest},
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderExists(httpx.HeaderReprDigest)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
}

func TestDigest_ContentEncoding(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)
		_, _ = w.Write([]byte("encoded"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Header(httpx.HeaderContentDigest, sha256Value("encoded"))
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderReprDigest)
}

func TestDigest_SkipStatusCodes(t *testing.T) {
	for _, status := range []int{http.StatusNoContent, http.StatusNotModified} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
			})
			req := zhtest.NewRequest(http.MethodGet, "/").Build()
			w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

			zhtest.AssertWith(t, w).Status(status)
			zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
			zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderReprDigest)
		})
	}
}

func TestDigest_SkipContentTypes(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextEventStream+"; charset=utf-8")
		_, _ = w.Write([]byte("data: hello\n\n"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderReprDigest)
}

func TestDigest_SkipHead(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodHead, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
}

func TestDigest_PreservesExistingHeaders(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentDigest, "custom")
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Header(httpx.HeaderContentDigest, "custom")
	zhtest.AssertWith(t, w).Header(httpx.HeaderReprDigest, sha256Value("hello"))
}

func TestDigest_PreservesExistingReprHeader(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderReprDigest, "custom")
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Header(httpx.HeaderReprDigest, "custom")
	zhtest.AssertWith(t, w).Header(httpx.HeaderContentDigest, sha256Value("hello"))
}

func TestDigest_Unwrap(t *testing.T) {
	var unwrapped http.ResponseWriter

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		zhtest.AssertTrue(t, ok)
		unwrapped = u.Unwrap()
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertNotNil(t, unwrapped)
}

func TestNewNegativeMaxBufferSizePanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{MaxBufferSize: new(int64(-1))})
	})
}

func TestDigest_BufferOverflow(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("this body is larger than the buffer"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		MaxBufferSize: new(int64(4)),
	}), handler, req)

	zhtest.AssertWith(t, w).Status(http.StatusOK).Body("this body is larger than the buffer")
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderReprDigest)
}

func TestDigest_Flush(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("part"))
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte("ial"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Body("partial")
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
}

func TestDigest_EmptyBody(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	w := zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertWith(t, w).Header(httpx.HeaderContentDigest, sha256Value(""))
}

func TestDigest_ExcludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/health").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedPaths: []string{"/health"},
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
}

func TestDigest_IncludedPaths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})

	req := zhtest.NewRequest(http.MethodGet, "/api/users").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertWith(t, w).HeaderExists(httpx.HeaderContentDigest)

	req = zhtest.NewRequest(http.MethodGet, "/other").Build()
	w = zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
}

func TestDigest_ExcludedFunc(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader("X-Skip", "1").Build()
	w := zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip") == "1" },
	}), handler, req)

	zhtest.AssertWith(t, w).HeaderNotExists(httpx.HeaderContentDigest)
}

func TestDigest_PathConfigConflict(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			ExcludedPaths: []string{"/a"},
			IncludedPaths: []string{"/b"},
		})
	})
}

func TestNormalizeAlgorithms(t *testing.T) {
	zhtest.AssertEqual(t, []Algorithm{SHA256}, normalizeAlgorithms(nil))
	zhtest.AssertEqual(t, []Algorithm{SHA256}, normalizeAlgorithms([]Algorithm{"unknown"}))
	zhtest.AssertEqual(t,
		[]Algorithm{SHA256, SHA512},
		normalizeAlgorithms([]Algorithm{SHA256, "unknown", SHA512, SHA256}),
	)
}

func TestNormalizeFields(t *testing.T) {
	zhtest.AssertEqual(t, []Field{ContentDigest, ReprDigest}, normalizeFields(nil))
	zhtest.AssertEqual(t, []Field{ContentDigest, ReprDigest}, normalizeFields([]Field{"unknown"}))
	zhtest.AssertEqual(t,
		[]Field{ReprDigest, ContentDigest},
		normalizeFields([]Field{ReprDigest, "unknown", ContentDigest, ReprDigest}),
	)
}

func TestFormatDigests(t *testing.T) {
	digests := [][]byte{{1, 2, 3}, {4, 5, 6}}
	expected := "sha-256=:AQID:, sha-512=:BAUG:"
	zhtest.AssertEqual(t, expected, formatDigests(digests, []Algorithm{SHA256, SHA512}))
}

func TestMediaType(t *testing.T) {
	zhtest.AssertEqual(t, "text/event-stream", mediaType("text/event-stream; charset=utf-8"))
	zhtest.AssertEqual(t, "application/json", mediaType("application/json"))
	zhtest.AssertEqual(t, "", mediaType(""))
}
