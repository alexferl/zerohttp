package zerohttp

import (
	"context"
	"net/http"
	"sync"
	"testing"

	"github.com/alexferl/zerohttp/middleware/tracer"
	"github.com/alexferl/zerohttp/trace"
	"github.com/alexferl/zerohttp/zhtest"
)

// spanRecordingTracer records the names of the spans it starts.
type spanRecordingTracer struct {
	mu    sync.Mutex
	spans []string
}

func (t *spanRecordingTracer) Start(ctx context.Context, name string, opts ...trace.SpanOption) (context.Context, trace.Span) {
	t.mu.Lock()
	t.spans = append(t.spans, name)
	t.mu.Unlock()
	return trace.NewNoopTracer().Start(ctx, name, opts...)
}

func (t *spanRecordingTracer) recorded() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]string(nil), t.spans...)
}

func okHandler(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func TestServer_TracerInstalledFromConfig(t *testing.T) {
	rec := &spanRecordingTracer{}
	app := New(Config{Tracer: tracer.Config{TracerField: rec}})
	app.GET("/", http.HandlerFunc(okHandler))

	w := zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/").Build())

	zhtest.AssertEqual(t, http.StatusOK, w.Code)
	spans := rec.recorded()
	zhtest.AssertEqual(t, 1, len(spans))
	zhtest.AssertEqual(t, "GET /", spans[0])
}

func TestServer_TracerNotInstalledWithoutTracer(t *testing.T) {
	without := New(Config{})
	with := New(Config{Tracer: tracer.Config{TracerField: &spanRecordingTracer{}}})

	zhtest.AssertTrue(t, len(without.defaultMiddleware) < len(with.defaultMiddleware))
}

func TestServer_TracerConfigApplied(t *testing.T) {
	rec := &spanRecordingTracer{}
	app := New(Config{Tracer: tracer.Config{
		TracerField:       rec,
		ExcludedPaths:     []string{"/skip"},
		SpanNameFormatter: func(r *http.Request) string { return "custom " + r.URL.Path },
	}})
	app.GET("/", http.HandlerFunc(okHandler))
	app.GET("/skip", http.HandlerFunc(okHandler))

	zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/").Build())
	zhtest.Serve(app, zhtest.NewRequest(http.MethodGet, "/skip").Build())

	spans := rec.recorded()
	zhtest.AssertEqual(t, 1, len(spans))
	zhtest.AssertEqual(t, "custom /", spans[0])
}
