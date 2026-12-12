// This file provides HTML template rendering support using Go's standard
// html/template package.
//
// The TemplateManager simplifies template rendering from embedded filesystems:
//
//	//go:embed templates/*
//	var templatesFS embed.FS
//
//	tmpl, err := zh.NewTemplateManager(templatesFS, "templates/*.html")
//	if err != nil {
//	    log.Fatal(err)
//	}
//
//	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    return tmpl.Render(w, http.StatusOK, "index.html", zh.M{"title": "Home"})
//	}))

package zerohttp

import (
	"embed"
	"html/template"
	"net/http"
)

// TemplateRenderer defines the interface for rendering HTML templates
type TemplateRenderer interface {
	Render(w http.ResponseWriter, code int, name string, data any) error
}

// Ensure TemplateManager implements TemplateRenderer
var _ TemplateRenderer = (*TemplateManager)(nil)

// TemplateManager implements TemplateRenderer using html/template
type TemplateManager struct {
	templates *template.Template
}

// NewTemplateManager parses templates from the embedded filesystem. Multiple
// patterns are supported, matching [template.ParseFS]. It returns an error
// instead of panicking when a pattern is invalid or a template fails to parse.
func NewTemplateManager(templatesFS embed.FS, patterns ...string) (TemplateRenderer, error) {
	tmpl, err := template.ParseFS(templatesFS, patterns...)
	if err != nil {
		return nil, err
	}
	return &TemplateManager{templates: tmpl}, nil
}

// Render renders the specified template with the given data and status code
func (tm *TemplateManager) Render(w http.ResponseWriter, code int, name string, data any) error {
	return R.Template(w, code, tm.templates, name, data)
}
