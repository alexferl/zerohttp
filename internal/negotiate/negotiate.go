// Package negotiate parses HTTP Accept headers and matches media types against
// server-side patterns. It is the single parser and matcher used by content
// negotiation in zerohttp.
package negotiate

import (
	"math"
	"mime"
	"strconv"
	"strings"
)

// Entry is one parsed media range from an Accept header.
type Entry struct {
	// MediaType is the lowercased media range without parameters, for example
	// "application/json", "application/*", or "*/*".
	MediaType string

	// Q is the quality value. An explicit q=0 is retained so callers can honor
	// refusals; callers that only need acceptable ranges should filter Q > 0.
	Q float64

	// Index is the position of the entry across all parsed header values,
	// starting at zero.
	Index int
}

// Parse parses Accept header values into entries. It handles quoted commas,
// uses mime.ParseMediaType so media types are lowercased and parameters are
// removed, and drops malformed entries and invalid quality values. Quality
// values above 1 are clamped to 1; negative and non-finite values are invalid.
func Parse(values []string) []Entry {
	var entries []Entry

	for _, value := range values {
		for _, part := range split(value) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}

			mediaType, params, err := mime.ParseMediaType(part)
			if err != nil {
				continue
			}

			q := 1.0
			if raw, ok := params["q"]; ok {
				q, err = strconv.ParseFloat(strings.TrimSpace(raw), 64)
				if err != nil || math.IsNaN(q) || math.IsInf(q, 0) || q < 0 {
					continue
				}
				if q > 1 {
					q = 1
				}
			}

			entries = append(entries, Entry{
				MediaType: mediaType,
				Q:         q,
				Index:     len(entries),
			})
		}
	}

	return entries
}

// ParseHeader parses a single Accept header value.
func ParseHeader(value string) []Entry {
	return Parse([]string{value})
}

// Quality returns the effective quality for mediaType from the parsed entries.
// The most specific matching range wins: an exact type beats a type wildcard
// such as "application/*" or "application/*+json", which beats "*/*". Among
// equally specific ranges the highest quality wins. found reports whether any
// range matched. A returned quality of zero means the representation was
// explicitly refused or not mentioned.
func Quality(entries []Entry, mediaType string) (q float64, found bool) {
	targetType, targetSubtype, ok := strings.Cut(strings.ToLower(mediaType), "/")
	if !ok {
		return 0, false
	}

	bestSpecificity := 0
	for _, entry := range entries {
		specificity, matches := match(entry.MediaType, targetType, targetSubtype)
		if !matches {
			continue
		}
		if specificity > bestSpecificity || (specificity == bestSpecificity && entry.Q > q) {
			q = entry.Q
			found = true
			bestSpecificity = specificity
		}
	}
	return q, found
}

// match reports how specifically an Accept media range matches a target media
// type. A higher value is more specific. Zero means no match.
func match(rangeType, targetType, targetSubtype string) (int, bool) {
	patternType, patternSubtype, ok := strings.Cut(rangeType, "/")
	if !ok {
		return 0, false
	}

	if patternType == "*" {
		if patternSubtype == "*" {
			return 1, true
		}
		// "*/subtype" is not a valid media range.
		return 0, false
	}
	if patternType != targetType {
		return 0, false
	}

	switch {
	case patternSubtype == "*":
		return 2, true
	case strings.HasPrefix(patternSubtype, "*+"):
		// Suffix wildcard such as "application/*+json".
		if strings.HasSuffix(targetSubtype, patternSubtype[1:]) {
			return 2, true
		}
		return 0, false
	case patternSubtype == targetSubtype:
		return 3, true
	default:
		return 0, false
	}
}

// Match reports whether the concrete media type mediaType matches a server-side
// media type pattern. Both values are lowercased and trimmed. A pattern can be
// an exact media type, contain "*" wildcards in the type or subtype (for
// example "application/*", "application/*+json", or
// "application/vnd.company.*+json"), or be "*/*". An empty pattern matches only
// an empty media type.
//
// Match is meant for patterns configured by the server. Use [Quality] to
// resolve a client's Accept ranges, where q-values and range specificity
// matter.
func Match(pattern, mediaType string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if pattern == "" {
		return mediaType == ""
	}

	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return mediaType == pattern
	}

	// The first part is a literal prefix.
	if !strings.HasPrefix(mediaType, parts[0]) {
		return false
	}
	remaining := mediaType[len(parts[0]):]

	// Match middle literals greedily and anchor the final part at the end.
	for i := 1; i < len(parts); i++ {
		part := parts[i]
		if i == len(parts)-1 {
			return strings.HasSuffix(remaining, part)
		}
		if part == "" {
			continue
		}
		idx := strings.Index(remaining, part)
		if idx < 0 {
			return false
		}
		remaining = remaining[idx+len(part):]
	}
	return true
}

// Split splits an Accept header value on commas, ignoring commas inside quoted
// parameter values.
func Split(value string) []string {
	return split(value)
}

func split(value string) []string {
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
	parts = append(parts, current.String())
	return parts
}
