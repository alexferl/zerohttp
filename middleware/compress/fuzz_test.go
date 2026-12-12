package compress

import "testing"

func FuzzMatchAcceptEncoding(f *testing.F) {
	f.Add("gzip")
	f.Add("gzip, deflate")
	f.Add("br;q=0.8, gzip;q=1.0")
	f.Add("*")
	f.Add("*;q=0")
	f.Add("identity;q=0")
	f.Add("gzip;q=0, identity;q=0")
	f.Add("")
	f.Add(",,;q=")

	f.Fuzz(func(t *testing.T, header string) {
		prefs := parseAcceptEncoding([]string{header})
		for _, pref := range prefs {
			if pref.name == "" {
				t.Fatalf("empty coding from %q", header)
			}
			if pref.q < 0 || pref.q > 1 {
				t.Fatalf("quality out of range %v from %q", pref.q, header)
			}
		}

		for _, encoding := range []string{"gzip", "deflate", "br", "zstd", "identity"} {
			q, found := encodingQuality(prefs, encoding)
			if q < 0 || q > 1 || (!found && q != 0) {
				t.Fatalf("invalid quality (%v, %v) for %q from %q", q, found, encoding, header)
			}
		}

		if q := identityQuality(prefs); q < 0 || q > 1 {
			t.Fatalf("invalid identity quality %v from %q", q, header)
		}
	})
}
