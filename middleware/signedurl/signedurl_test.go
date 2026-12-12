package signedurl

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

var testSecret = []byte("0123456789abcdef0123456789abcdef")

func TestSignVerify(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)
	signed, err := signer.Sign("https://example.com/files/report.pdf?a=1&b=2", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, strings.Contains(signed, "exp="))
	zhtest.AssertTrue(t, strings.Contains(signed, "sig="))
	zhtest.AssertNoError(t, signer.Verify(signed, http.MethodGet, now))
}

func TestVerifyQueryOrderDoesNotMatter(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)
	signed, err := signer.Sign("https://example.com/files?a=1&b=2", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	u, err := url.Parse(signed)
	zhtest.AssertNoError(t, err)
	params := u.Query()
	u.RawQuery = "b=2&a=1&exp=" + params.Get("exp") + "&sig=" + params.Get("sig")
	zhtest.AssertNoError(t, signer.Verify(u.String(), http.MethodGet, now))
}

func TestVerifyExpired(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)
	signed, err := signer.Sign("https://example.com/files", http.MethodGet, now.Add(-time.Second))
	zhtest.AssertNoError(t, err)
	zhtest.AssertErrorIs(t, signer.Verify(signed, http.MethodGet, now), ErrExpired)
}

func TestVerifyMissing(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	err := signer.Verify("https://example.com/files", http.MethodGet, time.Now())
	zhtest.AssertErrorIs(t, err, ErrMissing)
}

func TestVerifyTampered(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)

	tests := []struct {
		name   string
		mutate func(*url.URL) string
		method string
	}{
		{
			name: "path",
			mutate: func(u *url.URL) string {
				u.Path = "/files/other.pdf"
				return u.String()
			},
			method: http.MethodGet,
		},
		{
			name: "query",
			mutate: func(u *url.URL) string {
				q := u.Query()
				q.Set("a", "2")
				u.RawQuery = q.Encode()
				return u.String()
			},
			method: http.MethodGet,
		},
		{
			name:   "method",
			mutate: func(u *url.URL) string { return u.String() },
			method: http.MethodDelete,
		},
		{
			name: "host",
			mutate: func(u *url.URL) string {
				u.Host = "other.example.com"
				return u.String()
			},
			method: http.MethodGet,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			signed, err := signer.Sign("https://example.com/files/report.pdf?a=1", http.MethodGet, now.Add(time.Hour))
			zhtest.AssertNoError(t, err)
			u, err := url.Parse(signed)
			zhtest.AssertNoError(t, err)
			err = signer.Verify(tt.mutate(u), tt.method, now)
			zhtest.AssertErrorIs(t, err, ErrInvalid)
		})
	}
}

func TestVerifyHostNotBound(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret, BindHost: new(false)})
	now := time.Unix(1700000000, 0)
	signed, err := signer.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	u, err := url.Parse(signed)
	zhtest.AssertNoError(t, err)
	u.Host = "other.example.com"
	zhtest.AssertNoError(t, signer.Verify(u.String(), http.MethodGet, now))
}

func TestVerifyCustomParams(t *testing.T) {
	signer := NewSigner(Config{
		Secret:         testSecret,
		SignatureParam: "signature",
		ExpiresParam:   "expires",
	})
	now := time.Unix(1700000000, 0)
	signed, err := signer.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, strings.Contains(signed, "signature="))
	zhtest.AssertTrue(t, strings.Contains(signed, "expires="))
	zhtest.AssertNoError(t, signer.Verify(signed, http.MethodGet, now))
}

func TestSignErrors(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	_, err := signer.Sign("/files", http.MethodGet, time.Now().Add(time.Hour))
	zhtest.AssertError(t, err)

	_, err = signer.Sign("https://example.com/files", "", time.Now().Add(time.Hour))
	zhtest.AssertError(t, err)
}

func TestNewSignerRequiresSecret(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	NewSigner(Config{})
}

func TestNewSignerRequiresLongSecret(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "short secret",
			cfg:  Config{Secret: []byte("too-short")},
		},
		{
			name: "short rotation secret",
			cfg: Config{
				Secrets:     map[string][]byte{"k1": []byte("too-short")},
				ActiveKeyID: "k1",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			NewSigner(tt.cfg)
		})
	}
}

func TestMiddleware(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{Secret: testSecret, Now: func() time.Time { return now }})

	var got url.Values
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		w.WriteHeader(http.StatusOK)
	})
	handler := signer.Middleware()(next)

	signed, err := signer.Sign("http://example.com/files?a=1", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	req := zhtest.NewRequest(http.MethodGet, signed).Build()
	rec := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "1", got.Get("a"))
	zhtest.AssertEqual(t, "", got.Get("exp"))
	zhtest.AssertEqual(t, "", got.Get("sig"))
}

func TestMiddlewareRejects(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{Secret: testSecret, Now: func() time.Time { return now }})
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("missing signature", func(t *testing.T) {
		rec := zhtest.Serve(handler, zhtest.NewRequest(http.MethodGet, "http://example.com/files").Build())
		zhtest.AssertWith(t, rec).
			Status(http.StatusForbidden).
			Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
			JSONPathEqual("status", http.StatusForbidden)
	})

	t.Run("wrong method", func(t *testing.T) {
		signed, err := signer.Sign("http://example.com/files", http.MethodGet, now.Add(time.Hour))
		zhtest.AssertNoError(t, err)
		rec := zhtest.Serve(handler, zhtest.NewRequest(http.MethodPost, signed).Build())
		zhtest.AssertWith(t, rec).Status(http.StatusForbidden)
	})

	t.Run("custom error handler", func(t *testing.T) {
		var gotErr error
		h := NewSigner(Config{
			Secret: testSecret,
			ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
				gotErr = err
				w.WriteHeader(http.StatusUnauthorized)
			},
		}).Middleware()(handler)

		rec := zhtest.Serve(h, zhtest.NewRequest(http.MethodGet, "http://example.com/files").Build())
		zhtest.AssertWith(t, rec).Status(http.StatusUnauthorized)
		zhtest.AssertTrue(t, errors.Is(gotErr, ErrMissing))
	})
}

func TestMiddlewareHostBinding(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{Secret: testSecret, Now: func() time.Time { return now }})
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	signed, err := signer.Sign("http://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	req := zhtest.NewRequest(http.MethodGet, signed).Build()
	req.Host = "other.example.com"
	rec := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, rec).Status(http.StatusForbidden)
}

func TestVerifyLeeway(t *testing.T) {
	now := time.Unix(1700000000, 0)
	expires := now.Add(-2 * time.Second)

	allow := NewSigner(Config{Secret: testSecret, Leeway: 5 * time.Second})
	signed, err := allow.Sign("https://example.com/files", http.MethodGet, expires)
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, allow.Verify(signed, http.MethodGet, now))

	deny := NewSigner(Config{Secret: testSecret, Leeway: time.Second})
	zhtest.AssertErrorIs(t, deny.Verify(signed, http.MethodGet, now), ErrExpired)
}

func TestKeyRotation(t *testing.T) {
	key1 := []byte("11111111111111111111111111111111")
	key2 := []byte("22222222222222222222222222222222")
	secrets := map[string][]byte{"k1": key1, "k2": key2}
	now := time.Unix(1700000000, 0)

	oldSigner := NewSigner(Config{Secrets: secrets, ActiveKeyID: "k1"})
	oldURL, err := oldSigner.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, strings.Contains(oldURL, "kid=k1"))

	newSigner := NewSigner(Config{Secrets: secrets, ActiveKeyID: "k2"})
	newURL, err := newSigner.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, strings.Contains(newURL, "kid=k2"))

	// Both keys remain valid while they are in the map.
	zhtest.AssertNoError(t, newSigner.Verify(oldURL, http.MethodGet, now))
	zhtest.AssertNoError(t, newSigner.Verify(newURL, http.MethodGet, now))

	// Removing the old key invalidates links signed with it.
	rotated := NewSigner(Config{
		Secrets:     map[string][]byte{"k2": key2},
		ActiveKeyID: "k2",
	})
	zhtest.AssertErrorIs(t, rotated.Verify(oldURL, http.MethodGet, now), ErrInvalid)
	zhtest.AssertNoError(t, rotated.Verify(newURL, http.MethodGet, now))
}

func TestKeyRotationUnknownOrMissingKeyID(t *testing.T) {
	secrets := map[string][]byte{"k1": testSecret}
	signer := NewSigner(Config{Secrets: secrets, ActiveKeyID: "k1"})
	now := time.Unix(1700000000, 0)
	signed, err := signer.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	u, err := url.Parse(signed)
	zhtest.AssertNoError(t, err)

	q := u.Query()
	q.Set("kid", "nope")
	u.RawQuery = q.Encode()
	zhtest.AssertErrorIs(t, signer.Verify(u.String(), http.MethodGet, now), ErrInvalid)

	q.Del("kid")
	u.RawQuery = q.Encode()
	zhtest.AssertErrorIs(t, signer.Verify(u.String(), http.MethodGet, now), ErrInvalid)
}

func TestNewSignerKeyRotationConfig(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "both secret and secrets",
			cfg: Config{
				Secret:      testSecret,
				Secrets:     map[string][]byte{"k1": testSecret},
				ActiveKeyID: "k1",
			},
		},
		{
			name: "missing active key id",
			cfg:  Config{Secrets: map[string][]byte{"k1": testSecret}},
		},
		{
			name: "unknown active key id",
			cfg: Config{
				Secrets:     map[string][]byte{"k1": testSecret},
				ActiveKeyID: "k2",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			NewSigner(tt.cfg)
		})
	}
}

func TestMiddlewareStripsKeyID(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{
		Secrets:     map[string][]byte{"k1": testSecret},
		ActiveKeyID: "k1",
		Now:         func() time.Time { return now },
	})

	var got url.Values
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()
		w.WriteHeader(http.StatusOK)
	}))

	signed, err := signer.Sign("http://example.com/files?a=1", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	rec := zhtest.Serve(handler, zhtest.NewRequest(http.MethodGet, signed).Build())
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "", got.Get("kid"))
	zhtest.AssertEqual(t, "1", got.Get("a"))
}

func TestMiddlewareMetrics(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{Secret: testSecret, Now: func() time.Time { return now }})
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	reg := metrics.NewRegistry()
	ctx := metrics.WithRegistry(context.Background(), reg)

	serve := func(rawURL string) {
		t.Helper()
		req := zhtest.NewRequest(http.MethodGet, rawURL).Build().WithContext(ctx)
		zhtest.Serve(handler, req)
	}

	serve("http://example.com/files") // missing

	expired, err := signer.Sign("http://example.com/files", http.MethodGet, now.Add(-time.Minute))
	zhtest.AssertNoError(t, err)
	serve(expired) // expired

	invalid, err := signer.Sign("http://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	serve(invalid + "&a=1") // invalid

	zhtest.AssertEqual(t, float64(1), signedURLRejections(reg, "missing"))
	zhtest.AssertEqual(t, float64(1), signedURLRejections(reg, "expired"))
	zhtest.AssertEqual(t, float64(1), signedURLRejections(reg, "invalid"))
}

func signedURLRejections(reg metrics.Registry, reason string) float64 {
	for _, family := range reg.Gather() {
		if family.Name != "signedurl_rejected_total" {
			continue
		}
		for _, metric := range family.Metrics {
			if metric.Labels["reason"] == reason {
				return metric.Counter
			}
		}
	}
	return 0
}

func FuzzVerify(f *testing.F) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)

	f.Add("https://example.com/files?a=1&exp=1700000100&sig=abc", http.MethodGet)
	f.Add("not a url", http.MethodGet)
	f.Add("https://example.com/files/%zz", http.MethodGet)
	f.Add("https://example.com", "")
	f.Add("https://example.com/files?exp=999999999999999999999999", http.MethodPost)

	f.Fuzz(func(t *testing.T, rawURL, method string) {
		_ = signer.Verify(rawURL, method, now)

		signed, err := signer.Sign(rawURL, method, now.Add(time.Minute))
		if err != nil {
			return
		}
		if err := signer.Verify(signed, method, now); err != nil {
			t.Fatalf("round trip failed for %q: %v", rawURL, err)
		}
	})
}

func TestDefaultPortsNormalized(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)

	signed, err := signer.Sign("https://example.com:443/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	u, err := url.Parse(signed)
	zhtest.AssertNoError(t, err)

	u.Host = "example.com"
	zhtest.AssertNoError(t, signer.Verify(u.String(), http.MethodGet, now))

	u.Host = "example.com:443"
	zhtest.AssertNoError(t, signer.Verify(u.String(), http.MethodGet, now))

	// A trailing dot is also canonicalized.
	u.Host = "example.com."
	zhtest.AssertNoError(t, signer.Verify(u.String(), http.MethodGet, now))

	// Non-default ports stay part of the signature.
	signed, err = signer.Sign("https://example.com:8443/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	u, err = url.Parse(signed)
	zhtest.AssertNoError(t, err)

	u.Host = "example.com:8443"
	zhtest.AssertNoError(t, signer.Verify(u.String(), http.MethodGet, now))

	u.Host = "example.com"
	zhtest.AssertErrorIs(t, signer.Verify(u.String(), http.MethodGet, now), ErrInvalid)
}

func TestMiddlewareDefaultPort(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{Secret: testSecret, Now: func() time.Time { return now }})
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	signed, err := signer.Sign("http://example.com:80/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	req := zhtest.NewRequest(http.MethodGet, signed).Build()
	req.Host = "example.com"
	rec := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestMalformedQuery(t *testing.T) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)

	_, err := signer.Sign("https://example.com/files?a=%zz", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertError(t, err)

	zhtest.AssertErrorIs(t,
		signer.Verify("https://example.com/files?a=%zz&exp=1700000100&sig=abc", http.MethodGet, now),
		ErrInvalid,
	)

	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := &http.Request{
		Method: http.MethodGet,
		Host:   "example.com",
		URL: &url.URL{
			Scheme:   "http",
			Host:     "example.com",
			Path:     "/files",
			RawQuery: "a=%zz",
		},
	}
	rec := zhtest.Serve(handler, req)
	zhtest.AssertWith(t, rec).Status(http.StatusForbidden)
}

func BenchmarkSign(b *testing.B) {
	signer := NewSigner(Config{Secret: testSecret})
	expires := time.Unix(1700000000, 0).Add(time.Hour)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := signer.Sign("https://example.com/files/report.pdf?a=1&b=2", http.MethodGet, expires); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSignedURLConfig_ReturnsIndependentCopies(t *testing.T) {
	first := DefaultConfig()
	second := DefaultConfig()

	*first.BindHost = false

	if !*second.BindHost {
		t.Fatal("second default BindHost was changed")
	}
	if first.BindHost == second.BindHost {
		t.Fatal("DefaultConfig calls share the BindHost pointer")
	}
}

func TestSignedURLConfig_ClonesCallerSecrets(t *testing.T) {
	secret := []byte("first-key")
	secrets := map[string][]byte{"key-1": secret}
	cfg := Config{
		Secret:      secret,
		Secrets:     secrets,
		ActiveKeyID: "key-1",
	}.withDefaults()

	secret[0] = 'X'
	secrets["key-1"][0] = 'Y'
	secrets["key-2"] = []byte("second-key")

	if string(cfg.Secret) != "first-key" {
		t.Fatalf("withDefaults retained the caller Secret slice: %q", cfg.Secret)
	}
	if string(cfg.Secrets["key-1"]) != "first-key" {
		t.Fatalf("withDefaults retained the caller Secrets value: %q", cfg.Secrets["key-1"])
	}
	if _, ok := cfg.Secrets["key-2"]; ok {
		t.Fatal("withDefaults retained the caller Secrets map")
	}
}

func TestVerifySchemeBinding(t *testing.T) {
	now := time.Unix(1700000000, 0)
	signer := NewSigner(Config{Secret: testSecret})

	signed, err := signer.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, signer.Verify(signed, http.MethodGet, now))

	// The same URL over http does not verify.
	zhtest.AssertErrorIs(t,
		signer.Verify(strings.Replace(signed, "https://", "http://", 1), http.MethodGet, now),
		ErrInvalid,
	)

	// Disabling scheme binding allows the scheme to change.
	loose := NewSigner(Config{Secret: testSecret, BindScheme: new(false)})
	signed, err = loose.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	zhtest.AssertNoError(t, loose.Verify(strings.Replace(signed, "https://", "http://", 1), http.MethodGet, now))
}

func TestMiddlewareSchemeBinding(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{Secret: testSecret, Now: func() time.Time { return now }})
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	signed, err := signer.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	plain := zhtest.NewRequest(http.MethodGet, signed).Build()
	plain.URL.Scheme = ""
	plain.Host = "example.com"
	plain.TLS = nil
	zhtest.AssertWith(t, zhtest.Serve(handler, plain)).Status(http.StatusForbidden)

	secure := zhtest.NewRequest(http.MethodGet, signed).Build()
	secure.URL.Scheme = ""
	secure.Host = "example.com"
	secure.TLS = &tls.ConnectionState{}
	zhtest.AssertWith(t, zhtest.Serve(handler, secure)).Status(http.StatusOK)
}

func TestMiddlewareTrustForwardedProto(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{
		Secret:              testSecret,
		Now:                 func() time.Time { return now },
		TrustForwardedProto: new(true),
	})
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	signed, err := signer.Sign("https://example.com/files", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)

	req := zhtest.NewRequest(http.MethodGet, signed).Build()
	req.URL.Scheme = ""
	req.Host = "example.com"
	req.Header.Set(httpx.HeaderXForwardedProto, "https")
	zhtest.AssertWith(t, zhtest.Serve(handler, req)).Status(http.StatusOK)
}

func TestMiddlewarePreservesRawQuery(t *testing.T) {
	now := time.Now()
	signer := NewSigner(Config{Secret: testSecret, Now: func() time.Time { return now }})

	var gotQuery string
	handler := signer.Middleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	}))

	signed, err := signer.Sign("http://example.com/files?b=a%20b&a=1", http.MethodGet, now.Add(time.Hour))
	zhtest.AssertNoError(t, err)
	u, err := url.Parse(signed)
	zhtest.AssertNoError(t, err)
	params := u.Query()

	// The signature canonicalizes the query, so a reordered request still
	// verifies. The handler must see the original order and encoding.
	req := zhtest.NewRequest(http.MethodGet,
		"http://example.com/files?b=a%20b&a=1&exp="+params.Get("exp")+"&sig="+params.Get("sig"),
	).Build()
	rec := zhtest.Serve(handler, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "b=a%20b&a=1", gotQuery)
}

func BenchmarkVerify(b *testing.B) {
	signer := NewSigner(Config{Secret: testSecret})
	now := time.Unix(1700000000, 0)
	signed, err := signer.Sign("https://example.com/files/report.pdf?a=1&b=2", http.MethodGet, now.Add(time.Hour))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := signer.Verify(signed, http.MethodGet, now); err != nil {
			b.Fatal(err)
		}
	}
}
