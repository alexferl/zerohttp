package servertiming

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
	"go.zerohttp.dev/zerohttp/v2/internal/mwutil"
	"go.zerohttp.dev/zerohttp/v2/internal/rwutil"
)

// Metric is a single Server-Timing metric.
type Metric struct {
	// Name is the metric name. Characters that are not valid in an HTTP
	// token are replaced with underscores.
	Name string

	// Duration is the metric duration, reported in milliseconds.
	Duration time.Duration

	// Description is an optional human-readable description.
	Description string
}

type collector struct {
	mu      sync.Mutex
	metrics []Metric
}

func (c *collector) add(m Metric) {
	c.mu.Lock()
	c.metrics = append(c.metrics, m)
	c.mu.Unlock()
}

func (c *collector) snapshot() []Metric {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]Metric(nil), c.metrics...)
}

type contextKey struct{}

var collectorKey = contextKey{}

// Add records a metric for the Server-Timing header. It is a no-op when the
// ServerTiming middleware is not installed for the request.
func Add(ctx context.Context, m Metric) {
	if ctx == nil {
		return
	}
	if c, ok := ctx.Value(collectorKey).(*collector); ok {
		c.add(m)
	}
}

// AddDuration records a metric without a description.
func AddDuration(ctx context.Context, name string, d time.Duration) {
	Add(ctx, Metric{Name: name, Duration: d})
}

// Start records a metric from now until the returned function is called.
// Use it with defer:
//
//	defer servertiming.Start(r.Context(), "db")()
func Start(ctx context.Context, name string) func() {
	start := time.Now()
	return func() {
		AddDuration(ctx, name, time.Since(start))
	}
}

// New creates a Server-Timing middleware with the provided configuration.
//
// The middleware buffers responses up to Config.MaxBufferSize so the header
// can include metrics recorded during the handler. Responses that exceed the
// buffer, or that call Flush, are sent with the metrics collected so far. A
// nil MaxBufferSize uses the default; an explicit 0 buffers without limit.
func New(cfg ...Config) func(http.Handler) http.Handler {
	c := DefaultConfig()
	if user, ok := zconfig.SingleConfig("servertiming.New", cfg); ok {
		c = user.withDefaults()
	}

	mwutil.ValidatePathConfig(c.ExcludedPaths, c.IncludedPaths, "ServerTiming")

	if c.MaxBufferSize != nil && *c.MaxBufferSize < 0 {
		panic("servertiming: MaxBufferSize must not be negative")
	}

	includeTotal := zconfig.OrDefault(c.IncludeTotal, true)

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !mwutil.ShouldProcessRequest(r, c.IncludedPaths, c.ExcludedPaths) {
				next.ServeHTTP(w, r)
				return
			}

			if c.ExcludedFunc != nil && c.ExcludedFunc(r) {
				next.ServeHTTP(w, r)
				return
			}

			col := &collector{}
			tw := &timingWriter{
				ResponseBuffer: rwutil.NewResponseBuffer(w, *c.MaxBufferSize),
				col:            col,
				start:          time.Now(),
				includeTotal:   includeTotal,
			}

			r = r.WithContext(context.WithValue(r.Context(), collectorKey, col))
			next.ServeHTTP(tw, r)

			tw.mu.Lock()
			tw.finalizeLocked()
			tw.Commit()
			tw.mu.Unlock()
		})
	}
}

type timingWriter struct {
	*rwutil.ResponseBuffer
	col          *collector
	start        time.Time
	includeTotal bool
	finalized    bool
	mu           sync.Mutex
}

func (tw *timingWriter) finalizeLocked() {
	if tw.finalized {
		return
	}
	tw.finalized = true

	metrics := tw.col.snapshot()
	if tw.includeTotal {
		metrics = append([]Metric{{Name: "total", Duration: time.Since(tw.start)}}, metrics...)
	}

	if value := formatMetrics(metrics); value != "" {
		tw.Header().Set(httpx.HeaderServerTiming, value)
	}
}

// Write finalizes the header before the buffer overflows and commits the
// response, because metrics can no longer be added after that point. The
// buffer is not safe for concurrent use, so tw.mu is held across the write.
func (tw *timingWriter) Write(p []byte) (int, error) {
	tw.mu.Lock()
	defer tw.mu.Unlock()

	if tw.Buffering && tw.MaxBodySize > 0 && int64(tw.Buf.Len()+len(p)) > tw.MaxBodySize {
		tw.finalizeLocked()
	}

	return tw.ResponseBuffer.Write(p)
}

// Flush commits the buffered response with the metrics collected so far.
func (tw *timingWriter) Flush() {
	tw.mu.Lock()
	tw.finalizeLocked()
	tw.Commit()
	tw.mu.Unlock()

	if f, ok := tw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap returns the underlying ResponseWriter for http.ResponseController.
func (tw *timingWriter) Unwrap() http.ResponseWriter {
	return tw.ResponseWriter
}

func formatMetrics(metrics []Metric) string {
	var b strings.Builder
	for _, m := range metrics {
		name := metricName(m.Name)
		if name == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(", ")
		}
		b.WriteString(name)
		b.WriteString(";dur=")
		b.WriteString(formatMilliseconds(m.Duration))
		if m.Description != "" {
			b.WriteString(`;desc="`)
			b.WriteString(escapeDescription(m.Description))
			b.WriteString(`"`)
		}
	}
	return b.String()
}

func metricName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		if isTokenChar(c) {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}

func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return false
}

func formatMilliseconds(d time.Duration) string {
	if d < 0 {
		d = 0
	}

	ms := strconv.FormatFloat(float64(d)/float64(time.Millisecond), 'f', 3, 64)
	ms = strings.TrimRight(ms, "0")
	return strings.TrimSuffix(ms, ".")
}

func escapeDescription(desc string) string {
	replacer := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"\r", " ",
		"\n", " ",
	)
	return replacer.Replace(desc)
}
