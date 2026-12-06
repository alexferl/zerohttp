package jwtauth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func FuzzCookieExtractor(f *testing.F) {
	f.Add("Bearer abc", "token=abc", "token")
	f.Add("", "", "token")
	f.Add("Bearer ", "token=", "token")
	f.Add("", "a=b; token=c", "token")
	f.Add("Bearer x", "token=a; token=b", "token")
	f.Add("", "", "")

	f.Fuzz(func(t *testing.T, authorization, cookieHeader, name string) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		if cookieHeader != "" {
			req.Header.Set("Cookie", cookieHeader)
		}

		_ = CookieExtractor(name)(req)
		_ = HeaderOrCookieExtractor(name)(req)
	})
}
