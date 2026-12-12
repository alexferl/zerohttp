// Package digest provides Content-Digest and Repr-Digest middleware (RFC 9530).
//
// The digest headers let clients verify that a response body was not modified
// in transit. Content-Digest covers the content as sent, after content codings
// such as compression. Repr-Digest covers the selected representation, before
// content codings.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/digest"
//
//	app.Use(digest.New())
//
// A response then includes:
//
//	Content-Digest: sha-256=:X48E9qOokqqrvdts8nOJRJN3OWDUoyWxBf7kbu9DBPE=:
//	Repr-Digest: sha-256=:X48E9qOokqqrvdts8nOJRJN3OWDUoyWxBf7kbu9DBPE=:
//
// # Algorithms
//
// SHA-256 is the default. SHA-512 is also supported:
//
//	app.Use(digest.New(digest.Config{
//	    Algorithms: []digest.Algorithm{digest.SHA256, digest.SHA512},
//	}))
//
// # Middleware ordering
//
// Content-Digest must describe the bytes actually sent. Add the digest
// middleware before compression middleware so it sees the encoded body:
//
//	app.Use(digest.New())
//	app.Use(compress.New())
//
// Repr-Digest is omitted when the response has a Content-Encoding, because the
// decoded representation is not available at that point.
//
// # Buffering
//
// Digests can only be computed after the body is complete, but the headers
// must be written before the body. The middleware therefore buffers responses
// up to Config.MaxBufferSize. Larger responses, responses that call Flush, and
// hijacked connections are sent without digest headers.
package digest
