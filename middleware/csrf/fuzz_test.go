package csrf

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func FuzzParseTokenLookup(f *testing.F) {
	f.Add("header:X-CSRF-Token")
	f.Add("form:csrf_token")
	f.Add("query:token")
	f.Add("")
	f.Add(":")
	f.Add("bogus")
	f.Add("HEADER:x")

	f.Fuzz(func(t *testing.T, lookup string) {
		source, name := parseTokenLookup(lookup)

		req := httptest.NewRequest(http.MethodPost, "/?token=abc", nil)
		req.Header.Set(name, "value")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		_ = extractToken(httptest.NewRecorder(), req, source, name, 1<<20)
	})
}

func FuzzValidateTokenFormat(f *testing.F) {
	f.Add("abc.def.ghi")
	f.Add("")
	f.Add(".")
	f.Add("a.b.c")
	f.Add("!!!")
	f.Add("a.b.c.d")

	f.Fuzz(func(t *testing.T, token string) {
		_ = validateTokenFormat(token)
	})
}
