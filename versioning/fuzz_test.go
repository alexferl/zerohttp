package versioning

import "testing"

func FuzzParseAccept(f *testing.F) {
	f.Add("application/json")
	f.Add("application/vnd.example.v1+json")
	f.Add("application/vnd.example.v1+json;q=0.9, application/json;q=0.1")
	f.Add("")
	f.Add(",,,")
	f.Add(`text/html;foo="a,b"`)
	f.Add("application/vnd.example.v2+json;q=abc")
	f.Add("*/*")
	f.Add("application/*")

	f.Fuzz(func(t *testing.T, value string) {
		entries := parseAccept([]string{value})
		for _, entry := range entries {
			if entry.mediaType == "" {
				t.Fatalf("empty media type from %q", value)
			}
		}
	})
}
