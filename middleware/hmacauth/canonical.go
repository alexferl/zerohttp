package hmacauth

import (
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
)

// canonicalHeader is one signed header in canonical form.
type canonicalHeader struct {
	name  string
	value string
}

// credentialString binds the access key ID and credential timestamp into the
// canonical request. Both values come from the Authorization header or the
// presigned URL credential, so changing either invalidates the signature.
func credentialString(accessKeyID string, timestamp time.Time) string {
	return accessKeyID + "/" + timestamp.Format(time.RFC3339)
}

// canonicalHeaders resolves the values for the signed header names. For
// presigned URLs, the credential timestamp replaces the timestamp header,
// because the timestamp is carried in the URL credential rather than a header.
func canonicalHeaders(r *http.Request, headerNames []string, timestampHeader string, credentialTimestamp time.Time) []canonicalHeader {
	headers := make([]canonicalHeader, 0, len(headerNames))
	timestampHeader = strings.ToLower(strings.TrimSpace(timestampHeader))

	for _, raw := range headerNames {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}

		var value string
		switch {
		case name == "host":
			value = r.Host
		case !credentialTimestamp.IsZero() && name == timestampHeader:
			value = credentialTimestamp.Format(time.RFC3339)
		default:
			value = r.Header.Get(name)
		}

		headers = append(headers, canonicalHeader{
			name:  name,
			value: strings.TrimSpace(value),
		})
	}

	return headers
}

// buildCanonicalRequest builds the canonical request shared by the signer and
// the verifier. The escaped path is written as-is, so an encoded slash keeps a
// distinct signature from the decoded path. The credential line binds the
// access key ID and timestamp, and every signed header is included by name and
// value.
func buildCanonicalRequest(r *http.Request, query url.Values, credential string, headers []canonicalHeader, bodyHash string) string {
	queryString := buildCanonicalQueryString(query)
	path := mwutil.EscapedPath(r)

	var b strings.Builder
	b.Grow(len(r.Method) + len(path) + len(queryString) + len(credential) + len(bodyHash) + 8)

	b.WriteString(strings.ToUpper(r.Method))
	b.WriteByte('\n')
	b.WriteString(path)
	b.WriteByte('\n')
	b.WriteString(queryString)
	b.WriteByte('\n')
	b.WriteString(credential)
	b.WriteByte('\n')

	for _, header := range headers {
		b.WriteString(header.name)
		b.WriteByte(':')
		b.WriteString(header.value)
		b.WriteByte('\n')
	}

	b.WriteByte('\n')
	b.WriteString(bodyHash)

	return b.String()
}

// buildCanonicalQueryString builds the canonical query string (sorted by key).
func buildCanonicalQueryString(values url.Values) string {
	if len(values) == 0 {
		return ""
	}

	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		vals := values[k]
		sort.Strings(vals)
		for _, v := range vals {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}

	return strings.Join(parts, "&")
}

// validateRequiredHeaders verifies that every required header is present and
// covered by the signed-header list. For presigned URLs, the timestamp header
// is satisfied by the credential timestamp, which is bound by the canonical
// credential line.
func validateRequiredHeaders(
	r *http.Request,
	requiredHeaders []string,
	signedHeaders []string,
	timestampHeader string,
	presigned bool,
) *AuthError {
	signed := make(map[string]bool, len(signedHeaders))
	for _, header := range signedHeaders {
		signed[strings.ToLower(strings.TrimSpace(header))] = true
	}

	timestampHeader = strings.ToLower(strings.TrimSpace(timestampHeader))
	for _, raw := range requiredHeaders {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}

		if name == "host" {
			if r.Host == "" {
				return requiredHeaderError(name, "missing")
			}
			if !signed[name] {
				return requiredHeaderError(name, "not signed")
			}
			continue
		}

		if presigned && name == timestampHeader {
			// The credential timestamp is bound by the canonical credential line.
			continue
		}

		if r.Header.Get(name) == "" {
			return requiredHeaderError(name, "missing")
		}
		if !signed[name] {
			return requiredHeaderError(name, "not signed")
		}
	}

	return nil
}

func requiredHeaderError(name, reason string) *AuthError {
	return &AuthError{
		Type:   errMissingHeader.Type,
		Title:  errMissingHeader.Title,
		Status: errMissingHeader.Status,
		Detail: "Required header " + reason + ": " + name,
	}
}

// validateOptionalHeaders verifies that configured optional headers are covered
// by the signature when the request includes them. A header that is absent does
// not need to be signed, which lets clients omit optional headers they do not
// send.
func validateOptionalHeaders(r *http.Request, optionalHeaders, signedHeaders []string) *AuthError {
	if len(optionalHeaders) == 0 {
		return nil
	}

	signed := make(map[string]bool, len(signedHeaders))
	for _, header := range signedHeaders {
		signed[strings.ToLower(strings.TrimSpace(header))] = true
	}

	for _, name := range optionalHeaders {
		present := r.Header.Get(name) != ""
		if name == "host" {
			present = r.Host != ""
		}
		if present && !signed[name] {
			return &AuthError{
				Type:   errUnsignedHeader.Type,
				Title:  errUnsignedHeader.Title,
				Status: errUnsignedHeader.Status,
				Detail: "Header present but not signed: " + name,
			}
		}
	}

	return nil
}
