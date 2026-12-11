package requestlogger

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
)

// New creates a request logging middleware with the provided configuration.
// The logger comes from [Config.Logger] and defaults to [slog.Default].
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("requestlogger.New", cfg); ok {
		c = user.WithDefaults()
	}

	logger := c.Logger
	if logger == nil {
		logger = slog.Default()
	}

	if len(c.ExcludedPaths) > 0 && len(c.IncludedPaths) > 0 {
		panic("RequestLogger: cannot set both ExcludedPaths and IncludedPaths")
	}

	if c.Enabled != nil && !*c.Enabled {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	maxBodySize := zconfig.OrDefault(c.MaxBodySize, 1024)

	fieldMap := make(map[LogField]bool)
	for _, field := range c.Fields {
		fieldMap[field] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, excludedPath := range c.ExcludedPaths {
				if mwutil.PathMatches(mwutil.EscapedPath(r), excludedPath) {
					next.ServeHTTP(w, r)
					return
				}
			}

			start := time.Now()

			bodyLoggingAllowed := isBodyLoggingAllowed(r, c.IncludedPaths)

			var requestBody string
			var requestBodyRec *requestBodyRecorder
			if c.LogRequestBody && bodyLoggingAllowed {
				requestBodyRec = newRequestBodyRecorder(r, maxBodySize)
			}

			var wrapped *bodyCapturingResponseWriter
			if c.LogResponseBody && bodyLoggingAllowed {
				wrapped = newBodyCapturingResponseWriter(w, maxBodySize)
				next.ServeHTTP(wrapped, r)
			} else {
				wrapped = &bodyCapturingResponseWriter{
					ResponseWriter: rwutil.NewResponseWriter(w),
				}
				next.ServeHTTP(wrapped, r)
			}

			duration := time.Since(start)

			var responseBody string
			if c.LogResponseBody && bodyLoggingAllowed {
				responseBody = maskSensitiveData(wrapped.bodyString(), c.SensitiveFields)
			}
			if requestBodyRec != nil {
				requestBody = maskSensitiveData(requestBodyRec.bodyString(), c.SensitiveFields)
			}

			Log(logger, c, fieldMap, r, wrapped.StatusCode(), duration, requestBody, responseBody)
		})
	}
}

// Log logs an HTTP request with consistent formatting.
// If fieldMap is nil, it will be computed from cfg.Fields.
func Log(logger *slog.Logger, cfg Config, fieldMap map[LogField]bool, r *http.Request, statusCode int, duration time.Duration, requestBody, responseBody string) {
	if logger == nil {
		logger = slog.Default()
	}

	if fieldMap == nil {
		fieldMap = make(map[LogField]bool)
		for _, field := range cfg.Fields {
			fieldMap[field] = true
		}
	}

	var logFields []any

	if fieldMap[FieldMethod] {
		logFields = append(logFields, "method", r.Method)
	}
	if fieldMap[FieldURI] {
		logFields = append(logFields, "uri", r.RequestURI)
	}
	if fieldMap[FieldPath] {
		path := mwutil.OriginalPath(r)
		if path == "" {
			path = "/"
		}
		logFields = append(logFields, "path", path)
	}
	if fieldMap[FieldHost] {
		logFields = append(logFields, "host", r.Host)
	}
	if fieldMap[FieldProtocol] {
		logFields = append(logFields, "protocol", r.Proto)
	}
	if fieldMap[FieldReferer] {
		logFields = append(logFields, "referer", r.Referer())
	}
	if fieldMap[FieldUserAgent] {
		logFields = append(logFields, "user_agent", r.UserAgent())
	}
	if fieldMap[FieldStatus] {
		logFields = append(logFields, "status", statusCode)
	}
	if fieldMap[FieldDurationNS] {
		logFields = append(logFields, "duration_ns", duration.Nanoseconds())
	}
	if fieldMap[FieldDurationHuman] {
		logFields = append(logFields, "duration_human", duration.String())
	}
	if fieldMap[FieldRemoteAddr] {
		logFields = append(logFields, "remote_addr", r.RemoteAddr)
	}
	if fieldMap[FieldRequestID] {
		if requestID := r.Header.Get(httpx.HeaderXRequestId); requestID != "" {
			logFields = append(logFields, "request_id", requestID)
		}
	}
	if fieldMap[FieldRequestBody] && cfg.LogRequestBody && requestBody != "" {
		logFields = append(logFields, "request_body", requestBody)
	}
	if fieldMap[FieldResponseBody] && cfg.LogResponseBody && responseBody != "" {
		logFields = append(logFields, "response_body", responseBody)
	}

	// Add custom fields from user-defined callback
	if cfg.CustomFields != nil {
		customFields := cfg.CustomFields(r)
		logFields = append(logFields, customFields...)
	}

	msg := "Request completed"

	if zconfig.OrDefault(cfg.LogErrors, true) {
		if statusCode >= http.StatusInternalServerError {
			logger.ErrorContext(r.Context(), msg, logFields...)
		} else if statusCode >= http.StatusBadRequest {
			logger.WarnContext(r.Context(), msg, logFields...)
		} else {
			logger.InfoContext(r.Context(), msg, logFields...)
		}
	} else {
		logger.InfoContext(r.Context(), msg, logFields...)
	}
}

// bodyCapturingResponseWriter wraps ResponseWriter to capture response body for logging.
type bodyCapturingResponseWriter struct {
	*rwutil.ResponseWriter
	body      *bytes.Buffer
	maxSize   int
	sizeLimit bool
	truncated bool
}

// newBodyCapturingResponseWriter creates a new response writer that captures body.
func newBodyCapturingResponseWriter(w http.ResponseWriter, maxSize int) *bodyCapturingResponseWriter {
	return &bodyCapturingResponseWriter{
		ResponseWriter: rwutil.NewResponseWriter(w),
		body:           &bytes.Buffer{},
		maxSize:        maxSize,
		sizeLimit:      maxSize > 0,
	}
}

// Write captures the response body and forwards to the underlying ResponseWriter.
func (rw *bodyCapturingResponseWriter) Write(data []byte) (int, error) {
	// Capture body up to max size (only if body buffer is initialized)
	if rw.body != nil {
		if !rw.sizeLimit || rw.body.Len() < rw.maxSize {
			rw.body.Write(data)
			// If we exceeded the limit, truncate and mark as truncated
			if rw.sizeLimit && rw.body.Len() > rw.maxSize {
				rw.body.Truncate(rw.maxSize)
				rw.truncated = true
			}
		} else {
			// Already exceeded limit, mark as truncated
			rw.truncated = true
		}
	}
	return rw.ResponseWriter.Write(data)
}

// body returns the captured body as a string.
func (rw *bodyCapturingResponseWriter) bodyString() string {
	if rw.body == nil {
		return ""
	}
	body := rw.body.String()
	if rw.truncated {
		return body + "..."
	}
	return body
}

// Flush implements http.Flusher to support streaming responses like SSE.
// It passes the flush through to the underlying ResponseWriter if it supports Flusher.
func (rw *bodyCapturingResponseWriter) Flush() {
	if f, ok := rw.ResponseWriter.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// requestBodyRecorder tees the request body into a bounded buffer as the
// handler reads it. It never replaces or truncates the stream, so the handler
// sees the same bytes and errors (including *http.MaxBytesError) it would see
// without request body logging.
type requestBodyRecorder struct {
	io.ReadCloser
	body      bytes.Buffer
	maxSize   int
	truncated bool
}

// newRequestBodyRecorder wraps r.Body when request body logging is enabled.
// It returns nil when the body cannot be captured, including when maxSize is
// not positive.
func newRequestBodyRecorder(r *http.Request, maxSize int) *requestBodyRecorder {
	if maxSize <= 0 || r.Body == nil || r.Body == http.NoBody {
		return nil
	}

	rec := &requestBodyRecorder{
		ReadCloser: r.Body,
		maxSize:    maxSize,
	}
	r.Body = rec
	return rec
}

// Read records the bytes returned to the reader and passes them through
// unchanged, including any error from the underlying body.
func (r *requestBodyRecorder) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if n > 0 {
		r.capture(p[:n])
	}
	return n, err
}

func (r *requestBodyRecorder) capture(p []byte) {
	remaining := r.maxSize - r.body.Len()
	if remaining <= 0 {
		r.truncated = true
		return
	}
	if len(p) > remaining {
		_, _ = r.body.Write(p[:remaining])
		r.truncated = true
		return
	}
	_, _ = r.body.Write(p)
}

// bodyString returns the captured body, marked with an ellipsis when the
// handler read more than maxSize bytes.
func (r *requestBodyRecorder) bodyString() string {
	body := r.body.String()
	if r.truncated {
		return body + "..."
	}
	return body
}

// maskSensitiveData masks sensitive fields in JSON data.
func maskSensitiveData(data string, sensitiveFields []string) string {
	if data == "" || len(sensitiveFields) == 0 {
		return data
	}

	// Try to parse as JSON object
	var jsonObj map[string]any
	if err := json.Unmarshal([]byte(data), &jsonObj); err != nil {
		// Try to parse as JSON array
		var jsonArr []map[string]any
		if err := json.Unmarshal([]byte(data), &jsonArr); err != nil {
			// Not valid JSON, return as-is
			return data
		}
		// Process array of objects
		for i, obj := range jsonArr {
			jsonArr[i] = maskObject(obj, sensitiveFields)
		}
		result, err := json.Marshal(jsonArr)
		if err != nil {
			return data
		}
		return string(result)
	}

	// Process single object
	maskedObj := maskObject(jsonObj, sensitiveFields)
	result, err := json.Marshal(maskedObj)
	if err != nil {
		return data
	}
	return string(result)
}

// maskObject masks sensitive fields in a single JSON object.
func maskObject(obj map[string]any, sensitiveFields []string) map[string]any {
	if obj == nil {
		return nil
	}

	result := make(map[string]any, len(obj))
	for key, value := range obj {
		if isSensitiveField(key, sensitiveFields) {
			result[key] = "[REDACTED]"
		} else {
			// Recursively mask nested objects
			switch v := value.(type) {
			case map[string]any:
				result[key] = maskObject(v, sensitiveFields)
			case []any:
				result[key] = maskArray(v, sensitiveFields)
			default:
				result[key] = value
			}
		}
	}
	return result
}

// maskArray masks sensitive fields in a JSON array.
func maskArray(arr []any, sensitiveFields []string) []any {
	if arr == nil {
		return nil
	}

	result := make([]any, len(arr))
	for i, value := range arr {
		switch v := value.(type) {
		case map[string]any:
			result[i] = maskObject(v, sensitiveFields)
		case []any:
			result[i] = maskArray(v, sensitiveFields)
		default:
			result[i] = value
		}
	}
	return result
}

// isSensitiveField checks if a field name matches any sensitive field (case-insensitive).
func isSensitiveField(field string, sensitiveFields []string) bool {
	fieldLower := strings.ToLower(field)
	for _, sensitive := range sensitiveFields {
		if strings.EqualFold(sensitive, fieldLower) || strings.EqualFold(sensitive, field) {
			return true
		}
	}
	return false
}

// isBodyLoggingAllowed checks if body logging is allowed for the request.
// If includedPaths is empty, body logging is allowed for all paths.
// If includedPaths is set, body logging is only allowed for matching paths.
func isBodyLoggingAllowed(r *http.Request, includedPaths []string) bool {
	return mwutil.ShouldProcessRequest(r, includedPaths, nil)
}
