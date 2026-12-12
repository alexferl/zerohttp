package zerohttp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/internal/status"
)

// M is a convenience type for map[string]any, useful for quick JSON responses.
//
//	return zh.Render.JSON(w, http.StatusOK, zh.M{
//	    "message": "Hello, World!",
//	    "count":   42,
//	})
type M map[string]any

// Render is the default [Renderer] instance used by the package.
// Use it to write HTTP responses in various formats:
//
//	// JSON response
//	zh.Render.JSON(w, http.StatusOK, user)
//
//	// Plain text
//	zh.Render.Text(w, http.StatusOK, "Hello")
//
//	// File download
//	zh.Render.File(w, r, "/path/to/document.pdf")
//
// For convenience, use the [R] alias.
var Render Renderer = &defaultRenderer{}

// R is a short alias for [Render].
//
//	return zh.R.JSON(w, http.StatusOK, data)
var R = Render

// JSONRenderer writes JSON responses.
type JSONRenderer interface {
	// JSON writes a JSON response with the given status code and data.
	JSON(w http.ResponseWriter, statusCode int, data any) error
}

// TextRenderer writes plain text responses.
type TextRenderer interface {
	// Text writes a plain text response with the given status code and data.
	Text(w http.ResponseWriter, statusCode int, data string) error
}

// HTMLRenderer writes HTML responses.
type HTMLRenderer interface {
	// HTML writes an HTML response with the given status code and data.
	HTML(w http.ResponseWriter, statusCode int, data string) error
}

// HTMLTemplateRenderer renders html/template templates to a response.
type HTMLTemplateRenderer interface {
	// Template renders an HTML template with the proper Content-Type header.
	Template(w http.ResponseWriter, statusCode int, tmpl *template.Template, name string, data any) error
}

// BlobRenderer writes binary responses.
type BlobRenderer interface {
	// Blob writes a binary response with the given status code, content type,
	// and data.
	Blob(w http.ResponseWriter, statusCode int, contentType string, data []byte) error
}

// StreamRenderer writes streaming responses.
type StreamRenderer interface {
	// Stream writes a streaming response with the given status code and
	// content type, copying data from the provided reader.
	Stream(w http.ResponseWriter, statusCode int, contentType string, reader io.Reader) error
}

// FileRenderer serves files.
type FileRenderer interface {
	// File serves a file as the response, automatically setting the
	// appropriate headers.
	File(w http.ResponseWriter, r *http.Request, filename string) error
}

// NoContentRenderer writes responses that carry no body.
type NoContentRenderer interface {
	// NoContent writes a 204 No Content response with no body.
	NoContent(w http.ResponseWriter) error
}

// NotModifiedRenderer writes 304 Not Modified responses.
type NotModifiedRenderer interface {
	// NotModified writes a 304 Not Modified response for conditional requests.
	NotModified(w http.ResponseWriter) error
}

// RedirectRenderer performs HTTP redirects.
type RedirectRenderer interface {
	// Redirect performs an HTTP redirect with the specified status code and
	// location.
	Redirect(w http.ResponseWriter, r *http.Request, location string, statusCode int) error
}

// ProblemRenderer writes RFC 9457 Problem Details responses.
type ProblemRenderer interface {
	// ProblemDetail writes an RFC 9457 Problem Details response.
	ProblemDetail(w http.ResponseWriter, problem *ProblemDetail) error
}

// Renderer is the full rendering surface used by [Render]. It combines the
// capability interfaces so the package-level instance exposes every helper.
//
// Custom renderers are an advanced use case. Implement the capability
// interfaces you need and assign the combination to [Render] or use your
// renderer directly. Handlers that only need JSON can depend on
// [JSONRenderer].
type Renderer interface {
	JSONRenderer
	TextRenderer
	HTMLRenderer
	HTMLTemplateRenderer
	BlobRenderer
	StreamRenderer
	FileRenderer
	NoContentRenderer
	NotModifiedRenderer
	RedirectRenderer
	ProblemRenderer
}

// Ensure defaultRenderer implements Renderer
var _ Renderer = (*defaultRenderer)(nil)

// defaultRenderer implements the Renderer interface with standard HTTP response handling
type defaultRenderer struct{}

// JSON writes a JSON response with the given status code and data.
// The value is encoded before any headers are written, so an encoding error
// can still be returned to the router for a clean error response.
func (r *defaultRenderer) JSON(w http.ResponseWriter, statusCode int, data any) error {
	if err := status.Validate(statusCode); err != nil {
		return err
	}
	if !status.BodyAllowed(statusCode) {
		w.WriteHeader(statusCode)
		return nil
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(data); err != nil {
		return err
	}
	w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSONCharset)
	w.WriteHeader(statusCode)
	_, err := w.Write(buf.Bytes())
	return err
}

// Text writes a plain text response with the given status code and data
func (r *defaultRenderer) Text(w http.ResponseWriter, statusCode int, data string) error {
	if err := status.Validate(statusCode); err != nil {
		return err
	}
	if !status.BodyAllowed(statusCode) {
		w.WriteHeader(statusCode)
		return nil
	}
	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlainCharset)
	w.WriteHeader(statusCode)
	_, err := w.Write([]byte(data))
	return err
}

// HTML writes an HTML response with the given status code and data
func (r *defaultRenderer) HTML(w http.ResponseWriter, statusCode int, data string) error {
	if err := status.Validate(statusCode); err != nil {
		return err
	}
	if !status.BodyAllowed(statusCode) {
		w.WriteHeader(statusCode)
		return nil
	}
	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextHTMLCharset)
	w.WriteHeader(statusCode)
	_, err := w.Write([]byte(data))
	return err
}

// Template writes an HTML response with the given status code, rendered from the specified template and data
func (r *defaultRenderer) Template(w http.ResponseWriter, statusCode int, tmpl *template.Template, name string, data any) error {
	if err := status.Validate(statusCode); err != nil {
		return err
	}
	if !status.BodyAllowed(statusCode) {
		w.WriteHeader(statusCode)
		return nil
	}

	// Execute before committing headers. A template can fail after writing
	// part of its output, and a committed 200 cannot be replaced by an error.
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, name, data); err != nil {
		return err
	}

	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextHTMLCharset)
	w.WriteHeader(statusCode)
	_, err := w.Write(buf.Bytes())
	return err
}

// Blob writes a blob response with the given status code, content type, and data
func (r *defaultRenderer) Blob(w http.ResponseWriter, statusCode int, contentType string, data []byte) error {
	if err := status.Validate(statusCode); err != nil {
		return err
	}
	if !status.BodyAllowed(statusCode) {
		w.WriteHeader(statusCode)
		return nil
	}
	w.Header().Set(httpx.HeaderContentType, contentType)
	w.WriteHeader(statusCode)
	_, err := w.Write(data)
	return err
}

// Stream writes a streaming response with the given status code and content type,
// copying data from the provided reader to the response writer
func (r *defaultRenderer) Stream(w http.ResponseWriter, statusCode int, contentType string, reader io.Reader) error {
	if err := status.Validate(statusCode); err != nil {
		return err
	}
	if !status.BodyAllowed(statusCode) {
		w.WriteHeader(statusCode)
		return nil
	}
	w.Header().Set(httpx.HeaderContentType, contentType)
	w.WriteHeader(statusCode)
	_, err := io.Copy(w, reader)
	return err
}

// File sends the contents of a file as the response.
// It automatically sets the Content-Type header based on the file extension
// and handles file opening/closing. Also sets ETag and Content-Length headers.
func (r *defaultRenderer) File(w http.ResponseWriter, req *http.Request, filename string) (err error) {
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer func() {
		cErr := file.Close()
		if cErr != nil {
			// If there was no previous error, return the close error
			if err == nil {
				err = cErr
			}
		}
	}()

	fileInfo, err := file.Stat()
	if err != nil {
		return err
	}

	contentType := mime.TypeByExtension(filepath.Ext(filename))
	// Use charset-aware constants for known types
	if contentType == "application/json" {
		contentType = httpx.MIMEApplicationJSONCharset
	}
	if contentType == "" {
		buffer := make([]byte, 512)
		n, err := file.Read(buffer)
		if err != nil && err != io.EOF {
			return err
		}
		contentType = http.DetectContentType(buffer[:n])

		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}

	etag := fmt.Sprintf(`"%x-%x"`, fileInfo.ModTime().Unix(), fileInfo.Size())
	w.Header().Set(httpx.HeaderETag, etag)
	w.Header().Set(httpx.HeaderContentType, contentType)
	w.Header().Set(httpx.HeaderContentLength, strconv.FormatInt(fileInfo.Size(), 10))

	http.ServeContent(w, req, filepath.Base(filename), fileInfo.ModTime(), file)
	return
}

// NoContent writes a 204 No Content response with no body
func (r *defaultRenderer) NoContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// NotModified writes a 304 Not Modified response for conditional requests
func (r *defaultRenderer) NotModified(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNotModified)
	return nil
}

// Redirect performs an HTTP redirect with the specified status code and location
func (r *defaultRenderer) Redirect(w http.ResponseWriter, req *http.Request, location string, statusCode int) error {
	if statusCode < http.StatusMultipleChoices || statusCode > 399 {
		return fmt.Errorf("invalid HTTP redirect status code %d", statusCode)
	}
	http.Redirect(w, req, location, statusCode)
	return nil
}

// ProblemDetail writes an RFC 9457 Problem Details response
func (r *defaultRenderer) ProblemDetail(w http.ResponseWriter, problem *ProblemDetail) error {
	if problem == nil {
		return errors.New("problem detail is nil")
	}
	return problem.Render(w)
}
