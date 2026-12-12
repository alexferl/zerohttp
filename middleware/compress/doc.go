// Package compress provides response compression middleware.
//
// Supports gzip and deflate. Brotli, zstd, and other codings can be added
// through a [Provider] without adding dependencies to the core library.
//
// # Negotiation
//
// The Accept-Encoding header is parsed with quality values. The supported
// coding with the highest quality wins; equal qualities follow the
// [Config.Algorithms] order. A coding with q=0 is a refusal and is never selected,
// even when the client also sends a wildcard range. If the client refuses
// every supported coding and identity, the middleware responds with
// 406 Not Acceptable. When the client accepts no supported coding but accepts
// identity, the response is sent uncompressed.
//
// A missing Accept-Encoding header accepts any coding, and the middleware
// chooses identity. Every response whose content type is eligible for
// compression announces Vary: Accept-Encoding, whether or not the client
// accepted a coding, so caches key on the header.
//
// # Encodings
//
// deflate uses the zlib format (RFC 1950) wrapping DEFLATE data (RFC 1951),
// as required by HTTP. Content types are matched case-insensitively and
// Content-Type parameters are ignored.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/compress"
//
//	// Use defaults (gzip, level 6)
//	app.Use(compress.New())
//
//	// Custom configuration
//	app.Use(compress.New(compress.Config{
//	    Algorithms: []compress.Algorithm{compress.Gzip, compress.Deflate},
//	    Level:      5,
//	}))
//
// # Content Types
//
// Only compresses specific content types by default (text, json, etc).
// Customize with:
//
//	app.Use(compress.New(compress.Config{
//	    Types: []string{"text/html", "application/json", "application/xml"},
//	}))
package compress
