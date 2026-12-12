// Package zhtest provides testing utilities for zerohttp applications.
//
// This package uses only Go's standard library (net/http/httptest) to maintain
// the zero external dependencies constraint.
//
// # Quick Start
//
// Build and serve test requests:
//
//	func TestGetUser(t *testing.T) {
//	    router := setupRouter()
//
//	    req := zhtest.NewRequest(http.MethodGet, "/users/123").Build()
//	    w := zhtest.Serve(router, req)
//
//	    zhtest.AssertWith(t, w).Status(http.StatusOK)
//	}
//
// # Stateful Client
//
// Use [NewClient] when a test depends on cookies carried between requests,
// such as sessions and CSRF protection:
//
//	client := zhtest.NewClient(router)
//	client.Serve(zhtest.NewRequest(http.MethodPost, "/login").
//	    WithJSON(credentials).Build())
//
//	w := client.Serve(zhtest.NewRequest(http.MethodGet, "/me").Build())
//	zhtest.AssertWith(t, w).Status(http.StatusOK)
//
// Every Client has its own cookie jar, so two clients model two independent
// browsers. Serve follows redirects and does not modify the caller's request.
// Relative requests are scoped to https:// so Secure cookies (the default for
// csrf and jwtauth) are replayed; use an absolute http:// URL when testing a
// plain-HTTP client.
//
// # Request Builder
//
// Build requests with a fluent API:
//
//	req := zhtest.NewRequest(http.MethodPost, "/users").
//	    WithHeader(httpx.HeaderAuthorization, "Bearer token").
//	    WithJSON(zh.M{"name": "John", "email": "john@example.com"}).
//	    Build()
//
// Use WithHost, WithRemoteAddr, and WithContext to set request fields that are
// not part of the URL. WithJSON panics if the value cannot be marshaled, so a
// broken request fails at construction instead of only when the handler reads
// the body.
//
// # Response Assertions
//
// Chain assertions for readable tests:
//
//	zhtest.AssertWith(t, w).
//	    Status(http.StatusCreated).
//	    Header(httpx.HeaderContentType, "application/json").
//	    JSONPathEqual("name", "John").
//	    JSONPathEqual("email", "john@example.com").
//	    JSONPathNotEqual("status", "inactive").
//	    JSONPathExists("id").
//	    JSONPathNotExists("password")
//
// Use [Assert] when no testing.TB is available. A failed [Assert] panics with
// a descriptive message instead of being silently ignored. [AssertWith] stops
// the test at the first failed assertion.
//
// # General Assertions
//
// Use standalone assertion functions for general test assertions:
//
// Error Assertions:
//
//	zhtest.AssertNoError(t, err)
//	zhtest.AssertError(t, err)
//	zhtest.AssertErrorIs(t, err, os.ErrNotExist)
//	zhtest.AssertErrorContains(t, err, "connection refused")
//
// Nil/NotNil Assertions:
//
//	zhtest.AssertNil(t, ptr)
//	zhtest.AssertNotNil(t, result)
//
// Equality Assertions:
//
//	zhtest.AssertEqual(t, 42, result)
//	zhtest.AssertNotEqual(t, "old", result)
//	zhtest.AssertDeepEqual(t, []int{1, 2, 3}, result)
//
// Boolean Assertions:
//
//	zhtest.AssertTrue(t, len(items) > 0)
//	zhtest.AssertFalse(t, len(items) == 0)
//
// Empty/NotEmpty Assertions:
//
//	zhtest.AssertEmpty(t, "")
//	zhtest.AssertEmpty(t, []int{})
//	zhtest.AssertNotEmpty(t, "hello")
//	zhtest.AssertNotEmpty(t, []int{1, 2, 3})
//
// Collection Assertions:
//
//	zhtest.AssertLen(t, []int{1, 2, 3}, 3)
//	zhtest.AssertContains(t, []int{1, 2, 3}, 2)
//	zhtest.AssertNotContains(t, []int{1, 2, 3}, 4)
//
// Type Assertions:
//
//	zhtest.AssertIsType(t, (*MyError)(nil), err)
//	zhtest.AssertImplements(t, (*io.Reader)(nil), myReader)
//
// AssertIsType accepts either a value or pointer type, ignoring one level of
// pointer indirection.
//
// # Testing Problem Details
//
// Assert RFC 9457 Problem Detail responses:
//
//	zhtest.AssertWith(t, w).
//	    IsProblemDetail().
//	    ProblemDetailStatus(http.StatusUnprocessableEntity).
//	    ProblemDetailTitle("Unprocessable Entity")
//
// # Testing Middleware
//
// Test middleware in isolation:
//
//	mw := cors.New(cors.DefaultConfig())
//	w := zhtest.TestMiddleware(mw, req)
//	zhtest.AssertWith(t, w).Header(httpx.HeaderAccessControlAllowOrigin, "*")
//
// # Golden Files
//
// Compare response bodies or rendered output against files under testdata:
//
//	zhtest.AssertGolden(t, w, "get_user")
//	zhtest.AssertGoldenString(t, html, "index")
//
// Run go test with -zhtest.update (or set ZHTEST_UPDATE=1) to create or
// update golden files. Pass WithGoldenDir to use a directory other than
// testdata.
//
// # HTTP Fixtures
//
// Record outbound HTTP exchanges and replay them without network access:
//
//	client := zhtest.NewTestClient(t, "testdata/api.json")
//	resp, err := client.Get("https://api.example.com/users/1")
//
// The first run with -zhtest.update records the fixture; later runs replay
// it. Use NewFixtureRecorder directly to control the mode or transport.
//
// Snapshot an inbound handler response:
//
//	zhtest.AssertExchange(t, handler, req, "testdata/get_user.json")
//
// Pass IgnoreHeaders to AssertExchange to ignore response headers that vary
// between runs.
//
// # Direct Handler Testing
//
// Test handlers directly:
//
//	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
//	    zh.Render.JSON(w, http.StatusOK, zh.M{"ok": true})
//	})
//	w := zhtest.TestHandler(handler, req)
//	zhtest.AssertWith(t, w).Status(http.StatusOK)
//
// Use NewServer when a handler needs a real connection, such as a WebSocket
// upgrade, HTTP hijacking, or live streaming.
package zhtest
