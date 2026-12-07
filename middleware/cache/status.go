package cache

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alexferl/zerohttp/httpx"
)

// DefaultCacheName is the cache identifier used in [CacheStatus] when Name is
// empty.
const DefaultCacheName = "zerohttp"

// cacheStatusDetailRequestMaxStale is the RFC 9211 detail reported when a
// stale response was served because the request allowed it.
const cacheStatusDetailRequestMaxStale = "request-" + httpx.CacheControlMaxStale

// CacheStatus is one member of an RFC 9211 Cache-Status header.
//
// Set Hit for responses served from the cache, or Fwd to describe why the
// request was forwarded. The two are mutually exclusive. TTL is optional; a
// negative value means the response is stale. Detail carries
// implementation-specific information, for example
// "stale-while-revalidate".
type CacheStatus struct {
	// Name identifies the cache. Defaults to [DefaultCacheName].
	Name string

	// Hit reports that the cache served the response itself.
	Hit bool

	// Fwd reports why the request was forwarded to the next hop, such as
	// "miss", "bypass", "method", "stale", or "request".
	Fwd string

	// FwdStatus is the status code returned by the next hop. It is only
	// meaningful when Fwd is set.
	FwdStatus int

	// Stored reports that the cache stored the forwarded response.
	Stored bool

	// TTL is the remaining freshness lifetime, or a negative duration for a
	// stale response.
	TTL *time.Duration

	// Detail carries additional information about the outcome.
	Detail string
}

// legacyCacheStatus maps an RFC 9211 status to the legacy X-Cache value. It
// returns an empty string for outcomes that historically had no header, such
// as bypassed requests.
func legacyCacheStatus(status CacheStatus) string {
	switch {
	case status.TTL != nil && *status.TTL < 0:
		return httpx.XCacheStale
	case status.FwdStatus == http.StatusNotModified && status.Fwd != "":
		return httpx.XCacheHit
	case status.Hit:
		return httpx.XCacheHit
	case status.Fwd == "miss", status.Fwd == "stale", status.Fwd == "request":
		return httpx.XCacheMiss
	}
	return ""
}

// StaleTTL converts how long a response has been stale into the negative ttl
// reported by [CacheStatus]. It returns at least -1s so stale responses are
// unambiguous.
func StaleTTL(staleAge time.Duration) time.Duration {
	ttl := -staleAge
	if ttl > -time.Second {
		ttl = -time.Second
	}
	return ttl
}

// String formats the status as an RFC 9211 Cache-Status member.
func (s CacheStatus) String() string {
	name := s.Name
	if !isToken(name) {
		name = DefaultCacheName
	}

	params := make([]string, 0, 6)
	params = append(params, name)
	if s.Hit {
		params = append(params, "hit")
	}
	if s.Fwd != "" {
		params = append(params, "fwd="+s.Fwd)
	}
	if s.FwdStatus != 0 {
		params = append(params, fmt.Sprintf("fwd-status=%d", s.FwdStatus))
	}
	if s.Stored {
		params = append(params, "stored")
	}
	if s.TTL != nil {
		seconds := int64(*s.TTL / time.Second)
		// Stale is signalled by a negative ttl, so keep a negative sub-second
		// duration from truncating to zero.
		if *s.TTL < 0 && seconds == 0 {
			seconds = -1
		}
		params = append(params, fmt.Sprintf("ttl=%d", seconds))
	}
	if s.Detail != "" {
		params = append(params, "detail="+formatDetail(s.Detail))
	}
	return strings.Join(params, "; ")
}

// formatDetail formats a detail parameter as a Structured Fields token or
// string, quoting it when it is not a valid token.
func formatDetail(value string) string {
	if isToken(value) {
		return value
	}
	return strconv.Quote(value)
}

// isToken reports whether value is a Structured Fields token.
func isToken(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		if i == 0 {
			if !isAlpha(r) && r != '*' {
				return false
			}
			continue
		}
		if !isTChar(r) && r != ':' && r != '/' {
			return false
		}
	}
	return true
}

func isAlpha(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func isTChar(r rune) bool {
	if isAlpha(r) || r >= '0' && r <= '9' {
		return true
	}
	return strings.ContainsRune("!#$%&'*+-.^_`|~", r)
}
