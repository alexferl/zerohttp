package zhtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"mime"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Assert creates a new Assertions instance for the given ResponseRecorder.
// This is a convenience function that doesn't require passing testing.TB.
// A failed assertion panics with a descriptive message; use AssertWith to
// report failures through testing.T instead.
//
// Example:
//
//	w := httptest.NewRecorder()
//	router.ServeHTTP(w, req)
//	zhtest.Assert(w).Status(http.StatusOK)
func Assert(w *httptest.ResponseRecorder) *Assertions {
	return &Assertions{resp: &Response{w}, t: nil}
}

// AssertWith creates a new Assertions instance that reports failures through
// the test. It accepts [testing.TB], so it works with tests and benchmarks.
//
// Example:
//
//	w := httptest.NewRecorder()
//	router.ServeHTTP(w, req)
//	zhtest.AssertWith(t, w).Status(http.StatusOK)
func AssertWith(t testing.TB, w *httptest.ResponseRecorder) *Assertions {
	return &Assertions{resp: &Response{w}, t: t}
}

// Assertions provides fluent assertion methods for HTTP responses.
type Assertions struct {
	resp *Response
	t    testing.TB
}

// fail reports a test failure. Without a testing.TB it panics so an assertion
// can never fail silently. With a testing.TB it stops the test immediately, so
// later assertions do not run against a response that already failed.
func (a *Assertions) fail(format string, args ...any) {
	if a.t == nil {
		panic("zhtest: assertion failed: " + fmt.Sprintf(format, args...))
	}
	a.t.Helper()
	a.t.Fatalf(format, args...)
}

// Status asserts that the response status code equals the expected value.
//
// Example:
//
//	zhtest.AssertWith(t, w).Status(http.StatusOK)
func (a *Assertions) Status(expected int) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Code != expected {
		a.fail("expected status %d, got %d", expected, a.resp.Code)
	}
	return a
}

// StatusNot asserts that the response status code does not equal the given value.
//
// Example:
//
//	zhtest.AssertWith(t, w).StatusNot(http.StatusNotFound)
func (a *Assertions) StatusNot(unexpected int) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Code == unexpected {
		a.fail("expected status not to be %d, but it was", unexpected)
	}
	return a
}

// StatusBetween asserts that the response status code is within the given range (inclusive).
//
// Example:
//
//	zhtest.AssertWith(t, w).StatusBetween(200, 299)
func (a *Assertions) StatusBetween(min, max int) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Code < min || a.resp.Code > max {
		a.fail("expected status between %d and %d, got %d", min, max, a.resp.Code)
	}
	return a
}

// Header asserts that the response header with the given key equals the expected value.
// Only checks the first value if multiple values exist.
//
// Example:
//
//	zhtest.AssertWith(t, w).httpx.HeaderContentType, "application/json")
func (a *Assertions) Header(key, expected string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	actual := a.resp.Header().Get(key)
	if actual != expected {
		a.fail("expected header %q to be %q, got %q", key, expected, actual)
	}
	return a
}

// HeaderContains asserts that the response header with the given key contains the substring.
//
// Example:
//
//	zhtest.AssertWith(t, w).HeaderContains(httpx.HeaderContentType, "json")
func (a *Assertions) HeaderContains(key, substring string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	actual := a.resp.Header().Get(key)
	if !strings.Contains(actual, substring) {
		a.fail("expected header %q to contain %q, got %q", key, substring, actual)
	}
	return a
}

// HeaderExists asserts that the response header with the given key is present.
//
// Example:
//
//	zhtest.AssertWith(t, w).HeaderExists("X-Request-ID")
func (a *Assertions) HeaderExists(key string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Header().Get(key) == "" {
		a.fail("expected header %q to exist, but it was missing or empty", key)
	}
	return a
}

// HeaderNotExists asserts that the response header with the given key is not present.
//
// Example:
//
//	zhtest.AssertWith(t, w).HeaderNotExists("X-Powered-By")
func (a *Assertions) HeaderNotExists(key string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Header().Get(key) != "" {
		a.fail("expected header %q to not exist, but it was present", key)
	}
	return a
}

// Body asserts that the response body equals the expected string.
//
// Example:
//
//	zhtest.AssertWith(t, w).Body("Hello, World!")
func (a *Assertions) Body(expected string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	actual := a.resp.Body.String()
	if actual != expected {
		a.fail("expected body %q, got %q", expected, actual)
	}
	return a
}

// BodyContains asserts that the response body contains the substring.
//
// Example:
//
//	zhtest.AssertWith(t, w).BodyContains("success")
func (a *Assertions) BodyContains(substring string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	actual := a.resp.Body.String()
	if !strings.Contains(actual, substring) {
		a.fail("expected body to contain %q, got %q", substring, actual)
	}
	return a
}

// BodyNotContains asserts that the response body does not contain the substring.
//
// Example:
//
//	zhtest.AssertWith(t, w).BodyNotContains("error")
func (a *Assertions) BodyNotContains(substring string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	actual := a.resp.Body.String()
	if strings.Contains(actual, substring) {
		a.fail("expected body to not contain %q, but it did", substring)
	}
	return a
}

// BodyEmpty asserts that the response body is empty.
func (a *Assertions) BodyEmpty() *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Body.Len() > 0 {
		a.fail("expected body to be empty, got %q", a.resp.Body.String())
	}
	return a
}

// BodyNotEmpty asserts that the response body is not empty.
func (a *Assertions) BodyNotEmpty() *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Body.Len() == 0 {
		a.fail("expected body to not be empty")
	}
	return a
}

// JSON asserts that the response body is valid JSON and decodes it into v.
// This is useful when you want to decode and inspect the result.
//
// Example:
//
//	var user User
//	zhtest.AssertWith(t, w).JSON(&user)
func (a *Assertions) JSON(v any) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if err := json.Unmarshal(a.resp.Body.Bytes(), v); err != nil {
		a.fail("failed to decode JSON: %v\nbody: %s", err, a.resp.Body.String())
	}
	return a
}

// JSONEq asserts that the response body JSON equals the expected JSON string.
// Both are decoded with json.Number, compared by type, and numbers are
// compared by exact decimal value so large integers keep their precision.
//
// Example:
//
//	zhtest.AssertWith(t, w).JSONEq(`{"name": "John"}`)
func (a *Assertions) JSONEq(expected string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	expectedVal, err := decodeJSONValue([]byte(expected))
	if err != nil {
		a.fail("failed to unmarshal expected JSON: %v", err)
		return a
	}
	actualVal, err := decodeJSONValue(a.resp.Body.Bytes())
	if err != nil {
		a.fail("failed to decode response JSON: %v\nbody: %s", err, a.resp.Body.String())
		return a
	}

	if !jsonValuesEqual(expectedVal, actualVal) {
		a.fail("expected JSON %s, got %s", expected, a.resp.Body.String())
	}
	return a
}

// decodeJSONValue decodes one JSON value, preserving numbers as json.Number,
// and rejects trailing data the way json.Unmarshal does.
func decodeJSONValue(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()

	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}

	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, errors.New("unexpected trailing JSON value")
		}
		return nil, err
	}
	return v, nil
}

// jsonObject decodes the response body as a JSON object.
func (a *Assertions) jsonObject() (map[string]any, error) {
	v, err := decodeJSONValue(a.resp.Body.Bytes())
	if err != nil {
		return nil, err
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("JSON body is %T, want object", v)
	}
	return obj, nil
}

// normalizeJSONValue round-trips v through JSON so it can be compared with
// values decoded by decodeJSONValue.
func normalizeJSONValue(v any) (any, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return decodeJSONValue(data)
}

// jsonMapsEqual compares two maps for equality recursively.
func jsonMapsEqual(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		bv, ok := b[k]
		if !ok {
			return false
		}
		if !jsonValuesEqual(v, bv) {
			return false
		}
	}
	return true
}

// jsonValuesEqual compares two decoded JSON values. Types must match, so a
// string "1" is not equal to the number 1.
func jsonValuesEqual(a, b any) bool {
	switch av := a.(type) {
	case nil:
		return b == nil
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case json.Number:
		bv, ok := b.(json.Number)
		return ok && jsonNumbersEqual(av, bv)
	case map[string]any:
		bv, ok := b.(map[string]any)
		return ok && jsonMapsEqual(av, bv)
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !jsonValuesEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	default:
		return reflect.DeepEqual(a, b)
	}
}

// jsonNumbersEqual compares two JSON numbers by exact value, so equal values
// written differently (1 and 1.0) match while large integers do not collapse
// into the same float64.
func jsonNumbersEqual(a, b json.Number) bool {
	ar, aok := new(big.Rat).SetString(a.String())
	br, bok := new(big.Rat).SetString(b.String())
	if aok && bok {
		return ar.Cmp(br) == 0
	}
	return a.String() == b.String()
}

// JSONPathEqual asserts that the value at the given JSON path equals the expected value.
// Uses simple dot notation (e.g., "user.name", "items.0.id"). Types must match,
// so a string "1" is not equal to the number 1.
//
// Example:
//
//	zhtest.AssertWith(t, w).JSONPathEqual("user.name", "John")
func (a *Assertions) JSONPathEqual(path string, expected any) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	data, err := a.jsonObject()
	if err != nil {
		a.fail("failed to decode JSON: %v\nbody: %s", err, a.resp.Body.String())
		return a
	}

	value, err := getJSONPath(data, path)
	if err != nil {
		a.fail("JSON path error: %v", err)
		return a
	}

	want, err := normalizeJSONValue(expected)
	if err != nil {
		a.fail("failed to normalize expected JSON value: %v", err)
		return a
	}
	if !jsonValuesEqual(value, want) {
		a.fail("expected JSON path %q to be %v, got %v", path, expected, value)
	}
	return a
}

// JSONPathNotEqual asserts that the value at the given JSON path is not equal to the unexpected value.
// Uses simple dot notation (e.g., "user.name", "items.0.id"). Types must match,
// so a string "1" is not equal to the number 1.
//
// Example:
//
//	zhtest.AssertWith(t, w).JSONPathNotEqual("user.name", "Jane")
func (a *Assertions) JSONPathNotEqual(path string, unexpected any) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	data, err := a.jsonObject()
	if err != nil {
		a.fail("failed to decode JSON: %v\nbody: %s", err, a.resp.Body.String())
		return a
	}

	value, err := getJSONPath(data, path)
	if err != nil {
		a.fail("JSON path error: %v", err)
		return a
	}

	unexpectedVal, err := normalizeJSONValue(unexpected)
	if err != nil {
		a.fail("failed to normalize unexpected JSON value: %v", err)
		return a
	}
	if jsonValuesEqual(value, unexpectedVal) {
		a.fail("expected JSON path %q to not be %v", path, unexpected)
	}
	return a
}

// JSONPathExists asserts that the given JSON path exists in the response.
// Uses simple dot notation (e.g., "user.name", "items.0.id").
//
// Example:
//
//	zhtest.AssertWith(t, w).JSONPathExists("user.name")
func (a *Assertions) JSONPathExists(path string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	data, err := a.jsonObject()
	if err != nil {
		a.fail("failed to decode JSON: %v\nbody: %s", err, a.resp.Body.String())
		return a
	}

	if _, err := getJSONPath(data, path); err != nil {
		a.fail("expected JSON path %q to exist, but it was not found", path)
	}
	return a
}

// JSONPathNotExists asserts that the given JSON path does not exist in the response.
// Uses simple dot notation (e.g., "user.password", "items.0.secret").
//
// Example:
//
//	zhtest.AssertWith(t, w).JSONPathNotExists("user.password")
func (a *Assertions) JSONPathNotExists(path string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	data, err := a.jsonObject()
	if err != nil {
		a.fail("failed to decode JSON: %v\nbody: %s", err, a.resp.Body.String())
		return a
	}

	if _, err := getJSONPath(data, path); err == nil {
		a.fail("expected JSON path %q to not exist, but it was found", path)
	}
	return a
}

// getJSONPath retrieves a value from a JSON structure using dot notation.
func getJSONPath(data map[string]any, path string) (any, error) {
	parts := strings.Split(path, ".")
	current := any(data)

	for _, part := range parts {
		switch v := current.(type) {
		case map[string]any:
			next, ok := v[part]
			if !ok {
				return nil, fmt.Errorf("key %q not found", part)
			}
			current = next
		case []any:
			// Try to parse as array index
			var index int
			if _, err := fmt.Sscanf(part, "%d", &index); err != nil {
				return nil, fmt.Errorf("expected array index, got %q", part)
			}
			if index < 0 || index >= len(v) {
				return nil, fmt.Errorf("index %d out of bounds", index)
			}
			current = v[index]
		default:
			return nil, fmt.Errorf("cannot traverse %T", current)
		}
	}

	return current, nil
}

// Cookie asserts that a cookie with the given name exists and has the expected value.
//
// Example:
//
//	zhtest.AssertWith(t, w).Cookie("session", "abc123")
func (a *Assertions) Cookie(name, expected string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	cookie := a.resp.Cookie(name)
	if cookie == nil {
		a.fail("expected cookie %q to exist, but it was not found", name)
		return a
	}
	if cookie.Value != expected {
		a.fail("expected cookie %q to be %q, got %q", name, expected, cookie.Value)
	}
	return a
}

// CookieExists asserts that a cookie with the given name exists.
//
// Example:
//
//	zhtest.AssertWith(t, w).CookieExists("session")
func (a *Assertions) CookieExists(name string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Cookie(name) == nil {
		a.fail("expected cookie %q to exist, but it was not found", name)
	}
	return a
}

// CookieNotExists asserts that a cookie with the given name does not exist.
//
// Example:
//
//	zhtest.AssertWith(t, w).CookieNotExists("session")
func (a *Assertions) CookieNotExists(name string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Cookie(name) != nil {
		a.fail("expected cookie %q to not exist, but it was found", name)
	}
	return a
}

// Redirect asserts that the response is a redirect to the given location.
//
// Example:
//
//	zhtest.AssertWith(t, w).Redirect("/login")
func (a *Assertions) Redirect(location string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if a.resp.Code < 300 || a.resp.Code >= 400 {
		a.fail("expected redirect status (3xx), got %d", a.resp.Code)
		return a
	}
	actual := a.resp.Header().Get(httpx.HeaderLocation)
	if actual != location {
		a.fail("expected redirect to %q, got %q", location, actual)
	}
	return a
}

// IsSuccess asserts that the response status is 2xx.
func (a *Assertions) IsSuccess() *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if !a.resp.IsSuccess() {
		a.fail("expected success status (2xx), got %d", a.resp.Code)
	}
	return a
}

// IsClientError asserts that the response status is 4xx.
func (a *Assertions) IsClientError() *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if !a.resp.IsClientError() {
		a.fail("expected client error status (4xx), got %d", a.resp.Code)
	}
	return a
}

// IsServerError asserts that the response status is 5xx.
func (a *Assertions) IsServerError() *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	if !a.resp.IsServerError() {
		a.fail("expected server error status (5xx), got %d", a.resp.Code)
	}
	return a
}

// IsProblemDetail asserts that the response Content-Type is
// application/problem+json. Parameters and case differences are ignored.
//
// Example:
//
//	zhtest.AssertWith(t, w).IsProblemDetail()
func (a *Assertions) IsProblemDetail() *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	contentType := a.resp.Header().Get(httpx.HeaderContentType)
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.EqualFold(mediaType, httpx.MIMEApplicationProblemJSON) {
		a.fail("expected Content-Type application/problem+json, got %s", contentType)
	}
	return a
}

// ProblemDetailStatus asserts that the response is a Problem Detail with the given status.
//
// Example:
//
//	zhtest.AssertWith(t, w).ProblemDetailStatus(400)
func (a *Assertions) ProblemDetailStatus(expected int) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	a.IsProblemDetail()

	var problem struct {
		Status int `json:"status"`
	}
	if err := a.resp.JSON(&problem); err != nil {
		a.fail("failed to decode Problem Detail JSON: %v", err)
		return a
	}

	if problem.Status != expected {
		a.fail("expected Problem Detail status %d, got %d", expected, problem.Status)
	}
	return a
}

// ProblemDetailTitle asserts that the response is a Problem Detail with the given title.
//
// Example:
//
//	zhtest.AssertWith(t, w).ProblemDetailTitle("Bad Request")
func (a *Assertions) ProblemDetailTitle(expected string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	a.IsProblemDetail()

	var problem struct {
		Title string `json:"title"`
	}
	if err := a.resp.JSON(&problem); err != nil {
		a.fail("failed to decode Problem Detail JSON: %v", err)
		return a
	}

	if problem.Title != expected {
		a.fail("expected Problem Detail title %q, got %q", expected, problem.Title)
	}
	return a
}

// ProblemDetailDetail asserts that the response is a Problem Detail with the given detail message.
//
// Example:
//
//	zhtest.AssertWith(t, w).ProblemDetailDetail("The request was invalid")
func (a *Assertions) ProblemDetailDetail(expected string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	a.IsProblemDetail()

	var problem struct {
		Detail string `json:"detail"`
	}
	if err := a.resp.JSON(&problem); err != nil {
		a.fail("failed to decode Problem Detail JSON: %v", err)
		return a
	}

	if problem.Detail != expected {
		a.fail("expected Problem Detail detail %q, got %q", expected, problem.Detail)
	}
	return a
}

// ProblemDetailType asserts that the response is a Problem Detail with the given type URI.
//
// Example:
//
//	zhtest.AssertWith(t, w).ProblemDetailType("https://api.example.com/errors/invalid-request")
func (a *Assertions) ProblemDetailType(expected string) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	a.IsProblemDetail()

	var problem struct {
		Type string `json:"type"`
	}
	if err := a.resp.JSON(&problem); err != nil {
		a.fail("failed to decode Problem Detail JSON: %v", err)
		return a
	}

	if problem.Type != expected {
		a.fail("expected Problem Detail type %q, got %q", expected, problem.Type)
	}
	return a
}

// ProblemDetailExtension asserts that the response is a Problem Detail with the given extension field value.
//
// Example:
//
//	zhtest.AssertWith(t, w).ProblemDetailExtension("errors", []any{"field required"})
func (a *Assertions) ProblemDetailExtension(key string, expected any) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	a.IsProblemDetail()

	problem, err := a.jsonObject()
	if err != nil {
		a.fail("failed to decode Problem Detail JSON: %v", err)
		return a
	}

	value, ok := problem[key]
	if !ok {
		a.fail("expected Problem Detail extension %q to exist", key)
		return a
	}

	want, err := normalizeJSONValue(expected)
	if err != nil {
		a.fail("failed to normalize expected extension value: %v", err)
		return a
	}
	if !jsonValuesEqual(value, want) {
		a.fail("expected Problem Detail extension %q to be %v, got %v", key, expected, value)
	}
	return a
}

// ProblemDetail decodes the response as a Problem Detail and stores it in v.
//
// Example:
//
//	var problem zerohttp.ProblemDetail
//	zhtest.AssertWith(t, w).ProblemDetail(&problem)
func (a *Assertions) ProblemDetail(v any) *Assertions {
	if a.t != nil {
		a.t.Helper()
	}
	a.IsProblemDetail()

	if err := a.resp.JSON(v); err != nil {
		a.fail("failed to decode Problem Detail JSON: %v", err)
	}
	return a
}

// General Assertions

// fail reports a test failure. Without a testing.TB it panics so an assertion
// can never fail silently.
func fail(t testing.TB, format string, args ...any) {
	if t == nil {
		panic("zhtest: assertion failed: " + fmt.Sprintf(format, args...))
	}
	t.Helper()
	t.Fatalf(format, args...)
}

// AssertFail fails the test immediately with the given message.
// This is useful for timeout cases or unrecoverable test failures.
//
// Example:
//
//	select {
//	case <-done:
//	case <-time.After(time.Second):
//		zhtest.AssertFail(t, "timeout waiting for operation")
//	}
func AssertFail(t testing.TB, msg string) {
	if t != nil {
		t.Helper()
	}
	t.Helper()
	t.Fatal(msg)
}

// AssertFailf fails the test immediately with a formatted message.
// This is useful for timeout cases or unrecoverable test failures with dynamic values.
//
// Example:
//
//	zhtest.AssertFailf(t, "timeout after %v waiting for %s", duration, name)
func AssertFailf(t testing.TB, format string, args ...any) {
	if t != nil {
		t.Helper()
	}
	t.Helper()
	t.Fatalf(format, args...)
}

// AssertNoError fails if err is not nil.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	err := someFunction()
//	zhtest.AssertNoError(t, err)
func AssertNoError(t testing.TB, err error) {
	if t != nil {
		t.Helper()
	}
	if err != nil {
		fail(t, "expected no error, got: %v", err)
	}
}

// AssertError fails if err is nil.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	err := someFunctionThatShouldFail()
//	zhtest.AssertError(t, err)
func AssertError(t testing.TB, err error) {
	if t != nil {
		t.Helper()
	}
	if err == nil {
		fail(t, "expected an error, got nil")
	}
}

// AssertErrorIs fails if err does not match the target error using errors.Is().
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	err := os.Open("nonexistent")
//	zhtest.AssertErrorIs(t, err, os.ErrNotExist)
func AssertErrorIs(t testing.TB, err error, target error) {
	if t != nil {
		t.Helper()
	}
	if !errors.Is(err, target) {
		fail(t, "expected error to be %v, got %v", target, err)
	}
}

// AssertErrorContains fails if err is nil or its message does not contain the substring.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	err := errors.New("connection refused")
//	zhtest.AssertErrorContains(t, err, "refused")
func AssertErrorContains(t testing.TB, err error, substring string) {
	if t != nil {
		t.Helper()
	}
	if err == nil {
		fail(t, "expected an error containing %q, got nil", substring)
		return
	}
	if !strings.Contains(err.Error(), substring) {
		fail(t, "expected error to contain %q, got %q", substring, err.Error())
	}
}

// AnError is a sentinel error value for use in mock return values.
var AnError = errors.New("an error") //nolint:staticcheck // Named for fluent test assertions (e.g., return zhtest.AnError).

// AssertNil fails if v is not nil.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	var ptr *MyStruct
//	zhtest.AssertNil(t, ptr)
func AssertNil(t testing.TB, v any) {
	if t != nil {
		t.Helper()
	}
	if v != nil {
		// Handle wrapped nil values (typed nil pointers, interfaces, etc.)
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func, reflect.Interface:
			if !rv.IsNil() {
				fail(t, "expected nil, got %v", v)
			}
		default:
			fail(t, "expected nil, got %v", v)
		}
	}
}

// AssertNotNil fails if v is nil.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	result := someFunction()
//	zhtest.AssertNotNil(t, result)
func AssertNotNil(t testing.TB, v any) {
	if t != nil {
		t.Helper()
	}
	if v == nil {
		fail(t, "expected non-nil value, got nil")
		return
	}
	// Handle wrapped nil values (typed nil pointers, interfaces, etc.)
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func, reflect.Interface:
		if rv.IsNil() {
			fail(t, "expected non-nil value, got nil")
		}
	}
}

// AssertEqual fails if expected and actual are not equal.
// Uses reflect.DeepEqual for proper comparison of slices, maps, and structs.
// For numeric types, compares exact values without converting to float64, so
// large integers keep their precision while mixed int/uint/float values still
// compare by value.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertEqual(t, 42, result)
//	zhtest.AssertEqual(t, []int{1, 2, 3}, result)
func AssertEqual(t testing.TB, expected, actual any) {
	if t != nil {
		t.Helper()
	}
	// Try numeric comparison first for mixed numeric types
	if isNumeric(expected) && isNumeric(actual) {
		if !numericEqual(expected, actual) {
			fail(t, "expected %v, got %v", expected, actual)
		}
		return
	}
	if !reflect.DeepEqual(expected, actual) {
		fail(t, "expected %v, got %v", expected, actual)
	}
}

// isNumeric returns true if v is a numeric type.
func isNumeric(v any) bool {
	switch v.(type) {
	case int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64:
		return true
	default:
		return false
	}
}

// numericEqual compares two numeric values exactly.
// NaN is never equal to anything, including itself.
func numericEqual(a, b any) bool {
	cmp, ok := compareNumeric(a, b)
	return ok && cmp == 0
}

// compareNumeric compares two numeric values, preserving integer precision.
// The second result is false when a value is NaN, which has no ordering.
func compareNumeric(a, b any) (int, bool) {
	ar, aok := numericRat(a)
	br, bok := numericRat(b)
	if aok && bok {
		return ar.Cmp(br), true
	}

	// Infinities cannot be represented as big.Rat; compare them as floats
	// after ruling out NaN.
	af, aok := numericFloat64(a)
	bf, bok := numericFloat64(b)
	if !aok || !bok || math.IsNaN(af) || math.IsNaN(bf) {
		return 0, false
	}
	switch {
	case af < bf:
		return -1, true
	case af > bf:
		return 1, true
	default:
		return 0, true
	}
}

// numericRat converts a numeric value to an exact rational, if finite.
func numericRat(v any) (*big.Rat, bool) {
	r := new(big.Rat)
	switch val := v.(type) {
	case int:
		r.SetInt64(int64(val))
	case int8:
		r.SetInt64(int64(val))
	case int16:
		r.SetInt64(int64(val))
	case int32:
		r.SetInt64(int64(val))
	case int64:
		r.SetInt64(val)
	case uint:
		r.SetUint64(uint64(val))
	case uint8:
		r.SetUint64(uint64(val))
	case uint16:
		r.SetUint64(uint64(val))
	case uint32:
		r.SetUint64(uint64(val))
	case uint64:
		r.SetUint64(val)
	case float32:
		f := float64(val)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		r.SetFloat64(f)
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return nil, false
		}
		r.SetFloat64(val)
	default:
		return nil, false
	}
	return r, true
}

// numericFloat64 converts any numeric value to float64. It is used only for
// values that cannot be represented exactly, such as infinities.
func numericFloat64(v any) (float64, bool) {
	switch val := v.(type) {
	case int:
		return float64(val), true
	case int8:
		return float64(val), true
	case int16:
		return float64(val), true
	case int32:
		return float64(val), true
	case int64:
		return float64(val), true
	case uint:
		return float64(val), true
	case uint8:
		return float64(val), true
	case uint16:
		return float64(val), true
	case uint32:
		return float64(val), true
	case uint64:
		return float64(val), true
	case float32:
		return float64(val), true
	case float64:
		return val, true
	default:
		return 0, false
	}
}

// AssertNotEqual fails if unexpected and actual are equal.
// Uses reflect.DeepEqual for proper comparison of slices, maps, and structs.
// For numeric types, performs value-based comparison allowing mixed int/float types.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertNotEqual(t, "old", result)
func AssertNotEqual(t testing.TB, unexpected, actual any) {
	if t != nil {
		t.Helper()
	}
	// Try numeric comparison first for mixed numeric types
	if isNumeric(unexpected) && isNumeric(actual) {
		if numericEqual(unexpected, actual) {
			fail(t, "expected value not to be %v", unexpected)
		}
		return
	}
	if reflect.DeepEqual(unexpected, actual) {
		fail(t, "expected value not to be %v", unexpected)
	}
}

// AssertDeepEqual fails if expected and actual are not deeply equal using reflect.DeepEqual.
// Use this for slices, maps, and structs.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	expected := []int{1, 2, 3}
//	zhtest.AssertDeepEqual(t, expected, result)
func AssertDeepEqual(t testing.TB, expected, actual any) {
	if t != nil {
		t.Helper()
	}
	if !reflect.DeepEqual(expected, actual) {
		fail(t, "expected %v, got %v", expected, actual)
	}
}

// AssertGreater fails if actual <= expected.
// Large integers are compared exactly, including uint64 values above the int64
// range. Non-numeric and NaN values fail the assertion.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertGreater(t, 10, 5)
func AssertGreater(t testing.TB, actual, expected any) {
	if t != nil {
		t.Helper()
	}
	if !isNumeric(actual) || !isNumeric(expected) {
		fail(t, "AssertGreater requires numeric types, got %T and %T", actual, expected)
		return
	}
	cmp, ok := compareNumeric(actual, expected)
	if !ok {
		fail(t, "AssertGreater cannot compare NaN values")
		return
	}
	if cmp <= 0 {
		fail(t, "expected %v to be greater than %v", actual, expected)
	}
}

// AssertLess fails if actual >= expected.
// Large integers are compared exactly, including uint64 values above the int64
// range. Non-numeric and NaN values fail the assertion.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertLess(t, 5, 10)
func AssertLess(t testing.TB, actual, expected any) {
	if t != nil {
		t.Helper()
	}
	if !isNumeric(actual) || !isNumeric(expected) {
		fail(t, "AssertLess requires numeric types, got %T and %T", actual, expected)
		return
	}
	cmp, ok := compareNumeric(actual, expected)
	if !ok {
		fail(t, "AssertLess cannot compare NaN values")
		return
	}
	if cmp >= 0 {
		fail(t, "expected %v to be less than %v", actual, expected)
	}
}

// AssertWithin fails if actual is not within [expected-delta, expected+delta].
// All three arguments must be numeric, delta must be non-negative, and NaN
// values fail the assertion.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertWithin(t, 0.43, *resp.BatteryUsed, 0.01)
func AssertWithin(t testing.TB, expected, actual, delta any) {
	if t != nil {
		t.Helper()
	}
	if !isNumeric(expected) || !isNumeric(actual) || !isNumeric(delta) {
		fail(t, "AssertWithin requires numeric types, got %T, %T, and %T", expected, actual, delta)
		return
	}

	expFloat, expOK := numericFloat64(expected)
	actFloat, actOK := numericFloat64(actual)
	deltaFloat, deltaOK := numericFloat64(delta)
	if !expOK || !actOK || !deltaOK || math.IsNaN(expFloat) || math.IsNaN(actFloat) || math.IsNaN(deltaFloat) {
		fail(t, "AssertWithin cannot compare NaN values")
		return
	}
	if deltaFloat < 0 {
		fail(t, "AssertWithin delta must be non-negative, got %v", delta)
		return
	}

	if actFloat < expFloat-deltaFloat || actFloat > expFloat+deltaFloat {
		fail(t, "expected %v to be within %v of %v", actual, delta, expected)
	}
}

// AssertTrue fails if condition is false.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertTrue(t, len(items) > 0)
func AssertTrue(t testing.TB, condition bool) {
	if t != nil {
		t.Helper()
	}
	if !condition {
		fail(t, "expected condition to be true")
	}
}

// AssertFalse fails if condition is true.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertFalse(t, len(items) == 0)
func AssertFalse(t testing.TB, condition bool) {
	if t != nil {
		t.Helper()
	}
	if condition {
		fail(t, "expected condition to be false")
	}
}

// AssertEmpty fails if s is not empty.
// Works with strings, slices, maps, and arrays.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertEmpty(t, "")
//	zhtest.AssertEmpty(t, []int{})
func AssertEmpty(t testing.TB, s any) {
	if t != nil {
		t.Helper()
	}
	if !isEmpty(s) {
		fail(t, "expected empty value, got %v", s)
	}
}

// AssertNotEmpty fails if s is empty.
// Works with strings, slices, maps, and arrays.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertNotEmpty(t, "hello")
//	zhtest.AssertNotEmpty(t, []int{1, 2, 3})
func AssertNotEmpty(t testing.TB, s any) {
	if t != nil {
		t.Helper()
	}
	if isEmpty(s) {
		fail(t, "expected non-empty value")
	}
}

// isEmpty checks if a value is empty.
func isEmpty(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array, reflect.Chan:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return true
		}
		// Dereference and check again
		return isEmpty(rv.Elem().Interface())
	}
	return false
}

// AssertLen fails if collection does not have the expected length.
// Works with strings, slices, maps, arrays, and channels.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertLen(t, []int{1, 2, 3}, 3)
func AssertLen(t testing.TB, collection any, expectedLen int) {
	if t != nil {
		t.Helper()
	}
	rv := reflect.ValueOf(collection)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array, reflect.Chan:
		actualLen := rv.Len()
		if actualLen != expectedLen {
			fail(t, "expected length %d, got %d", expectedLen, actualLen)
		}
	default:
		fail(t, "AssertLen requires a collection type, got %T", collection)
	}
}

// AssertContains fails if slice does not contain the element, or if s does not contain substring.
// For slices, uses reflect.DeepEqual for comparison.
// For strings, uses strings.Contains.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertContains(t, []int{1, 2, 3}, 2)
//	zhtest.AssertContains(t, "hello world", "world")
func AssertContains(t testing.TB, s any, element any) {
	if t != nil {
		t.Helper()
	}
	// Handle string containment
	str, isString := s.(string)
	if isString {
		substr, isSubstr := element.(string)
		if !isSubstr {
			fail(t, "AssertContains requires substring to be a string when s is a string, got %T", element)
			return
		}
		if !strings.Contains(str, substr) {
			fail(t, "expected %q to contain %q", str, substr)
		}
		return
	}

	rv := reflect.ValueOf(s)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		fail(t, "AssertContains requires a slice, array, or string, got %T", s)
		return
	}

	for i := 0; i < rv.Len(); i++ {
		if reflect.DeepEqual(rv.Index(i).Interface(), element) {
			return
		}
	}
	fail(t, "expected slice to contain %v", element)
}

// AssertNotContains fails if slice contains the element, or if s contains substring.
// For slices, uses reflect.DeepEqual for comparison.
// For strings, uses strings.Contains.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertNotContains(t, []int{1, 2, 3}, 4)
//	zhtest.AssertNotContains(t, "hello world", "goodbye")
func AssertNotContains(t testing.TB, s any, element any) {
	if t != nil {
		t.Helper()
	}
	// Handle string containment
	str, isString := s.(string)
	if isString {
		substr, isSubstr := element.(string)
		if !isSubstr {
			fail(t, "AssertNotContains requires substring to be a string when s is a string, got %T", element)
			return
		}
		if strings.Contains(str, substr) {
			fail(t, "expected %q to not contain %q", str, substr)
		}
		return
	}

	rv := reflect.ValueOf(s)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		fail(t, "AssertNotContains requires a slice, array, or string, got %T", s)
		return
	}

	for i := 0; i < rv.Len(); i++ {
		if reflect.DeepEqual(rv.Index(i).Interface(), element) {
			fail(t, "expected slice to not contain %v", element)
			return
		}
	}
}

// AssertIsType fails if actual is not of the expected type.
//
// A pointer type also matches its element type and vice versa, ignoring one
// level of pointer indirection. For example, (*MyError)(nil) matches both
// MyError and *MyError, and *MyError matches **MyError.
//
// Example:
//
//	zhtest.AssertIsType(t, (*MyError)(nil), err)
func AssertIsType(t testing.TB, expectedType any, actual any) {
	if t != nil {
		t.Helper()
	}
	expected := reflect.TypeOf(expectedType)
	actualType := reflect.TypeOf(actual)

	matches := expected == actualType
	if !matches && expected != nil && actualType != nil {
		if expected.Kind() == reflect.Pointer {
			matches = expected.Elem() == actualType
		}
		if !matches && actualType.Kind() == reflect.Pointer {
			matches = actualType.Elem() == expected
		}
	}

	if !matches {
		switch {
		case expected == nil:
			fail(t, "expected type nil, got %v", actualType)
		case actualType == nil:
			fail(t, "expected type %v, got nil", expected)
		default:
			fail(t, "expected type %v, got %v", expected, actualType)
		}
	}
}

// AssertImplements fails if actual does not implement the interfaceType.
// The interfaceType should be a pointer to an interface (e.g., (*io.Reader)(nil)).
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertImplements(t, (*io.Reader)(nil), myReader)
func AssertImplements(t testing.TB, interfaceType any, actual any) {
	if t != nil {
		t.Helper()
	}
	interfaceReflectType := reflect.TypeOf(interfaceType)

	if interfaceReflectType == nil || interfaceReflectType.Kind() != reflect.Pointer || interfaceReflectType.Elem().Kind() != reflect.Interface {
		fail(t, "AssertImplements requires a pointer to an interface as the first argument (e.g., (*io.Reader)(nil)), got %T", interfaceType)
		return
	}

	iface := interfaceReflectType.Elem()
	actualReflectType := reflect.TypeOf(actual)

	if actualReflectType == nil {
		fail(t, "expected type to implement %v, but got nil", iface)
		return
	}

	if !actualReflectType.Implements(iface) {
		fail(t, "expected type %v to implement %v", actualReflectType, iface)
	}
}

// AssertPanic fails if f does not panic.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertPanic(t, func() {
//	    someFunctionThatPanics()
//	})
func AssertPanic(t testing.TB, f func()) {
	if t != nil {
		t.Helper()
	}
	panicked := false
	func() {
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()
		f()
	}()
	if !panicked {
		fail(t, "expected function to panic, but it did not")
	}
}

// AssertNoPanic fails if f panics.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertNoPanic(t, func() {
//	    someFunctionThatShouldNotPanic()
//	})
func AssertNoPanic(t testing.TB, f func()) {
	if t != nil {
		t.Helper()
	}
	panicked := false
	var panicValue any
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				panicValue = r
			}
		}()
		f()
	}()
	if panicked {
		fail(t, "expected function not to panic, but it panicked with: %v", panicValue)
	}
}

// AssertPanicContains fails if f does not panic with a message containing substring.
// For automatic test failures, pass a non-nil testing.TB.
//
// Example:
//
//	zhtest.AssertPanicContains(t, func() {
//	    someFunctionThatPanicsWithMessage()
//	}, "expected error message")
func AssertPanicContains(t testing.TB, f func(), substring string) {
	if t != nil {
		t.Helper()
	}
	panicked := false
	var panicValue any
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				panicValue = r
			}
		}()
		f()
	}()
	if !panicked {
		fail(t, "expected function to panic, but it did not")
		return
	}
	panicStr := fmt.Sprintf("%v", panicValue)
	if !strings.Contains(panicStr, substring) {
		fail(t, "expected panic message to contain %q, got %q", substring, panicStr)
	}
}
