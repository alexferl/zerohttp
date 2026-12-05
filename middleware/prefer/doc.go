// Package prefer provides RFC 7240 Prefer header parsing.
//
// The Prefer request header lets clients ask the server to apply optional
// behavior, such as waiting for a response, returning a minimal body, or
// processing the request asynchronously. Servers confirm the preferences they
// applied with the Preference-Applied response header.
//
// # Usage
//
//	import "github.com/alexferl/zerohttp/middleware/prefer"
//
//	app.Use(prefer.New())
//
//	func handler(w http.ResponseWriter, r *http.Request) error {
//	    p, _ := prefer.FromContext(r.Context())
//
//	    if p.Return == prefer.ReturnMinimal {
//	        prefer.Apply(w, p, prefer.Return)
//	        w.WriteHeader(http.StatusNoContent)
//	        return nil
//	    }
//
//	    return zh.Render.JSON(w, http.StatusOK, data)
//	}
//
// # Without middleware
//
// Parse the header directly when the middleware is not installed:
//
//	p := prefer.FromRequest(r)
//
// # Supported preferences
//
//   - respond-async
//   - wait (delta-seconds)
//   - handling (strict or lenient)
//   - return (minimal or representation)
//
// Unrecognized preferences are preserved in Preferences.Unknown and are never
// written to Preference-Applied.
package prefer
