package trace_test

import (
	"fmt"
	"net/http"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/trace"
)

func ExampleParseTraceparent() {
	tc, ok := trace.ParseTraceparent(
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
	)
	if !ok {
		fmt.Println("invalid traceparent")
		return
	}

	fmt.Println(tc.TraceID)
	fmt.Println(tc.SpanID)
	fmt.Println(tc.Sampled())
	// Output:
	// 4bf92f3577b34da6a3ce929d0e0e4736
	// 00f067aa0ba902b7
	// true
}

func ExampleInject() {
	tc := trace.TraceContext{
		TraceID: "4bf92f3577b34da6a3ce929d0e0e4736",
		SpanID:  "00f067aa0ba902b7",
		Flags:   1,
	}

	header := http.Header{}
	trace.Inject(header, tc)

	fmt.Println(header.Get(httpx.HeaderTraceparent))
	// Output:
	// 00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01
}
