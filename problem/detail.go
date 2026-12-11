// Package problem implements RFC 9457 Problem Details responses.
//
// The root zerohttp package aliases the main types as zh.ProblemDetail,
// zh.ValidationError, zh.NewProblemDetail, and zh.NewValidationProblemDetail.
package problem

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/negotiate"
	"go.zerohttp.dev/zerohttp/v2/internal/status"
)

// Detail represents an RFC 9457 Problem Details response.
// It provides a standardized way to carry machine-readable details of errors
// in HTTP response bodies.
type Detail struct {
	// Type is a URI reference that identifies the problem type
	Type string `json:"type,omitempty"`

	// Title is a short, human-readable summary of the problem type
	Title string `json:"title"`

	// Status is the HTTP status code for this occurrence of the problem
	Status int `json:"status"`

	// Detail is a human-readable explanation specific to this occurrence of the problem
	Detail string `json:"detail,omitempty"`

	// Instance is a URI reference that identifies the specific occurrence of the problem
	Instance string `json:"instance,omitempty"`

	// Extensions contains additional problem-specific data
	Extensions map[string]any `json:"-"`
}

// NewDetail creates a new Detail with the given status code and detail message.
// The title is automatically set based on the HTTP status code.
func NewDetail(statusCode int, detail string) *Detail {
	return &Detail{
		Title:      http.StatusText(statusCode),
		Status:     statusCode,
		Detail:     detail,
		Extensions: make(map[string]any),
	}
}

// reservedMembers are the standard RFC 9457 member names. Extension fields
// cannot use them.
var reservedMembers = map[string]struct{}{
	"type":     {},
	"title":    {},
	"status":   {},
	"detail":   {},
	"instance": {},
}

// isReservedMember reports whether key is a standard RFC 9457 member name.
func isReservedMember(key string) bool {
	_, ok := reservedMembers[key]
	return ok
}

// MarshalJSON implements custom JSON marshaling to include extensions as top-level fields
func (p *Detail) MarshalJSON() ([]byte, error) {
	result := make(map[string]any, len(p.Extensions)+5)

	// Extensions cannot override the standard RFC 9457 members.
	for key, value := range p.Extensions {
		if !isReservedMember(key) {
			result[key] = value
		}
	}

	result["title"] = p.Title
	result["status"] = p.Status

	if p.Type != "" {
		result["type"] = p.Type
	}
	if p.Detail != "" {
		result["detail"] = p.Detail
	}
	if p.Instance != "" {
		result["instance"] = p.Instance
	}

	return json.Marshal(result)
}

// Set adds an extension field to the problem detail. Extension fields are
// included as top-level JSON properties. Keys that collide with the standard
// RFC 9457 members (type, title, status, detail, instance) are ignored.
func (p *Detail) Set(key string, value any) {
	if isReservedMember(key) {
		return
	}
	if p.Extensions == nil {
		p.Extensions = make(map[string]any)
	}
	p.Extensions[key] = value
}

// With adds an extension field and returns the Detail for method chaining.
func (p *Detail) With(key string, value any) *Detail {
	p.Set(key, value)
	return p
}

// Error implements the error interface so a Detail can be returned from a
// handler as an error. The detail message is preferred, then the title, then
// the HTTP status text.
func (p *Detail) Error() string {
	if p == nil {
		return "problem detail"
	}
	if p.Detail != "" {
		return p.Detail
	}
	if p.Title != "" {
		return p.Title
	}
	if text := http.StatusText(p.Status); text != "" {
		return text
	}
	return "problem detail"
}

// ProblemDetail returns the detail itself, implementing ProblemDetailer.
func (p *Detail) ProblemDetail() *Detail {
	return p
}

// Render writes the Detail as an HTTP response. The status code is validated
// and the body is encoded before any headers are written, so errors are
// returned without committing a response.
func (p *Detail) Render(w http.ResponseWriter) error {
	if err := status.Validate(p.Status); err != nil {
		return err
	}
	if !status.BodyAllowed(p.Status) {
		w.WriteHeader(p.Status)
		return nil
	}

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(p); err != nil {
		return err
	}

	w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON)
	w.WriteHeader(p.Status)
	_, err := w.Write(buf.Bytes())
	return err
}

// RenderAuto writes the Detail as an HTTP response, automatically selecting the
// content type based on the Accept header. Returns JSON if the client accepts
// application/json, application/problem+json, or a vendor +json type;
// otherwise returns plain text.
func (p *Detail) RenderAuto(w http.ResponseWriter, r *http.Request) error {
	if AcceptsJSON(r) {
		return p.Render(w)
	}

	if err := status.Validate(p.Status); err != nil {
		return err
	}
	if !status.BodyAllowed(p.Status) {
		w.WriteHeader(p.Status)
		return nil
	}

	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlainCharset)
	w.WriteHeader(p.Status)
	text := p.Detail
	if text == "" {
		text = p.Title
	}
	if text != "" {
		_, _ = w.Write([]byte(text + "\n"))
	}
	return nil
}

// ValidationError represents a single validation error with optional field location information
type ValidationError struct {
	// Detail describes what went wrong with the validation
	Detail string `json:"detail"`

	// Pointer is a JSON Pointer (RFC 6901) to the field that failed validation
	Pointer string `json:"pointer,omitempty"`

	// Field is the name of the field that failed validation (alternative to Pointer)
	Field string `json:"field,omitempty"`
}

// NewValidationDetail creates a problem detail for validation errors (HTTP 422).
// It accepts any slice type for errors, allowing custom validation error structures.
// The errors are added as an "errors" extension field.
func NewValidationDetail[T any](detail string, errors []T) *Detail {
	problem := NewDetail(http.StatusUnprocessableEntity, detail)
	problem.Set("errors", errors)
	return problem
}

// AcceptsJSON checks if the client accepts JSON responses based on the Accept
// header. It returns true when the header includes application/json,
// application/problem+json, a vendor type with a +json suffix, an
// application/* or application/*+json range, or */*.
//
// Matching is case-insensitive and uses quality values. The most specific
// matching range wins, so an explicit application/json;q=0 refusal overrides a
// */* wildcard. When no Accept header is present, or when it contains no
// parseable media ranges, JSON is the default.
func AcceptsJSON(r *http.Request) bool {
	values := r.Header.Values(httpx.HeaderAccept)
	if len(values) == 0 {
		return true
	}

	entries := negotiate.Parse(values)
	if len(entries) == 0 {
		// The header had no parseable media ranges; treat it as absent.
		return true
	}

	jsonQ := jsonQuality(entries)
	htmlQ, _ := negotiate.Quality(entries, httpx.MIMETextHTML)

	if jsonQ <= 0 {
		return false
	}
	// Prefer JSON ties, matching the framework default.
	return jsonQ >= htmlQ
}

// jsonQuality returns the best quality at which the client accepts JSON.
//
// application/json and application/problem+json are treated as one JSON
// family. An explicit refusal of either type at q=0 overrides a wildcard,
// matching the framework's documented behavior, while an explicit positive
// quality wins over wildcards. When neither type is named explicitly, vendor
// +json types, application/*+json, application/*, and */* all accept JSON.
func jsonQuality(entries []negotiate.Entry) float64 {
	var (
		exactJSON         float64
		exactProblem      float64
		exactFound        bool
		vendor            float64
		vendorRange       float64
		typeWildcard      float64
		typeWildcardFound bool
		anyWildcard       float64
	)

	for _, entry := range entries {
		mediaType, subtype, ok := strings.Cut(entry.MediaType, "/")
		if !ok {
			continue
		}

		switch {
		case mediaType == "application" && subtype == "json":
			exactJSON = max(exactJSON, entry.Q)
			exactFound = true
		case mediaType == "application" && subtype == "problem+json":
			exactProblem = max(exactProblem, entry.Q)
			exactFound = true
		case mediaType == "application" && subtype == "*+json":
			vendorRange = max(vendorRange, entry.Q)
		case mediaType == "application" && subtype == "*":
			typeWildcard = max(typeWildcard, entry.Q)
			typeWildcardFound = true
		case mediaType == "application" && strings.HasSuffix(subtype, "+json"):
			vendor = max(vendor, entry.Q)
		case mediaType == "*" && subtype == "*":
			anyWildcard = max(anyWildcard, entry.Q)
		}
	}

	if exactFound {
		q := max(exactJSON, exactProblem)
		if q > 0 {
			return max(q, vendor, vendorRange)
		}
		// Both or either JSON types were explicitly refused. Wildcards do
		// not override the refusal, but a positive vendor type still shows
		// that the client accepts JSON.
		return max(vendor, vendorRange)
	}

	if typeWildcardFound {
		// application/* is more specific than */*, so its refusal or quality
		// applies to every application type.
		return max(vendor, vendorRange, typeWildcard)
	}

	return max(vendor, vendorRange, anyWildcard)
}
