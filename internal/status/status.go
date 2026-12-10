// Package status validates HTTP status codes used by response renderers.
package status

import (
	"fmt"
	"net/http"
)

// Validate returns an error when code is not a valid HTTP status code.
// Response writers panic on codes outside 100-599, so renderers validate the
// code before writing any headers.
func Validate(code int) error {
	if code < 100 || code > 599 {
		return fmt.Errorf("invalid HTTP status code %d", code)
	}
	return nil
}

// BodyAllowed reports whether a response with code may include a body.
// Informational responses, 204 No Content, 205 Reset Content, and 304 Not
// Modified must not carry one.
func BodyAllowed(code int) bool {
	switch {
	case code >= 100 && code <= 199:
		return false
	case code == http.StatusNoContent:
		return false
	case code == http.StatusResetContent:
		return false
	case code == http.StatusNotModified:
		return false
	}
	return true
}
