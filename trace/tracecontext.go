package trace

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"uuid"

	"github.com/alexferl/zerohttp/httpx"
)

const (
	traceparentLength = 55
	maxTracestateLen  = 512
)

// TraceContext is a W3C Trace Context.
//
// TraceID is a 32-character lowercase hex string. SpanID is a 16-character
// lowercase hex string and is written to the traceparent header as the
// parent-id. Flags holds the trace flags, where bit 0 indicates sampling.
type TraceContext struct {
	TraceID    string
	SpanID     string
	Flags      byte
	TraceState string
}

// Sampled reports whether the sampled trace flag is set.
func (tc TraceContext) Sampled() bool {
	return tc.Flags&1 == 1
}

// Valid reports whether the trace and span IDs are well formed.
func (tc TraceContext) Valid() bool {
	return validTraceID(tc.TraceID) && validSpanID(tc.SpanID)
}

// Traceparent returns the traceparent header value for the context.
func (tc TraceContext) Traceparent() string {
	return fmt.Sprintf("00-%s-%s-%02x", tc.TraceID, tc.SpanID, tc.Flags)
}

// ParseTraceparent parses a W3C traceparent header value.
//
// Version 00 is parsed strictly. Higher versions are accepted when their
// first 55 characters conform to the version 00 layout.
func ParseTraceparent(value string) (TraceContext, bool) {
	value = strings.TrimSpace(value)
	if len(value) < traceparentLength {
		return TraceContext{}, false
	}
	if value[2] != '-' || value[35] != '-' || value[52] != '-' {
		return TraceContext{}, false
	}

	version := value[0:2]
	if !isLowerHex(version) || version == "ff" {
		return TraceContext{}, false
	}

	traceID := value[3:35]
	spanID := value[36:52]
	flagsText := value[53:55]
	if !validTraceID(traceID) || !validSpanID(spanID) || !isLowerHex(flagsText) {
		return TraceContext{}, false
	}

	if version == "00" && len(value) != traceparentLength {
		return TraceContext{}, false
	}
	if version != "00" && len(value) > traceparentLength && value[traceparentLength] != '-' {
		return TraceContext{}, false
	}

	flags, err := strconv.ParseUint(flagsText, 16, 8)
	if err != nil {
		return TraceContext{}, false
	}

	return TraceContext{
		TraceID: traceID,
		SpanID:  spanID,
		Flags:   byte(flags),
	}, true
}

// Extract reads the traceparent and tracestate headers. It returns false when
// the traceparent header is missing or invalid.
func Extract(header http.Header) (TraceContext, bool) {
	if header == nil {
		return TraceContext{}, false
	}

	tc, ok := ParseTraceparent(header.Get(httpx.HeaderTraceparent))
	if !ok {
		return TraceContext{}, false
	}

	if state := strings.TrimSpace(header.Get(httpx.HeaderTracestate)); state != "" && len(state) <= maxTracestateLen {
		tc.TraceState = state
	}

	return tc, true
}

// Inject writes the trace context to the traceparent and tracestate headers.
// Invalid contexts are ignored.
func Inject(header http.Header, tc TraceContext) {
	if header == nil || !tc.Valid() {
		return
	}

	header.Set(httpx.HeaderTraceparent, tc.Traceparent())
	if tc.TraceState != "" {
		header.Set(httpx.HeaderTracestate, tc.TraceState)
	} else {
		header.Del(httpx.HeaderTracestate)
	}
}

// NewTraceID returns a random 128-bit trace ID as 32 lowercase hex characters.
func NewTraceID() string {
	id := uuid.NewV4()
	return hex.EncodeToString(id[:])
}

// NewSpanID returns a random 64-bit span ID as 16 lowercase hex characters.
func NewSpanID() string {
	id := uuid.NewV4()
	return hex.EncodeToString(id[:8])
}

// NewTraceContext returns a new trace context with random trace and span IDs.
func NewTraceContext(sampled bool) TraceContext {
	var flags byte
	if sampled {
		flags = 1
	}
	return TraceContext{TraceID: NewTraceID(), SpanID: NewSpanID(), Flags: flags}
}

func allZeroString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

func validTraceID(s string) bool {
	return len(s) == 32 && isLowerHex(s) && !allZeroString(s)
}

func validSpanID(s string) bool {
	return len(s) == 16 && isLowerHex(s) && !allZeroString(s)
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

const traceContextKey contextKey = 1

// ContextWithTraceContext returns a new context containing the trace context.
func ContextWithTraceContext(ctx context.Context, tc TraceContext) context.Context {
	return context.WithValue(ctx, traceContextKey, tc)
}

// TraceContextFromContext returns the trace context stored in ctx, if any.
func TraceContextFromContext(ctx context.Context) (TraceContext, bool) {
	if ctx == nil {
		return TraceContext{}, false
	}
	tc, ok := ctx.Value(traceContextKey).(TraceContext)
	return tc, ok
}
