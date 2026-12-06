package host

import "testing"

func FuzzIsValidHost(f *testing.F) {
	allowed := []string{"example.com", "*.example.org"}

	f.Add("example.com")
	f.Add("example.com:8080")
	f.Add("api.example.org")
	f.Add("")
	f.Add(".")
	f.Add("[::1]")
	f.Add("example.com.")

	f.Fuzz(func(t *testing.T, host string) {
		_ = isValidHost(host, allowed, true)
		_ = isValidHost(host, allowed, false)
	})
}
