// Package servertiming provides Server-Timing response header middleware.
//
// Server-Timing lets servers report timing metrics to browsers, where they
// appear in the developer tools Performance panel.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/servertiming"
//
//	app.Use(servertiming.New())
//
// The middleware adds a "total" metric for the handler chain. Handlers can add
// their own metrics through the request context:
//
//	func handler(w http.ResponseWriter, r *http.Request) error {
//	    defer servertiming.Start(r.Context(), "db")()
//
//	    servertiming.Add(r.Context(), servertiming.Metric{
//	        Name:        "render",
//	        Duration:    12 * time.Millisecond,
//	        Description: "template render",
//	    })
//
//	    return zh.Render.JSON(w, http.StatusOK, data)
//	}
//
// # Buffering
//
// The Server-Timing header must be written before the response body, but
// metrics are only known after the handler returns. The middleware therefore
// buffers responses up to Config.MaxBufferSize. Larger responses and responses
// that call Flush are sent with the metrics collected so far.
//
// # Disabling the total metric
//
//	app.Use(servertiming.New(servertiming.Config{
//	    IncludeTotal: new(false),
//	}))
package servertiming
