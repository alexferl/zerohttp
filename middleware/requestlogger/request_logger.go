package requestlogger

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
	"go.zerohttp.dev/zerohttp/v2/log"
)

// New creates a request logging middleware with the provided configuration.
// The logger comes from the request context ([log.FromContext]) and defaults
// to [slog.Default].
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("requestlogger.New", cfg); ok {
		c = user.WithDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "requestlogger")

	if c.MaxBodySize != nil && *c.MaxBodySize < 0 {
		panic("RequestLogger: MaxBodySize must not be negative")
	}

	if c.Enabled != nil && !*c.Enabled {
		return func(next http.Handler) http.Handler {
			return next
		}
	}

	maxBodySize := zconfig.OrDefault(c.MaxBodySize, 1024)
	bodyCapture := maxBodySize > 0

	logConfig := c
	if !bodyCapture {
		// A zero or negative limit disables body logging entirely; do not emit
		// empty body fields for a feature that is off.
		logConfig.LogRequestBody = false
		logConfig.LogResponseBody = false
	}

	fieldMap := make(map[LogField]bool)
	for _, field := range c.Fields {
		fieldMap[field] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, nil, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			// Cache background refreshes have no client request to log.
			if mwutil.IsBackgroundRefresh(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()

			bodyLoggingAllowed := isBodyLoggingAllowed(r, c.IncludedPaths)
			requestBodyEnabled := c.LogRequestBody && bodyLoggingAllowed && bodyCapture
			responseBodyEnabled := c.LogResponseBody && bodyLoggingAllowed && bodyCapture

			var requestBodyRec *requestBodyRecorder
			if requestBodyEnabled {
				requestBodyRec = newRequestBodyRecorder(r, maxBodySize)
			}

			var wrapped *bodyCapturingResponseWriter
			if responseBodyEnabled {
				wrapped = newBodyCapturingResponseWriter(w, maxBodySize)
			} else {
				wrapped = &bodyCapturingResponseWriter{
					ResponseWriter: rwutil.NewResponseWriter(w),
				}
			}

			logged := false
			finish := func(panicked bool) {
				if logged {
					return
				}
				logged = true

				statusCode := wrapped.StatusCode()
				if panicked && !wrapped.HeaderWritten() {
					// The handler panicked before writing a response. The
					// recover middleware turns it into a 500, so log it as one.
					statusCode = http.StatusInternalServerError
				}

				var requestBody, responseBody string
				if responseBodyEnabled {
					responseBody = maskSensitiveData(wrapped.bodyString(), c.SensitiveFields)
				}
				if requestBodyRec != nil {
					requestBody = maskSensitiveData(requestBodyRec.bodyString(), c.SensitiveFields)
				}

				logRequestConfig := logConfig
				logRequestConfig.LogRequestBody = requestBodyEnabled
				logRequestConfig.LogResponseBody = responseBodyEnabled

				Log(log.FromContext(r.Context()), logRequestConfig, fieldMap, r, statusCode, time.Since(start), requestBody, responseBody)
			}

			// Log panic paths too. The deferred call is a no-op after a normal
			// completion because finish marks the request as logged first.
			defer func() {
				finish(true)
			}()

			next.ServeHTTP(wrapped, r)
			finish(false)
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
		logFields = append(logFields, "uri", redactQuery(r.RequestURI, cfg.SensitiveFields))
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
		logFields = append(logFields, "referer", redactQuery(r.Referer(), cfg.SensitiveFields))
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
	if fieldMap[FieldClientIP] {
		logFields = append(logFields, "client_ip", clientIP(r.RemoteAddr))
	}
	if fieldMap[FieldRequestID] {
		// Emit the field even when the header is absent so configured fields
		// keep a stable shape.
		logFields = append(logFields, "request_id", r.Header.Get(httpx.HeaderXRequestId))
	}
	if fieldMap[FieldRequestBody] && cfg.LogRequestBody {
		logFields = append(logFields, "request_body", requestBody)
	}
	if fieldMap[FieldResponseBody] && cfg.LogResponseBody {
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
	truncated bool
}

// newBodyCapturingResponseWriter creates a new response writer that captures body.
// A non-positive maxSize leaves the body uncaptured instead of buffering the
// whole response.
func newBodyCapturingResponseWriter(w http.ResponseWriter, maxSize int) *bodyCapturingResponseWriter {
	rw := &bodyCapturingResponseWriter{
		ResponseWriter: rwutil.NewResponseWriter(w),
		maxSize:        maxSize,
	}
	if maxSize > 0 {
		rw.body = &bytes.Buffer{}
	}
	return rw
}

// Write captures the response body up to the size limit and forwards the
// original bytes to the underlying ResponseWriter. Only the prefix that fits
// is copied into the log buffer.
func (rw *bodyCapturingResponseWriter) Write(data []byte) (int, error) {
	if rw.body != nil && !rw.truncated {
		remaining := rw.maxSize - rw.body.Len()
		if remaining <= 0 {
			rw.truncated = true
		} else {
			n := min(len(data), remaining)
			_, _ = rw.body.Write(data[:n])
			if n < len(data) {
				rw.truncated = true
			}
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
// It goes through the embedded ResponseWriter so the committed status is
// recorded, which lets a later panic be logged with the status actually sent.
func (rw *bodyCapturingResponseWriter) Flush() {
	rw.ResponseWriter.Flush()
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

// Redaction markers used in logged values.
const (
	redactedValue      = "[REDACTED]"
	redactedQueryValue = "REDACTED"
)

// maskSensitiveData masks sensitive values in logged data. JSON bodies are
// rewritten token by token so masked values are replaced in place and the rest
// of the body keeps its exact formatting and number precision. Malformed or
// truncated JSON is redacted entirely because a partial value may contain a
// secret. Other bodies fall back to masking key=value pairs.
func maskSensitiveData(data string, sensitiveFields []string) string {
	if data == "" || len(sensitiveFields) == 0 {
		return data
	}

	if masked, ok := maskJSON(data, sensitiveFields); ok {
		return masked
	}

	trimmed := strings.TrimSpace(data)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		// Truncated or malformed JSON. Masking a partial object cannot be done
		// safely, so redact the whole value rather than leak a partial secret.
		return redactedValue
	}

	return maskKeyValue(data, sensitiveFields)
}

// maskJSON masks sensitive object values while preserving the rest of the
// document byte for byte. It reports false when data is not a single valid
// JSON value.
func maskJSON(data string, sensitiveFields []string) (string, bool) {
	sensitive := make(map[string]struct{}, len(sensitiveFields))
	for _, field := range sensitiveFields {
		sensitive[strings.ToLower(field)] = struct{}{}
	}

	dec := json.NewDecoder(strings.NewReader(data))
	spans, err := collectMaskSpans(dec, data, sensitive)
	if err != nil {
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false
	}
	if len(spans) == 0 {
		return data, true
	}
	return applyMaskSpans(data, spans), true
}

// maskSpan identifies a value to replace in the original JSON text.
type maskSpan struct {
	start int
	end   int
}

func collectMaskSpans(dec *json.Decoder, data string, sensitive map[string]struct{}) ([]maskSpan, error) {
	var spans []maskSpan
	if err := walkMaskValue(dec, data, sensitive, &spans); err != nil {
		return nil, err
	}
	return spans, nil
}

// walkMaskValue consumes exactly one JSON value, recording spans for object
// values whose keys are sensitive.
func walkMaskValue(dec *json.Decoder, data string, sensitive map[string]struct{}, spans *[]maskSpan) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}

	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}

	switch delim {
	case '{':
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := keyTok.(string)
			if !ok {
				return fmt.Errorf("json object key is not a string")
			}

			start := jsonValueStart(data, dec.InputOffset())
			if _, found := sensitive[strings.ToLower(key)]; found {
				if err := skipJSONValue(dec); err != nil {
					return err
				}
				*spans = append(*spans, maskSpan{start: start, end: int(dec.InputOffset())})
				continue
			}
			if err := walkMaskValue(dec, data, sensitive, spans); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := walkMaskValue(dec, data, sensitive, spans); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	default:
		return fmt.Errorf("unexpected json delimiter %q", delim)
	}
}

// skipJSONValue consumes one complete JSON value.
func skipJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	if delim != '{' && delim != '[' {
		return fmt.Errorf("unexpected json delimiter %q", delim)
	}

	depth := 1
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		delim, ok := tok.(json.Delim)
		if !ok {
			continue
		}
		switch delim {
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		}
	}
	return nil
}

// jsonValueStart returns the offset of the value that follows a key at
// afterKey, skipping the colon and whitespace.
func jsonValueStart(data string, afterKey int64) int {
	i := int(afterKey)
	for i < len(data) && isJSONSpace(data[i]) {
		i++
	}
	if i < len(data) && data[i] == ':' {
		i++
	}
	for i < len(data) && isJSONSpace(data[i]) {
		i++
	}
	return i
}

func isJSONSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// applyMaskSpans replaces each span with a redacted JSON string.
func applyMaskSpans(data string, spans []maskSpan) string {
	var b strings.Builder
	b.Grow(len(data))

	last := 0
	for _, span := range spans {
		b.WriteString(data[last:span.start])
		b.WriteString(`"` + redactedValue + `"`)
		last = span.end
	}
	b.WriteString(data[last:])
	return b.String()
}

// maskKeyValue masks sensitive keys in non-JSON key=value data, such as form
// bodies. Matching is case-insensitive and limited to keys at the start of the
// value or after a separator, so arbitrary prose is left alone.
func maskKeyValue(data string, sensitiveFields []string) string {
	result := data
	for _, field := range sensitiveFields {
		if field == "" {
			continue
		}
		pattern := `(?i)(^|[&?\s;])(` + regexp.QuoteMeta(field) + `)=([^&\s;]*)`
		re := regexp.MustCompile(pattern)
		result = re.ReplaceAllString(result, `${1}${2}=`+redactedQueryValue)
	}
	return result
}

// isSensitiveField checks if a field name matches any sensitive field (case-insensitive).
func isSensitiveField(field string, sensitiveFields []string) bool {
	for _, sensitive := range sensitiveFields {
		if strings.EqualFold(sensitive, field) {
			return true
		}
	}
	return false
}

// redactQuery replaces the values of sensitive query parameters in raw, which
// may be a request URI or a full URL such as a Referer. The rest of the string
// is preserved when no sensitive key is present.
func redactQuery(raw string, sensitiveFields []string) string {
	if raw == "" || len(sensitiveFields) == 0 {
		return raw
	}

	base, query, fragment := raw, "", ""
	if before, after, ok := strings.Cut(raw, "?"); ok {
		base, query = before, after
	}
	if i := strings.IndexByte(query, '#'); i >= 0 {
		fragment, query = query[i:], query[:i]
	} else if i := strings.IndexByte(base, '#'); i >= 0 {
		fragment, base = base[i:], base[:i]
	}

	if query == "" {
		return raw
	}

	values, err := url.ParseQuery(query)
	if err != nil {
		// A query that cannot be parsed may still contain a secret.
		return base + "?" + redactedQueryValue + fragment
	}

	changed := false
	for key := range values {
		if isSensitiveField(key, sensitiveFields) {
			values[key] = []string{redactedQueryValue}
			changed = true
		}
	}
	if !changed {
		return raw
	}
	return base + "?" + values.Encode() + fragment
}

// clientIP returns the host part of a RemoteAddr, matching the address the
// realip middleware exposes.
func clientIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return strings.Trim(remoteAddr, "[]")
}

// isBodyLoggingAllowed checks if body logging is allowed for the request.
// If includedPaths is empty, body logging is allowed for all paths.
// If includedPaths is set, body logging is only allowed for matching paths.
func isBodyLoggingAllowed(r *http.Request, includedPaths []string) bool {
	return mwutil.ShouldProcessRequest(r, includedPaths, nil)
}
