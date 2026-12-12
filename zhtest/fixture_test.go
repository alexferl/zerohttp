package zhtest

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("read error") }

func TestFixtureSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "api.json")
	f := Fixture{Exchanges: []Exchange{{
		Request: RecordedRequest{
			Method: http.MethodPost,
			URL:    "https://example.com/users",
			Header: http.Header{"X-Test": {"1"}},
			Body:   []byte("request"),
		},
		Response: RecordedResponse{
			Status: http.StatusCreated,
			Header: http.Header{"Content-Type": {"text/plain"}},
			Body:   []byte("response"),
		},
	}}}

	AssertNoError(t, f.Save(path))

	got, err := LoadFixture(path)
	AssertNoError(t, err)
	AssertDeepEqual(t, f, *got)
}

func TestRecorderRecordReplay(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("X-Echo", string(body))
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("recorded:" + r.Method))
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "api.json")

	rec, err := NewFixtureRecorder(path, RecordMode)
	AssertNoError(t, err)

	client := &http.Client{Transport: rec}
	resp, err := client.Post(srv.URL+"/users", "text/plain", strings.NewReader("hello"))
	AssertNoError(t, err)
	body, err := io.ReadAll(resp.Body)
	AssertNoError(t, err)
	AssertNoError(t, resp.Body.Close())
	AssertEqual(t, http.StatusCreated, resp.StatusCode)
	AssertEqual(t, "recorded:POST", string(body))
	AssertEqual(t, "hello", resp.Header.Get("X-Echo"))
	AssertNoError(t, rec.Close())
	AssertEqual(t, int32(1), hits.Load())

	f, err := LoadFixture(path)
	AssertNoError(t, err)
	AssertEqual(t, 1, len(f.Exchanges))
	AssertEqual(t, "hello", string(f.Exchanges[0].Request.Body))

	replay, err := NewFixtureRecorder(path, ReplayMode)
	AssertNoError(t, err)
	client = &http.Client{Transport: replay}
	resp, err = client.Post(srv.URL+"/users", "text/plain", strings.NewReader("hello"))
	AssertNoError(t, err)
	body, err = io.ReadAll(resp.Body)
	AssertNoError(t, err)
	AssertNoError(t, resp.Body.Close())
	AssertEqual(t, http.StatusCreated, resp.StatusCode)
	AssertEqual(t, "recorded:POST", string(body))
	AssertEqual(t, "hello", resp.Header.Get("X-Echo"))
	AssertEqual(t, int32(1), hits.Load())
}

func TestRecorderNoMatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	f := Fixture{Exchanges: []Exchange{{
		Request:  RecordedRequest{Method: http.MethodGet, URL: "https://example.com/a"},
		Response: RecordedResponse{Status: http.StatusOK},
	}}}
	AssertNoError(t, f.Save(path))

	rec, err := NewFixtureRecorder(path, ReplayMode)
	AssertNoError(t, err)

	_, err = (&http.Client{Transport: rec}).Get("https://example.com/b")
	AssertError(t, err)
	AssertContains(t, err.Error(), "no fixture exchange matches")
}

func TestRecorderRecordsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("boom")
	})

	rec, err := NewFixtureRecorder(path, RecordMode, WithTransport(rt))
	AssertNoError(t, err)

	_, err = (&http.Client{Transport: rec}).Get("https://example.com/x")
	AssertError(t, err)
	AssertNoError(t, rec.Close())

	replay, err := NewFixtureRecorder(path, ReplayMode)
	AssertNoError(t, err)

	_, err = (&http.Client{Transport: replay}).Get("https://example.com/x")
	AssertError(t, err)
	AssertContains(t, err.Error(), "boom")
}

func TestRecorderMissingFixture(t *testing.T) {
	_, err := NewFixtureRecorder(filepath.Join(t.TempDir(), "missing.json"), ReplayMode)
	AssertError(t, err)
}

func TestNewTestRecorder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "api.json")
	f := Fixture{Exchanges: []Exchange{{
		Request:  RecordedRequest{Method: http.MethodGet, URL: srv.URL},
		Response: RecordedResponse{Status: http.StatusOK, Body: []byte("ok")},
	}}}
	AssertNoError(t, f.Save(path))

	rec := NewTestRecorder(t, path)
	resp, err := (&http.Client{Transport: rec}).Get(srv.URL)
	AssertNoError(t, err)
	body, err := io.ReadAll(resp.Body)
	AssertNoError(t, err)
	AssertNoError(t, resp.Body.Close())
	AssertEqual(t, "ok", string(body))
}

func TestNewTestClient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "api.json")
	f := Fixture{Exchanges: []Exchange{{
		Request:  RecordedRequest{Method: http.MethodGet, URL: srv.URL},
		Response: RecordedResponse{Status: http.StatusOK, Body: []byte("ok")},
	}}}
	AssertNoError(t, f.Save(path))

	client := NewTestClient(t, path)
	resp, err := client.Get(srv.URL)
	AssertNoError(t, err)
	body, err := io.ReadAll(resp.Body)
	AssertNoError(t, err)
	AssertNoError(t, resp.Body.Close())
	AssertEqual(t, "ok", string(body))
}

func TestRecordExchange(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("got:" + string(body)))
	})

	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("hello"))
	ex, err := RecordExchange(handler, req)
	AssertNoError(t, err)
	AssertEqual(t, http.MethodPost, ex.Request.Method)
	AssertEqual(t, "hello", string(ex.Request.Body))
	AssertEqual(t, http.StatusAccepted, ex.Response.Status)
	AssertEqual(t, "got:hello", string(ex.Response.Body))
}

func TestRecordExchange_RedactsCredentials(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "secret"})
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Proxy-Authorization", "Basic secret")
	req.Header.Set("Cookie", "session=secret")

	ex, err := RecordExchange(handler, req)
	AssertNoError(t, err)
	AssertEqual(t, RedactedHeaderValue, ex.Request.Header.Get("Authorization"))
	AssertEqual(t, RedactedHeaderValue, ex.Request.Header.Get("Proxy-Authorization"))
	AssertEqual(t, RedactedHeaderValue, ex.Request.Header.Get("Cookie"))
	AssertEqual(t, RedactedHeaderValue, ex.Response.Header.Get("Set-Cookie"))
}

func TestRecorder_RedactsCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Set-Cookie": {"session=secret"}},
			Body:       io.NopCloser(strings.NewReader("ok")),
		}, nil
	})
	rec, err := NewFixtureRecorder(path, RecordMode, WithTransport(rt))
	AssertNoError(t, err)

	req := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Cookie", "session=secret")
	_, err = rec.RoundTrip(req)
	AssertNoError(t, err)
	AssertNoError(t, rec.Save())

	f, err := LoadFixture(path)
	AssertNoError(t, err)
	AssertEqual(t, RedactedHeaderValue, f.Exchanges[0].Request.Header.Get("Authorization"))
	AssertEqual(t, RedactedHeaderValue, f.Exchanges[0].Request.Header.Get("Cookie"))
	AssertEqual(t, RedactedHeaderValue, f.Exchanges[0].Response.Header.Get("Set-Cookie"))
	AssertEqual(t, "ok", string(f.Exchanges[0].Response.Body))
}

func TestCompareResponse_RedactsSensitiveHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	http.SetCookie(rec, &http.Cookie{Name: "session", Value: "actual"})
	rec.WriteHeader(http.StatusOK)

	err := compareResponse(RecordedResponse{
		Status: http.StatusOK,
		Header: http.Header{"Set-Cookie": {RedactedHeaderValue}},
	}, rec.Result())
	AssertNoError(t, err)
}

func TestCompareResponse_IgnoreHeaders(t *testing.T) {
	want := RecordedResponse{
		Status: http.StatusOK,
		Header: http.Header{"X-Request-Id": {"recorded"}},
	}

	rec := httptest.NewRecorder()
	rec.Header().Set("X-Request-ID", "actual")
	rec.WriteHeader(http.StatusOK)
	AssertError(t, compareResponse(want, rec.Result()))

	rec = httptest.NewRecorder()
	rec.Header().Set("X-Request-ID", "actual")
	rec.WriteHeader(http.StatusOK)
	AssertNoError(t, compareResponse(want, rec.Result(), IgnoreHeaders("x-request-id")))
}

func TestAssertExchange(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello"))
	})

	req := httptest.NewRequest(http.MethodGet, "/hello", nil)
	path := filepath.Join(t.TempDir(), "exchange.json")

	ex, err := RecordExchange(handler, req)
	AssertNoError(t, err)
	AssertNoError(t, (Fixture{Exchanges: []Exchange{*ex}}).Save(path))

	AssertExchange(t, handler, httptest.NewRequest(http.MethodGet, "/hello", nil), path)
}

func TestCompareResponseMismatch(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello"))
	})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	err := compareResponse(RecordedResponse{Status: http.StatusTeapot}, rec.Result())
	AssertError(t, err)
	AssertContains(t, err.Error(), "status")

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	err = compareResponse(RecordedResponse{Status: http.StatusOK, Body: []byte("bye")}, rec.Result())
	AssertError(t, err)
	AssertContains(t, err.Error(), "body")

	AssertNoError(t, compareResponse(RecordedResponse{Status: http.StatusOK}, &http.Response{
		StatusCode: http.StatusOK,
	}))
}

func TestRecordedRequestRequest(t *testing.T) {
	req, err := RecordedRequest{
		Method: http.MethodPost,
		URL:    "https://example.com/users",
		Header: http.Header{"X-Test": {"1"}},
		Body:   []byte("body"),
	}.Request()
	AssertNoError(t, err)
	AssertEqual(t, http.MethodPost, req.Method)
	AssertEqual(t, "https://example.com/users", req.URL.String())
	AssertEqual(t, "1", req.Header.Get("X-Test"))

	body, err := io.ReadAll(req.Body)
	AssertNoError(t, err)
	AssertEqual(t, "body", string(body))

	_, err = RecordedRequest{Method: http.MethodGet, URL: "://bad"}.Request()
	AssertError(t, err)

	req, err = RecordedRequest{Method: http.MethodGet, URL: "/x"}.Request()
	AssertNoError(t, err)
	AssertNotNil(t, req.Header)
}

func TestModeString(t *testing.T) {
	AssertEqual(t, "replay", ReplayMode.String())
	AssertEqual(t, "record", RecordMode.String())
}

func TestRecorderPathAndReplaySave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	f := Fixture{Exchanges: []Exchange{{
		Request:  RecordedRequest{Method: http.MethodGet, URL: "https://example.com/a"},
		Response: RecordedResponse{Status: http.StatusOK},
	}}}
	AssertNoError(t, f.Save(path))

	rec, err := NewFixtureRecorder(path, ReplayMode)
	AssertNoError(t, err)
	AssertEqual(t, ReplayMode, rec.Mode())
	AssertEqual(t, path, rec.Path())
	AssertNoError(t, rec.Save())
	AssertNoError(t, rec.Close())
}

func TestRecorderCustomMatcher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	f := Fixture{Exchanges: []Exchange{{
		Request:  RecordedRequest{Method: http.MethodGet, URL: "https://example.com/a"},
		Response: RecordedResponse{Status: http.StatusOK, Body: []byte("ok")},
	}}}
	AssertNoError(t, f.Save(path))

	rec, err := NewFixtureRecorder(path, ReplayMode, WithMatcher(func(req *http.Request, ex *Exchange) bool {
		return req.Header.Get("X-Match") == "yes"
	}))
	AssertNoError(t, err)

	req, err := http.NewRequest(http.MethodGet, "https://example.com/other", nil)
	AssertNoError(t, err)
	req.Header.Set("X-Match", "yes")

	resp, err := (&http.Client{Transport: rec}).Do(req)
	AssertNoError(t, err)
	body, err := io.ReadAll(resp.Body)
	AssertNoError(t, err)
	AssertNoError(t, resp.Body.Close())
	AssertEqual(t, "ok", string(body))
}

func TestFixtureSaveErrors(t *testing.T) {
	dir := t.TempDir()

	path := filepath.Join(dir, "asdir")
	AssertNoError(t, os.Mkdir(path, 0o755))
	AssertError(t, (Fixture{}).Save(path))

	file := filepath.Join(dir, "file")
	AssertNoError(t, os.WriteFile(file, []byte("x"), 0o644))
	AssertError(t, (Fixture{}).Save(filepath.Join(file, "child", "fixture.json")))
}

func TestLoadFixtureInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	AssertNoError(t, os.WriteFile(path, []byte("{"), 0o644))

	_, err := LoadFixture(path)
	AssertError(t, err)
}

func TestRecorderBodyErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	rec, err := NewFixtureRecorder(path, RecordMode)
	AssertNoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "https://example.com/x", nil)
	req.Body = io.NopCloser(errReader{})
	_, err = rec.RoundTrip(req)
	AssertError(t, err)
	AssertContains(t, err.Error(), "read request body")

	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(errReader{})}, nil
	})
	rec, err = NewFixtureRecorder(filepath.Join(t.TempDir(), "api2.json"), RecordMode, WithTransport(rt))
	AssertNoError(t, err)

	_, err = rec.RoundTrip(httptest.NewRequest(http.MethodGet, "https://example.com/x", nil))
	AssertError(t, err)
	AssertContains(t, err.Error(), "read response body")

	rt = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusNoContent}, nil
	})
	rec, err = NewFixtureRecorder(filepath.Join(t.TempDir(), "api3.json"), RecordMode, WithTransport(rt))
	AssertNoError(t, err)

	resp, err := rec.RoundTrip(httptest.NewRequest(http.MethodGet, "https://example.com/x", nil))
	AssertNoError(t, err)
	AssertNotNil(t, resp)
	AssertNil(t, resp.Body)
}

func TestRecorderReplayConsumesExchanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "api.json")
	f := Fixture{Exchanges: []Exchange{{
		Request:  RecordedRequest{Method: http.MethodGet, URL: "https://example.com/x"},
		Response: RecordedResponse{Status: http.StatusOK, Body: []byte("ok")},
	}}}
	AssertNoError(t, f.Save(path))

	rec, err := NewFixtureRecorder(path, ReplayMode)
	AssertNoError(t, err)
	client := &http.Client{Transport: rec}

	resp, err := client.Get("https://example.com/x")
	AssertNoError(t, err)
	AssertNoError(t, resp.Body.Close())

	_, err = client.Get("https://example.com/x")
	AssertError(t, err)
	AssertContains(t, err.Error(), "no fixture exchange matches")
}

func TestRecorderGetBody(t *testing.T) {
	rt := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	})

	rec, err := NewFixtureRecorder(filepath.Join(t.TempDir(), "api.json"), RecordMode, WithTransport(rt))
	AssertNoError(t, err)

	req := httptest.NewRequest(http.MethodPost, "https://example.com/x", strings.NewReader("body"))
	_, err = rec.RoundTrip(req)
	AssertNoError(t, err)
	AssertNotNil(t, req.GetBody)

	body, err := req.GetBody()
	AssertNoError(t, err)
	defer func() { _ = body.Close() }()

	data, err := io.ReadAll(body)
	AssertNoError(t, err)
	AssertEqual(t, "body", string(data))
}

func TestRecordExchangeBodyError(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Body = io.NopCloser(errReader{})

	_, err := RecordExchange(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), req)
	AssertError(t, err)
	AssertContains(t, err.Error(), "read request body")
}

func TestCompareResponseBodyError(t *testing.T) {
	err := compareResponse(RecordedResponse{Status: http.StatusOK}, &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(errReader{}),
	})
	AssertError(t, err)
	AssertContains(t, err.Error(), "read response body")
}

func TestHeadersEqual(t *testing.T) {
	AssertTrue(t, headersEqual(http.Header{"A": {"1"}}, http.Header{"A": {"1"}}))
	AssertFalse(t, headersEqual(http.Header{"A": {"1"}}, http.Header{"A": {"2"}}))
	AssertFalse(t, headersEqual(http.Header{"A": {"1"}}, http.Header{"B": {"1"}}))
	AssertFalse(t, headersEqual(http.Header{"A": {"1"}}, http.Header{"A": {"1"}, "B": {"2"}}))
}

func TestRecordedResponseDefaults(t *testing.T) {
	resp, err := (RecordedResponse{}).response(httptest.NewRequest(http.MethodGet, "/", nil))
	AssertNoError(t, err)
	AssertEqual(t, http.StatusOK, resp.StatusCode)
	AssertNotNil(t, resp.Header)

	_, err = (RecordedResponse{Error: "boom"}).response(nil)
	AssertError(t, err)
	AssertContains(t, err.Error(), "boom")
}

func TestAssertExchangeUpdate(t *testing.T) {
	old := *updateFlag
	*updateFlag = true
	t.Cleanup(func() { *updateFlag = old })

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("hello"))
	})
	path := filepath.Join(t.TempDir(), "exchange.json")

	AssertExchange(t, handler, httptest.NewRequest(http.MethodGet, "/hello", nil), path)

	f, err := LoadFixture(path)
	AssertNoError(t, err)
	AssertEqual(t, 1, len(f.Exchanges))
}

func TestNewTestRecorderRecord(t *testing.T) {
	old := *updateFlag
	*updateFlag = true
	t.Cleanup(func() { *updateFlag = old })

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "api.json")
	rec := NewTestRecorder(t, path)
	AssertEqual(t, RecordMode, rec.Mode())

	resp, err := (&http.Client{Transport: rec}).Get(srv.URL)
	AssertNoError(t, err)
	body, err := io.ReadAll(resp.Body)
	AssertNoError(t, err)
	AssertNoError(t, resp.Body.Close())
	AssertEqual(t, "ok", string(body))

	AssertNoError(t, rec.Save())

	f, err := LoadFixture(path)
	AssertNoError(t, err)
	AssertEqual(t, 1, len(f.Exchanges))
}
