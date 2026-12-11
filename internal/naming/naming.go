// Package naming provides the canonical field name conversion used by request
// binding and validation.
package naming

import "strings"

// SnakeCase converts a Go field name to snake_case. It is the fallback used
// when a field has no explicit json, form, query, or path tag.
//
// Consecutive capitals are separated individually (UserID becomes user_i_d)
// so the result is stable and independent of dictionary knowledge. Fields that
// need a different wire name should use a struct tag.
func SnakeCase(s string) string {
	var result strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			result.WriteByte('_')
		}
		result.WriteRune(r)
	}
	return strings.ToLower(result.String())
}
