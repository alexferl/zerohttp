// Package realip provides client IP extraction middleware.
//
// Extracts the real client IP from X-Forwarded-For, X-Real-Ip, and Forwarded
// headers. Forwarding headers are only honored when the request comes from a
// configured trusted proxy, so clients cannot spoof their address.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/realip"
//
//	// No proxies trusted: use r.RemoteAddr as-is.
//	app.Use(realip.New())
//
//	// Trust forwarding headers only from these proxies.
//	app.Use(realip.New(realip.Config{
//	    TrustedProxies: []string{"10.0.0.0/8", "172.16.0.0/12"},
//	}))
//
// For X-Forwarded-For, the extractor walks the list from right to left and
// returns the first address that is not itself a trusted proxy, which prevents
// clients from spoofing the leftmost entry.
//
// # Custom Extractors
//
//	app.Use(realip.New(realip.Config{
//	    IPExtractor: realip.XRealIPExtractor,
//	}))
//
// Note that XRealIPExtractor and DefaultIPExtractor trust forwarding headers
// without checking the peer. Use them only when the server is reachable
// exclusively through a trusted proxy.
package realip
