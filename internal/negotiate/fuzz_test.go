package negotiate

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
	f.Add("application/*+json;q=0")
	f.Add("application/json;q=NaN")
	f.Add("application/json;q=-1")
	f.Add("application/json;q=2")

	f.Fuzz(func(t *testing.T, value string) {
		entries := Parse([]string{value})

		lastIndex := -1
		for _, entry := range entries {
			if entry.MediaType == "" {
				t.Fatalf("empty media type from %q", value)
			}
			if entry.Q < 0 || entry.Q > 1 {
				t.Fatalf("quality out of range %v from %q", entry.Q, value)
			}
			if entry.Index != lastIndex+1 {
				t.Fatalf("non-contiguous index %d from %q", entry.Index, value)
			}
			lastIndex = entry.Index
		}

		for _, mediaType := range []string{
			"application/json",
			"application/problem+json",
			"text/html",
			"*/*",
			"",
			"invalid",
		} {
			q, found := Quality(entries, mediaType)
			if q < 0 || q > 1 || (!found && q != 0) {
				t.Fatalf("invalid quality result (%v, %v) for %q from %q", q, found, mediaType, value)
			}

			for _, pattern := range []string{
				"application/json",
				"application/*",
				"application/*+json",
				"application/vnd.*+json",
				"*/*",
				"",
			} {
				Match(pattern, mediaType)
			}
		}
	})
}
