package zhtest

import (
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
)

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
// request and storing cookies set by the response. It returns the response
// recorder, like [Serve].
//
// Cookies appended by the jar are added to any cookies already present on the
// request.
func (c *Client) Serve(req *http.Request) *httptest.ResponseRecorder {
	u := requestURL(req)
	for _, cookie := range c.jar.Cookies(u) {
		req.AddCookie(cookie)
	}

	w := Serve(c.handler, req)
	c.jar.SetCookies(u, w.Result().Cookies())
	return w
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
