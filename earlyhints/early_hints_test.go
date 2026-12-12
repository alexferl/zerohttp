package earlyhints

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestLink_String(t *testing.T) {
	tests := []struct {
		name string
		link Link
		want string
	}{
		{
			name: "full",
			link: Link{URI: "/styles.css", Rel: "preload", Params: []string{`as="style"`}},
			want: `</styles.css>; rel="preload"; as="style"`,
		},
		{
			name: "no rel or params",
			link: Link{URI: "/styles.css"},
			want: `</styles.css>`,
		},
		{
			name: "empty param ignored",
			link: Link{URI: "/styles.css", Rel: "preload", Params: []string{"", `as="style"`}},
			want: `</styles.css>; rel="preload"; as="style"`,
		},
		{
			name: "encodes URI delimiters and control characters",
			link: Link{URI: "/a>b\r\nX-Evil: 1"},
			want: `</a%3Eb%0D%0AX-Evil:%201>`,
		},
		{
			name: "escapes quoted relation",
			link: Link{URI: "/styles.css", Rel: `pre"load\test`},
			want: `</styles.css>; rel="pre\"load\\test"`,
		},
		{
			name: "sanitizes parameters",
			link: Link{URI: "/styles.css", Params: []string{"as=\"style\"\r\nX-Evil: 1"}},
			want: `</styles.css>; as="style" X-Evil: 1`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertEqual(t, tt.want, tt.link.String())
		})
	}
}

func TestSendSanitizesRawLinks(t *testing.T) {
	rr := httptest.NewRecorder()
	Send(rr, "</a>\r\nX-Evil: 1")

	got := rr.Header().Get(httpx.HeaderLink)
	zhtest.AssertEqual(t, "</a> X-Evil: 1", got)
	zhtest.AssertFalse(t, strings.ContainsAny(got, "\r\n"))
}

func TestSend(t *testing.T) {
	var codes []int
	var headers []http.Header

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Send(w,
			`</styles.css>; rel="preload"; as="style"`,
			`</app.js>; rel="preload"; as="script"`,
			"",
		)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	trace := &httptrace.ClientTrace{
		Got1xxResponse: func(code int, header textproto.MIMEHeader) error {
			codes = append(codes, code)
			headers = append(headers, http.Header(header).Clone())
			return nil
		},
	}
	req, err := http.NewRequestWithContext(
		httptrace.WithClientTrace(context.Background(), trace),
		http.MethodGet, srv.URL, nil,
	)
	zhtest.AssertNoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	zhtest.AssertNoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	zhtest.AssertNoError(t, err)

	zhtest.AssertEqual(t, []int{http.StatusEarlyHints}, codes)
	zhtest.AssertEqual(t, 2, len(headers[0].Values(httpx.HeaderLink)))
	zhtest.AssertEqual(t, "ok", string(body))
	zhtest.AssertEqual(t, http.StatusOK, resp.StatusCode)
	// RFC 8297 permits keeping the headers on the final response.
	zhtest.AssertTrue(t, strings.Contains(resp.Header.Get(httpx.HeaderLink), "</styles.css>"))
}

func TestSendLinks(t *testing.T) {
	w := newTrackingWriter()
	SendLinks(w,
		Link{URI: "/styles.css", Rel: "preload", Params: []string{`as="style"`}},
		Link{},
	)

	zhtest.AssertEqual(t, []int{http.StatusEarlyHints}, w.codes)
	zhtest.AssertEqual(t, `</styles.css>; rel="preload"; as="style"`, w.Header().Get(httpx.HeaderLink))
}

func TestSend_NoLinks(t *testing.T) {
	w := newTrackingWriter()
	Send(w)
	Send(w, "")
	Send(nil, "</a>")

	zhtest.AssertEqual(t, 0, len(w.codes))
	zhtest.AssertEqual(t, "", w.Header().Get(httpx.HeaderLink))
}

type trackingWriter struct {
	header http.Header
	codes  []int
	buf    bytes.Buffer
}

func newTrackingWriter() *trackingWriter {
	return &trackingWriter{header: make(http.Header)}
}

func (w *trackingWriter) Header() http.Header {
	return w.header
}

func (w *trackingWriter) WriteHeader(code int) {
	w.codes = append(w.codes, code)
}

func (w *trackingWriter) Write(p []byte) (int, error) {
	return w.buf.Write(p)
}
