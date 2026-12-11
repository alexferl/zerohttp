package pagination

import (
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestRequest_Params(t *testing.T) {
	tests := []struct {
		name     string
		request  Request
		expected Params
	}{
		{
			name:     "zero values",
			request:  Request{},
			expected: Params{Page: 0, PerPage: 0},
		},
		{
			name:     "with page only",
			request:  Request{Page: 5},
			expected: Params{Page: 5, PerPage: 0},
		},
		{
			name:     "with per_page only",
			request:  Request{PerPage: 25},
			expected: Params{Page: 0, PerPage: 25},
		},
		{
			name:     "with both values",
			request:  Request{Page: 3, PerPage: 50},
			expected: Params{Page: 3, PerPage: 50},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.request.Params()
			zhtest.AssertEqual(t, tt.expected.Page, result.Page)
			zhtest.AssertEqual(t, tt.expected.PerPage, result.PerPage)
		})
	}
}

func TestConfig_DefaultPerPage(t *testing.T) {
	tests := []struct {
		name           string
		defaultPerPage int
		input          Params
		expectedPage   int
	}{
		{
			name:           "custom default per page is applied",
			defaultPerPage: 50,
			input:          Params{},
			expectedPage:   50,
		},
		{
			name:           "custom default of 10",
			defaultPerPage: 10,
			input:          Params{Page: 2},
			expectedPage:   10,
		},
		{
			name:           "explicit per_page is not overridden",
			defaultPerPage: 50,
			input:          Params{PerPage: 30},
			expectedPage:   30,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{PerPage: tt.defaultPerPage}
			result := cfg.Defaults(tt.input)
			zhtest.AssertEqual(t, tt.expectedPage, result.PerPage)
		})
	}
}

func TestConfig_DefaultMaxPerPage(t *testing.T) {
	tests := []struct {
		name        string
		maxPerPage  int
		input       Params
		expectedMax int
	}{
		{
			name:        "custom max per page caps value",
			maxPerPage:  50,
			input:       Params{Page: 1, PerPage: 100},
			expectedMax: 50,
		},
		{
			name:        "custom max of 200",
			maxPerPage:  200,
			input:       Params{Page: 1, PerPage: 250},
			expectedMax: 200,
		},
		{
			name:        "value under custom max is allowed",
			maxPerPage:  50,
			input:       Params{Page: 1, PerPage: 30},
			expectedMax: 30,
		},
		{
			name:        "value at custom max is allowed",
			maxPerPage:  50,
			input:       Params{Page: 1, PerPage: 50},
			expectedMax: 50,
		},
		{
			name:        "default per page is capped by max",
			maxPerPage:  10,
			input:       Params{Page: 1},
			expectedMax: 10,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Config{MaxPerPage: tt.maxPerPage}
			result := cfg.Defaults(tt.input)
			zhtest.AssertEqual(t, tt.expectedMax, result.PerPage)
		})
	}
}

func TestParams_Defaults(t *testing.T) {
	tests := []struct {
		name     string
		input    Params
		expected Params
	}{
		{
			name:     "zero values get defaults",
			input:    Params{},
			expected: Params{Page: 1, PerPage: 25},
		},
		{
			name:     "negative page gets default",
			input:    Params{Page: -1, PerPage: 10},
			expected: Params{Page: 1, PerPage: 10},
		},
		{
			name:     "negative per_page gets default",
			input:    Params{Page: 5, PerPage: -5},
			expected: Params{Page: 5, PerPage: 25},
		},
		{
			name:     "per_page over max gets capped",
			input:    Params{Page: 1, PerPage: 200},
			expected: Params{Page: 1, PerPage: 100},
		},
		{
			name:     "per_page at max is allowed",
			input:    Params{Page: 1, PerPage: 100},
			expected: Params{Page: 1, PerPage: 100},
		},
		{
			name:     "valid values unchanged",
			input:    Params{Page: 3, PerPage: 25},
			expected: Params{Page: 3, PerPage: 25},
		},
		{
			name:     "page 1 is valid",
			input:    Params{Page: 1, PerPage: 25},
			expected: Params{Page: 1, PerPage: 25},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.input.Defaults()
			zhtest.AssertEqual(t, tt.expected.Page, result.Page)
			zhtest.AssertEqual(t, tt.expected.PerPage, result.PerPage)
		})
	}
}

func TestParams_Offset(t *testing.T) {
	tests := []struct {
		name     string
		params   Params
		expected int
	}{
		{
			name:     "page 1 has offset 0",
			params:   Params{Page: 1, PerPage: 20},
			expected: 0,
		},
		{
			name:     "page 2 with per_page 20 has offset 20",
			params:   Params{Page: 2, PerPage: 20},
			expected: 20,
		},
		{
			name:     "page 3 with per_page 10 has offset 20",
			params:   Params{Page: 3, PerPage: 10},
			expected: 20,
		},
		{
			name:     "page 5 with per_page 50 has offset 200",
			params:   Params{Page: 5, PerPage: 50},
			expected: 200,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.params.Offset()
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestParams_LimitSkip(t *testing.T) {
	params := Params{Page: 3, PerPage: 25}
	limit, skip := params.LimitSkip()

	zhtest.AssertEqual(t, 25, limit)
	zhtest.AssertEqual(t, 50, skip)
}

func TestParams_LimitSkip_AppliesDefaults(t *testing.T) {
	tests := []struct {
		name      string
		params    Params
		wantLimit int
		wantSkip  int
	}{
		{
			name:      "zero values use defaults",
			params:    Params{},
			wantLimit: DefaultPerPage,
			wantSkip:  0,
		},
		{
			name:      "page only uses default per page",
			params:    Params{Page: 3},
			wantLimit: DefaultPerPage,
			wantSkip:  50,
		},
		{
			name:      "negative per page uses default",
			params:    Params{Page: 2, PerPage: -1},
			wantLimit: DefaultPerPage,
			wantSkip:  DefaultPerPage,
		},
		{
			name:      "per page above max is capped",
			params:    Params{Page: 2, PerPage: 500},
			wantLimit: DefaultMaxPerPage,
			wantSkip:  DefaultMaxPerPage,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			limit, skip := tt.params.LimitSkip()
			zhtest.AssertEqual(t, tt.wantLimit, limit)
			zhtest.AssertEqual(t, tt.wantSkip, skip)
		})
	}
}

func TestConfig_LimitSkip(t *testing.T) {
	cfg := Config{PerPage: 10, MaxPerPage: 20}

	limit, skip := cfg.LimitSkip(Params{Page: 3})
	zhtest.AssertEqual(t, 10, limit)
	zhtest.AssertEqual(t, 20, skip)

	limit, skip = cfg.LimitSkip(Params{Page: 3, PerPage: 100})
	zhtest.AssertEqual(t, 20, limit)
	zhtest.AssertEqual(t, 40, skip)
}

func TestParams_TotalPages(t *testing.T) {
	tests := []struct {
		name     string
		params   Params
		total    int
		expected int
	}{
		{
			name:     "zero total returns 1",
			params:   Params{PerPage: 20},
			total:    0,
			expected: 1,
		},
		{
			name:     "total less than per_page returns 1",
			params:   Params{PerPage: 20},
			total:    15,
			expected: 1,
		},
		{
			name:     "total equal to per_page returns 1",
			params:   Params{PerPage: 20},
			total:    20,
			expected: 1,
		},
		{
			name:     "total slightly more than per_page returns 2",
			params:   Params{PerPage: 20},
			total:    21,
			expected: 2,
		},
		{
			name:     "exact multiple",
			params:   Params{PerPage: 10},
			total:    100,
			expected: 10,
		},
		{
			name:     "large total",
			params:   Params{PerPage: 25},
			total:    1000,
			expected: 40,
		},
		{
			name:     "single item",
			params:   Params{PerPage: 20},
			total:    1,
			expected: 1,
		},
		{
			name:     "negative total returns 1",
			params:   Params{PerPage: 20},
			total:    -5,
			expected: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.params.TotalPages(tt.total)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestParams_Headers(t *testing.T) {
	tests := []struct {
		name     string
		params   Params
		total    int
		expected ResponseHeaders
	}{
		{
			name:   "first page of many",
			params: Params{Page: 1, PerPage: 20},
			total:  100,
			expected: ResponseHeaders{
				Total:      100,
				TotalPages: 5,
				Page:       1,
				PerPage:    20,
				HasPrev:    false,
				HasNext:    true,
				PrevPage:   0,
				NextPage:   2,
			},
		},
		{
			name:   "middle page",
			params: Params{Page: 3, PerPage: 20},
			total:  100,
			expected: ResponseHeaders{
				Total:      100,
				TotalPages: 5,
				Page:       3,
				PerPage:    20,
				HasPrev:    true,
				HasNext:    true,
				PrevPage:   2,
				NextPage:   4,
			},
		},
		{
			name:   "last page",
			params: Params{Page: 5, PerPage: 20},
			total:  100,
			expected: ResponseHeaders{
				Total:      100,
				TotalPages: 5,
				Page:       5,
				PerPage:    20,
				HasPrev:    true,
				HasNext:    false,
				PrevPage:   4,
				NextPage:   0,
			},
		},
		{
			name:   "single page no navigation",
			params: Params{Page: 1, PerPage: 20},
			total:  15,
			expected: ResponseHeaders{
				Total:      15,
				TotalPages: 1,
				Page:       1,
				PerPage:    20,
				HasPrev:    false,
				HasNext:    false,
				PrevPage:   0,
				NextPage:   0,
			},
		},
		{
			name:   "empty result",
			params: Params{Page: 1, PerPage: 20},
			total:  0,
			expected: ResponseHeaders{
				Total:      0,
				TotalPages: 1,
				Page:       1,
				PerPage:    20,
				HasPrev:    false,
				HasNext:    false,
				PrevPage:   0,
				NextPage:   0,
			},
		},
		{
			name:   "page 2 of 2",
			params: Params{Page: 2, PerPage: 10},
			total:  15,
			expected: ResponseHeaders{
				Total:      15,
				TotalPages: 2,
				Page:       2,
				PerPage:    10,
				HasPrev:    true,
				HasNext:    false,
				PrevPage:   1,
				NextPage:   0,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.params.Headers(tt.total)

			zhtest.AssertEqual(t, tt.expected.Total, result.Total)
			zhtest.AssertEqual(t, tt.expected.TotalPages, result.TotalPages)
			zhtest.AssertEqual(t, tt.expected.Page, result.Page)
			zhtest.AssertEqual(t, tt.expected.PerPage, result.PerPage)
			zhtest.AssertEqual(t, tt.expected.HasPrev, result.HasPrev)
			zhtest.AssertEqual(t, tt.expected.HasNext, result.HasNext)
			zhtest.AssertEqual(t, tt.expected.PrevPage, result.PrevPage)
			zhtest.AssertEqual(t, tt.expected.NextPage, result.NextPage)
		})
	}
}

func TestParams_WriteHeaders(t *testing.T) {
	u, _ := url.Parse("http://example.com/api/items?page=2&per_page=20")
	rec := httptest.NewRecorder()

	params := Params{Page: 2, PerPage: 20}
	params.WriteHeaders(rec, u, 50)

	headers := rec.Header()

	zhtest.AssertEqual(t, "50", headers.Get(httpx.HeaderXTotal))
	zhtest.AssertEqual(t, "3", headers.Get(httpx.HeaderXTotalPages))
	zhtest.AssertEqual(t, "2", headers.Get(httpx.HeaderXPage))
	zhtest.AssertEqual(t, "20", headers.Get(httpx.HeaderXPerPage))
	zhtest.AssertEqual(t, "1", headers.Get(httpx.HeaderXPrevPage))
	zhtest.AssertEqual(t, "3", headers.Get(httpx.HeaderXNextPage))
	zhtest.AssertNotEmpty(t, headers.Get("Link"))
}

func TestParams_WriteHeaders_FirstPage(t *testing.T) {
	u, _ := url.Parse("http://example.com/api/items?page=1&per_page=20")
	rec := httptest.NewRecorder()

	params := Params{Page: 1, PerPage: 20}
	params.WriteHeaders(rec, u, 50)

	headers := rec.Header()

	zhtest.AssertEmpty(t, headers.Get(httpx.HeaderXPrevPage))
	zhtest.AssertEqual(t, "2", headers.Get(httpx.HeaderXNextPage))
}

func TestParams_WriteHeaders_LastPage(t *testing.T) {
	u, _ := url.Parse("http://example.com/api/items?page=3&per_page=20")
	rec := httptest.NewRecorder()

	params := Params{Page: 3, PerPage: 20}
	params.WriteHeaders(rec, u, 50)

	headers := rec.Header()

	zhtest.AssertEqual(t, "2", headers.Get(httpx.HeaderXPrevPage))
	zhtest.AssertEmpty(t, headers.Get(httpx.HeaderXNextPage))
}

func TestParams_WriteHeaders_SinglePage(t *testing.T) {
	u, _ := url.Parse("http://example.com/api/items?page=1&per_page=20")
	rec := httptest.NewRecorder()

	params := Params{Page: 1, PerPage: 20}
	params.WriteHeaders(rec, u, 10)

	headers := rec.Header()

	zhtest.AssertEmpty(t, headers.Get(httpx.HeaderXPrevPage))
	zhtest.AssertEmpty(t, headers.Get(httpx.HeaderXNextPage))
}

func TestParams_Headers_AppliesDefaults(t *testing.T) {
	headers := Params{}.Headers(50)

	zhtest.AssertEqual(t, 1, headers.Page)
	zhtest.AssertEqual(t, DefaultPerPage, headers.PerPage)
	totalPages := 50 / DefaultPerPage
	if 50%DefaultPerPage != 0 {
		totalPages++
	}
	zhtest.AssertEqual(t, totalPages, headers.TotalPages)
	zhtest.AssertTrue(t, headers.HasNext)
	zhtest.AssertEqual(t, 2, headers.NextPage)
}

func TestConfig_Headers(t *testing.T) {
	cfg := Config{PerPage: 10, MaxPerPage: 20}
	headers := cfg.Headers(Params{PerPage: 100}, 95)

	zhtest.AssertEqual(t, 1, headers.Page)
	zhtest.AssertEqual(t, 20, headers.PerPage)
	zhtest.AssertEqual(t, 5, headers.TotalPages)
	zhtest.AssertTrue(t, headers.HasNext)
	zhtest.AssertEqual(t, 2, headers.NextPage)
}

func TestParams_WriteHeaders_AppliesDefaults(t *testing.T) {
	rec := httptest.NewRecorder()
	Params{}.WriteHeaders(rec, mustParseURL(t, "http://example.com/items"), 50)

	headers := rec.Header()
	zhtest.AssertEqual(t, "50", headers.Get(httpx.HeaderXTotal))
	zhtest.AssertEqual(t, "2", headers.Get(httpx.HeaderXTotalPages))
	zhtest.AssertEqual(t, "1", headers.Get(httpx.HeaderXPage))
	zhtest.AssertEqual(t, strconv.Itoa(DefaultPerPage), headers.Get(httpx.HeaderXPerPage))
	zhtest.AssertEqual(t, "2", headers.Get(httpx.HeaderXNextPage))
	zhtest.AssertTrue(t, strings.Contains(headers.Get(httpx.HeaderLink), "per_page="+strconv.Itoa(DefaultPerPage)))
}

func TestParams_WriteHeaders_NilURL(t *testing.T) {
	rec := httptest.NewRecorder()
	Params{}.WriteHeaders(rec, nil, 50)

	headers := rec.Header()
	zhtest.AssertEqual(t, "50", headers.Get(httpx.HeaderXTotal))
	zhtest.AssertEqual(t, "2", headers.Get(httpx.HeaderXTotalPages))
	zhtest.AssertEqual(t, "1", headers.Get(httpx.HeaderXPage))
	zhtest.AssertEmpty(t, headers.Get(httpx.HeaderLink))
}

func TestConfig_WriteHeaders(t *testing.T) {
	cfg := Config{PerPage: 10, MaxPerPage: 20}
	rec := httptest.NewRecorder()
	cfg.WriteHeaders(rec, mustParseURL(t, "http://example.com/items?search=x"), Params{PerPage: 100}, 95)

	headers := rec.Header()
	zhtest.AssertEqual(t, "95", headers.Get(httpx.HeaderXTotal))
	zhtest.AssertEqual(t, "5", headers.Get(httpx.HeaderXTotalPages))
	zhtest.AssertEqual(t, "20", headers.Get(httpx.HeaderXPerPage))
	zhtest.AssertEqual(t, "2", headers.Get(httpx.HeaderXNextPage))
	link := headers.Get(httpx.HeaderLink)
	zhtest.AssertTrue(t, strings.Contains(link, "per_page=20"))
	zhtest.AssertTrue(t, strings.Contains(link, "search=x"))
}

func TestConfig_ConcurrentUse(t *testing.T) {
	cfg := Config{PerPage: 20, MaxPerPage: 50}
	params := Params{Page: 2}
	u := mustParseURL(t, "http://example.com/items")

	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 100 {
				_ = cfg.Defaults(params)
				_ = cfg.Offset(params)
				_, _ = cfg.LimitSkip(params)
				_ = cfg.TotalPages(params, 100)
				_ = cfg.Headers(params, 100)
				_ = cfg.BuildLinkHeader(u, 2, 0, 5)
			}
		})
	}
	wg.Wait()
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("url.Parse(%q) error = %v", raw, err)
	}
	return u
}

func TestBuildLinkHeader_NilURL(t *testing.T) {
	zhtest.AssertEmpty(t, BuildLinkHeader(nil, 1, 20, 5))
}

func TestBuildLinkHeader_DefaultPerPage(t *testing.T) {
	u := mustParseURL(t, "http://example.com/items")
	got := BuildLinkHeader(u, 1, 0, 5)
	zhtest.AssertTrue(t, strings.Contains(got, "per_page="+strconv.Itoa(DefaultPerPage)))
}

func TestBuildLinkHeader(t *testing.T) {
	tests := []struct {
		name       string
		url        string
		page       int
		perPage    int
		totalPages int
		expected   string
	}{
		{
			name:       "first page includes first, next, last",
			url:        "http://example.com/api/items",
			page:       1,
			perPage:    20,
			totalPages: 5,
			expected:   `<http://example.com/api/items?page=1&per_page=20>; rel="first", <http://example.com/api/items?page=2&per_page=20>; rel="next", <http://example.com/api/items?page=5&per_page=20>; rel="last"`,
		},
		{
			name:       "middle page includes all links",
			url:        "http://example.com/api/items",
			page:       3,
			perPage:    20,
			totalPages: 5,
			expected:   `<http://example.com/api/items?page=1&per_page=20>; rel="first", <http://example.com/api/items?page=2&per_page=20>; rel="prev", <http://example.com/api/items?page=4&per_page=20>; rel="next", <http://example.com/api/items?page=5&per_page=20>; rel="last"`,
		},
		{
			name:       "last page includes first, prev, last",
			url:        "http://example.com/api/items",
			page:       5,
			perPage:    20,
			totalPages: 5,
			expected:   `<http://example.com/api/items?page=1&per_page=20>; rel="first", <http://example.com/api/items?page=4&per_page=20>; rel="prev", <http://example.com/api/items?page=5&per_page=20>; rel="last"`,
		},
		{
			name:       "preserves existing query params",
			url:        "http://example.com/api/items?search=test&category=books",
			page:       2,
			perPage:    10,
			totalPages: 3,
			expected:   `<http://example.com/api/items?category=books&page=1&per_page=10&search=test>; rel="first", <http://example.com/api/items?category=books&page=1&per_page=10&search=test>; rel="prev", <http://example.com/api/items?category=books&page=3&per_page=10&search=test>; rel="next", <http://example.com/api/items?category=books&page=3&per_page=10&search=test>; rel="last"`,
		},
		{
			name:       "single page has no prev or next",
			url:        "http://example.com/api/items",
			page:       1,
			perPage:    20,
			totalPages: 1,
			expected:   `<http://example.com/api/items?page=1&per_page=20>; rel="first", <http://example.com/api/items?page=1&per_page=20>; rel="last"`,
		},
		{
			name:       "with path",
			url:        "http://example.com/v2/resources",
			page:       2,
			perPage:    50,
			totalPages: 10,
			expected:   `<http://example.com/v2/resources?page=1&per_page=50>; rel="first", <http://example.com/v2/resources?page=1&per_page=50>; rel="prev", <http://example.com/v2/resources?page=3&per_page=50>; rel="next", <http://example.com/v2/resources?page=10&per_page=50>; rel="last"`,
		},
		{
			name:       "zero total pages returns empty",
			url:        "http://example.com/api/items",
			page:       1,
			perPage:    20,
			totalPages: 0,
			expected:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, _ := url.Parse(tt.url)
			result := BuildLinkHeader(u, tt.page, tt.perPage, tt.totalPages)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestCloneURLWithParams(t *testing.T) {
	tests := []struct {
		name     string
		url      string
		page     int
		perPage  int
		expected string
	}{
		{
			name:     "simple URL",
			url:      "http://example.com/api/items",
			page:     2,
			perPage:  20,
			expected: "http://example.com/api/items?page=2&per_page=20",
		},
		{
			name:     "URL with existing params",
			url:      "http://example.com/api/items?search=test",
			page:     3,
			perPage:  10,
			expected: "http://example.com/api/items?page=3&per_page=10&search=test",
		},
		{
			name:     "URL with pagination params to be replaced",
			url:      "http://example.com/api/items?page=1&per_page=5&search=test",
			page:     2,
			perPage:  10,
			expected: "http://example.com/api/items?page=2&per_page=10&search=test",
		},
		{
			name:     "HTTPS URL",
			url:      "https://api.example.com/v1/users",
			page:     1,
			perPage:  25,
			expected: "https://api.example.com/v1/users?page=1&per_page=25",
		},
		{
			name:     "URL with port",
			url:      "http://localhost:8080/api/items",
			page:     5,
			perPage:  50,
			expected: "http://localhost:8080/api/items?page=5&per_page=50",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, _ := url.Parse(tt.url)
			result := cloneURLWithParams(u, tt.page, tt.perPage)
			zhtest.AssertEqual(t, tt.expected, result)
		})
	}
}

func TestParams_OffsetAndTotalPagesGuards(t *testing.T) {
	maxInt := int(^uint(0) >> 1)

	zhtest.AssertEqual(t, 0, Params{}.Offset())
	zhtest.AssertEqual(t, DefaultPerPage, Params{Page: 2}.Offset())
	zhtest.AssertEqual(t, maxInt, Params{Page: maxInt, PerPage: 2}.Offset())

	zhtest.AssertEqual(t, 1, Params{}.TotalPages(0))
	zhtest.AssertEqual(t, 4, Params{}.TotalPages(100))
	zhtest.AssertEqual(t, 1, Params{PerPage: 100}.TotalPages(0))
}
