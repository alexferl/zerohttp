package mediatype

import (
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/internal/negotiate"
)

func FuzzSelectRepresentation(f *testing.F) {
	allowed := normalizePatterns([]string{
		"application/json",
		"application/vnd.api+json",
		"text/*",
	})

	f.Add("application/json")
	f.Add("application/vnd.api+json")
	f.Add("text/plain; q=0.5")
	f.Add("application/json;q=0, */*")
	f.Add("text/*;q=0")
	f.Add("*/*")
	f.Add("")
	f.Add(",;q=")

	f.Fuzz(func(t *testing.T, accept string) {
		entries := negotiate.Parse([]string{accept})

		selected, acceptable := selectRepresentation(entries, allowed)
		if strings.Contains(selected, "*") {
			t.Fatalf("selected wildcard %q from %q", selected, accept)
		}
		if selected != "" && !matchesAllowed(selected, allowed) {
			t.Fatalf("selected %q is not allowed from %q", selected, accept)
		}
		if !acceptable && selected != "" {
			t.Fatalf("selected %q while not acceptable from %q", selected, accept)
		}
	})
}
