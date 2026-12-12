package compress

import (
	"bufio"
	"compress/gzip"
	"compress/zlib"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"sync"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/metrics"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type compressFlusherRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (f *compressFlusherRecorder) Flush() {
	f.flushed = true
}

type compressErrorFlusher struct {
	flushed bool
}

func (f *compressErrorFlusher) Write(p []byte) (int, error) {
	return len(p), nil
}

func (f *compressErrorFlusher) Flush() error {
	f.flushed = true
	return nil
}

type compressHijackPusher struct {
	*httptest.ResponseRecorder
	hijacked bool
	pushed   string
}

func (m *compressHijackPusher) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	m.hijacked = true
	return nil, nil, nil
}

func (m *compressHijackPusher) Push(target string, _ *http.PushOptions) error {
	m.pushed = target
	return nil
}

func TestCompressResponseWriter_OptionalInterfaces(t *testing.T) {
	base := &compressHijackPusher{ResponseRecorder: httptest.NewRecorder()}
	cw := &compressResponseWriter{ResponseWriter: base}

	zhtest.AssertTrue(t, cw.Unwrap() == base)

	_, _, err := cw.Hijack()
	zhtest.AssertNoError(t, err)
	zhtest.AssertTrue(t, base.hijacked)

	zhtest.AssertNoError(t, cw.Push("/style.css", nil))
	zhtest.AssertEqual(t, "/style.css", base.pushed)

	plain := httptest.NewRecorder()
	cw = &compressResponseWriter{ResponseWriter: plain}
	_, _, err = cw.Hijack()
	zhtest.AssertError(t, err)
	zhtest.AssertError(t, cw.Push("/style.css", nil))
}

func TestCompressResponseWriter_Flush(t *testing.T) {
	base := &compressFlusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	cw := &compressResponseWriter{ResponseWriter: base}

	cw.Flush()
	zhtest.AssertTrue(t, base.flushed)

	errorFlusher := &compressErrorFlusher{}
	base = &compressFlusherRecorder{ResponseRecorder: httptest.NewRecorder()}
	cw = &compressResponseWriter{
		ResponseWriter: base,
		w:              errorFlusher,
		compressible:   true,
	}

	cw.Flush()
	zhtest.AssertTrue(t, errorFlusher.flushed)
	zhtest.AssertTrue(t, base.flushed)
}

func TestCompressor_SetEncoderPanics(t *testing.T) {
	c := NewCompressor(Config{Level: 6})

	zhtest.AssertPanic(t, func() {
		c.SetEncoder("", func(w io.Writer, level int) io.Writer { return nil })
	})
	zhtest.AssertPanic(t, func() {
		c.SetEncoder("gzip", nil)
	})
}

func TestCompressor_SetEncoderAfterHandler(t *testing.T) {
	c := NewCompressor(Config{Level: 5, Types: []string{"text/plain"}})
	handler := c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte("hello"))
	}))

	// Register the encoding and add it to the precedence order after the
	// handler has already been created.
	c.mu.Lock()
	c.algorithms[Algorithm("nop")] = true
	c.algorithmOrder = append([]Algorithm{Algorithm("nop")}, c.algorithmOrder...)
	c.mu.Unlock()
	c.SetEncoder("nop", func(w io.Writer, _ int) io.Writer { return w })

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, "nop")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).
		Header(httpx.HeaderContentEncoding, "nop").
		Body("hello")
}

func TestCompressor_SetEncoderConcurrentWithHandler(t *testing.T) {
	c := NewCompressor(Config{Level: 5, Types: []string{"text/plain"}})
	handler := c.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte("hello hello hello"))
	}))

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
			for {
				select {
				case <-stop:
					return
				default:
					handler.ServeHTTP(httptest.NewRecorder(), req)
				}
			}
		})
	}

	for range 100 {
		c.SetEncoder(httpx.ContentEncodingGzip, encoderGzip)
	}
	close(stop)
	wg.Wait()
}

func TestEncoders_InvalidLevel(t *testing.T) {
	zhtest.AssertNil(t, encoderGzip(io.Discard, 100))
	zhtest.AssertNil(t, encoderDeflate(io.Discard, 100))
}

func TestEncodingQuality(t *testing.T) {
	tests := []struct {
		name     string
		header   string
		encoding string
		wantQ    float64
		wantOK   bool
	}{
		// Basic matching
		{"exact match", "gzip", "gzip", 1, true},
		{"no match", "deflate", "gzip", 0, false},
		{"wildcard", "*", "gzip", 1, true},
		{"case insensitive", "GZIP", "gzip", 1, true},

		// Quality values (RFC 9110)
		{"q=0 rejected", "gzip;q=0", "gzip", 0, true},
		{"q=0.0 rejected", "gzip;q=0.0", "gzip", 0, true},
		{"q=0.0000 rejected", "gzip;q=0.0000", "gzip", 0, true},
		{"q=0 with spaces", "gzip; q=0", "gzip", 0, true},
		{"q=1 accepted", "gzip;q=1", "gzip", 1, true},
		{"q=0.5 accepted", "gzip;q=0.5", "gzip", 0.5, true},
		{"q above one clamps", "gzip;q=2", "gzip", 1, true},
		{"invalid q dropped", "gzip;q=abc", "gzip", 0, false},
		{"negative q dropped", "gzip;q=-1", "gzip", 0, false},

		// No substring matching (br vs brotli)
		{"br not match brotli", "brotli", "br", 0, false},
		{"gzip not match gzip2", "gzip2", "gzip", 0, false},
		{"deflate not match deflatefast", "deflatefast", "deflate", 0, false},

		// Multiple encodings
		{"second encoding matches", "br, gzip", "gzip", 1, true},
		{"exact q=0 overrides wildcard", "*;q=1, gzip;q=0", "gzip", 0, true},
		{"wildcard applies when not listed", "gzip;q=0.5, *;q=0.8", "deflate", 0.8, true},
		{"exact beats wildcard quality", "gzip;q=0.5, *;q=0.8", "gzip", 0.5, true},
		{"highest duplicate wins", "gzip;q=0.2, gzip;q=0.7", "gzip", 0.7, true},
		{"wildcard q=0 refused", "*;q=0", "gzip", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, found := encodingQuality(parseAcceptEncoding([]string{tt.header}), tt.encoding)
			zhtest.AssertEqual(t, tt.wantOK, found)
			zhtest.AssertEqual(t, tt.wantQ, q)
		})
	}
}

func TestIdentityQuality(t *testing.T) {
	tests := []struct {
		name   string
		header string
		wantQ  float64
	}{
		{"gzip only implies identity", "gzip", 1},
		{"identity listed", "identity;q=0.5", 0.5},
		{"identity refused", "identity;q=0", 0},
		{"wildcard q=0 refuses identity", "*;q=0", 0},
		{"exact identity overrides wildcard", "*;q=0, identity;q=0.5", 0.5},
		{"wildcard accepts identity", "*;q=0.5", 0.5},
		{"empty header accepts identity", "", 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.wantQ, identityQuality(parseAcceptEncoding([]string{tt.header})))
		})
	}
}

func TestCompress(t *testing.T) {
	middleware := New(Config{
		Types: []string{"text/html", "application/json"},
		Level: 9,
	})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/html")
		_, err := w.Write([]byte("test content for compression"))
		zhtest.AssertNoError(t, err)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)

	// Test decompression
	reader, err := gzip.NewReader(rr.Body)
	zhtest.AssertNoError(t, err)
	defer func() {
		_ = reader.Close()
	}()

	decompressed, err := io.ReadAll(reader)
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, "test content for compression", string(decompressed))
}

func TestCompressExcludedPaths(t *testing.T) {
	middleware := New(Config{
		ExcludedPaths: []string{"/health", "/metrics", "/api/internal/"},
	})

	tests := []struct {
		path           string
		shouldCompress bool
	}{
		{"/health", false},
		{"/metrics", false},
		{"/api/internal/", false},
		{"/api/internal/status", false},
		{"/api/public", true},
		{"/regular", true},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
				_, err := w.Write([]byte(strings.Repeat("test content ", 10)))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			hasCompression := rr.Header().Get(httpx.HeaderContentEncoding) != ""
			zhtest.AssertEqual(t, tt.shouldCompress, hasCompression)
		})
	}
}

func TestCompressAlgorithms(t *testing.T) {
	tests := []struct {
		name             string
		algorithms       []Algorithm
		acceptEncoding   string
		expectedEncoding string
	}{
		{
			name:             "gzip only",
			algorithms:       []Algorithm{Gzip},
			acceptEncoding:   "gzip, deflate",
			expectedEncoding: "gzip",
		},
		{
			name:             "deflate only",
			algorithms:       []Algorithm{Deflate},
			acceptEncoding:   "gzip, deflate",
			expectedEncoding: "deflate",
		},
		{
			name:             "no matching algorithm",
			algorithms:       []Algorithm{Gzip},
			acceptEncoding:   "deflate",
			expectedEncoding: "",
		},
		{
			name:             "both algorithms allowed",
			algorithms:       []Algorithm{Gzip, Deflate},
			acceptEncoding:   "deflate, gzip",
			expectedEncoding: "gzip", // gzip has higher precedence
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New(Config{
				Algorithms: tt.algorithms,
			})

			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
				_, err := w.Write([]byte(strings.Repeat("test content ", 10)))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, tt.acceptEncoding)
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, tt.expectedEncoding)
		})
	}
}

func TestCompressQualityAndIdentity(t *testing.T) {
	tests := []struct {
		name           string
		acceptEncoding *string
		expectEncoding string
		expectStatus   int
	}{
		{"highest quality wins", new("gzip;q=0.1, deflate;q=0.9"), httpx.ContentEncodingDeflate, http.StatusOK},
		{"q=0 exact is skipped", new("gzip;q=0, deflate;q=0.5"), httpx.ContentEncodingDeflate, http.StatusOK},
		{"q=0.0000 is refused", new("gzip;q=0.0000, deflate"), httpx.ContentEncodingDeflate, http.StatusOK},
		{"wildcard selects unlisted coding", new("gzip;q=0, *;q=0.5"), httpx.ContentEncodingDeflate, http.StatusOK},
		{"exact refusal beats wildcard", new("gzip;q=0, *;q=1"), httpx.ContentEncodingDeflate, http.StatusOK},
		{"equal quality uses config order", new("deflate, gzip"), httpx.ContentEncodingGzip, http.StatusOK},
		{"empty header serves identity", new(""), "", http.StatusOK},
		{"absent header serves identity", nil, "", http.StatusOK},
		{"identity only", new("identity"), "", http.StatusOK},
		{"unsupported coding with identity allowed", new("br"), "", http.StatusOK},
		{"identity refused", new("gzip;q=0, deflate;q=0, identity;q=0"), "", http.StatusNotAcceptable},
		{"wildcard q=0 refuses everything", new("*;q=0"), "", http.StatusNotAcceptable},
		{"unsupported coding with identity refused", new("br, identity;q=0"), "", http.StatusNotAcceptable},
	}

	middleware := New()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
				_, _ = w.Write([]byte(strings.Repeat("test content ", 20)))
			}))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.acceptEncoding != nil {
				req.Header.Set(httpx.HeaderAcceptEncoding, *tt.acceptEncoding)
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Status(tt.expectStatus)
			zhtest.AssertEqual(t, tt.expectEncoding, rr.Header().Get(httpx.HeaderContentEncoding))
			if tt.expectStatus == http.StatusNotAcceptable {
				zhtest.AssertTrue(t, hasVary(rr.Header(), httpx.HeaderAcceptEncoding))
			}
		})
	}
}

func hasVary(h http.Header, value string) bool {
	for _, vary := range h.Values(httpx.HeaderVary) {
		for token := range strings.SplitSeq(vary, ",") {
			if strings.EqualFold(strings.TrimSpace(token), value) {
				return true
			}
		}
	}
	return false
}

func TestCompressVary(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		status      int
		accept      string
		expectVary  bool
		expectCE    string
	}{
		{"compressed response", httpx.MIMETextPlain, http.StatusOK, "gzip", true, httpx.ContentEncodingGzip},
		{"identity served for compressible type", httpx.MIMETextPlain, http.StatusOK, "identity", true, ""},
		{"no accept header", httpx.MIMETextPlain, http.StatusOK, "", true, ""},
		{"unsupported content type", "image/png", http.StatusOK, "gzip", false, ""},
		{"not modified", httpx.MIMETextPlain, http.StatusNotModified, "gzip", true, ""},
		{"reset content", httpx.MIMETextPlain, http.StatusResetContent, "gzip", false, ""},
		{"partial content", httpx.MIMETextPlain, http.StatusPartialContent, "gzip", false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New()
			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, tt.contentType)
				w.WriteHeader(tt.status)
			}))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			if tt.accept != "" {
				req.Header.Set(httpx.HeaderAcceptEncoding, tt.accept)
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectVary, hasVary(rr.Header(), httpx.HeaderAcceptEncoding))
			zhtest.AssertEqual(t, tt.expectCE, rr.Header().Get(httpx.HeaderContentEncoding))
		})
	}

	t.Run("existing vary is not duplicated", func(t *testing.T) {
		middleware := New()
		handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			w.Header().Set(httpx.HeaderVary, httpx.HeaderAcceptEncoding)
			_, _ = w.Write([]byte("body"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, "gzip")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, 1, len(rr.Header().Values(httpx.HeaderVary)))
	})
}

type flushSnapshotWriter struct {
	*httptest.ResponseRecorder
	flushedHeader http.Header
}

func (w *flushSnapshotWriter) Flush() {
	if w.flushedHeader == nil {
		w.flushedHeader = w.ResponseRecorder.Header().Clone()
	}
	w.ResponseRecorder.Flush()
}

func TestCompressFlushBeforeWriteHeader(t *testing.T) {
	middleware := New()
	base := &flushSnapshotWriter{ResponseRecorder: httptest.NewRecorder()}
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		w.(http.Flusher).Flush()
		_, _ = w.Write([]byte(strings.Repeat("streamed ", 10)))
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, "gzip")
	handler.ServeHTTP(base, req)

	zhtest.AssertTrue(t, base.flushedHeader != nil)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, base.flushedHeader.Get(httpx.HeaderContentEncoding))
	zhtest.AssertTrue(t, hasVary(base.flushedHeader, httpx.HeaderAcceptEncoding))
}

func TestCompressDeflateUsesZlib(t *testing.T) {
	middleware := New(Config{Algorithms: []Algorithm{Deflate}})
	content := strings.Repeat("deflate content ", 20)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte(content))
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingDeflate)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingDeflate)

	reader, err := zlib.NewReader(rr.Body)
	zhtest.AssertNoError(t, err)
	defer func() {
		_ = reader.Close()
	}()
	decompressed, err := io.ReadAll(reader)
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, content, string(decompressed))
}

func TestCompressContentTypeNormalization(t *testing.T) {
	tests := []struct {
		name        string
		types       []string
		contentType string
		expectCE    string
	}{
		{"case insensitive content type", []string{"text/html"}, "Text/HTML; charset=utf-8", httpx.ContentEncodingGzip},
		{"whitespace in content type", []string{"text/html"}, " text/html ; charset=utf-8", httpx.ContentEncodingGzip},
		{"configured type normalized", []string{" TEXT/HTML "}, "text/html", httpx.ContentEncodingGzip},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			middleware := New(Config{Types: tt.types})
			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, tt.contentType)
				_, _ = w.Write([]byte(strings.Repeat("normalized ", 10)))
			}))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, "gzip")
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			zhtest.AssertEqual(t, tt.expectCE, rr.Header().Get(httpx.HeaderContentEncoding))
		})
	}
}

func TestCompressInvalidLevelPanics(t *testing.T) {
	for _, level := range []int{100, -3} {
		t.Run(fmt.Sprintf("config level %d", level), func(t *testing.T) {
			zhtest.AssertPanic(t, func() {
				_ = New(Config{Level: level})
			})
		})
		t.Run(fmt.Sprintf("compressor level %d", level), func(t *testing.T) {
			zhtest.AssertPanic(t, func() {
				_ = NewCompressor(Config{Level: level, Types: []string{"text/plain"}})
			})
		})
	}

	t.Run("encoder returning nil panics", func(t *testing.T) {
		c := NewCompressor(Config{Level: 6, Types: []string{"text/plain"}})
		zhtest.AssertPanic(t, func() {
			c.SetEncoder("nilencoder", func(w io.Writer, level int) io.Writer { return nil })
		})
	})
}

func TestCompressAllOptions(t *testing.T) {
	// Test all options working together
	middleware := New(Config{
		Level:         9,
		Types:         []string{"text/html", "application/json"},
		Algorithms:    []Algorithm{Gzip},
		ExcludedPaths: []string{"/health"},
	})

	tests := []struct {
		name             string
		path             string
		contentType      string
		content          string
		acceptEncoding   string
		expectedEncoding string
	}{
		{
			name:             "compressed HTML",
			path:             "/page",
			contentType:      "text/html",
			content:          strings.Repeat("html content ", 10),
			acceptEncoding:   "gzip",
			expectedEncoding: "gzip",
		},
		{
			name:             "excluded path not compressed",
			path:             "/health",
			contentType:      "text/html",
			content:          strings.Repeat("health check ", 10),
			acceptEncoding:   "gzip",
			expectedEncoding: "",
		},
		{
			name:             "unsupported content type",
			path:             "/image",
			contentType:      "image/png",
			content:          strings.Repeat("binary data ", 10),
			acceptEncoding:   "gzip",
			expectedEncoding: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, tt.contentType)
				_, err := w.Write([]byte(tt.content))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, tt.acceptEncoding)
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, tt.expectedEncoding)
		})
	}
}

func TestCompressor(t *testing.T) {
	mux := http.NewServeMux()

	compressor := NewCompressor(Config{Level: 5, Types: []string{"text/html", "text/css"}})
	zhtest.AssertTrue(t, len(compressor.encoders) == 0 || len(compressor.pooledEncoders) == 2)

	compressor.SetEncoder("nop", func(w io.Writer, _ int) io.Writer {
		return w
	})
	// Add nop to algorithm order so selectEncoder will consider it
	compressor.algorithmOrder = append([]Algorithm{Algorithm("nop")}, compressor.algorithmOrder...)
	compressor.algorithms[Algorithm("nop")] = true

	zhtest.AssertEqual(t, 1, len(compressor.encoders))

	// Use the compressor middleware with HTTP handlers
	mux.Handle("/gethtml", compressor.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/html")
		_, err := w.Write([]byte("textstring"))
		zhtest.AssertNoError(t, err)
	})))

	mux.Handle("/getcss", compressor.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/css")
		_, err := w.Write([]byte("textstring"))
		zhtest.AssertNoError(t, err)
	})))

	mux.Handle("/getplain", compressor.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, err := w.Write([]byte("textstring"))
		zhtest.AssertNoError(t, err)
	})))

	ts := httptest.NewServer(mux)
	defer ts.Close()

	tests := []struct {
		name              string
		path              string
		expectedEncoding  string
		acceptedEncodings []string
	}{
		{
			name:              "no expected encodings due to no accepted encodings",
			path:              "/gethtml",
			acceptedEncodings: nil,
			expectedEncoding:  "",
		},
		{
			name:              "no expected encodings due to content type",
			path:              "/getplain",
			acceptedEncodings: nil,
			expectedEncoding:  "",
		},
		{
			name:              "gzip is only encoding",
			path:              "/gethtml",
			acceptedEncodings: []string{"gzip"},
			expectedEncoding:  "gzip",
		},
		{
			name:              "gzip is preferred over deflate",
			path:              "/getcss",
			acceptedEncodings: []string{"gzip", "deflate"},
			expectedEncoding:  "gzip",
		},
		{
			name:              "deflate is used",
			path:              "/getcss",
			acceptedEncodings: []string{"deflate"},
			expectedEncoding:  "deflate",
		},
		{
			name:              "nop is preferred",
			path:              "/getcss",
			acceptedEncodings: []string{"nop, gzip, deflate"},
			expectedEncoding:  "nop",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			resp, respString := testRequestWithAcceptedEncodings(t, ts, http.MethodGet, tc.path, tc.acceptedEncodings...)
			zhtest.AssertEqual(t, "textstring", respString)
			zhtest.AssertEqual(t, tc.expectedEncoding, resp.Header.Get(httpx.HeaderContentEncoding))
		})
	}
}

func TestCompressorWildcards(t *testing.T) {
	tests := []struct {
		name       string
		recover    string
		types      []string
		typesCount int
		wcCount    int
	}{
		{
			name:       "defaults",
			typesCount: 11,
		},
		{
			name:       "no wildcard",
			types:      []string{"text/plain", "text/html"},
			typesCount: 2,
		},
		{
			name:    "invalid wildcard #1",
			types:   []string{"audio/*wav"},
			recover: "middleware/compress: Unsupported content-type wildcard pattern 'audio/*wav'. Only '/*' supported",
		},
		{
			name:    "invalid wildcard #2",
			types:   []string{"application*/*"},
			recover: "middleware/compress: Unsupported content-type wildcard pattern 'application*/*'. Only '/*' supported",
		},
		{
			name:    "valid wildcard",
			types:   []string{"text/*"},
			wcCount: 1,
		},
		{
			name:       "mixed",
			types:      []string{"audio/wav", "text/*"},
			typesCount: 1,
			wcCount:    1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if tt.recover == "" {
					tt.recover = "<nil>"
				}
				if r := recover(); tt.recover != fmt.Sprintf("%v", r) {
					zhtest.AssertFailf(t, "Unexpected value recovered: %v", r)
				}
			}()
			compressor := NewCompressor(Config{Level: 5, Types: tt.types})
			zhtest.AssertEqual(t, tt.typesCount, len(compressor.allowedTypes))
			zhtest.AssertEqual(t, tt.wcCount, len(compressor.allowedWildcards))
		})
	}
}

func TestCompressorLevels(t *testing.T) {
	tests := []struct {
		name  string
		level int
	}{
		{"best speed", 1},
		{"default", 6},
		{"best compression", 9},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			compressor := NewCompressor(Config{Level: tt.level, Types: []string{"text/plain"}})

			handler := compressor.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
				_, err := w.Write([]byte(strings.Repeat("test data ", 100)))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, "/test", nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)

			// Verify the data can be decompressed
			reader, err := gzip.NewReader(rr.Body)
			zhtest.AssertNoError(t, err)
			defer func() {
				_ = reader.Close()
			}()

			_, err = io.ReadAll(reader)
			zhtest.AssertNoError(t, err)
		})
	}
}

func TestCompressConfigDefaults(t *testing.T) {
	tests := []struct {
		name           string
		config         Config
		description    string
		shouldCompress bool
	}{
		{
			name:           "no config - use all defaults",
			config:         Config{},
			description:    "Should use default level, types, algorithms, and excluded paths",
			shouldCompress: true,
		},
		{
			name:           "zero level - fallback to default",
			config:         Config{Level: 0},
			description:    "Level 0 should fallback to default level (6)",
			shouldCompress: true,
		},
		{
			name:           "negative level - fallback to default",
			config:         Config{Level: -1},
			description:    "Negative level should fallback to default",
			shouldCompress: true,
		},
		{
			name:           "nil types - use defaults",
			config:         Config{Types: nil},
			description:    "Nil types should use default compressible types",
			shouldCompress: true,
		},
		{
			name:           "nil algorithms - use defaults",
			config:         Config{Algorithms: nil},
			description:    "Nil algorithms should use default algorithms (gzip, deflate)",
			shouldCompress: true,
		},
		{
			name:           "nil excluded paths - use defaults",
			config:         Config{ExcludedPaths: nil},
			description:    "Nil excluded paths should use default (empty list)",
			shouldCompress: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mw := New(tt.config)
			handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, "text/html")
				_, err := w.Write([]byte(strings.Repeat("test content ", 50)))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			hasCompression := rr.Header().Get(httpx.HeaderContentEncoding) != ""
			zhtest.AssertEqual(t, tt.shouldCompress, hasCompression)
		})
	}
}

func TestCompressConfigExplicitEmptyValues(t *testing.T) {
	tests := []struct {
		name              string
		config            Config
		description       string
		expectCompression bool
	}{
		{
			name:              "empty algorithms slice - disable compression",
			config:            Config{Algorithms: []Algorithm{}},
			description:       "Empty algorithms slice should disable all compression algorithms",
			expectCompression: false,
		},
		{
			name:              "empty excluded paths - allow compression",
			config:            Config{ExcludedPaths: []string{}},
			description:       "Empty excluded paths should allow compression on all paths",
			expectCompression: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mw := New(tt.config)
			handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, "text/html")
				_, err := w.Write([]byte(strings.Repeat("test content ", 50)))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			hasCompression := rr.Header().Get(httpx.HeaderContentEncoding) != ""
			zhtest.AssertEqual(t, tt.expectCompression, hasCompression)
		})
	}
}

func TestCompressConfigDefaultsVsOverrides(t *testing.T) {
	t.Run("defaults used when config values are nil or invalid", func(t *testing.T) {
		mw := New(Config{
			Level:         0,   // Should fallback to default (6)
			Types:         nil, // Should use defaults
			Algorithms:    nil, // Should use defaults
			ExcludedPaths: nil, // Should use defaults
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, "application/json") // Default compressible type
			_, err := w.Write([]byte(strings.Repeat("json data ", 50)))
			zhtest.AssertNoError(t, err)
		}))

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)

		zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)
	})

	t.Run("overrides work when explicitly set", func(t *testing.T) {
		mw := New(Config{
			Level:      9,                       // Explicit level
			Types:      []string{"text/custom"}, // Custom type only
			Algorithms: []Algorithm{Gzip},       // Gzip only
		})

		// Test with non-matching type
		handler1 := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, "application/json") // Not in custom types
			_, err := w.Write([]byte(strings.Repeat("json data ", 50)))
			zhtest.AssertNoError(t, err)
		}))

		req1 := httptest.NewRequest(http.MethodGet, "/", nil)
		req1.Header.Set(httpx.HeaderAcceptEncoding, "gzip")
		rr1 := httptest.NewRecorder()
		handler1.ServeHTTP(rr1, req1)

		zhtest.AssertWith(t, rr1).HeaderNotExists(httpx.HeaderContentEncoding)

		// Test with matching custom type
		handler2 := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, "text/custom") // Matches custom types
			_, err := w.Write([]byte(strings.Repeat("custom data ", 50)))
			zhtest.AssertNoError(t, err)
		}))

		req2 := httptest.NewRequest(http.MethodGet, "/", nil)
		req2.Header.Set(httpx.HeaderAcceptEncoding, "gzip")
		rr2 := httptest.NewRecorder()
		handler2.ServeHTTP(rr2, req2)

		zhtest.AssertWith(t, rr2).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)
	})
}

func testRequestWithAcceptedEncodings(t *testing.T, ts *httptest.Server, method, path string, encodings ...string) (*http.Response, string) {
	req, err := http.NewRequest(method, ts.URL+path, nil)
	zhtest.AssertNoError(t, err)

	if len(encodings) > 0 {
		encodingsString := strings.Join(encodings, ",")
		req.Header.Set(httpx.HeaderAcceptEncoding, encodingsString)
	}

	resp, err := http.DefaultClient.Do(req)
	zhtest.AssertNoError(t, err)

	respBody := decodeResponseBody(t, resp)
	defer func() {
		_ = resp.Body.Close()
	}()

	return resp, respBody
}

func decodeResponseBody(t *testing.T, resp *http.Response) string {
	var reader io.ReadCloser
	switch resp.Header.Get(httpx.HeaderContentEncoding) {
	case "gzip":
		var err error
		reader, err = gzip.NewReader(resp.Body)
		zhtest.AssertNoError(t, err)
	case "deflate":
		var err error
		reader, err = zlib.NewReader(resp.Body)
		zhtest.AssertNoError(t, err)
	default:
		reader = resp.Body
	}
	respBody, err := io.ReadAll(reader)
	zhtest.AssertNoError(t, err)

	if reader != resp.Body {
		_ = reader.Close()
	}

	return string(respBody)
}

func TestCompress_Metrics(t *testing.T) {
	reg := metrics.NewRegistry()
	mw := New(Config{
		Types: []string{"text/plain"},
	})

	metricsMw := metrics.NewMiddleware(metrics.Config{
		Registry:      reg,
		Enabled:       new(true),
		PathLabelFunc: func(p string) string { return p },
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
		_, _ = w.Write([]byte(strings.Repeat("test content ", 100)))
	}))
	wrapped := metricsMw(handler)

	// Test gzip compression
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rr := httptest.NewRecorder()
	wrapped.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, "gzip", rr.Header().Get(httpx.HeaderContentEncoding))

	// Check metrics
	families := reg.Gather()
	var reqCounter *metrics.MetricFamily
	for _, f := range families {
		if f.Name == "compress_requests_total" {
			reqCounter = &f
			break
		}
	}
	zhtest.AssertNotNil(t, reqCounter)

	hasGzip := false
	for _, m := range reqCounter.Metrics {
		if m.Labels["encoding"] == "gzip" && m.Counter > 0 {
			hasGzip = true
			break
		}
	}
	zhtest.AssertTrue(t, hasGzip)
}

func TestCompress_WriteHeader_MultipleCalls(t *testing.T) {
	mw := New(Config{
		Types: []string{"text/html"},
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/html")
		w.WriteHeader(http.StatusOK)
		// Subsequent WriteHeader calls should be ignored (standard library behavior)
		w.WriteHeader(http.StatusInternalServerError)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("test content"))
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// The status code should be 200 (first WriteHeader), not 404 or 500
	zhtest.AssertEqual(t, http.StatusOK, rr.Code)
}

func TestCompress_HEADRequest_ContentEncoding(t *testing.T) {
	// Test that HEAD requests return Content-Encoding header when compression is applicable
	// even when Content-Type is not explicitly set (relies on default detection)
	mw := New(Config{
		Types: []string{"text/html"},
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Handler does NOT set Content-Type explicitly
		// This simulates real-world cases where WriteHeader is called before Content-Type is determined
		w.WriteHeader(http.StatusOK)
		// Note: No body written, which is typical for HEAD requests
	}))

	req := httptest.NewRequest(http.MethodHead, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// HEAD requests should still return Content-Encoding header when Accept-Encoding is sent
	// because the middleware should assume compression is possible
	encoding := rr.Header().Get(httpx.HeaderContentEncoding)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, encoding)
}

func TestCompress_HEADRequest_WithContentType_ContentEncoding(t *testing.T) {
	// Test that HEAD requests return Content-Encoding header when Content-Type is set
	mw := New(Config{
		Types: []string{"text/html"},
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/html")
		w.WriteHeader(http.StatusOK)
		// Note: No body written, which is typical for HEAD requests
	}))

	req := httptest.NewRequest(http.MethodHead, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// HEAD requests should return Content-Encoding header when Content-Type is compressible
	encoding := rr.Header().Get(httpx.HeaderContentEncoding)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, encoding)
}

func TestCompress_HEADRequest_NoContentLength(t *testing.T) {
	// Test that HEAD requests don't have Content-Length set for compressed responses
	// since we can't know the compressed size without actually compressing
	mw := New(Config{
		Types: []string{"text/html"},
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "text/html")
		_, _ = w.Write([]byte("test content that would be compressed"))
	}))

	req := httptest.NewRequest(http.MethodHead, "/test", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rr := httptest.NewRecorder()

	handler.ServeHTTP(rr, req)

	// HEAD requests should not have Content-Length for compressed responses
	// since we can't determine the compressed size without actually compressing
	contentLength := rr.Header().Get(httpx.HeaderContentLength)
	zhtest.AssertEqual(t, "", contentLength)

	// But Content-Encoding should still be set
	encoding := rr.Header().Get(httpx.HeaderContentEncoding)
	zhtest.AssertEqual(t, httpx.ContentEncodingGzip, encoding)
}

func TestCompress_IncludedPaths(t *testing.T) {
	middleware := New(Config{
		IncludedPaths: []string{"/api/", "/compress/*"},
	})

	tests := []struct {
		path           string
		shouldCompress bool
	}{
		{"/api/data", true},
		{"/api/users", true},
		{"/compress/anything", true},
		{"/other", false},
		{"/health", false},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
				_, err := w.Write([]byte(strings.Repeat("test content ", 10)))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
			rr := httptest.NewRecorder()

			handler.ServeHTTP(rr, req)

			hasCompression := rr.Header().Get(httpx.HeaderContentEncoding) != ""
			zhtest.AssertEqual(t, tt.shouldCompress, hasCompression)
		})
	}
}

func TestCompress_BothExcludedAndIncludedPathsPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			zhtest.AssertFail(t, "expected panic when both ExcludedPaths and IncludedPaths are set")
		}
	}()

	_ = New(Config{
		ExcludedPaths: []string{"/health"},
		IncludedPaths: []string{"/api"},
	})
}

// TestCompressionProvider tests the pluggable Provider interface
func TestCompressionProvider(t *testing.T) {
	t.Run("custom encoder is registered and used", func(t *testing.T) {
		nopEncoder := &testEncoder{encoding: "nop"}
		provider := &testProvider{encoders: map[string]Encoder{
			"nop": nopEncoder,
		}}

		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{"nop", Gzip},
			Providers:  []Provider{provider},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, "nop")
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, "nop")
		zhtest.AssertTrue(t, nopEncoder.used)
	})

	t.Run("provider returns nil for unsupported encoding", func(t *testing.T) {
		provider := &testProvider{encoders: map[string]Encoder{}}

		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{Gzip},
			Providers:  []Provider{provider},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		// Request gzip which is built-in, not from provider
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)
	})

	t.Run("custom encoder with level parameter", func(t *testing.T) {
		levelEncoder := &testEncoderWithLevel{encoding: "testlevel"}
		provider := &testProvider{encoders: map[string]Encoder{
			"testlevel": levelEncoder,
		}}

		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{"testlevel"},
			Level:      9,
			Providers:  []Provider{provider},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, "testlevel")
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, 9, levelEncoder.receivedLevel)
	})

	t.Run("multiple custom encoders from provider", func(t *testing.T) {
		encoder1 := &testEncoder{encoding: "custom1"}
		encoder2 := &testEncoder{encoding: "custom2"}
		provider := &testProvider{encoders: map[string]Encoder{
			"custom1": encoder1,
			"custom2": encoder2,
		}}

		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{"custom1", "custom2"},
			Providers:  []Provider{provider},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		// Test first custom encoder
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req1.Header.Set(httpx.HeaderAcceptEncoding, "custom1")
		rr1 := httptest.NewRecorder()
		handler.ServeHTTP(rr1, req1)
		zhtest.AssertWith(t, rr1).Header(httpx.HeaderContentEncoding, "custom1")

		// Test second custom encoder
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set(httpx.HeaderAcceptEncoding, "custom2")
		rr2 := httptest.NewRecorder()
		handler.ServeHTTP(rr2, req2)
		zhtest.AssertWith(t, rr2).Header(httpx.HeaderContentEncoding, "custom2")
	})

	t.Run("custom encoder alongside built-in", func(t *testing.T) {
		customEncoder := &testEncoder{encoding: "custom"}
		provider := &testProvider{encoders: map[string]Encoder{
			"custom": customEncoder,
		}}

		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{Gzip, "custom"},
			Providers:  []Provider{provider},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		// Test built-in gzip still works
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req1.Header.Set(httpx.HeaderAcceptEncoding, "gzip")
		rr1 := httptest.NewRecorder()
		handler.ServeHTTP(rr1, req1)
		zhtest.AssertWith(t, rr1).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)

		// Test custom encoder
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set(httpx.HeaderAcceptEncoding, "custom")
		rr2 := httptest.NewRecorder()
		handler.ServeHTTP(rr2, req2)
		zhtest.AssertWith(t, rr2).Header(httpx.HeaderContentEncoding, "custom")
	})

	t.Run("multiple providers", func(t *testing.T) {
		encoder1 := &testEncoder{encoding: "brotli"}
		encoder2 := &testEncoder{encoding: "zstd"}
		provider1 := &testProvider{encoders: map[string]Encoder{
			"brotli": encoder1,
		}}
		provider2 := &testProvider{encoders: map[string]Encoder{
			"zstd": encoder2,
		}}

		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{"brotli", "zstd"},
			Providers:  []Provider{provider1, provider2},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		// Test first provider's encoder
		req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req1.Header.Set(httpx.HeaderAcceptEncoding, "brotli")
		rr1 := httptest.NewRecorder()
		handler.ServeHTTP(rr1, req1)
		zhtest.AssertWith(t, rr1).Header(httpx.HeaderContentEncoding, "brotli")

		// Test second provider's encoder
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set(httpx.HeaderAcceptEncoding, "zstd")
		rr2 := httptest.NewRecorder()
		handler.ServeHTTP(rr2, req2)
		zhtest.AssertWith(t, rr2).Header(httpx.HeaderContentEncoding, "zstd")
	})

	t.Run("nil provider uses defaults only", func(t *testing.T) {
		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{Gzip},
			Providers:  nil,
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, httpx.ContentEncodingGzip)
	})

	t.Run("algorithms order determines precedence with providers", func(t *testing.T) {
		// When both algorithms are acceptable, the first one in Algorithms list should be chosen
		brotliEncoder := &testEncoder{encoding: "br"}
		zstdEncoder := &testEncoder{encoding: "zstd"}

		brotliProvider := &testProvider{encoders: map[string]Encoder{
			"br": brotliEncoder,
		}}
		zstdProvider := &testProvider{encoders: map[string]Encoder{
			"zstd": zstdEncoder,
		}}

		// Test with zstd first in algorithms - it should be preferred
		mw := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{"zstd", "br"},
			Providers:  []Provider{brotliProvider, zstdProvider},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		// Client accepts both, but zstd should be chosen (first in Algorithms)
		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, "br, zstd")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		zhtest.AssertWith(t, rr).Header(httpx.HeaderContentEncoding, "zstd")

		// Test with brotli first in algorithms - it should be preferred
		mw2 := New(Config{
			Types:      []string{"text/plain"},
			Algorithms: []Algorithm{"br", "zstd"},
			Providers:  []Provider{zstdProvider, brotliProvider},
		})

		handler2 := mw2(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			_, _ = w.Write([]byte("test content"))
		}))

		// Client accepts both, but brotli should be chosen (first in Algorithms)
		req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		req2.Header.Set(httpx.HeaderAcceptEncoding, "br, zstd")
		rr2 := httptest.NewRecorder()
		handler2.ServeHTTP(rr2, req2)
		zhtest.AssertWith(t, rr2).Header(httpx.HeaderContentEncoding, "br")
	})
}

// testEncoder is a simple test implementation of Encoder
type testEncoder struct {
	encoding string
	used     bool
}

func (e *testEncoder) Encode(w io.Writer, level int) io.Writer {
	e.used = true
	return w
}

func (e *testEncoder) Encoding() string {
	return e.encoding
}

// testEncoderWithLevel captures the level parameter for verification
type testEncoderWithLevel struct {
	encoding      string
	receivedLevel int
}

func (e *testEncoderWithLevel) Encode(w io.Writer, level int) io.Writer {
	e.receivedLevel = level
	return w
}

func (e *testEncoderWithLevel) Encoding() string {
	return e.encoding
}

// testProvider is a test implementation of Provider
type testProvider struct {
	encoders map[string]Encoder
}

func (p *testProvider) GetEncoder(encoding string) Encoder {
	if enc, ok := p.encoders[encoding]; ok {
		return enc
	}
	return nil
}

// TestCompress_WriteHeaderBeforeWrite tests that calling WriteHeader before Write
// still works correctly with compression middleware
func TestCompress_WriteHeaderBeforeWrite(t *testing.T) {
	t.Run("status code is preserved when WriteHeader is called before Write", func(t *testing.T) {
		mw := New(Config{
			Types: []string{"text/html"},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextHTML)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<html><body>Not Found</body></html>"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusNotFound, rr.Code)
		zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rr.Header().Get(httpx.HeaderContentEncoding))
	})

	t.Run("non-200 status codes work correctly", func(t *testing.T) {
		mw := New(Config{
			Types: []string{"application/json"},
		})

		testCases := []int{
			http.StatusBadRequest,
			http.StatusUnauthorized,
			http.StatusForbidden,
			http.StatusNotFound,
			http.StatusInternalServerError,
		}

		for _, status := range testCases {
			t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
				handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"error":"test"}`))
				}))

				req := httptest.NewRequest(http.MethodGet, "/test", nil)
				req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
				rr := httptest.NewRecorder()

				handler.ServeHTTP(rr, req)

				zhtest.AssertEqual(t, status, rr.Code)
			})
		}
	})

	t.Run("multiple WriteHeader calls use first status", func(t *testing.T) {
		mw := New(Config{
			Types: []string{"text/plain"},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)
			w.WriteHeader(http.StatusNotFound)
			w.WriteHeader(http.StatusOK) // Should be ignored
			_, _ = w.Write([]byte("content"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusNotFound, rr.Code)
	})

	t.Run("implicit 200 when Write is called without WriteHeader", func(t *testing.T) {
		mw := New(Config{
			Types: []string{"text/html"},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextHTML)
			// No WriteHeader call - Write should trigger implicit 200
			_, _ = w.Write([]byte("<html>content</html>"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)
		zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rr.Header().Get(httpx.HeaderContentEncoding))
	})

	t.Run("non-compressible types are not compressed", func(t *testing.T) {
		mw := New(Config{
			Types: []string{"text/html"}, // Only HTML, not images
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, "image/png")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("fake-image-data"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test.png", nil)
		req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, http.StatusOK, rr.Code)

		// Should NOT have Content-Encoding header since image/png is not compressible
		zhtest.AssertEqual(t, "", rr.Header().Get(httpx.HeaderContentEncoding))
	})

	t.Run("no compression when Accept-Encoding not set", func(t *testing.T) {
		mw := New(Config{
			Types: []string{"text/html"},
		})

		handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMETextHTML)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>content</html>"))
		}))

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		// No Accept-Encoding header
		rr := httptest.NewRecorder()

		handler.ServeHTTP(rr, req)

		zhtest.AssertEqual(t, "", rr.Header().Get(httpx.HeaderContentEncoding))
	})
}

func TestCompressStructuredSyntaxSuffixes(t *testing.T) {
	// RFC 6839 suffixes: +json and +xml are compressible whenever their base
	// type is allowed, regardless of the vendor prefix.
	tests := []struct {
		name        string
		contentType string
	}{
		{"openapi json", "application/openapi+json; charset=utf-8"},
		{"problem json", "application/problem+json"},
		{"ld json", "application/ld+json"},
		{"vnd api json", "application/vnd.api+json"},
		{"generic xml", "application/vnd.example+xml"},
		{"text xml", "text/vnd.example+xml"},
	}

	middleware := New()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(httpx.HeaderContentType, tt.contentType)
				_, err := w.Write([]byte(strings.Repeat(`{"test":true}`, 10)))
				zhtest.AssertNoError(t, err)
			}))

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			zhtest.AssertEqual(t, httpx.ContentEncodingGzip, rr.Header().Get(httpx.HeaderContentEncoding))
		})
	}
}

func TestCompressStructuredSuffixRespectsAllowedTypes(t *testing.T) {
	// Without application/json in the allowed types, +json must stay plain.
	middleware := New(Config{Types: []string{httpx.MIMETextHTML}})

	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "application/problem+json")
		_, err := w.Write([]byte(`{"detail":"nope"}`))
		zhtest.AssertNoError(t, err)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(httpx.HeaderAcceptEncoding, httpx.ContentEncodingGzip)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	zhtest.AssertEqual(t, "", rr.Header().Get(httpx.HeaderContentEncoding))
}

type tracedResponse struct {
	status int
	oneXX  []int
	body   string
	header http.Header
}

func doTracedRequest(t *testing.T, handler http.Handler, method string) tracedResponse {
	t.Helper()

	srv := httptest.NewServer(handler)
	defer srv.Close()

	var oneXX []int
	trace := &httptrace.ClientTrace{
		Got1xxResponse: func(code int, _ textproto.MIMEHeader) error {
			oneXX = append(oneXX, code)
			return nil
		},
	}
	req, err := http.NewRequestWithContext(
		httptrace.WithClientTrace(context.Background(), trace),
		method, srv.URL+"/", nil,
	)
	zhtest.AssertNoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	zhtest.AssertNoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	zhtest.AssertNoError(t, err)

	return tracedResponse{
		status: resp.StatusCode,
		oneXX:  oneXX,
		body:   string(body),
		header: resp.Header.Clone(),
	}
}

func TestCompress_EarlyHintsDoNotCommitFinalStatus(t *testing.T) {
	handler := New()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlainCharset)
		w.Header().Add(httpx.HeaderLink, `</style.css>; rel="preload"; as="style"`)
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("missing"))
	}))

	resp := doTracedRequest(t, handler, http.MethodGet)
	zhtest.AssertEqual(t, http.StatusNotFound, resp.status)
	zhtest.AssertEqual(t, []int{http.StatusEarlyHints}, resp.oneXX)
	zhtest.AssertEqual(t, "missing", resp.body)
}

func TestNewCompressor_UnknownAlgorithmPanics(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		_ = NewCompressor(Config{Algorithms: []Algorithm{"unknown"}})
	})
}
