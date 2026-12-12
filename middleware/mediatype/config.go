package mediatype

import "slices"

// Config allows customization of allowed media types
type Config struct {
	// AllowedTypes is a list of allowed media type patterns.
	// Supports wildcards (*) and suffix matching (+json, +xml, etc.).
	// Examples:
	//   - "application/vnd.api+json" - exact vendor type
	//   - "application/*+json" - any JSON-based media type
	//   - "application/vnd.company.*+json" - vendor types with wildcards
	//
	// The Accept header is validated against these patterns using the client's
	// quality values; q=0 ranges are refusals. An empty list disables Accept
	// validation but leaves the other features enabled.
	// Default: [] (no Accept validation, allows any)
	AllowedTypes []string

	// DefaultType is the media type to use when the client accepts any type
	// (*/*) or when no Accept header is provided, unless the client also
	// refuses that type with q=0. It is set as the Accept header on the request
	// when the client expressed no concrete preference, allowing handlers to
	// perform content negotiation. It must be a concrete media type that
	// matches AllowedTypes when that list is set; New panics otherwise.
	// If empty, the Accept header is left as-is and the negotiated response
	// type falls back to the first allowed concrete type.
	// Default: ""
	DefaultType string

	// ValidateContentType also validates the request Content-Type header.
	// When true, a request with a body must carry a syntactically valid,
	// concrete Content-Type. When AllowedTypes is set, the type must also match
	// one of the allowed patterns; when AllowedTypes is empty, any valid type
	// is accepted.
	// Default: false
	ValidateContentType bool

	// ResponseTypeHeader is the response header name to set with the effective
	// media type. e.g. "X-App-Media-Type"
	// Default: ""
	ResponseTypeHeader string

	// ResponseTypeFunc transforms the negotiated media type into the response header value.
	// The negotiated type is either the client's requested type (if matched) or DefaultType.
	// If nil, the negotiated type is used as-is.
	//
	// Use VendorShortType to extract short identifiers from vendor types:
	//
	//    "application/vnd.app.v1+json" -> "app.v1"
	//
	// Or provide a custom function for different formatting:
	//
	//    ResponseTypeFunc: func(t string) string {
	//        return "version=" + t
	//    }
	//    // "application/vnd.app.v1+json" -> "version=application/vnd.app.v1+json"
	ResponseTypeFunc func(string) string

	// ExcludedPaths contains paths that skip media type validation.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// Cannot be used with IncludedPaths - setting both will panic.
	// Default: []
	ExcludedPaths []string

	// IncludedPaths contains paths where media type validation is explicitly applied.
	// If set, validation will only occur for paths matching these patterns.
	// Supports exact matches, prefixes (ending with /), and wildcards (ending with *).
	// If empty, validation applies to all paths (subject to ExcludedPaths).
	// Cannot be used with ExcludedPaths - setting both will panic.
	// Default: []
	IncludedPaths []string
}

// DefaultConfig returns the default values for media type configuration.
func DefaultConfig() Config {
	return Config{
		AllowedTypes:        []string{},
		DefaultType:         "",
		ValidateContentType: false,
		ResponseTypeHeader:  "",
		ResponseTypeFunc:    nil,
		ExcludedPaths:       []string{},
		IncludedPaths:       []string{},
	}
}

// withDefaults returns c with unset fields filled from the package defaults.
// Non-nil slices and maps, including empty ones, are kept so they can clear a default.
// Pointer fields keep an explicit zero value; nil pointers keep the default.
func (c Config) withDefaults() Config {
	d := DefaultConfig()
	if c.AllowedTypes != nil {
		d.AllowedTypes = slices.Clone(c.AllowedTypes)
	}
	if c.DefaultType != "" {
		d.DefaultType = c.DefaultType
	}
	if c.ValidateContentType {
		d.ValidateContentType = true
	}
	if c.ResponseTypeHeader != "" {
		d.ResponseTypeHeader = c.ResponseTypeHeader
	}
	if c.ResponseTypeFunc != nil {
		d.ResponseTypeFunc = c.ResponseTypeFunc
	}
	if c.ExcludedPaths != nil {
		d.ExcludedPaths = slices.Clone(c.ExcludedPaths)
	}
	if c.IncludedPaths != nil {
		d.IncludedPaths = slices.Clone(c.IncludedPaths)
	}
	return d
}
