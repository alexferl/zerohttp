// Package pagination provides utilities for handling pagination in HTTP APIs.
//
// It supports common pagination patterns including offset-based pagination with
// standardized response headers. The package integrates with zerohttp's query
// binding and validation for easy use in handlers.
//
// Basic usage:
//
//	import "go.zerohttp.dev/zerohttp/v2/pagination"
//
//	// In your handler
//	func ListItems(w http.ResponseWriter, r *http.Request) error {
//	    var req struct {
//	        pagination.Request
//	    }
//	    if err := zh.B.Query(r, &req); err != nil {
//	        return err
//	    }
//
//	    params := req.Params()
//	    limit, skip := params.LimitSkip()
//	    items, total := fetchItems(limit, skip)
//
//	    params.WriteHeaders(w, r.URL, total)
//	    return zh.R.JSON(w, http.StatusOK, items)
//	}
//
// Defaults and limits are applied by Defaults, Offset, LimitSkip, TotalPages,
// Headers, and WriteHeaders, so the values used for the query and the response
// headers always agree. DefaultPerPage and DefaultMaxPerPage are constants.
//
// Use Config when a handler needs different defaults:
//
//	cfg := pagination.Config{PerPage: 50, MaxPerPage: 200}
//	limit, skip := cfg.LimitSkip(params)
//	cfg.WriteHeaders(w, r.URL, params, total)
//
// Response Headers:
//
// The following headers are set by WriteHeaders:
//   - X-Total: Total number of items available
//   - X-Total-Pages: Total number of pages
//   - X-Page: Current page number
//   - X-Per-Page: Items per page
//   - X-Prev-Page: Previous page number (if available)
//   - X-Next-Page: Next page number (if available)
//   - Link: RFC 5988 Link header with first, prev, next, last relations
package pagination
