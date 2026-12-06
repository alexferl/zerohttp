package compress

import (
	"strings"
	"testing"
)

func FuzzMatchAcceptEncoding(f *testing.F) {
	f.Add("gzip")
	f.Add("gzip, deflate")
	f.Add("br;q=0.8, gzip;q=1.0")
	f.Add("*")
	f.Add("")
	f.Add(",,;q=")

	f.Fuzz(func(t *testing.T, header string) {
		accepted := strings.Split(strings.ToLower(header), ",")
		for _, encoding := range []string{"gzip", "deflate", "br", "zstd", "*"} {
			_ = matchAcceptEncoding(accepted, encoding)
		}
	})
}
