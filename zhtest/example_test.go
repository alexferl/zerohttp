package zhtest_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/alexferl/zerohttp/zhtest"
)

func ExampleNewFixtureRecorder() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	dir, err := os.MkdirTemp("", "zhtest-example")
	if err != nil {
		panic(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "api.json")

	rec, err := zhtest.NewFixtureRecorder(path, zhtest.RecordMode)
	if err != nil {
		panic(err)
	}
	resp, err := (&http.Client{Transport: rec}).Get(srv.URL)
	if err != nil {
		panic(err)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		panic(err)
	}
	_ = resp.Body.Close()
	if err := rec.Close(); err != nil {
		panic(err)
	}
	fmt.Println(resp.StatusCode, string(body))

	replay, err := zhtest.NewFixtureRecorder(path, zhtest.ReplayMode)
	if err != nil {
		panic(err)
	}
	resp, err = (&http.Client{Transport: replay}).Get(srv.URL)
	if err != nil {
		panic(err)
	}
	body, err = io.ReadAll(resp.Body)
	if err != nil {
		panic(err)
	}
	_ = resp.Body.Close()
	fmt.Println(resp.StatusCode, string(body))

	// Output:
	// 201 hello
	// 201 hello
}

func ExampleAssertGolden() {
	w := httptest.NewRecorder()
	_, _ = w.Write([]byte(`{"message":"hello"}`))

	// In a real test, t is the *testing.T from the test function.
	var t testing.TB
	zhtest.AssertGolden(t, w, "response")
}

func ExampleAssertExchange() {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello"))
	})
	req := httptest.NewRequest(http.MethodGet, "/hello", nil)

	// In a real test, t is the *testing.T from the test function.
	var t testing.TB
	zhtest.AssertExchange(t, handler, req, "testdata/exchange.json")
}
