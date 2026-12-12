package apikeyauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func staticKeys() []Key {
	return []Key{
		{ID: "svc-a", Secret: "secret-a", Scopes: []string{"read"}},
		{ID: "svc-b", Secret: "secret-b", Scopes: []string{"read", "write"}},
	}
}

func serve(t *testing.T, h http.Handler, target string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestAPIKeyAuth_Static(t *testing.T) {
	var called atomic.Int32
	var identity Identity
	h := New(Config{Keys: staticKeys()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		identity, _ = GetIdentity(r)
		w.WriteHeader(http.StatusNoContent)
	}))

	w := serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "secret-a"})
	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)
	zhtest.AssertEqual(t, "svc-a", identity.KeyID)
	zhtest.AssertEqual(t, []string{"read"}, identity.Scopes)

	w = serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "wrong"})
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)

	w = serve(t, h, "/", nil)
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)

	zhtest.AssertEqual(t, int32(1), called.Load())
}

func TestAPIKeyAuth_HeaderName(t *testing.T) {
	h := New(Config{
		Keys:       staticKeys(),
		HeaderName: "X-Custom-Key",
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	w := serve(t, h, "/", map[string]string{"X-Custom-Key": "secret-a"})
	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)

	w = serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "secret-a"})
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)
}

func TestAPIKeyAuth_Query(t *testing.T) {
	h := New(Config{
		Keys:       staticKeys(),
		QueryParam: "api_key",
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, _ := GetIdentity(r)
		_, _ = w.Write([]byte(identity.KeyID))
	}))

	w := serve(t, h, "/?api_key=secret-a", nil)
	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	zhtest.AssertEqual(t, "svc-a", w.Body.String())

	// The header wins when both are present.
	w = serve(t, h, "/?api_key=secret-a", map[string]string{httpx.HeaderXAPIKey: "secret-b"})
	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	zhtest.AssertEqual(t, "svc-b", w.Body.String())

	// Query extraction is off by default.
	h = New(Config{Keys: staticKeys()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	w = serve(t, h, "/?api_key=secret-a", nil)
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)
}

func TestAPIKeyAuth_Rotation(t *testing.T) {
	keys := []Key{
		{ID: "svc-a", Secret: "new", Scopes: []string{"read", "write"}},
		// Scope order does not matter for a rotation alias.
		{ID: "svc-a", Secret: "old", Scopes: []string{"write", "read"}},
	}
	h := New(Config{Keys: keys})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, _ := GetIdentity(r)
		_, _ = w.Write([]byte(identity.KeyID))
	}))

	for _, secret := range []string{"new", "old"} {
		w := serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: secret})
		zhtest.AssertEqual(t, http.StatusOK, w.Code)
		zhtest.AssertEqual(t, "svc-a", w.Body.String())
	}

	// Removing the old secret completes the rotation.
	h = New(Config{Keys: keys[:1]})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	w := serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "old"})
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)
}

func TestAPIKeyAuth_Lookup(t *testing.T) {
	h := New(Config{
		Lookup: func(_ context.Context, presented string) (Identity, bool, error) {
			switch presented {
			case "good":
				return Identity{KeyID: "dynamic", Scopes: []string{"read"}}, true, nil
			case "boom":
				return Identity{}, false, errors.New("backend down")
			default:
				return Identity{}, false, nil
			}
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, _ := GetIdentity(r)
		_, _ = w.Write([]byte(identity.KeyID))
	}))

	w := serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "good"})
	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	zhtest.AssertEqual(t, "dynamic", w.Body.String())

	w = serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "bad"})
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)

	w = serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "boom"})
	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)
}

func TestAPIKeyAuth_ErrorHandler(t *testing.T) {
	var gotErr error
	h := New(Config{
		Keys: staticKeys(),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request) {
			gotErr = GetError(r)
			w.WriteHeader(http.StatusTeapot)
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	w := serve(t, h, "/", nil)
	zhtest.AssertEqual(t, http.StatusTeapot, w.Code)
	zhtest.AssertTrue(t, errors.Is(gotErr, ErrMissingKey))

	w = serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "wrong"})
	zhtest.AssertEqual(t, http.StatusTeapot, w.Code)
	zhtest.AssertTrue(t, errors.Is(gotErr, ErrInvalidKey))

	h = New(Config{
		Lookup: func(context.Context, string) (Identity, bool, error) {
			return Identity{}, false, errors.New("backend down")
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request) {
			gotErr = GetError(r)
			w.WriteHeader(http.StatusTeapot)
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "anything"})
	zhtest.AssertTrue(t, errors.Is(gotErr, ErrLookup))
	zhtest.AssertContains(t, gotErr.Error(), "backend down")
}

func TestAPIKeyAuth_Extractor(t *testing.T) {
	h := New(Config{
		Keys: staticKeys(),
		Extractor: func(r *http.Request) string {
			return strings.TrimPrefix(r.Header.Get(httpx.HeaderAuthorization), "ApiKey ")
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	w := serve(t, h, "/", map[string]string{httpx.HeaderAuthorization: "ApiKey secret-a"})
	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)

	w = serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "secret-a"})
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)
}

func TestAPIKeyAuth_Paths(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	h := New(Config{
		Keys:          staticKeys(),
		ExcludedPaths: []string{"/public"},
	})(handler)
	zhtest.AssertEqual(t, http.StatusNoContent, serve(t, h, "/public", nil).Code)
	zhtest.AssertEqual(t, http.StatusUnauthorized, serve(t, h, "/private", nil).Code)

	h = New(Config{
		Keys:          staticKeys(),
		IncludedPaths: []string{"/private"},
	})(handler)
	zhtest.AssertEqual(t, http.StatusUnauthorized, serve(t, h, "/private", nil).Code)
	zhtest.AssertEqual(t, http.StatusNoContent, serve(t, h, "/public", nil).Code)
}

func TestAPIKeyAuth_OnSuccess(t *testing.T) {
	var (
		called         atomic.Bool
		got            Identity
		ctxIdentity    Identity
		ctxHadIdentity bool
	)
	h := New(Config{
		Keys: staticKeys(),
		OnSuccess: func(r *http.Request, identity Identity) {
			called.Store(true)
			got = identity
			ctxIdentity, ctxHadIdentity = GetIdentity(r)
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "secret-a"})
	zhtest.AssertTrue(t, called.Load())
	zhtest.AssertEqual(t, "svc-a", got.KeyID)
	zhtest.AssertTrue(t, ctxHadIdentity)
	zhtest.AssertEqual(t, "svc-a", ctxIdentity.KeyID)

	called.Store(false)
	serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "wrong"})
	zhtest.AssertFalse(t, called.Load())
}

func TestAPIKeyAuth_IdentityScopesAreIsolated(t *testing.T) {
	var (
		seen  [][]string
		calls int
	)
	h := New(Config{Keys: staticKeys()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, _ := GetIdentity(r)
		seen = append(seen, append([]string(nil), identity.Scopes...))
		identity.Scopes[0] = "mutated"
		calls++
		w.WriteHeader(http.StatusNoContent)
	}))

	serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "secret-a"})
	serve(t, h, "/", map[string]string{httpx.HeaderXAPIKey: "secret-a"})

	zhtest.AssertEqual(t, 2, calls)
	zhtest.AssertEqual(t, []string{"read"}, seen[0])
	zhtest.AssertEqual(t, []string{"read"}, seen[1])
}

func TestAPIKeyAuth_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	ctx := metrics.WithRegistry(context.Background(), reg)
	h := New(Config{Keys: staticKeys()})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	request := func(key string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
		if key != "" {
			req.Header.Set(httpx.HeaderXAPIKey, key)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
	}

	request("")
	request("wrong")
	request("secret-a")

	zhtest.AssertEqual(t, float64(1), authCounter(reg, "missing"))
	zhtest.AssertEqual(t, float64(1), authCounter(reg, "invalid"))
	zhtest.AssertEqual(t, float64(1), authCounter(reg, "valid"))
}

func TestAPIKeyAuth_MetricsLookupError(t *testing.T) {
	reg := metrics.NewRegistry()
	ctx := metrics.WithRegistry(context.Background(), reg)
	h := New(Config{
		Lookup: func(context.Context, string) (Identity, bool, error) {
			return Identity{}, false, errors.New("backend down")
		},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	req.Header.Set(httpx.HeaderXAPIKey, "anything")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	zhtest.AssertEqual(t, http.StatusInternalServerError, w.Code)
	zhtest.AssertEqual(t, float64(1), authCounter(reg, "error"))
}

func TestAPIKeyAuth_GetIdentityWithoutMiddleware(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	_, ok := GetIdentity(req)
	zhtest.AssertFalse(t, ok)
	zhtest.AssertNil(t, GetError(req))
}

func TestAPIKeyAuth_InvalidConfig(t *testing.T) {
	zhtest.AssertPanicContains(t, func() { New(Config{}) }, "exactly one")
	zhtest.AssertPanicContains(t, func() {
		New(Config{
			Keys:   staticKeys(),
			Lookup: func(context.Context, string) (Identity, bool, error) { return Identity{}, false, nil },
		})
	}, "exactly one")
	zhtest.AssertPanicContains(t, func() {
		New(Config{Keys: []Key{{Secret: "secret"}}})
	}, "ID")
	zhtest.AssertPanicContains(t, func() {
		New(Config{Keys: []Key{{ID: "id"}}})
	}, "secret")
	zhtest.AssertPanicContains(t, func() {
		New(Config{Keys: []Key{
			{ID: "id", Secret: "one", Scopes: []string{"read"}},
			{ID: "id", Secret: "two", Scopes: []string{"write"}},
		}})
	}, "different scopes")
	zhtest.AssertPanicContains(t, func() {
		New(Config{Keys: []Key{
			{ID: "one", Secret: "same"},
			{ID: "two", Secret: "same"},
		}})
	}, "same secret")
}

func authCounter(reg metrics.Registry, result string) float64 {
	for _, family := range reg.Gather() {
		if family.Name != "api_key_auth_requests_total" {
			continue
		}
		for _, metric := range family.Metrics {
			if metric.Labels["result"] == result {
				return metric.Counter
			}
		}
	}
	return 0
}
