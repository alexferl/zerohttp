package negotiate

import (
	"testing"

	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name   string
		values []string
		want   []Entry
	}{
		{
			name:   "empty",
			values: nil,
			want:   nil,
		},
		{
			name:   "single",
			values: []string{"application/json"},
			want:   []Entry{{MediaType: "application/json", Q: 1}},
		},
		{
			name:   "lowercases and strips parameters",
			values: []string{"Application/JSON; charset=utf-8"},
			want:   []Entry{{MediaType: "application/json", Q: 1}},
		},
		{
			name:   "quality",
			values: []string{"application/json;q=0.8, text/html;q=0.9"},
			want: []Entry{
				{MediaType: "application/json", Q: 0.8},
				{MediaType: "text/html", Q: 0.9, Index: 1},
			},
		},
		{
			name:   "quality zero is retained",
			values: []string{"application/json;q=0"},
			want:   []Entry{{MediaType: "application/json", Q: 0}},
		},
		{
			name:   "quality above one is clamped",
			values: []string{"application/json;q=1.5"},
			want:   []Entry{{MediaType: "application/json", Q: 1}},
		},
		{
			name:   "invalid quality is dropped",
			values: []string{"application/json;q=invalid, text/html"},
			want:   []Entry{{MediaType: "text/html", Q: 1}},
		},
		{
			name:   "negative quality is dropped",
			values: []string{"application/json;q=-0.5, text/html"},
			want:   []Entry{{MediaType: "text/html", Q: 1}},
		},
		{
			name:   "non-finite quality is dropped",
			values: []string{"application/json;q=NaN, text/html"},
			want:   []Entry{{MediaType: "text/html", Q: 1}},
		},
		{
			name:   "quoted comma",
			values: []string{`text/html;foo="a,b", application/json`},
			want: []Entry{
				{MediaType: "text/html", Q: 1},
				{MediaType: "application/json", Q: 1, Index: 1},
			},
		},
		{
			name:   "multiple header values",
			values: []string{"application/json", "text/html"},
			want: []Entry{
				{MediaType: "application/json", Q: 1},
				{MediaType: "text/html", Q: 1, Index: 1},
			},
		},
		{
			name:   "empty entries",
			values: []string{",,application/json,,"},
			want:   []Entry{{MediaType: "application/json", Q: 1}},
		},
		{
			name:   "malformed entries",
			values: []string{"not a media type", ";;;"},
			want:   nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, Parse(tt.values))
		})
	}
}

func TestQuality(t *testing.T) {
	tests := []struct {
		name      string
		accept    string
		mediaType string
		wantQ     float64
		wantFound bool
	}{
		{
			name:      "exact",
			accept:    "application/json",
			mediaType: "application/json",
			wantQ:     1,
			wantFound: true,
		},
		{
			name:      "case insensitive",
			accept:    "APPLICATION/JSON",
			mediaType: "application/json",
			wantQ:     1,
			wantFound: true,
		},
		{
			name:      "type wildcard",
			accept:    "application/*",
			mediaType: "application/json",
			wantQ:     1,
			wantFound: true,
		},
		{
			name:      "full wildcard",
			accept:    "*/*",
			mediaType: "text/html",
			wantQ:     1,
			wantFound: true,
		},
		{
			name:      "suffix wildcard",
			accept:    "application/*+json",
			mediaType: "application/problem+json",
			wantQ:     1,
			wantFound: true,
		},
		{
			name:      "suffix wildcard does not match plain json",
			accept:    "application/*+json",
			mediaType: "application/json",
			wantQ:     0,
			wantFound: false,
		},
		{
			name:      "exact beats wildcard",
			accept:    "application/json;q=0, */*;q=1",
			mediaType: "application/json",
			wantQ:     0,
			wantFound: true,
		},
		{
			name:      "type wildcard beats full wildcard",
			accept:    "application/*;q=0, */*;q=1",
			mediaType: "application/json",
			wantQ:     0,
			wantFound: true,
		},
		{
			name:      "highest quality among equally specific ranges",
			accept:    "application/json;q=0.2, application/json;q=0.7",
			mediaType: "application/json",
			wantQ:     0.7,
			wantFound: true,
		},
		{
			name:      "no match",
			accept:    "text/html",
			mediaType: "application/json",
			wantQ:     0,
			wantFound: false,
		},
		{
			name:      "other type wildcard does not match",
			accept:    "text/*",
			mediaType: "application/json",
			wantQ:     0,
			wantFound: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, found := Quality(ParseHeader(tt.accept), tt.mediaType)
			zhtest.AssertEqual(t, tt.wantFound, found)
			zhtest.AssertEqual(t, tt.wantQ, q)
		})
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		name      string
		pattern   string
		mediaType string
		want      bool
	}{
		{"exact", "application/json", "application/json", true},
		{"exact mismatch", "application/json", "application/xml", false},
		{"case insensitive", "Application/JSON", "APPLICATION/JSON", true},
		{"whitespace trimmed", " application/json ", " application/json ", true},
		{"type wildcard", "application/*", "application/json", true},
		{"type wildcard mismatch", "application/*", "text/plain", false},
		{"full wildcard", "*/*", "application/json", true},
		{"full wildcard matches any type", "*/*", "text/plain;charset", true},
		{"suffix wildcard", "application/*+json", "application/vnd.api+json", true},
		{"suffix wildcard does not match plain json", "application/*+json", "application/json", false},
		{"suffix wildcard matches any subtype", "application/*+json", "application/xml+json", true},
		{"vendor wildcard", "application/vnd.company.*+json", "application/vnd.company.resource+json", true},
		{"vendor wildcard mismatch", "application/vnd.company.*+json", "application/vnd.other+json", false},
		{"suffix wildcard from empty type", "*+json", "application/vnd.api+json", true},
		{"suffix wildcard from empty type mismatch", "*+json", "application/json", false},
		{"trailing wildcard", "application/json*", "application/json-patch", true},
		{"infix wildcard", "application/*xml*", "application/vnd.xml+json", true},
		{"path-like wildcard", "*/json", "application/json", true},
		{"multiple wildcards", "application/**", "application/json", true},
		{"empty pattern matches empty type", "", "", true},
		{"empty pattern does not match", "", "application/json", false},
		{"empty type with wildcard", "*/*", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, Match(tt.pattern, tt.mediaType))
		})
	}
}

func TestMatchSuffixSymmetry(t *testing.T) {
	// A pattern without a suffix and a media type with one must not match in
	// either direction, and the same holds for the reverse.
	zhtest.AssertFalse(t, Match("application/json", "application/json+foo"))
	zhtest.AssertFalse(t, Match("application/json+foo", "application/json"))
	zhtest.AssertTrue(t, Match("application/json+foo", "application/json+foo"))
}

func TestSplit(t *testing.T) {
	zhtest.AssertEqual(t,
		[]string{"text/html;foo=\"a,b\"", " application/json"},
		Split(`text/html;foo="a,b", application/json`),
	)
}
