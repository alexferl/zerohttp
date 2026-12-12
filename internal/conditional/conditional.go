// Package conditional evaluates HTTP conditional request headers (RFC 9110).
package conditional

import (
	"net/http"
	"strings"
	"time"
)

// ETagMatches reports whether an If-None-Match condition matches etag using
// the weak comparison. The wildcard matches any current representation.
func ETagMatches(ifNoneMatch, etag string) bool {
	if ifNoneMatch == "*" {
		return true
	}

	for _, candidate := range SplitETags(ifNoneMatch) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		switch {
		case strings.HasPrefix(candidate, "W/") && strings.HasPrefix(etag, "W/"):
			if candidate == etag {
				return true
			}
		case strings.HasPrefix(candidate, "W/"):
			if candidate[2:] == etag {
				return true
			}
		case strings.HasPrefix(etag, "W/"):
			if candidate == etag[2:] {
				return true
			}
		default:
			if candidate == etag {
				return true
			}
		}
	}
	return false
}

// StrongMatch reports whether an If-Match or If-Range condition contains etag
// using the strong comparison. Weak validators never match.
func StrongMatch(condition, etag string) bool {
	if etag == "" || strings.HasPrefix(etag, "W/") {
		return false
	}
	for _, candidate := range SplitETags(condition) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || strings.HasPrefix(candidate, "W/") {
			continue
		}
		if candidate == etag {
			return true
		}
	}
	return false
}

// NotModified evaluates If-None-Match and If-Modified-Since. If-None-Match
// takes precedence.
func NotModified(ifNoneMatch, ifModifiedSince, etag string, lastModified time.Time) bool {
	if ifNoneMatch != "" {
		return etag != "" && ETagMatches(ifNoneMatch, etag)
	}

	if ifModifiedSince == "" {
		return false
	}
	parsed, err := http.ParseTime(ifModifiedSince)
	if err != nil {
		return false
	}
	return !lastModified.IsZero() && !lastModified.After(parsed)
}

// PreconditionsSatisfied evaluates If-Match and If-Unmodified-Since.
// If-Match takes precedence and uses the strong comparison.
func PreconditionsSatisfied(ifMatch, ifUnmodifiedSince, etag string, lastModified time.Time) bool {
	if ifMatch != "" {
		if ifMatch == "*" {
			return true
		}
		return StrongMatch(ifMatch, etag)
	}

	if ifUnmodifiedSince == "" {
		return true
	}
	parsed, err := http.ParseTime(ifUnmodifiedSince)
	if err != nil {
		return true
	}
	return lastModified.IsZero() || !lastModified.After(parsed)
}

// SplitETags splits a comma-separated entity-tag list, ignoring commas inside
// quoted opaque tags.
func SplitETags(value string) []string {
	var (
		parts   []string
		current strings.Builder
		quoted  bool
	)
	for _, r := range value {
		switch r {
		case '"':
			quoted = !quoted
			current.WriteRune(r)
		case ',':
			if quoted {
				current.WriteRune(r)
				continue
			}
			parts = append(parts, current.String())
			current.Reset()
		default:
			current.WriteRune(r)
		}
	}
	return append(parts, current.String())
}
