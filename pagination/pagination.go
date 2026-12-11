package pagination

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Request is an embeddable struct for pagination query parameters.
// Use this in your request structs to automatically bind page and per_page
// from query strings with validation.
//
// Example:
//
//	type ListRequest struct {
//	    pagination.Request
//	    Search string `query:"search"`
//	}
type Request struct {
	Page    int `query:"page" validate:"omitempty,min=1"`
	PerPage int `query:"per_page" validate:"omitempty,min=1"`
}

// Params returns pagination Params from the request values.
func (r Request) Params() Params {
	return Params(r)
}

// DefaultPerPage is the default number of items per page when not specified.
const DefaultPerPage = 25

// DefaultMaxPerPage is the maximum allowed number of items per page.
const DefaultMaxPerPage = 100

// Config holds pagination defaults. It lets a handler use different defaults
// without changing package state, so requests can run concurrently.
//
// The zero value uses DefaultPerPage and DefaultMaxPerPage.
type Config struct {
	// PerPage is the page size used when the request does not specify one.
	// Values below 1 use DefaultPerPage. MaxPerPage also caps this value.
	PerPage int

	// MaxPerPage is the upper bound for a requested page size. Values below 1
	// use DefaultMaxPerPage.
	MaxPerPage int
}

// DefaultConfig returns the package default configuration.
func DefaultConfig() Config {
	return Config{PerPage: DefaultPerPage, MaxPerPage: DefaultMaxPerPage}
}

// withDefaults fills unset fields.
func (c Config) withDefaults() Config {
	if c.PerPage < 1 {
		c.PerPage = DefaultPerPage
	}
	if c.MaxPerPage < 1 {
		c.MaxPerPage = DefaultMaxPerPage
	}
	return c
}

// Defaults returns p with the configuration defaults and limits applied.
// A page below 1 becomes 1, a per-page value below 1 becomes Config.PerPage,
// and a value above Config.MaxPerPage is capped.
func (c Config) Defaults(p Params) Params {
	c = c.withDefaults()

	if p.Page < 1 {
		p.Page = 1
	}
	if p.PerPage < 1 {
		p.PerPage = c.PerPage
	}
	if p.PerPage > c.MaxPerPage {
		p.PerPage = c.MaxPerPage
	}
	return p
}

// Offset calculates the database skip offset for the current page.
// Returns (Page-1) * PerPage, clamped to the maximum int if it would overflow.
// It applies the same defaults and limits as Defaults.
func (c Config) Offset(p Params) int {
	return offset(c.Defaults(p))
}

// LimitSkip returns perPage and offset values for database queries.
// Both values use the same defaults and limits as Defaults.
func (c Config) LimitSkip(p Params) (limit, skip int) {
	p = c.Defaults(p)
	return p.PerPage, offset(p)
}

// TotalPages calculates total pages from total items count.
// Returns at least 1 even for empty results to maintain consistent
// pagination semantics. It applies the same defaults and limits as Defaults.
func (c Config) TotalPages(p Params, total int) int {
	if total <= 0 {
		return 1
	}
	p = c.Defaults(p)

	pages := total / p.PerPage
	if total%p.PerPage != 0 {
		pages++
	}
	if pages < 1 {
		return 1
	}
	return pages
}

// Params holds pagination parameters after binding and validation.
type Params struct {
	Page    int
	PerPage int
}

// Defaults returns pagination params with defaults applied.
// If Page is less than 1, it defaults to 1.
// If PerPage is less than 1, it defaults to DefaultPerPage (25 by default).
// If PerPage is greater than DefaultMaxPerPage (100 by default), it is capped.
func (p Params) Defaults() Params {
	return DefaultConfig().Defaults(p)
}

// Offset calculates the database skip offset for the current page.
// Returns (Page-1) * PerPage, clamped to the maximum int if it would overflow.
// It applies the same minimum page and per-page defaults as Defaults.
func (p Params) Offset() int {
	return DefaultConfig().Offset(p)
}

// LimitSkip returns perPage and offset values for database queries.
// This is a convenience method that returns the common parameters
// needed for LIMIT/OFFSET style queries. It applies the same defaults and
// limits as Defaults, so limit is never zero or above the maximum.
func (p Params) LimitSkip() (limit, skip int) {
	return DefaultConfig().LimitSkip(p)
}

// TotalPages calculates total pages from total items count.
// Returns at least 1 even for empty results to maintain consistent
// pagination semantics. It applies the same defaults and limits as Defaults.
func (p Params) TotalPages(total int) int {
	return DefaultConfig().TotalPages(p, total)
}

// ResponseHeaders contains pagination header values.
type ResponseHeaders struct {
	Total      int
	TotalPages int
	Page       int
	PerPage    int
	HasPrev    bool
	HasNext    bool
	PrevPage   int
	NextPage   int
}

// Headers calculates pagination headers from params and total.
// This computes all the values needed for response headers without
// writing them, allowing inspection or modification before sending.
// It applies the same defaults and limits as Defaults, so Page and PerPage
// match the values used for TotalPages and the query.
func (p Params) Headers(total int) ResponseHeaders {
	return DefaultConfig().Headers(p, total)
}

// Headers calculates pagination headers from p and total.
func (c Config) Headers(p Params, total int) ResponseHeaders {
	p = c.Defaults(p)
	totalPages := c.TotalPages(p, total)
	headers := ResponseHeaders{
		Total:      total,
		TotalPages: totalPages,
		Page:       p.Page,
		PerPage:    p.PerPage,
	}

	if p.Page > 1 {
		headers.HasPrev = true
		headers.PrevPage = p.Page - 1
	}
	if p.Page < totalPages {
		headers.HasNext = true
		headers.NextPage = p.Page + 1
	}

	return headers
}

// WriteHeaders writes all pagination headers to the response.
// This sets X-Total, X-Total-Pages, X-Page, X-Per-Page, X-Prev-Page,
// X-Next-Page, and Link headers based on the current pagination state.
// It applies the same defaults and limits as Defaults. A nil URL skips the
// Link header instead of panicking.
func (p Params) WriteHeaders(w http.ResponseWriter, u *url.URL, total int) {
	DefaultConfig().WriteHeaders(w, u, p, total)
}

// WriteHeaders writes all pagination headers using the configuration.
func (c Config) WriteHeaders(w http.ResponseWriter, u *url.URL, p Params, total int) {
	headers := c.Headers(p, total)

	w.Header().Set(httpx.HeaderXTotal, strconv.Itoa(headers.Total))
	w.Header().Set(httpx.HeaderXTotalPages, strconv.Itoa(headers.TotalPages))
	w.Header().Set(httpx.HeaderXPage, strconv.Itoa(headers.Page))
	w.Header().Set(httpx.HeaderXPerPage, strconv.Itoa(headers.PerPage))

	if headers.HasPrev {
		w.Header().Set(httpx.HeaderXPrevPage, strconv.Itoa(headers.PrevPage))
	}
	if headers.HasNext {
		w.Header().Set(httpx.HeaderXNextPage, strconv.Itoa(headers.NextPage))
	}

	links := c.BuildLinkHeader(u, headers.Page, headers.PerPage, headers.TotalPages)
	if links != "" {
		w.Header().Set(httpx.HeaderLink, links)
	}
}

// BuildLinkHeader creates the RFC 5988 Link header for pagination.
// Returns a string with first, prev, next, and last relations as appropriate.
// The returned string is empty if u is nil or totalPages is less than 1.
func BuildLinkHeader(u *url.URL, page, perPage, totalPages int) string {
	return DefaultConfig().BuildLinkHeader(u, page, perPage, totalPages)
}

// BuildLinkHeader creates the RFC 5988 Link header using the configuration.
func (c Config) BuildLinkHeader(u *url.URL, page, perPage, totalPages int) string {
	if u == nil || totalPages < 1 {
		return ""
	}
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = c.Defaults(Params{}).PerPage
	}

	var links []string

	// First page
	first := cloneURLWithParams(u, 1, perPage)
	links = append(links, fmt.Sprintf("<%s>; rel=\"first\"", first))

	// Previous page
	if page > 1 {
		prev := cloneURLWithParams(u, page-1, perPage)
		links = append(links, fmt.Sprintf("<%s>; rel=\"prev\"", prev))
	}

	// Next page
	if page < totalPages {
		next := cloneURLWithParams(u, page+1, perPage)
		links = append(links, fmt.Sprintf("<%s>; rel=\"next\"", next))
	}

	// Last page
	last := cloneURLWithParams(u, totalPages, perPage)
	links = append(links, fmt.Sprintf("<%s>; rel=\"last\"", last))

	return strings.Join(links, ", ")
}

// offset calculates the skip offset for already normalized params.
func offset(p Params) int {
	maxInt := int(^uint(0) >> 1)
	if p.Page-1 > maxInt/p.PerPage {
		return maxInt
	}
	return (p.Page - 1) * p.PerPage
}

// cloneURLWithParams creates a URL with updated pagination params.
// Preserves all existing query parameters and updates page and per_page.
func cloneURLWithParams(original *url.URL, page, perPage int) string {
	if original == nil {
		return ""
	}
	u := &url.URL{
		Scheme: original.Scheme,
		Host:   original.Host,
		Path:   original.Path,
	}
	q := original.Query()
	q.Set("page", strconv.Itoa(page))
	q.Set("per_page", strconv.Itoa(perPage))
	u.RawQuery = q.Encode()
	return u.String()
}
