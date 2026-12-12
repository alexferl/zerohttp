package prefer

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// Preference is a preference defined by RFC 7240.
type Preference string

const (
	// RespondAsync asks the server to process the request asynchronously.
	RespondAsync Preference = "respond-async"

	// Wait asks the server to wait up to the given number of seconds before
	// responding.
	Wait Preference = "wait"

	// Handling asks the server to use strict or lenient handling.
	Handling Preference = "handling"

	// Return asks the server to return a minimal response or a representation.
	Return Preference = "return"
)

// Values accepted by the handling preference.
const (
	HandlingStrict  = "strict"
	HandlingLenient = "lenient"
)

// Values accepted by the return preference.
const (
	ReturnMinimal        = "minimal"
	ReturnRepresentation = "representation"
)

// Preferences holds the preferences parsed from a Prefer header.
type Preferences struct {
	// RespondAsync is true when the respond-async preference was present.
	RespondAsync bool

	// Wait is the wait preference duration. Check HasWait before using it,
	// because a wait of zero is valid.
	Wait time.Duration

	// HasWait reports whether the wait preference was present and valid.
	HasWait bool

	// Handling is "strict" or "lenient", or empty when not present.
	Handling string

	// Return is "minimal" or "representation", or empty when not present.
	Return string

	// Unknown contains unrecognized preferences, preserving their original form.
	Unknown []string

	// Invalid contains known preferences whose value could not be parsed or
	// was not accepted, preserving their original form. Invalid preferences are
	// not set and are never written to Preference-Applied.
	Invalid []string
}

// Parse parses a Prefer header value.
func Parse(header string) Preferences {
	var p Preferences

	for _, item := range splitOutsideQuotes(header, ',') {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		name, value, _ := parseItem(item)
		switch Preference(strings.ToLower(name)) {
		case RespondAsync:
			// respond-async takes no value; a value makes the preference
			// malformed rather than silently ignored.
			if value == "" {
				p.RespondAsync = true
			} else {
				p.Invalid = append(p.Invalid, item)
			}
		case Wait:
			seconds, err := strconv.Atoi(value)
			if err == nil && seconds >= 0 {
				p.Wait = time.Duration(seconds) * time.Second
				p.HasWait = true
			} else {
				p.Invalid = append(p.Invalid, item)
			}
		case Handling:
			value = strings.ToLower(value)
			if value == HandlingStrict || value == HandlingLenient {
				p.Handling = value
			} else {
				p.Invalid = append(p.Invalid, item)
			}
		case Return:
			value = strings.ToLower(value)
			if value == ReturnMinimal || value == ReturnRepresentation {
				p.Return = value
			} else {
				p.Invalid = append(p.Invalid, item)
			}
		default:
			p.Unknown = append(p.Unknown, item)
		}
	}

	return p
}

// FromRequest parses the Prefer header values from r.
func FromRequest(r *http.Request) Preferences {
	if r == nil {
		return Preferences{}
	}
	return Parse(strings.Join(r.Header.Values(httpx.HeaderPrefer), ", "))
}

// Applied returns the Preference-Applied header value for the named
// preferences that are present and valid. Callers must name the preferences
// they actually applied. With no names it returns an empty string, so a
// response never claims a preference the server did not honor.
func (p Preferences) Applied(prefs ...Preference) string {
	var parts []string
	for _, pref := range prefs {
		switch pref {
		case RespondAsync:
			if p.RespondAsync {
				parts = append(parts, string(RespondAsync))
			}
		case Wait:
			if p.HasWait {
				seconds := int64(p.Wait / time.Second)
				parts = append(parts, string(Wait)+"="+strconv.FormatInt(seconds, 10))
			}
		case Handling:
			if p.Handling != "" {
				parts = append(parts, string(Handling)+"="+p.Handling)
			}
		case Return:
			if p.Return != "" {
				parts = append(parts, string(Return)+"="+p.Return)
			}
		}
	}

	return strings.Join(parts, ", ")
}

// Apply sets the Preference-Applied header for the named preferences that are
// present and valid. It does nothing when no preferences are named or none of
// the named preferences are present.
func Apply(w http.ResponseWriter, p Preferences, prefs ...Preference) {
	if w == nil {
		return
	}
	if value := p.Applied(prefs...); value != "" {
		w.Header().Set(httpx.HeaderPreferenceApplied, value)
	}
}

type contextKey struct{}

var preferencesKey = contextKey{}

// New creates a Prefer middleware with the provided configuration.
//
// It parses the Prefer request header and stores the result in the request
// context, where handlers can retrieve it with FromContext.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("prefer.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "Prefer")

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if c.ExcludedFunc != nil && c.ExcludedFunc(r) {
				next.ServeHTTP(w, r)
				return
			}

			if len(r.Header.Values(httpx.HeaderPrefer)) > 0 {
				p := FromRequest(r)
				r = r.WithContext(context.WithValue(r.Context(), preferencesKey, p))
			}

			next.ServeHTTP(w, r)
		})
	}
}

// FromContext returns the preferences stored in ctx by the middleware.
func FromContext(ctx context.Context) (Preferences, bool) {
	if ctx == nil {
		return Preferences{}, false
	}
	p, ok := ctx.Value(preferencesKey).(Preferences)
	return p, ok
}

func parseItem(item string) (name, value string, params []string) {
	parts := splitOutsideQuotes(item, ';')
	name, value = splitNameValue(strings.TrimSpace(parts[0]))

	for _, param := range parts[1:] {
		if param = strings.TrimSpace(param); param != "" {
			params = append(params, param)
		}
	}

	return name, value, params
}

func splitNameValue(s string) (string, string) {
	idx := indexOutsideQuotes(s, '=')
	if idx < 0 {
		return strings.TrimSpace(s), ""
	}

	name := strings.TrimSpace(s[:idx])
	value := strings.TrimSpace(s[idx+1:])
	return name, unquote(value)
}

func unquote(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}

	s = s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func splitOutsideQuotes(s string, sep byte) []string {
	var parts []string
	start := 0
	inQuotes := false

	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if inQuotes && i+1 < len(s) {
				i++
			}
		case '"':
			inQuotes = !inQuotes
		case sep:
			if !inQuotes {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}

	return append(parts, s[start:])
}

func indexOutsideQuotes(s string, target byte) int {
	inQuotes := false

	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if inQuotes && i+1 < len(s) {
				i++
			}
		case '"':
			inQuotes = !inQuotes
		case target:
			if !inQuotes {
				return i
			}
		}
	}

	return -1
}
