package zhtest

import (
	"fmt"
	"html"
	"html/template"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// TemplateRenderer provides utilities for testing template rendering.
// It wraps a template and provides methods to render and assert on the output.
type TemplateRenderer struct {
	templates *template.Template
}

// NewTemplateRenderer creates a new TemplateRenderer with the given template.
//
// Example:
//
//	tmpl := template.Must(template.New("test").Parse(`<h1>{{.Title}}</h1>`))
//	tr := zhtest.NewTemplateRenderer(tmpl)
func NewTemplateRenderer(templates *template.Template) *TemplateRenderer {
	return &TemplateRenderer{templates: templates}
}

// Render renders the template with the given name and data, returning the response.
//
// Example:
//
//	w := tr.Render("index.html", map[string]string{"Title": "Hello"})
//	zhtest.AssertEqual(t, http.StatusOK, w.Code)
func (tr *TemplateRenderer) Render(name string, data any) *Response {
	w := httptest.NewRecorder()
	if err := tr.templates.ExecuteTemplate(w, name, data); err != nil {
		// Return a response with error status
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(err.Error()))
		return &Response{ResponseRecorder: w}
	}
	w.WriteHeader(http.StatusOK)
	return &Response{ResponseRecorder: w}
}

// RenderToString renders the template and returns the output as a string.
//
// Example:
//
//	html := tr.RenderToString("index.html", map[string]string{"Title": "Hello"})
//	zhtest.AssertContains(t, html, "<h1>Hello</h1>")
func (tr *TemplateRenderer) RenderToString(name string, data any) string {
	w := tr.Render(name, data)
	return w.BodyString()
}

// MustRender renders the template and returns the response.
// Panics if rendering fails.
//
// Example:
//
//	w := tr.MustRender("index.html", map[string]string{"Title": "Hello"})
//	zhtest.AssertWith(t, w).Status(http.StatusOK)
func (tr *TemplateRenderer) MustRender(name string, data any) *Response {
	w := httptest.NewRecorder()
	if err := tr.templates.ExecuteTemplate(w, name, data); err != nil {
		panic(err)
	}
	w.WriteHeader(http.StatusOK)
	return &Response{ResponseRecorder: w}
}

// TestTemplate creates a new template with the given content and renders it.
// This is useful for testing template fragments without setting up a full template.FS.
//
// Example:
//
//	w := zhtest.TestTemplate(`<h1>{{.Title}}</h1>`, map[string]string{"Title": "Hello"})
//	zhtest.AssertWith(t, w).BodyContains("<h1>Hello</h1>")
func TestTemplate(content string, data any) *Response {
	tmpl := template.Must(template.New("test").Parse(content))
	tr := NewTemplateRenderer(tmpl)
	return tr.Render("test", data)
}

// TestTemplateToString renders a template fragment and returns the output as a string.
//
// Example:
//
//	html := zhtest.TestTemplateToString(`<h1>{{.Title}}</h1>`, map[string]string{"Title": "Hello"})
//	zhtest.AssertEqual(t, "<h1>Hello</h1>", html)
func TestTemplateToString(content string, data any) string {
	return TestTemplate(content, data).BodyString()
}

// TemplateAssertions provides assertions specific to HTML template output.
type TemplateAssertions struct {
	resp *Response
	t    testing.TB
}

// AssertTemplate creates template-specific assertions for the response.
//
// Example:
//
//	zhtest.AssertTemplateWith(t, w).
//	    Contains("<h1>Hello</h1>").
//	    Contains(`class="content"`).
//	    HasTitle("Welcome")
func AssertTemplate(w *httptest.ResponseRecorder) *TemplateAssertions {
	return &TemplateAssertions{resp: &Response{w}, t: nil}
}

// AssertTemplateWith creates template-specific assertions that fail the test.
// It accepts [testing.TB], so it works with tests and benchmarks.
//
// Example:
//
//	zhtest.AssertTemplateWith(t, w).Contains("<h1>Hello</h1>")
func AssertTemplateWith(t testing.TB, w *httptest.ResponseRecorder) *TemplateAssertions {
	return &TemplateAssertions{resp: &Response{w}, t: t}
}

// fail reports a test failure. Without a testing.TB it panics so an assertion
// can never fail silently. With a testing.TB it stops the test immediately.
func (a *TemplateAssertions) fail(format string, args ...any) {
	if a.t == nil {
		panic("zhtest: assertion failed: " + fmt.Sprintf(format, args...))
	}
	a.t.Helper()
	a.t.Fatalf(format, args...)
}

// Contains asserts that the rendered HTML contains the given substring.
//
// Example:
//
//	zhtest.AssertTemplateWith(t, w).Contains("<h1>Hello</h1>")
func (a *TemplateAssertions) Contains(substring string) *TemplateAssertions {
	if !strings.Contains(a.resp.BodyString(), substring) {
		a.fail("expected template output to contain %q, got %q", substring, a.resp.BodyString())
	}
	return a
}

// NotContains asserts that the rendered HTML does not contain the given substring.
//
// Example:
//
//	zhtest.AssertTemplateWith(t, w).NotContains("error")
func (a *TemplateAssertions) NotContains(substring string) *TemplateAssertions {
	if strings.Contains(a.resp.BodyString(), substring) {
		a.fail("expected template output to not contain %q", substring)
	}
	return a
}

// titleElementRE matches a title element, including attributes and content
// that spans multiple lines.
var titleElementRE = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)

// HasTitle asserts that the rendered HTML contains a title element with the
// given text. Attribute differences and surrounding whitespace are ignored,
// and HTML entities are decoded before comparison.
//
// Example:
//
//	zhtest.AssertTemplateWith(t, w).HasTitle("Welcome")
func (a *TemplateAssertions) HasTitle(title string) *TemplateAssertions {
	matches := titleElementRE.FindStringSubmatch(a.resp.BodyString())
	if len(matches) < 2 {
		a.fail("expected template to have title %q", title)
		return a
	}
	got := html.UnescapeString(strings.TrimSpace(matches[1]))
	if got != title {
		a.fail("expected template to have title %q, got %q", title, got)
	}
	return a
}

// Equals asserts that the rendered HTML equals the expected string.
//
// Example:
//
//	zhtest.AssertTemplateWith(t, w).Equals("<h1>Hello</h1>")
func (a *TemplateAssertions) Equals(expected string) *TemplateAssertions {
	if a.resp.BodyString() != expected {
		a.fail("expected template output %q, got %q", expected, a.resp.BodyString())
	}
	return a
}

// Status asserts that the response has the expected status code.
//
// Example:
//
//	zhtest.AssertTemplateWith(t, w).Status(http.StatusOK)
func (a *TemplateAssertions) Status(code int) *TemplateAssertions {
	if a.resp.Code != code {
		a.fail("expected status %d, got %d", code, a.resp.Code)
	}
	return a
}
