// Package earlyhints provides helpers for sending HTTP 103 Early Hints responses.
//
// Early Hints let a server tell the client about resources it will need before
// the final response is ready, so the client can start fetching them. Browsers
// typically use the Link header with rel="preload" to fetch assets earlier.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/earlyhints"
//
//	func handler(w http.ResponseWriter, r *http.Request) error {
//	    earlyhints.Send(w,
//	        `</styles.css>; rel="preload"; as="style"`,
//	        `</app.js>; rel="preload"; as="script"`,
//	    )
//
//	    // ... build the response ...
//	    return zh.Render.JSON(w, http.StatusOK, data)
//	}
//
// Use SendLinks for a typed form:
//
//	earlyhints.SendLinks(w,
//	    earlyhints.Link{URI: "/styles.css", Rel: "preload", Params: []string{`as="style"`}},
//	)
//
// # Headers on the final response
//
// Per RFC 8297 the headers set for the informational response are not cleared
// for the final response, so the Link headers remain visible there. This is
// allowed and can be useful, but it means the final response also advertises
// the preloads.
//
// # Middleware
//
// The framework's first-party middleware forwards 1xx responses immediately,
// so Early Hints work with the default stack. Third-party middleware with its
// own response writer may treat 103 as the final status; verify such middleware
// on routes that send Early Hints.
package earlyhints

import (
	"net/http"
	"strings"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Link is a Link header value used for an early hint.
type Link struct {
	// URI is the target of the link.
	URI string

	// Rel is the link relation, for example "preload" or "preconnect".
	Rel string

	// Params contains additional link parameters, for example `as="style"`.
	Params []string
}

// String returns the Link header value. URI characters that could terminate
// the URI reference are percent-encoded, and quoted values are escaped, so
// caller-controlled values cannot inject another header.
func (l Link) String() string {
	var b strings.Builder
	b.WriteString("<")
	b.WriteString(sanitizeLinkURI(l.URI))
	b.WriteString(">")

	if l.Rel != "" {
		b.WriteString(`; rel="`)
		b.WriteString(sanitizeQuotedValue(l.Rel))
		b.WriteString(`"`)
	}

	for _, param := range l.Params {
		if param == "" {
			continue
		}
		b.WriteString("; ")
		b.WriteString(sanitizeHeaderValue(param))
	}

	return b.String()
}

// sanitizeLinkURI percent-encodes characters that could end the URI reference
// or start a new header line.
func sanitizeLinkURI(uri string) string {
	return strings.NewReplacer(
		"\r", "%0D",
		"\n", "%0A",
		"<", "%3C",
		">", "%3E",
		" ", "%20",
	).Replace(uri)
}

// sanitizeQuotedValue removes control characters and escapes a quoted-string
// value.
func sanitizeQuotedValue(value string) string {
	value = sanitizeHeaderValue(value)
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	return value
}

// sanitizeHeaderValue replaces line breaks that could inject a header.
func sanitizeHeaderValue(value string) string {
	value = strings.ReplaceAll(value, "\r\n", " ")
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return value
}

// Send writes a 103 Early Hints response with the given Link header values.
// Empty values are ignored. Send does nothing when links is empty.
func Send(w http.ResponseWriter, links ...string) {
	send(w, links)
}

// SendLinks writes a 103 Early Hints response with the given links.
func SendLinks(w http.ResponseWriter, links ...Link) {
	values := make([]string, 0, len(links))
	for _, link := range links {
		if link.URI == "" {
			continue
		}
		values = append(values, link.String())
	}
	send(w, values)
}

func send(w http.ResponseWriter, links []string) {
	if w == nil {
		return
	}

	added := false
	for _, link := range links {
		link = sanitizeHeaderValue(link)
		if link != "" {
			w.Header().Add(httpx.HeaderLink, link)
			added = true
		}
	}

	if added {
		w.WriteHeader(http.StatusEarlyHints)
	}
}
