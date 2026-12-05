// Package deprecation provides middleware for announcing deprecated resources.
//
// It adds the RFC 9745 Deprecation header, the RFC 8594 Sunset header, and a
// Link header with rel="deprecation". Apply it to a route or group when the
// endpoints below it are deprecated.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/deprecation"
//
//	app.GET("/v1/users", listUsersV1,
//	    deprecation.New(deprecation.Config{
//	        Deprecation: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
//	        Sunset:      time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
//	        Link:        "https://example.com/deprecations/v1-users",
//	    }),
//	)
//
// The response includes:
//
//	Deprecation: @1767225600
//	Sunset: Mon, 01 Jun 2026 00:00:00 GMT
//	Link: <https://example.com/deprecations/v1-users>; rel="deprecation"
//
// # Groups
//
//	app.Group(func(api zh.Router) {
//	    api.Use(deprecation.New(deprecation.Config{
//	        Deprecation: time.Now(),
//	        Link:        "https://example.com/deprecations/v1",
//	    }))
//	    api.GET("/users", listUsers)
//	})
package deprecation
