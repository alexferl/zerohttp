// Package contentencoding provides Content-Encoding validation middleware.
//
// Validates that every coding in the request Content-Encoding header is
// accepted. The identity coding is always allowed because it means no
// transformation. Requests with a body that use any other unconfigured coding
// are rejected with 415 Unsupported Media Type.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/contentencoding"
//
//	// Accept specific encodings
//	app.Use(contentencoding.New(contentencoding.Config{
//	    Encodings: []string{"gzip", "deflate", "br"},
//	}))
package contentencoding
