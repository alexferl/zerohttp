package trace

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/alexferl/zerohttp/httpx"
)

const (
	testTraceID  = "4bf92f3577b34da6a3ce929d0e0e4736"
	testSpanID   = "00f067aa0ba902b7"
	testParentID = "00-" + testTraceID + "-" + testSpanID + "-01"
)

func TestParseTraceparent(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  TraceContext
		ok    bool
	}{
		{
			name:  "sampled",
			value: testParentID,
			want:  TraceContext{TraceID: testTraceID, SpanID: testSpanID, Flags: 1},
			ok:    true,
		},
		{
			name:  "unsampled",
			value: "00-" + testTraceID + "-" + testSpanID + "-00",
			want:  TraceContext{TraceID: testTraceID, SpanID: testSpanID, Flags: 0},
			ok:    true,
		},
		{
			name:  "future version",
			value: "01-" + testTraceID + "-" + testSpanID + "-01-extra",
			want:  TraceContext{TraceID: testTraceID, SpanID: testSpanID, Flags: 1},
			ok:    true,
		},
		{
			name:  "future version without separator",
			value: "01-" + testTraceID + "-" + testSpanID + "-01x",
			ok:    false,
		},
		{
			name:  "too short",
			value: "00-abc",
			ok:    false,
		},
		{
			name:  "uppercase",
			value: strings.ToUpper(testParentID),
			ok:    false,
		},
		{
			name:  "all zero trace id",
			value: "00-" + strings.Repeat("0", 32) + "-" + testSpanID + "-01",
			ok:    false,
		},
		{
			name:  "all zero span id",
			value: "00-" + testTraceID + "-" + strings.Repeat("0", 16) + "-01",
			ok:    false,
		},
		{
			name:  "forbidden version",
			value: "ff-" + testTraceID + "-" + testSpanID + "-01",
			ok:    false,
		},
		{
			name:  "version 00 with extra fields",
			value: testParentID + "-extra",
			ok:    false,
		},
		{
			name:  "bad separators",
			value: "00_" + testTraceID + "_" + testSpanID + "_01",
			ok:    false,
		},
		{
			name:  "bad flags",
			value: "00-" + testTraceID + "-" + testSpanID + "-zz",
			ok:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseTraceparent(tt.value)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if ok && got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestTraceContext_Traceparent(t *testing.T) {
	tc, ok := ParseTraceparent(testParentID)
	if !ok {
		t.Fatal("failed to parse valid traceparent")
	}
	if got := tc.Traceparent(); got != testParentID {
		t.Fatalf("Traceparent() = %q, want %q", got, testParentID)
	}
	if !tc.Sampled() {
		t.Fatal("expected sampled")
	}
	if !tc.Valid() {
		t.Fatal("expected valid")
	}
}

func TestExtractInject(t *testing.T) {
	header := http.Header{}
	header.Set(httpx.HeaderTraceparent, testParentID)
	header.Set(httpx.HeaderTracestate, "vendor=value")

	tc, ok := Extract(header)
	if !ok {
		t.Fatal("Extract() failed")
	}
	if tc.TraceState != "vendor=value" {
		t.Fatalf("TraceState = %q", tc.TraceState)
	}

	out := http.Header{}
	Inject(out, tc)
	if got := out.Get(httpx.HeaderTraceparent); got != testParentID {
		t.Fatalf("traceparent = %q", got)
	}
	if got := out.Get(httpx.HeaderTracestate); got != "vendor=value" {
		t.Fatalf("tracestate = %q", got)
	}

	// An empty tracestate removes a stale value.
	tc.TraceState = ""
	out.Set(httpx.HeaderTracestate, "stale")
	Inject(out, tc)
	if got := out.Get(httpx.HeaderTracestate); got != "" {
		t.Fatalf("tracestate = %q, want empty", got)
	}
}

func TestExtract_TraceStateTooLong(t *testing.T) {
	header := http.Header{}
	header.Set(httpx.HeaderTraceparent, testParentID)
	header.Set(httpx.HeaderTracestate, strings.Repeat("a", maxTracestateLen+1))

	tc, ok := Extract(header)
	if !ok {
		t.Fatal("Extract() failed")
	}
	if tc.TraceState != "" {
		t.Fatalf("TraceState = %q, want empty", tc.TraceState)
	}
}

func TestInject_Invalid(t *testing.T) {
	header := http.Header{}
	Inject(header, TraceContext{})
	if got := header.Get(httpx.HeaderTraceparent); got != "" {
		t.Fatalf("traceparent = %q, want empty", got)
	}

	Inject(nil, TraceContext{TraceID: testTraceID, SpanID: testSpanID})
}

func TestExtract_Missing(t *testing.T) {
	if _, ok := Extract(nil); ok {
		t.Fatal("expected no trace context for nil header")
	}
	if _, ok := Extract(http.Header{}); ok {
		t.Fatal("expected no trace context without traceparent")
	}
}

func TestNewTraceContext(t *testing.T) {
	tc := NewTraceContext(true)
	if !tc.Valid() {
		t.Fatalf("invalid trace context: %+v", tc)
	}
	if len(tc.TraceID) != 32 || len(tc.SpanID) != 16 {
		t.Fatalf("unexpected ID lengths: %+v", tc)
	}
	if !tc.Sampled() {
		t.Fatal("expected sampled")
	}

	if NewTraceContext(false).Sampled() {
		t.Fatal("expected unsampled")
	}
}

func TestTraceContextFromContext(t *testing.T) {
	tc := NewTraceContext(false)

	ctx := ContextWithTraceContext(context.Background(), tc)
	got, ok := TraceContextFromContext(ctx)
	if !ok || got != tc {
		t.Fatalf("TraceContextFromContext() = %+v, %v", got, ok)
	}

	if _, ok := TraceContextFromContext(context.Background()); ok {
		t.Fatal("expected no trace context")
	}
}
