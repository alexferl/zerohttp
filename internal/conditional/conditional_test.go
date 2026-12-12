package conditional

import (
	"net/http"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETagMatches(t *testing.T) {
	tests := []struct {
		name        string
		ifNoneMatch string
		etag        string
		want        bool
	}{
		{"exact", `"abc"`, `"abc"`, true},
		{"different", `"abc"`, `"def"`, false},
		{"wildcard", "*", `"abc"`, true},
		{"weak client strong server", `W/"abc"`, `"abc"`, true},
		{"strong client weak server", `"abc"`, `W/"abc"`, true},
		{"both weak", `W/"abc"`, `W/"abc"`, true},
		{"list", `"a", "abc"`, `"abc"`, true},
		{"quoted comma", `"a,b"`, `"a,b"`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, ETagMatches(tt.ifNoneMatch, tt.etag))
		})
	}
}

func TestStrongMatch(t *testing.T) {
	tests := []struct {
		name      string
		condition string
		etag      string
		want      bool
	}{
		{"exact", `"abc"`, `"abc"`, true},
		{"list", `"a", "abc"`, `"abc"`, true},
		{"weak candidate ignored", `W/"abc"`, `"abc"`, false},
		{"weak etag never matches", `"abc"`, `W/"abc"`, false},
		{"empty etag", `"abc"`, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, StrongMatch(tt.condition, tt.etag))
		})
	}
}

func TestNotModified(t *testing.T) {
	lastModified := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	formatted := lastModified.Format(http.TimeFormat)

	zhtest.AssertTrue(t, NotModified(`"abc"`, "", `"abc"`, lastModified))
	// If-None-Match takes precedence over If-Modified-Since.
	zhtest.AssertFalse(t, NotModified(`"def"`, formatted, `"abc"`, lastModified))
	zhtest.AssertTrue(t, NotModified("", formatted, `"abc"`, lastModified))
	zhtest.AssertFalse(t, NotModified("", "not a date", `"abc"`, lastModified))
	zhtest.AssertFalse(t, NotModified("", formatted, `"abc"`, time.Time{}))
	zhtest.AssertFalse(t, NotModified("", "", `"abc"`, lastModified))
}

func TestPreconditionsSatisfied(t *testing.T) {
	lastModified := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	formatted := lastModified.Format(http.TimeFormat)

	zhtest.AssertTrue(t, PreconditionsSatisfied("", "", `"abc"`, lastModified))
	zhtest.AssertTrue(t, PreconditionsSatisfied("*", "", `"abc"`, lastModified))
	zhtest.AssertTrue(t, PreconditionsSatisfied(`"abc"`, "", `"abc"`, lastModified))
	zhtest.AssertFalse(t, PreconditionsSatisfied(`"def"`, "", `"abc"`, lastModified))
	zhtest.AssertFalse(t, PreconditionsSatisfied(`W/"abc"`, "", `"abc"`, lastModified))
	// If-Match takes precedence over If-Unmodified-Since.
	zhtest.AssertFalse(t, PreconditionsSatisfied(`"def"`, formatted, `"abc"`, lastModified))
	zhtest.AssertTrue(t, PreconditionsSatisfied("", formatted, `"abc"`, lastModified))
	zhtest.AssertTrue(t, PreconditionsSatisfied("", "not a date", `"abc"`, lastModified))
	zhtest.AssertTrue(t, PreconditionsSatisfied("", formatted, `"abc"`, time.Time{}))
}
