package zerohttp

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/extensions/http3"
	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestBuildAltSvcHeader(t *testing.T) {
	srv := &mockHTTP3Server{}

	tests := []struct {
		name   string
		server http3.Server
		cfg    HTTP3AltSvcConfig
		addr   string
		want   string
	}{
		{
			name: "no server",
			addr: "localhost:8443",
		},
		{
			name:   "disabled",
			server: srv,
			cfg:    HTTP3AltSvcConfig{Enabled: new(false)},
			addr:   "localhost:8443",
		},
		{
			name:   "derived port",
			server: srv,
			addr:   "localhost:8443",
			want:   `h3=":8443"; ma=86400`,
		},
		{
			name:   "empty address",
			server: srv,
			want:   `h3=":443"; ma=86400`,
		},
		{
			name:   "address without port",
			server: srv,
			addr:   "localhost",
			want:   `h3=":443"; ma=86400`,
		},
		{
			name:   "explicit port",
			server: srv,
			cfg:    HTTP3AltSvcConfig{Port: "9443"},
			addr:   "localhost:8443",
			want:   `h3=":9443"; ma=86400`,
		},
		{
			name:   "explicit port with colon",
			server: srv,
			cfg:    HTTP3AltSvcConfig{Port: ":9443"},
			addr:   "localhost:8443",
			want:   `h3=":9443"; ma=86400`,
		},
		{
			name:   "custom max age",
			server: srv,
			cfg:    HTTP3AltSvcConfig{MaxAge: time.Hour},
			addr:   "localhost:8443",
			want:   `h3=":8443"; ma=3600`,
		},
		{
			name:   "sub second max age",
			server: srv,
			cfg:    HTTP3AltSvcConfig{MaxAge: 500 * time.Millisecond},
			addr:   "localhost:8443",
			want:   `h3=":8443"; ma=1`,
		},
		{
			name:   "negative max age",
			server: srv,
			cfg:    HTTP3AltSvcConfig{MaxAge: -time.Hour},
			addr:   "localhost:8443",
			want:   `h3=":8443"; ma=86400`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, buildAltSvcHeader(tt.server, tt.cfg, tt.addr))
		})
	}
}

func TestServer_AltSvcOnHTTPS(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":8443"; ma=86400`, rec.Header().Get(httpx.HeaderAltSvc))

	// Plain HTTP does not advertise HTTP/3.
	rec = httptest.NewRecorder()
	s.server.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcDisabled(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
			HTTP3AltSvc: HTTP3AltSvcConfig{Enabled: new(false)},
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcCustomConfig(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
			HTTP3AltSvc: HTTP3AltSvcConfig{
				Port:   "9443",
				MaxAge: time.Hour,
			},
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":9443"; ma=3600`, rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcAfterSetHTTP3Server(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
	})

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, "", rec.Header().Get(httpx.HeaderAltSvc))

	s.SetHTTP3Server(&mockHTTP3Server{})

	rec = httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":8443"; ma=86400`, rec.Header().Get(httpx.HeaderAltSvc))
}

func TestServer_AltSvcHandlerOverride(t *testing.T) {
	s := New(Config{
		TLS: TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "cert.pem",
			KeyFile:  "key.pem",
		},
		Extensions: ExtensionsConfig{
			HTTP3Server: &mockHTTP3Server{},
		},
	})

	s.GET("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderAltSvc, `h3=":443"; ma=60`)
	}))

	rec := httptest.NewRecorder()
	s.tlsServer.Handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	zhtest.AssertEqual(t, `h3=":443"; ma=60`, rec.Header().Get(httpx.HeaderAltSvc))
}
