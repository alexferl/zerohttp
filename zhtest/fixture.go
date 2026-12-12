package zhtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

// RedactedHeaderValue replaces credential-bearing header values in recorded
// fixtures and in response comparisons.
const RedactedHeaderValue = "[REDACTED]"

// sensitiveHeaders are stored as RedactedHeaderValue instead of their real
// values when an exchange is recorded.
var sensitiveHeaders = map[string]struct{}{
	"Authorization":       {},
	"Proxy-Authorization": {},
	"Cookie":              {},
	"Set-Cookie":          {},
}

// redactHeaders replaces the values of credential-bearing headers in place.
func redactHeaders(h http.Header) http.Header {
	for key := range h {
		if _, ok := sensitiveHeaders[http.CanonicalHeaderKey(key)]; !ok {
			continue
		}
		for i := range h[key] {
			h[key][i] = RedactedHeaderValue
		}
	}
	return h
}

// Fixture is a recorded sequence of HTTP exchanges.
type Fixture struct {
	Exchanges []Exchange `json:"exchanges"`
}

// Exchange is one recorded request and response pair.
type Exchange struct {
	Request  RecordedRequest  `json:"request"`
	Response RecordedResponse `json:"response"`
}

// RecordedRequest is the request half of an Exchange.
type RecordedRequest struct {
	Method string      `json:"method"`
	URL    string      `json:"url"`
	Header http.Header `json:"header,omitempty"`
	Body   []byte      `json:"body,omitempty"`
}

// RecordedResponse is the response half of an Exchange. Error is set when the
// recorded transport returned an error instead of a response.
type RecordedResponse struct {
	Status int         `json:"status,omitempty"`
	Header http.Header `json:"header,omitempty"`
	Body   []byte      `json:"body,omitempty"`
	Error  string      `json:"error,omitempty"`
}

// Save writes the fixture to path as indented JSON, creating parent
// directories as needed.
func (f Fixture) Save(path string) error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("zhtest: encode fixture: %w", err)
	}
	data = append(data, '\n')

	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("zhtest: create fixture directory %s: %w", dir, err)
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("zhtest: write fixture %s: %w", path, err)
	}
	return nil
}

// LoadFixture reads a fixture from path.
func LoadFixture(path string) (*Fixture, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("zhtest: read fixture %s: %w", path, err)
	}

	var f Fixture
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("zhtest: decode fixture %s: %w", path, err)
	}
	return &f, nil
}

// Request builds an *http.Request from the recorded request.
func (r RecordedRequest) Request() (*http.Request, error) {
	req, err := http.NewRequest(r.Method, r.URL, bytes.NewReader(r.Body))
	if err != nil {
		return nil, err
	}
	req.Header = r.Header.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	return req, nil
}

// RecordExchange serves req through handler and captures the request and
// response. Authorization, Proxy-Authorization, Cookie, and Set-Cookie header
// values are recorded as RedactedHeaderValue.
func RecordExchange(handler http.Handler, req *http.Request) (*Exchange, error) {
	body, err := readRequestBody(req)
	if err != nil {
		return nil, err
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	resp := rec.Result()
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("zhtest: read response body: %w", err)
	}

	return &Exchange{
		Request: RecordedRequest{
			Method: req.Method,
			URL:    req.URL.String(),
			Header: redactHeaders(req.Header.Clone()),
			Body:   body,
		},
		Response: RecordedResponse{
			Status: resp.StatusCode,
			Header: redactHeaders(resp.Header.Clone()),
			Body:   respBody,
		},
	}, nil
}

// ExchangeOption configures fixture comparison.
type ExchangeOption func(*exchangeOptions)

type exchangeOptions struct {
	ignoredHeaders map[string]struct{}
}

// IgnoreHeaders marks response headers to ignore when comparing a fixture.
// Header names are canonicalized. The default volatile headers are always
// ignored.
func IgnoreHeaders(headers ...string) ExchangeOption {
	return func(o *exchangeOptions) {
		if o.ignoredHeaders == nil {
			o.ignoredHeaders = make(map[string]struct{}, len(headers))
		}
		for _, h := range headers {
			o.ignoredHeaders[http.CanonicalHeaderKey(h)] = struct{}{}
		}
	}
}

func newExchangeOptions(opts []ExchangeOption) exchangeOptions {
	var o exchangeOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	return o
}

// AssertExchange compares the response from handler for req with the fixture
// at path.
//
// Run the test with -zhtest.update (or ZHTEST_UPDATE=1) to record the
// fixture. Otherwise the handler is served and its status, body, and
// non-volatile headers are compared with the recorded response. Use
// [IgnoreHeaders] to ignore additional response headers.
//
// Example:
//
//	zhtest.AssertExchange(t, handler, req, "testdata/get_user.json")
func AssertExchange(t testing.TB, handler http.Handler, req *http.Request, path string, opts ...ExchangeOption) {
	t.Helper()

	if updating() {
		ex, err := RecordExchange(handler, req)
		if err != nil {
			t.Fatalf("zhtest: record exchange: %v", err)
		}
		if err := (Fixture{Exchanges: []Exchange{*ex}}).Save(path); err != nil {
			t.Fatalf("zhtest: %v", err)
		}
		t.Logf("updated fixture %s", path)
		return
	}

	f, err := LoadFixture(path)
	if err != nil {
		t.Fatalf("zhtest: %v", err)
	}
	if len(f.Exchanges) == 0 {
		t.Fatalf("zhtest: fixture %s has no exchanges", path)
	}

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if err := compareResponse(f.Exchanges[0].Response, rec.Result(), opts...); err != nil {
		t.Errorf("zhtest: fixture %s mismatch: %v", path, err)
	}
}

// compareResponse compares a recorded response with an actual response.
func compareResponse(want RecordedResponse, got *http.Response, opts ...ExchangeOption) error {
	var body []byte
	if got.Body != nil {
		defer func() { _ = got.Body.Close() }()

		var err error
		body, err = io.ReadAll(got.Body)
		if err != nil {
			return fmt.Errorf("read response body: %w", err)
		}
	}

	if want.Status != got.StatusCode {
		return fmt.Errorf("status: want %d, got %d", want.Status, got.StatusCode)
	}
	if !bytes.Equal(want.Body, body) {
		return fmt.Errorf("body mismatch%s", textDiff(want.Body, body))
	}
	o := newExchangeOptions(opts)
	if wh, gh := cleanHeaders(want.Header, o.ignoredHeaders), cleanHeaders(got.Header, o.ignoredHeaders); !headersEqual(wh, gh) {
		return fmt.Errorf("headers: want %v, got %v", wh, gh)
	}
	return nil
}

// cleanHeaders canonicalizes header keys, redacts credentials, and removes
// headers that vary between otherwise identical responses.
func cleanHeaders(h http.Header, ignored map[string]struct{}) http.Header {
	c := make(http.Header, len(h))
	for k, v := range h {
		c[http.CanonicalHeaderKey(k)] = append([]string(nil), v...)
	}
	redactHeaders(c)
	for k := range c {
		if isDefaultIgnoredHeader(k) {
			c.Del(k)
			continue
		}
		if _, ok := ignored[k]; ok {
			c.Del(k)
		}
	}
	return c
}

func isDefaultIgnoredHeader(key string) bool {
	switch key {
	case "Connection", "Content-Length", "Date", "Transfer-Encoding":
		return true
	default:
		return false
	}
}

func headersEqual(a, b http.Header) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || !slices.Equal(av, bv) {
			return false
		}
	}
	return true
}

// Mode selects whether a Recorder records or replays exchanges.
type Mode int

const (
	// ReplayMode serves responses from the fixture file.
	ReplayMode Mode = iota
	// RecordMode calls the underlying transport and records the exchanges.
	RecordMode
)

func (m Mode) String() string {
	switch m {
	case RecordMode:
		return "record"
	default:
		return "replay"
	}
}

// MatchFunc reports whether a request matches a recorded exchange.
type MatchFunc func(req *http.Request, ex *Exchange) bool

// MatchMethodAndURL matches exchanges by HTTP method and full URL.
func MatchMethodAndURL(req *http.Request, ex *Exchange) bool {
	return req.Method == ex.Request.Method && req.URL.String() == ex.Request.URL
}

// RecorderOption configures a Recorder.
type RecorderOption func(*Recorder)

// WithTransport sets the transport used in RecordMode.
func WithTransport(rt http.RoundTripper) RecorderOption {
	return func(r *Recorder) { r.transport = rt }
}

// WithMatcher sets the function used to match requests to exchanges in
// ReplayMode.
func WithMatcher(m MatchFunc) RecorderOption {
	return func(r *Recorder) { r.match = m }
}

// Recorder is an http.RoundTripper that records or replays HTTP exchanges.
//
// In RecordMode it delegates to an underlying transport, stores each request
// and response, and writes them to a fixture on Save. Authorization,
// Proxy-Authorization, Cookie, and Set-Cookie header values are stored as
// RedactedHeaderValue. In ReplayMode it serves responses from a previously
// recorded fixture without making network calls.
type Recorder struct {
	mu        sync.Mutex
	path      string
	mode      Mode
	transport http.RoundTripper
	match     MatchFunc
	fixture   Fixture
	used      []bool
	recorded  Fixture
}

// NewFixtureRecorder creates a Recorder for path. In ReplayMode the fixture
// is loaded immediately and a missing or invalid file returns an error.
func NewFixtureRecorder(path string, mode Mode, opts ...RecorderOption) (*Recorder, error) {
	r := &Recorder{
		path:      path,
		mode:      mode,
		transport: http.DefaultTransport,
		match:     MatchMethodAndURL,
	}
	for _, opt := range opts {
		opt(r)
	}
	if r.transport == nil {
		r.transport = http.DefaultTransport
	}
	if r.match == nil {
		r.match = MatchMethodAndURL
	}

	if mode == ReplayMode {
		f, err := LoadFixture(path)
		if err != nil {
			return nil, err
		}
		r.fixture = *f
		r.used = make([]bool, len(f.Exchanges))
	}

	return r, nil
}

// NewTestRecorder creates a Recorder for a test. When updates are enabled it
// records and saves the fixture on test cleanup. Otherwise it replays an
// existing fixture and fails the test when the fixture is missing.
func NewTestRecorder(t testing.TB, path string, opts ...RecorderOption) *Recorder {
	t.Helper()

	mode := ReplayMode
	if updating() {
		mode = RecordMode
	} else if _, err := os.Stat(path); err != nil {
		t.Fatalf("zhtest: fixture %s does not exist; run go test -zhtest.update or set ZHTEST_UPDATE=1 to record it", path)
	}

	r, err := NewFixtureRecorder(path, mode, opts...)
	if err != nil {
		t.Fatalf("zhtest: %v", err)
	}

	t.Cleanup(func() {
		if r.Mode() == RecordMode {
			if err := r.Save(); err != nil {
				t.Errorf("zhtest: %v", err)
			}
		}
	})

	return r
}

// NewTestClient creates an *http.Client that records or replays HTTP
// exchanges through a Recorder.
//
// Example:
//
//	client := zhtest.NewTestClient(t, "testdata/api.json")
//	resp, err := client.Get("https://api.example.com/users/1")
func NewTestClient(t testing.TB, path string, opts ...RecorderOption) *http.Client {
	t.Helper()
	return &http.Client{Transport: NewTestRecorder(t, path, opts...)}
}

// RoundTrip implements http.RoundTripper.
func (r *Recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	if r.mode == RecordMode {
		return r.record(req)
	}
	return r.replay(req)
}

// Save writes recorded exchanges to the fixture path. It is a no-op in
// ReplayMode.
func (r *Recorder) Save() error {
	if r.mode != RecordMode {
		return nil
	}

	r.mu.Lock()
	f := Fixture{Exchanges: append([]Exchange(nil), r.recorded.Exchanges...)}
	r.mu.Unlock()

	return f.Save(r.path)
}

// Close saves the fixture in RecordMode and does nothing in ReplayMode.
func (r *Recorder) Close() error {
	return r.Save()
}

// Mode returns the recorder mode.
func (r *Recorder) Mode() Mode {
	return r.mode
}

// Path returns the fixture path.
func (r *Recorder) Path() string {
	return r.path
}

func (r *Recorder) record(req *http.Request) (*http.Response, error) {
	body, err := readRequestBody(req)
	if err != nil {
		return nil, err
	}

	resp, err := r.transport.RoundTrip(req)
	if err != nil {
		r.append(Exchange{
			Request: RecordedRequest{
				Method: req.Method,
				URL:    req.URL.String(),
				Header: redactHeaders(req.Header.Clone()),
				Body:   body,
			},
			Response: RecordedResponse{Error: err.Error()},
		})
		return nil, err
	}

	var respBody []byte
	if resp.Body != nil {
		respBody, err = io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("zhtest: read response body: %w", err)
		}
		resp.Body = io.NopCloser(bytes.NewReader(respBody))
	}

	r.append(Exchange{
		Request: RecordedRequest{
			Method: req.Method,
			URL:    req.URL.String(),
			Header: redactHeaders(req.Header.Clone()),
			Body:   body,
		},
		Response: RecordedResponse{
			Status: resp.StatusCode,
			Header: redactHeaders(resp.Header.Clone()),
			Body:   respBody,
		},
	})

	return resp, nil
}

func (r *Recorder) append(ex Exchange) {
	r.mu.Lock()
	r.recorded.Exchanges = append(r.recorded.Exchanges, ex)
	r.mu.Unlock()
}

func (r *Recorder) replay(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for i := range r.fixture.Exchanges {
		if r.used[i] {
			continue
		}
		ex := &r.fixture.Exchanges[i]
		if r.match(req, ex) {
			r.used[i] = true
			return ex.Response.response(req)
		}
	}

	return nil, fmt.Errorf("zhtest: no fixture exchange matches %s %s in %s", req.Method, req.URL, r.path)
}

func (rr RecordedResponse) response(req *http.Request) (*http.Response, error) {
	if rr.Error != "" {
		return nil, errors.New(rr.Error)
	}

	status := rr.Status
	if status == 0 {
		status = http.StatusOK
	}

	header := rr.Header.Clone()
	if header == nil {
		header = make(http.Header)
	}

	return &http.Response{
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode:    status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        header,
		Body:          io.NopCloser(bytes.NewReader(rr.Body)),
		ContentLength: int64(len(rr.Body)),
		Request:       req,
	}, nil
}

// readRequestBody reads req.Body into memory and restores it so the request
// can still be sent.
func readRequestBody(req *http.Request) ([]byte, error) {
	if req.Body == nil {
		return nil, nil
	}

	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, fmt.Errorf("zhtest: read request body: %w", err)
	}
	_ = req.Body.Close()

	req.Body = io.NopCloser(bytes.NewReader(body))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}

	return body, nil
}
