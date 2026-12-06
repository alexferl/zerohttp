package mediatype

import "testing"

func FuzzFindMatchingType(f *testing.F) {
	allowed := normalizePatterns([]string{
		"application/json",
		"application/vnd.api+json",
		"text/*",
	})

	f.Add("application/json")
	f.Add("application/vnd.api+json")
	f.Add("text/plain; q=0.5")
	f.Add("*/*")
	f.Add("")
	f.Add(",;q=")

	f.Fuzz(func(t *testing.T, accept string) {
		_ = findMatchingType(accept, allowed)
		_ = matchAcceptHeader(accept, allowed)
	})
}
