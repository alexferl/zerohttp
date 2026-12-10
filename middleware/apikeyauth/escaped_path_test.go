package apikeyauth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	zh "github.com/alexferl/zerohttp"
	"github.com/alexferl/zerohttp/middleware/apikeyauth"
	"github.com/alexferl/zerohttp/zhtest"
)

func TestEncodedSlashDoesNotBypassExcludedPath(t *testing.T) {
	app := zh.New()
	app.Use(apikeyauth.New(apikeyauth.Config{
		Keys:          []apikeyauth.Key{{ID: "svc", Secret: "secret"}},
		ExcludedPaths: []string{"/public/"},
	}))

	app.GET("/public/{name}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	protected := false
	app.GET("/{name}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		protected = true
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/public/user", nil))
	zhtest.AssertEqual(t, http.StatusNoContent, w.Code)

	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/public%2Fsecret", nil))
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)
	zhtest.AssertFalse(t, protected)
}

func TestEncodedUnreservedCharacterDoesNotBypassIncludedPath(t *testing.T) {
	app := zh.New()
	app.Use(apikeyauth.New(apikeyauth.Config{
		Keys:          []apikeyauth.Key{{ID: "svc", Secret: "secret"}},
		IncludedPaths: []string{"/api/"},
	}))

	protected := false
	app.GET("/api/{name}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		protected = true
		w.WriteHeader(http.StatusNoContent)
		return nil
	}))

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/%61pi/secret", nil))
	zhtest.AssertEqual(t, http.StatusUnauthorized, w.Code)
	zhtest.AssertFalse(t, protected)
}
