package zhtest

import (
	"fmt"
	"net/http"
	"testing"
)

func newCookieTestHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc123", Path: "/"})
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "", Path: "/", MaxAge: -1})
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, cookie.Value)
	})
	return mux
}

func TestClientPersistsCookies(t *testing.T) {
	client := NewClient(newCookieTestHandler())

	w := client.Serve(NewRequest(http.MethodPost, "/login").Build())
	AssertWith(t, w).Status(http.StatusNoContent)

	req := NewRequest(http.MethodGet, "/me").Build()
	w = client.Serve(req)
	AssertWith(t, w).Status(http.StatusOK).Body("abc123")

	cookie, ok := client.Cookie(req, "session")
	AssertTrue(t, ok)
	AssertEqual(t, "abc123", cookie.Value)
}

func TestClientReplaysSecureCookiesForRelativeRequests(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{
			Name: "session", Value: "secure", Path: "/", Secure: true,
		})
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = fmt.Fprint(w, cookie.Value)
	})

	client := NewClient(mux)
	client.Serve(NewRequest(http.MethodPost, "/login").Build())

	req := NewRequest(http.MethodGet, "/me").Build()
	w := client.Serve(req)
	AssertWith(t, w).Status(http.StatusOK).Body("secure")

	cookie, ok := client.Cookie(req, "session")
	AssertTrue(t, ok)
	AssertEqual(t, "secure", cookie.Value)
}

func TestClientCookieMissing(t *testing.T) {
	client := NewClient(newCookieTestHandler())
	req := NewRequest(http.MethodGet, "/me").Build()

	cookie, ok := client.Cookie(req, "session")

	AssertFalse(t, ok)
	AssertNil(t, cookie)
}

func TestRequestURLDefaultsHost(t *testing.T) {
	req := NewRequest(http.MethodGet, "/").Build()
	req.Host = ""

	u := requestURL(req)

	AssertEqual(t, "https", u.Scheme)
	AssertEqual(t, "example.com", u.Host)
}

func TestClientDeletesCookies(t *testing.T) {
	client := NewClient(newCookieTestHandler())

	client.Serve(NewRequest(http.MethodPost, "/login").Build())
	client.Serve(NewRequest(http.MethodPost, "/logout").Build())

	req := NewRequest(http.MethodGet, "/me").Build()
	w := client.Serve(req)
	AssertWith(t, w).Status(http.StatusUnauthorized)
	AssertEqual(t, 0, len(client.Cookies(req)))
}

func TestClientsHaveIndependentJars(t *testing.T) {
	handler := newCookieTestHandler()
	alice := NewClient(handler)
	bob := NewClient(handler)

	alice.Serve(NewRequest(http.MethodPost, "/login").Build())

	AssertWith(t, alice.Serve(NewRequest(http.MethodGet, "/me").Build())).
		Status(http.StatusOK)
	AssertWith(t, bob.Serve(NewRequest(http.MethodGet, "/me").Build())).
		Status(http.StatusUnauthorized)
}

func TestClientAbsoluteURL(t *testing.T) {
	client := NewClient(newCookieTestHandler())
	req := NewRequest(http.MethodPost, "https://api.example.test/login").Build()

	client.Serve(req)

	cookie, ok := client.Cookie(req, "session")
	AssertTrue(t, ok)
	AssertEqual(t, "abc123", cookie.Value)
}
