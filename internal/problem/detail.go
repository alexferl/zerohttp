package problem

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/internal/status"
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

	// Detail is a human-readable explanation specific to this occurrence
	Detail string `json:"detail,omitempty"`

	// Instance is a URI reference that identifies the specific occurrence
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
// application/json or application/problem+json; otherwise returns plain text.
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

// AcceptsJSON checks if the client accepts JSON responses based on the Accept header.
// Returns true if the Accept header includes application/json, application/problem+json,
// or any vendor media type with +json suffix (e.g., application/vnd.api.v1+json).
// Explicit q=0 refusals (e.g., "application/json;q=0, */*") are respected per RFC 7231.
func AcceptsJSON(r *http.Request) bool {
	accept := r.Header.Get(httpx.HeaderAccept)
	if accept == "" {
		return true // Default to JSON when no Accept header is present
	}

	// Parse explicit types only (no wildcard expansion)
	jsonQ, jsonExplicit := parseAcceptQualityExact(accept, httpx.MIMEApplicationJSON, httpx.MIMEApplicationProblemJSON)
	// Also check for vendor JSON media types (e.g., application/vnd.api.v1+json)
	vendorJsonQ, vendorJsonExplicit := parseAcceptVendorJSON(accept)
	if vendorJsonQ > jsonQ {
		jsonQ = vendorJsonQ
	}
	if vendorJsonExplicit {
		jsonExplicit = true
	}

	htmlQ, _ := parseAcceptQualityExact(accept, httpx.MIMETextHTML)
	// Parse wildcards separately
	wildcardQ := parseWildcardQuality(accept)

	// Explicit HTML preference wins over explicit JSON
	if htmlQ > jsonQ {
		return false
	}
	// Explicit JSON listed with positive quality and not outranked
	if jsonQ > 0 {
		return true
	}
	// Only use wildcard if JSON was never explicitly mentioned (not even as q=0 refusal)
	return !jsonExplicit && wildcardQ > 0 && htmlQ < wildcardQ
}

// parseAcceptQualityExact parses the Accept header and returns the highest quality value
// for any of the specified media types, using exact matching only (no wildcards).
// Returns the max quality and a boolean indicating if any of the types were explicitly present.
func parseAcceptQualityExact(accept string, mediaTypes ...string) (q float64, found bool) {
	maxQ := 0.0
	wasFound := false

	eachAcceptEntry(accept, func(mediaType string, quality float64) {
		// Skip wildcards - type/* wildcards are silently dropped (intentional limitation)
		if mediaType == "*/*" || strings.HasSuffix(mediaType, "/*") {
			return
		}

		for _, mt := range mediaTypes {
			if mediaType == mt {
				wasFound = true
				if quality > maxQ {
					maxQ = quality
				}
			}
		}
	})

	return maxQ, wasFound
}

// parseAcceptVendorJSON parses the Accept header for vendor JSON media types
// (e.g., application/vnd.api.v1+json) and returns the highest quality value.
// Also returns true if any vendor JSON type was explicitly present.
func parseAcceptVendorJSON(accept string) (q float64, found bool) {
	maxQ := 0.0
	wasFound := false

	eachAcceptEntry(accept, func(mediaType string, quality float64) {
		// Check for vendor JSON media types: application/*+json
		if strings.HasPrefix(mediaType, "application/") && strings.HasSuffix(mediaType, "+json") {
			wasFound = true
			if quality > maxQ {
				maxQ = quality
			}
		}
	})

	return maxQ, wasFound
}

// parseWildcardQuality parses the Accept header and returns the highest quality value
// for */* wildcard entries only.
func parseWildcardQuality(accept string) float64 {
	maxQ := 0.0

	eachAcceptEntry(accept, func(mediaType string, quality float64) {
		// Only match */*
		if mediaType == "*/*" && quality > maxQ {
			maxQ = quality
		}
	})

	return maxQ
}

// eachAcceptEntry iterates over each entry in an Accept header, yielding the media type
// and quality value (default 1.0) for each.
func eachAcceptEntry(accept string, fn func(mediaType string, q float64)) {
	for r := range strings.SplitSeq(accept, ",") {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}

		parts := strings.Split(r, ";")
		mediaType := strings.TrimSpace(parts[0])

		q := 1.0
		for _, p := range parts[1:] {
			p = strings.TrimSpace(p)
			if prefix, ok := strings.CutPrefix(p, "q="); ok {
				if qv, err := parseQuality(prefix); err == nil {
					q = qv
				}
				break
			}
		}

		fn(mediaType, q)
	}
}

// parseQuality parses a quality value string, returning an error if invalid.
func parseQuality(s string) (float64, error) {
	q, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil {
		return 0, err
	}
	if q < 0 || q > 1 {
		return 0, strconv.ErrRange
	}
	return q, nil
}
