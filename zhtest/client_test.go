package zhtest

import (
	"fmt"
	"io"
	"net/http"
	"strings"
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

func TestClientDoesNotMutateRequest(t *testing.T) {
	client := NewClient(newCookieTestHandler())
	client.Serve(NewRequest(http.MethodPost, "/login").Build())

	req := NewRequest(http.MethodGet, "/me").Build()
	client.Serve(req)

	AssertEqual(t, 0, len(req.Cookies()))
	AssertEqual(t, "", req.Header.Get("Cookie"))
}

func TestClientFollowsRedirects(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new", http.StatusFound)
	})
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "new")
	})

	client := NewClient(mux)
	w := client.Serve(NewRequest(http.MethodGet, "/old").Build())

	AssertWith(t, w).Status(http.StatusOK).Body("new")
}

func TestClientRedirectChangesMethod(t *testing.T) {
	var method string
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new", http.StatusSeeOther)
	})
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		w.WriteHeader(http.StatusOK)
	})

	client := NewClient(mux)
	client.Serve(NewRequest(http.MethodPost, "/old").Build())

	AssertEqual(t, http.MethodGet, method)
}

func TestClientRedirectPreservesMethodAndBody(t *testing.T) {
	var (
		method string
		body   string
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/new", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) {
		method = r.Method
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		w.WriteHeader(http.StatusOK)
	})

	client := NewClient(mux)
	req := NewRequest(http.MethodPost, "/old").WithBytes([]byte("payload")).Build()
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("payload")), nil
	}
	client.Serve(req)

	AssertEqual(t, http.MethodPost, method)
	AssertEqual(t, "payload", body)
}

func TestClientRedirectLimit(t *testing.T) {
	hits := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, "/loop", http.StatusFound)
	})

	client := NewClient(mux)
	w := client.Serve(NewRequest(http.MethodGet, "/loop").Build())

	AssertEqual(t, http.StatusFound, w.Code)
	AssertEqual(t, maxClientRedirects+1, hits)
}
