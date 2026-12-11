// Package contentencoding provides Content-Encoding validation middleware.
//
// Validates that the request Content-Encoding header is acceptable.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/contentencoding"
//
//	// Accept specific encodings
//	app.Use(contentencoding.New(contentencoding.Config{
//	    AllowedEncodings: []string{"gzip", "deflate", "identity"},
//	}))
package contentencoding
