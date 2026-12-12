package zhtest

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// maxClientRedirects bounds how many redirects Serve follows.
const maxClientRedirects = 10

// Client is a stateful HTTP test client that keeps cookies between requests.
// Requests are served through a fixed http.Handler, mirroring [Serve].
//
// Use Client for flows that depend on cookies, such as sessions and CSRF
// protection:
//
//	client := zhtest.NewClient(router)
//	client.Serve(zhtest.NewRequest(http.MethodPost, "/login").
//	    WithJSON(credentials).Build())
//
//	req := zhtest.NewRequest(http.MethodGet, "/me").Build()
//	w := client.Serve(req)
type Client struct {
	handler http.Handler
	jar     http.CookieJar
}

// NewClient creates a Client that serves requests through handler and stores
// cookies in a private cookie jar. Each Client has its own jar, so two clients
// model two independent browsers.
func NewClient(handler http.Handler) *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{handler: handler, jar: jar}
}

// Serve sends req through the handler, adding cookies from the jar to the
// request and storing cookies set by the response. Redirects are followed up
// to a fixed limit. The caller's request is not modified.
//
// Cookies appended by the jar are added to any cookies already present on the
// request.
func (c *Client) Serve(req *http.Request) *httptest.ResponseRecorder {
	req = req.Clone(req.Context())

	var w *httptest.ResponseRecorder
	for range maxClientRedirects + 1 {
		w = c.serveOnce(req)
		location := w.Header().Get(httpx.HeaderLocation)
		if w.Code < 300 || w.Code >= 400 || location == "" {
			return w
		}
		next, ok := redirectRequest(req, w.Code, location)
		if !ok {
			return w
		}
		req = next
	}
	return w
}

// serveOnce serves a single request and updates the cookie jar.
func (c *Client) serveOnce(req *http.Request) *httptest.ResponseRecorder {
	u := requestURL(req)
	for _, cookie := range c.jar.Cookies(u) {
		req.AddCookie(cookie)
	}

	w := Serve(c.handler, req)
	c.jar.SetCookies(u, w.Result().Cookies())
	return w
}

// redirectRequest builds the request for the next redirect hop. It returns
// false for redirects it cannot represent, such as a 307 whose body was
// consumed and cannot be replayed.
func redirectRequest(prev *http.Request, status int, location string) (*http.Request, bool) {
	loc, err := prev.URL.Parse(location)
	if err != nil {
		return nil, false
	}

	method := prev.Method
	var body io.Reader
	contentLength := prev.ContentLength
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther:
		if method != http.MethodHead {
			method = http.MethodGet
		}
		contentLength = 0
	case http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		if prev.GetBody != nil {
			body, err = prev.GetBody()
			if err != nil {
				return nil, false
			}
		} else if prev.Body != nil && prev.ContentLength != 0 {
			// The previous handler consumed the body and it cannot be replayed.
			return nil, false
		}
	default:
		return nil, false
	}

	next := prev.Clone(prev.Context())
	next.Method = method
	next.URL = loc
	next.Header.Del(httpx.HeaderCookie)
	next.Body = http.NoBody
	next.GetBody = nil
	next.ContentLength = contentLength
	if body != nil {
		next.Body = io.NopCloser(body)
		next.GetBody = prev.GetBody
	} else {
		next.Header.Del(httpx.HeaderContentLength)
	}
	if loc.Host != "" {
		next.Host = loc.Host
	}
	return next, true
}

// Cookies returns the cookies the client currently holds for req's URL.
// The request is used only to determine the URL; it is not sent.
func (c *Client) Cookies(req *http.Request) []*http.Cookie {
	return c.jar.Cookies(requestURL(req))
}

// Cookie returns the named cookie the client holds for req's URL.
func (c *Client) Cookie(req *http.Request, name string) (*http.Cookie, bool) {
	for _, cookie := range c.Cookies(req) {
		if cookie.Name == name {
			return cookie, true
		}
	}
	return nil, false
}

// requestURL returns the URL used to scope cookies. Requests built by
// [NewRequest] are relative and carry their host in req.Host; absolute
// requests use their own scheme and host.
//
// Relative requests are scoped to https:// so Secure cookies, which csrf and
// jwtauth set by default, are replayed. Use an absolute http:// URL to model
// a plain-HTTP client (Secure cookies are then intentionally not sent).
func requestURL(req *http.Request) *url.URL {
	if req.URL.IsAbs() {
		return req.URL
	}

	u := *req.URL
	u.Scheme = "https"
	if req.Host != "" {
		u.Host = req.Host
	} else {
		u.Host = "example.com"
	}
	return &u
}
