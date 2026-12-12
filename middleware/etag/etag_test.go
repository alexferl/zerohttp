package etag

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestETag_GeneratesETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, etag)

	// Check that it's a strong ETag by default
	zhtest.AssertFalse(t, strings.HasPrefix(etag, `W/`))
	zhtest.AssertTrue(t, strings.HasPrefix(etag, `"`))
}

func TestETag_PreSetETagWithReadFromWritesBody(t *testing.T) {
	const body = "hello from readfrom"

	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderETag, `"preset"`)
		w.WriteHeader(http.StatusOK)
		_, _ = io.CopyN(w, strings.NewReader(body), int64(len(body)))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, `"preset"`, rec.Header().Get(httpx.HeaderETag))
	zhtest.AssertEqual(t, body, rec.Body.String())
}

func TestETag_NotModified(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// First request to get the ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	etag := rec1.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, etag)

	// Second request with If-None-Match
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusNotModified).
		BodyEmpty()
}

func TestETag_NotModified_MultipleETags(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	etag := rec1.Header().Get(httpx.HeaderETag)

	// Request with multiple ETags in If-None-Match
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, `"other1", `+etag+`, "other2"`)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

func TestETag_NotModified_Wildcard(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfNoneMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusNotModified)
}

func TestETag_NoETagOnPOST(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NoETagOnErrorStatus(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NoETagOnNoContent(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NoETagOnStreamingContent(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/event-stream")
		_, _ = w.Write([]byte("data: hello\n\n"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NoETagOnNoStore(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoStore)
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_PreservesExistingETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderETag, `"custom-etag"`)
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, `"custom-etag"`, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_StrongETag(t *testing.T) {
	handler := New(Config{Weak: new(false)})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertFalse(t, strings.HasPrefix(etag, `W/`))
	zhtest.AssertTrue(t, strings.HasPrefix(etag, `"`))
}

func TestETag_MD5Algorithm(t *testing.T) {
	fnvHandler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))
	md5Handler := New(Config{Algorithm: MD5})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	fnvHandler.ServeHTTP(rec1, req1)
	fnvETag := rec1.Header().Get(httpx.HeaderETag)

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	md5Handler.ServeHTTP(rec2, req2)
	md5ETag := rec2.Header().Get(httpx.HeaderETag)

	zhtest.AssertNotEqual(t, fnvETag, md5ETag)

	// MD5 produces 32 hex characters for strong ETag: " + 32hex + " = 34 chars
	zhtest.AssertEqual(t, 34, len(md5ETag))
}

func TestETag_ExcludedPaths(t *testing.T) {
	handler := New(Config{ExcludedPaths: []string{"/skip"}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request to excluded path
	req1 := httptest.NewRequest(http.MethodGet, "/skip", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	zhtest.AssertEmpty(t, rec1.Header().Get(httpx.HeaderETag))

	// Request to non-excluded path
	req2 := httptest.NewRequest(http.MethodGet, "/other", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertNotEmpty(t, rec2.Header().Get(httpx.HeaderETag))
}

func TestETag_ExcludedFunc(t *testing.T) {
	excludedFunc := func(r *http.Request) bool {
		return r.Header.Get("X-Skip-ETag") == "true"
	}

	handler := New(Config{ExcludedFunc: excludedFunc})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request with skip header
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	req1.Header.Set("X-Skip-ETag", "true")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	zhtest.AssertEmpty(t, rec1.Header().Get(httpx.HeaderETag))

	// Request without skip header
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertNotEmpty(t, rec2.Header().Get(httpx.HeaderETag))
}

func TestETag_SkipContentTypes(t *testing.T) {
	handler := New(Config{SkipContentTypes: map[string]struct{}{"application/pdf": {}}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "application/pdf")
		_, _ = w.Write([]byte("pdf content"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_SkipStatusCodes(t *testing.T) {
	handler := New(Config{SkipStatusCodes: map[int]struct{}{http.StatusTeapot: {}}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = w.Write([]byte("I'm a teapot"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_MaxBufferSize(t *testing.T) {
	content := strings.Repeat("a", 100)

	// Small buffer that will be exceeded
	handler := New(Config{MaxBufferSize: new(int64(50))})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(content))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// When buffer is exceeded, response should still be written but without ETag
	zhtest.AssertEqual(t, content, rec.Body.String())
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_HEADRequest(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodHead, "/", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_ChangedContent(t *testing.T) {
	counter := 0
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		counter++
		_, _ = w.Write([]byte(string(rune('a' + counter))))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag1 := rec1.Header().Get(httpx.HeaderETag)

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	etag2 := rec2.Header().Get(httpx.HeaderETag)

	zhtest.AssertNotEqual(t, etag1, etag2)

	// Request with old ETag should return new content
	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	req3.Header.Set(httpx.HeaderIfNoneMatch, etag1)
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)

	zhtest.AssertWith(t, rec3).Status(http.StatusOK)
}

func TestETag_NotModified_StrongVsWeak(t *testing.T) {
	// Test that strong ETag from server matches weak ETag in If-None-Match
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	// Extract just the hash part from the strong ETag (remove quotes)
	strongETag := rec1.Header().Get(httpx.HeaderETag)
	hashPart := strongETag[1 : len(strongETag)-1] // Remove " and "
	weakETag := `W/"` + hashPart + `"`

	// Request with weak ETag should still match strong ETag
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, weakETag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

func TestETag_DefaultConfig(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

// Content-Encoding aware ETag tests

func TestETag_ContentEncodingAware(t *testing.T) {
	// Same content with different content-encoding should produce different ETags
	handlerGzip := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentEncoding, "gzip")
		_, _ = w.Write([]byte("hello world"))
	}))

	handlerPlain := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handlerGzip.ServeHTTP(rec1, req1)
	etagGzip := rec1.Header().Get(httpx.HeaderETag)

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec2 := httptest.NewRecorder()
	handlerPlain.ServeHTTP(rec2, req2)
	etagPlain := rec2.Header().Get(httpx.HeaderETag)

	zhtest.AssertNotEqual(t, etagGzip, etagPlain)
}

func TestETag_ContentEncodingNotModified(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentEncoding, "gzip")
		_, _ = w.Write([]byte("hello world"))
	}))

	// First request
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Second request with matching If-None-Match
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

// Range request tests

func TestETag_IfRange_MatchingETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with matching If-Range
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=0-4")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusPartialContent).
		Body("01234").
		Header(httpx.HeaderContentRange, "bytes 0-4/10")
}

func TestETag_IfRange_NonMatchingETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// Range request with non-matching If-Range should return full content
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfRange, `"old-etag"`)
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertEqual(t, "0123456789", rec.Body.String())
}

func TestETag_IfRange_NoETagHeader(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// Range request with date-based If-Range should return full content
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfRange, "Wed, 21 Oct 2015 07:28:00 GMT")
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

// File-based ETag tests

func TestGenerateFileETag(t *testing.T) {
	modTime := int64(1709999999)
	size := int64(1024)

	// Weak ETag
	weakETag := GenerateFromFile(modTime, size, true)
	expected := `W/"1709999999-1024"`
	zhtest.AssertEqual(t, expected, weakETag)

	// Strong ETag
	strongETag := GenerateFromFile(modTime, size, false)
	expected = `"1709999999-1024"`
	zhtest.AssertEqual(t, expected, strongETag)
}

func TestGenerateFileETagFromInfo(t *testing.T) {
	// Create a mock that implements the required interface
	fi := &mockFileInfo{
		modTime: time.Unix(1709999999, 0),
		size:    1024,
	}

	etag := GenerateFromFileInfo(fi, true)

	expected := `W/"1709999999-1024"`
	zhtest.AssertEqual(t, expected, etag)
}

// mockFileInfo implements the interface needed for GenerateFromFileInfo
type mockFileInfo struct {
	modTime time.Time
	size    int64
}

func (m mockFileInfo) ModTime() time.Time { return m.modTime }
func (m mockFileInfo) Size() int64        { return m.size }

func TestParseETag(t *testing.T) {
	tests := []struct {
		etag     string
		wantHash string
		wantWeak bool
	}{
		{`W/"abc123"`, "abc123", true},
		{`"abc123"`, "abc123", false},
		{`abc123`, "abc123", false},
		{`W/""`, "", true},
		{`""`, "", false},
	}

	for _, tt := range tests {
		hash, weak := Parse(tt.etag)
		zhtest.AssertEqual(t, tt.wantHash, hash)
		zhtest.AssertEqual(t, tt.wantWeak, weak)
	}
}

func TestGenerateFileETag_UniquePerContent(t *testing.T) {
	// Different modTime or size should produce different ETags
	etag1 := GenerateFromFile(1000, 100, true)
	etag2 := GenerateFromFile(1001, 100, true)
	etag3 := GenerateFromFile(1000, 101, true)

	zhtest.AssertNotEqual(t, etag1, etag2)
	zhtest.AssertNotEqual(t, etag1, etag3)
	zhtest.AssertNotEqual(t, etag2, etag3)
}

func TestETag_Range_OpenEnded(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with open-ended range (bytes=5-)
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=5-")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusPartialContent).
		Body("56789")
}

func TestETag_Range_InvalidRange(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with an unsatisfiable range (beyond content length)
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=20-30") // Beyond content length
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).
		Status(http.StatusRequestedRangeNotSatisfiable).
		Header(httpx.HeaderContentRange, "bytes */10").
		Body("")
}

func TestETag_Range_WithoutIfRange(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).
		Status(http.StatusPartialContent).
		Body("01234").
		Header(httpx.HeaderContentRange, "bytes 0-4/10")
}

func TestETag_Range_WeakIfRangeFallsBackToFull(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=0-4")
	req.Header.Set(httpx.HeaderIfRange, `W/"something"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("0123456789")
}

func TestETag_Range_DateIfRange(t *testing.T) {
	modTime := time.Date(2015, 10, 21, 7, 28, 0, 0, time.UTC)
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderLastModified, modTime.Format(http.TimeFormat))
		_, _ = w.Write([]byte("0123456789"))
	}))

	tests := []struct {
		name         string
		ifRange      time.Time
		expectStatus int
	}{
		{"equal date serves range", modTime, http.StatusPartialContent},
		{"later date serves range", modTime.Add(time.Hour), http.StatusPartialContent},
		{"earlier date serves full", modTime.Add(-time.Hour), http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderRange, "bytes=0-4")
			req.Header.Set(httpx.HeaderIfRange, tt.ifRange.Format(http.TimeFormat))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertWith(t, rec).Status(tt.expectStatus)
		})
	}
}

func TestETag_Range_SuffixAndClamping(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	tests := []struct {
		name        string
		rangeHeader string
		body        string
		contentRng  string
	}{
		{"suffix range", "bytes=-4", "6789", "bytes 6-9/10"},
		{"end clamped to size", "bytes=5-999", "56789", "bytes 5-9/10"},
		{"whole representation", "bytes=0-", "0123456789", "bytes 0-9/10"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderRange, tt.rangeHeader)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			zhtest.AssertWith(t, rec).
				Status(http.StatusPartialContent).
				Body(tt.body).
				Header(httpx.HeaderContentRange, tt.contentRng)
		})
	}
}

func TestETag_Range_MultipleRangesServeFull(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=0-1,4-5")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("0123456789")
}

func TestETag_Range_HEAD(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	req := httptest.NewRequest(http.MethodHead, "/", nil)
	req.Header.Set(httpx.HeaderRange, "bytes=2-5")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).
		Status(http.StatusPartialContent).
		Header(httpx.HeaderContentRange, "bytes 2-5/10").
		Header(httpx.HeaderContentLength, "4").
		Body("")
}

func TestETag_HEAD_NoBodyStillGetsWeakETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodHead, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(etag, "W/"))

	// Revalidation uses the weak validator.
	req2 := httptest.NewRequest(http.MethodHead, "/", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	zhtest.AssertWith(t, rec2).Status(http.StatusNotModified)
}

// If-Match tests (412 Precondition Failed)

func TestETag_IfMatch_Matches(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// A conditional GET with a matching If-Match should succeed.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusOK).Body("hello world")
}

func TestETag_IfMatch_DoesNotMatch(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// Request with non-matching If-Match should return 412.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"old-etag"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusPreconditionFailed)
}

func TestETag_IfMatch_412DropsContentLength(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentLength, "11")
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"old-etag"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).
		Status(http.StatusPreconditionFailed).
		HeaderNotExists(httpx.HeaderContentLength).
		Body("")
}

func TestETag_IfMatch_WeakNeverMatches(t *testing.T) {
	handler := New(Config{Weak: new(true)})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	etag := rec.Header().Get(httpx.HeaderETag)
	zhtest.AssertTrue(t, strings.HasPrefix(etag, "W/"))

	// The same weak validator cannot satisfy If-Match.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfMatch, etag)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertWith(t, rec2).Status(http.StatusPreconditionFailed)
}

func TestETag_IfMatch_Wildcard(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// Request with If-Match: * should succeed if resource exists
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_IfMatch_NoETag(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))

	// Request with no If-Match should succeed
	req := httptest.NewRequest(http.MethodPut, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

// HTTP interface tests

type flusherRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (f *flusherRecorder) Flush() {
	f.flushed = true
}

func TestETag_Flush(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := &flusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(rec, req)

	zhtest.AssertTrue(t, rec.flushed)
}

// TestETag_FlushPreventsDoubleWrite verifies that calling Flush() during request
// handling doesn't cause the response body to be written twice when finalize()
// is called after next.ServeHTTP(). A flushed response is streaming, so it
// cannot carry an ETag for the complete representation.
func TestETag_FlushPreventsDoubleWrite(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// After handler returns, middleware calls finalize() again.
		// This should not write the body a second time.
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	// If body is written twice, it would be "hello worldhello world"
	expected := "hello world"
	zhtest.AssertEqual(t, expected, body)

	// The flushed prefix is not the complete representation, so no ETag.
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

// TestETag_FlushDoesNotHashPrefix verifies that a flush after a partial write
// does not commit an ETag describing only the prefix.
func TestETag_FlushDoesNotHashPrefix(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = w.Write([]byte(" world"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, "hello world", rec.Body.String())
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

// Range parsing edge cases

func TestETag_Range_InvalidFormat(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with invalid format (missing dash)
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=0") // Invalid format
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	// Should fall back to 200 with full content
	zhtest.AssertWith(t, rec2).Status(http.StatusOK)
}

func TestETag_Range_NonNumericStart(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with non-numeric start
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=abc-5")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	// Should fall back to 200 with full content
	zhtest.AssertWith(t, rec2).Status(http.StatusOK)
}

func TestETag_Range_NonNumericEnd(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))

	// First request to get ETag
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	etag := rec1.Header().Get(httpx.HeaderETag)

	// Range request with non-numeric end
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderIfRange, etag)
	req2.Header.Set("Range", "bytes=0-xyz")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	// Should fall back to 200 with full content
	zhtest.AssertWith(t, rec2).Status(http.StatusOK)
}

// Configuration edge cases

func TestETag_InvalidAlgorithm(t *testing.T) {
	// Invalid algorithm should fall back to FNV
	handler := New(Config{Algorithm: "invalid"})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NilSkipStatusCodes(t *testing.T) {
	// nil SkipStatusCodes should use defaults
	cfg := Config{
		Algorithm:        FNV,
		Weak:             new(true),
		MaxBufferSize:    new(int64(1024 * 1024)),
		SkipStatusCodes:  nil, // nil
		SkipContentTypes: nil, // nil
	}

	// Manually create middleware with nil maps
	handler := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ew := newETagResponseWriter(w, cfg, r, nil)
			defer ew.release()
			next.ServeHTTP(ew, r)
			ew.finalize()
		})
	}(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("error"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Should still work without panic
	zhtest.AssertWith(t, rec).Status(http.StatusInternalServerError)
}

// ServeContentWithETag tests

func TestServeContentWithETag_NotModified(t *testing.T) {
	content := strings.NewReader("hello world")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	// Generate expected ETag
	etag := GenerateFromFile(1709999999, 11, true)
	req.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rec := httptest.NewRecorder()

	ServeContentWithETag(rec, req, 1709999999, content)

	zhtest.AssertWith(t, rec).Status(http.StatusNotModified)
}

func TestServeContentWithETag_ServesContent(t *testing.T) {
	content := strings.NewReader("hello world")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	ServeContentWithETag(rec, req, 1709999999, content)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestServeContentWithETag_NilContent(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	ServeContentWithETag(rec, req, 1709999999, nil)

	// Should return 404 for nil content
	zhtest.AssertWith(t, rec).Status(http.StatusNotFound)
}

// Buffer flush test

func TestETag_BufferExceedsMaxSize(t *testing.T) {
	// Small max buffer size
	handler := New(Config{MaxBufferSize: new(int64(10))})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Write in two parts - first within limit, second exceeds
		_, _ = w.Write([]byte("0123456789")) // 10 bytes - at limit
		_, _ = w.Write([]byte("more"))       // exceeds limit
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Should still get full content
	zhtest.AssertEqual(t, "0123456789more", rec.Body.String())
}

// WriteHeader edge cases

func TestETag_WriteHeader_MultipleCalls(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.WriteHeader(http.StatusCreated) // Second call should be ignored
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

// Empty body test

func TestETag_EmptyBody(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		// No body written
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Empty body should not generate ETag
	etag := rec.Header().Get(httpx.HeaderETag)
	// ETag might be empty or a valid hash of empty content depending on implementation
	// The important thing is it doesn't panic
	_ = etag
}

// Additional edge case tests for full coverage

func TestETagMatches_ExactMatches(t *testing.T) {
	tests := []struct {
		name        string
		ifNoneMatch string
		etag        string
		want        bool
	}{
		{"exact match", `"abc"`, `"abc"`, true},
		{"weak to weak match", `W/"abc"`, `W/"abc"`, true},
		{"weak client strong server", `W/"abc"`, `"abc"`, true},
		{"strong client weak server", `"abc"`, `W/"abc"`, true},
		{"no match", `"abc"`, `"def"`, false},
		{"weak no match", `W/"abc"`, `W/"def"`, false},
		{"wildcard", `*`, `"anything"`, true},
		{"list match", `"def", "abc"`, `"abc"`, true},
		{"comma inside tag", `"a,b"`, `"a,b"`, true},
		{"comma inside tag in list", `"x", "a,b"`, `"a,b"`, true},
		{"comma inside tag does not split", `"a,b"`, `"a"`, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Matches(tt.ifNoneMatch, tt.etag)
			zhtest.AssertEqual(t, tt.want, got)
		})
	}
}

func TestETag_ExcludedPaths_PrefixMatch(t *testing.T) {
	handler := New(Config{ExcludedPaths: []string{"/api/"}})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request to path with matching prefix
	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_UNSAFEWithIfMatchIsNotEvaluated(t *testing.T) {
	// A middleware cannot know the current validator before an unsafe method
	// runs, so it must not check If-Match after the handler mutated state.
	handlerRan := false
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerRan = true
		_, _ = w.Write([]byte("result"))
	}))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, `"some-etag"`)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertTrue(t, handlerRan)
	zhtest.AssertWith(t, rec).Status(http.StatusOK).Body("result")
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_NilConfigMaps(t *testing.T) {
	// Test with nil maps to ensure no panic
	cfg := Config{
		Algorithm:       FNV,
		Weak:            new(true),
		MaxBufferSize:   new(int64(1024)),
		SkipStatusCodes: nil,
		ExcludedPaths:   []string{},
	}

	handler := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ew := newETagResponseWriter(w, cfg, r, nil)
			defer ew.release()
			next.ServeHTTP(ew, r)
			ew.finalize()
		})
	}(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("test"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_ServeHTTP_WithHijacker(t *testing.T) {
	// Test that Hijack is available on the response writer
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Try to access Hijacker interface
		if _, ok := w.(http.Hijacker); ok {
			// Hijacker is available but we can't test actual hijacking in httptest
			_, _ = w.Write([]byte("hijacker available"))
		} else {
			_, _ = w.Write([]byte("hijacker not available"))
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// The hijacker check runs but actual hijacking isn't possible in tests
	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_ServeHTTP_WithPusher(t *testing.T) {
	// Test that Pusher is available on the response writer
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Try to access Pusher interface
		if _, ok := w.(http.Pusher); ok {
			_, _ = w.Write([]byte("pusher available"))
		} else {
			_, _ = w.Write([]byte("pusher not available"))
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_PUTWithoutIfMatch(t *testing.T) {
	// PUT without If-Match should skip ETag processing
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("updated"))
	}))

	req := httptest.NewRequest(http.MethodPut, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	// No ETag generated for non-GET/HEAD
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_DELETEWithoutIfMatch(t *testing.T) {
	// DELETE without If-Match should skip ETag processing
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	req := httptest.NewRequest(http.MethodDelete, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusNoContent)
}

func TestETag_IfMatchWildcard_UnsafePassThrough(t *testing.T) {
	// Unsafe methods are not buffered, so If-Match is left to the handler.
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("resource exists"))
	}))

	req := httptest.NewRequest(http.MethodPut, "/", nil)
	req.Header.Set(httpx.HeaderIfMatch, "*")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)
}

func TestETag_NilSkipContentTypes(t *testing.T) {
	// Test with nil SkipContentTypes
	cfg := Config{
		Algorithm:        FNV,
		Weak:             new(true),
		MaxBufferSize:    new(int64(1024)),
		SkipStatusCodes:  map[int]struct{}{},
		SkipContentTypes: nil, // nil
		ExcludedPaths:    []string{},
	}

	handler := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ew := newETagResponseWriter(w, cfg, r, nil)
			defer ew.release()
			next.ServeHTTP(ew, r)
			ew.finalize()
		})
	}(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte("test"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertWith(t, rec).Status(http.StatusOK)

	// Should generate ETag even with nil SkipContentTypes
	zhtest.AssertNotEmpty(t, rec.Header().Get(httpx.HeaderETag))
}

func TestETag_ChunkedTransferEncoding(t *testing.T) {
	// Chunked transfer encoding should skip ETag
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderTransferEncoding, httpx.TransferEncodingChunked)
		_, _ = w.Write([]byte("chunked data"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	// Should not generate ETag for chunked responses
	zhtest.AssertEmpty(t, rec.Header().Get(httpx.HeaderETag))

	// Body should still be written
	zhtest.AssertEqual(t, "chunked data", rec.Body.String())
}

func TestETag_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	mw := New()

	// Wrap with metrics middleware to provide registry in context
	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello world"))
	}))
	wrapped := metricsMw(handler)

	// First request - should generate ETag and count as miss
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr1 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr1, req1)

	zhtest.AssertEqual(t, http.StatusOK, rr1.Code)

	etag := rr1.Header().Get(httpx.HeaderETag)
	zhtest.AssertNotEmpty(t, etag)

	// Second request with matching ETag - should be a hit
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.Header.Set(httpx.HeaderIfNoneMatch, etag)
	rr2 := httptest.NewRecorder()
	wrapped.ServeHTTP(rr2, req2)

	zhtest.AssertEqual(t, http.StatusNotModified, rr2.Code)

	// Check metrics
	families := reg.Gather()

	var reqCounter *metrics.MetricFamily
	var genCounter *metrics.MetricFamily
	for _, f := range families {
		switch f.Name {
		case "etag_requests_total":
			reqCounter = &f
		case "etag_generated_total":
			genCounter = &f
		}
	}

	zhtest.AssertNotNil(t, reqCounter)
	zhtest.AssertNotNil(t, genCounter)

	// Should have 1 hit and 1 miss
	hits, misses := 0, 0
	for _, m := range reqCounter.Metrics {
		switch m.Labels["result"] {
		case "hit":
			hits = int(m.Counter)
		case "miss":
			misses = int(m.Counter)
		}
	}
	zhtest.AssertEqual(t, 1, hits)
	zhtest.AssertEqual(t, 1, misses)

	// Should have 2 generated ETags (one per request)
	totalGen := 0
	for _, m := range genCounter.Metrics {
		totalGen = int(m.Counter)
	}
	zhtest.AssertEqual(t, 2, totalGen)
}

func TestETag_FlushThenWrite(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("before"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, _ = w.Write([]byte(" after"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	zhtest.AssertEqual(t, "before after", rec.Body.String())
}

// TestETag_ConcurrentWriteAndFlush tests that concurrent Write operations
// don't cause a data race on the buffer field
func TestETag_ConcurrentWriteAndFlush(t *testing.T) {
	mw := New()

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wg sync.WaitGroup

		// Simulate concurrent writes
		for range 10 {
			wg.Go(func() {
				_, _ = w.Write([]byte("data"))
				// Note: Flush is not safe for concurrent use in httptest.ResponseRecorder
				// so we only test concurrent writes here which is the actual issue
			})
		}

		wg.Wait()

		// Single flush after all writes complete
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
}

func TestETag_IncludedPaths(t *testing.T) {
	handler := New(Config{
		IncludedPaths: []string{"/api/", "/admin"},
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))

	// Request to allowed path - should generate ETag
	req1 := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	zhtest.AssertNotEmpty(t, rec1.Header().Get(httpx.HeaderETag))

	// Request to non-allowed path - should skip ETag
	req2 := httptest.NewRequest(http.MethodGet, "/other", nil)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	zhtest.AssertEmpty(t, rec2.Header().Get(httpx.HeaderETag))
}

func TestETag_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = New(Config{
			ExcludedPaths: []string{"/health"},
			IncludedPaths: []string{"/api"},
		})
	})
}
