package prefer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestParse(t *testing.T) {
	p := Parse("respond-async, wait=100, handling=lenient, return=minimal")

	zhtest.AssertTrue(t, p.RespondAsync)
	zhtest.AssertTrue(t, p.HasWait)
	zhtest.AssertEqual(t, 100*time.Second, p.Wait)
	zhtest.AssertEqual(t, HandlingLenient, p.Handling)
	zhtest.AssertEqual(t, ReturnMinimal, p.Return)
	zhtest.AssertEqual(t, 0, len(p.Unknown))
}

func TestParse_CaseInsensitive(t *testing.T) {
	p := Parse("Respond-Async, WAIT=10, Handling=STRICT, Return=Representation")

	zhtest.AssertTrue(t, p.RespondAsync)
	zhtest.AssertEqual(t, 10*time.Second, p.Wait)
	zhtest.AssertEqual(t, HandlingStrict, p.Handling)
	zhtest.AssertEqual(t, ReturnRepresentation, p.Return)
}

func TestParse_QuotedValues(t *testing.T) {
	p := Parse(`wait="100", handling="lenient", return="minimal"`)

	zhtest.AssertEqual(t, 100*time.Second, p.Wait)
	zhtest.AssertEqual(t, HandlingLenient, p.Handling)
	zhtest.AssertEqual(t, ReturnMinimal, p.Return)
}

func TestParse_EscapedQuotes(t *testing.T) {
	p := Parse(`foo="a\"b,c", wait=5`)

	zhtest.AssertEqual(t, 1, len(p.Unknown))
	zhtest.AssertEqual(t, `foo="a\"b,c"`, p.Unknown[0])
	zhtest.AssertEqual(t, 5*time.Second, p.Wait)
}

func TestParse_InvalidValues(t *testing.T) {
	p := Parse("wait=abc, wait=-1, handling=other, return=other")

	zhtest.AssertFalse(t, p.HasWait)
	zhtest.AssertEqual(t, "", p.Handling)
	zhtest.AssertEqual(t, "", p.Return)
}

func TestParse_Unknown(t *testing.T) {
	p := Parse("respond-async, custom=value, foo; bar=baz")

	zhtest.AssertTrue(t, p.RespondAsync)
	zhtest.AssertEqual(t, []string{"custom=value", "foo; bar=baz"}, p.Unknown)
}

func TestParse_Empty(t *testing.T) {
	p := Parse("")
	zhtest.AssertEqual(t, Preferences{}, p)

	p = Parse(" , , ")
	zhtest.AssertEqual(t, Preferences{}, p)
}

func TestParse_WaitZero(t *testing.T) {
	p := Parse("wait=0")
	zhtest.AssertTrue(t, p.HasWait)
	zhtest.AssertEqual(t, time.Duration(0), p.Wait)
}

func TestParse_InvalidPreferences(t *testing.T) {
	p := Parse("respond-async=1, wait=-5, handling=maybe, return=all")

	zhtest.AssertFalse(t, p.RespondAsync)
	zhtest.AssertFalse(t, p.HasWait)
	zhtest.AssertEqual(t, "", p.Handling)
	zhtest.AssertEqual(t, "", p.Return)
	zhtest.AssertEqual(t,
		[]string{"respond-async=1", "wait=-5", "handling=maybe", "return=all"},
		p.Invalid)
	zhtest.AssertEqual(t, "", p.Applied(RespondAsync, Wait, Handling, Return))
}

func TestParse_ParametersIgnoredForKnownPreferences(t *testing.T) {
	p := Parse("respond-async; foo=bar, wait=5; bar=baz")

	zhtest.AssertTrue(t, p.RespondAsync)
	zhtest.AssertEqual(t, 5*time.Second, p.Wait)
}

func TestApplied_RequiresExplicitNames(t *testing.T) {
	p := Parse("respond-async, wait=100, handling=strict, return=minimal")

	// With no names, Applied must not claim preferences the caller did not
	// say it applied.
	zhtest.AssertEqual(t, "", p.Applied())
	zhtest.AssertEqual(t,
		"respond-async, wait=100, handling=strict, return=minimal",
		p.Applied(RespondAsync, Wait, Handling, Return))
}

func TestApplied_Subset(t *testing.T) {
	p := Parse("respond-async, wait=100, handling=strict, return=minimal")

	zhtest.AssertEqual(t, "respond-async, wait=100", p.Applied(RespondAsync, Wait))
	zhtest.AssertEqual(t, "", Preferences{}.Applied())
}

func TestApplied_Empty(t *testing.T) {
	zhtest.AssertEqual(t, "", Preferences{}.Applied())
	zhtest.AssertEqual(t, "", Preferences{}.Applied(Wait))
}

func TestApply(t *testing.T) {
	p := Parse("wait=10, return=representation")

	w := httptest.NewRecorder()
	Apply(w, p, Wait, Return)
	zhtest.AssertEqual(t, "wait=10, return=representation", w.Header().Get(httpx.HeaderPreferenceApplied))

	Apply(nil, p)
}

func TestFromRequest(t *testing.T) {
	req := zhtest.NewRequest(http.MethodGet, "/").
		WithHeader(httpx.HeaderPrefer, "wait=10").
		WithHeader(httpx.HeaderPrefer, "return=minimal").
		Build()

	p := FromRequest(req)
	zhtest.AssertEqual(t, 10*time.Second, p.Wait)
	zhtest.AssertEqual(t, ReturnMinimal, p.Return)

	zhtest.AssertEqual(t, Preferences{}, FromRequest(nil))
}

func TestMiddleware(t *testing.T) {
	var got Preferences
	var ok bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = FromContext(r.Context())
	})
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader(httpx.HeaderPrefer, "wait=10").Build()
	zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertTrue(t, ok)
	zhtest.AssertEqual(t, 10*time.Second, got.Wait)
}

func TestMiddleware_NoHeader(t *testing.T) {
	var ok bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok = FromContext(r.Context())
	})
	req := zhtest.NewRequest(http.MethodGet, "/").Build()
	zhtest.TestMiddlewareWithHandler(New(), handler, req)

	zhtest.AssertFalse(t, ok)
}

func TestMiddleware_ExcludedPaths(t *testing.T) {
	var ok bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok = FromContext(r.Context())
	})
	req := zhtest.NewRequest(http.MethodGet, "/health").WithHeader(httpx.HeaderPrefer, "wait=10").Build()
	zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedPaths: []string{"/health"},
	}), handler, req)

	zhtest.AssertFalse(t, ok)
}

func TestMiddleware_IncludedPaths(t *testing.T) {
	var ok bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok = FromContext(r.Context())
	})

	req := zhtest.NewRequest(http.MethodGet, "/api/users").WithHeader(httpx.HeaderPrefer, "wait=10").Build()
	zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertTrue(t, ok)

	ok = false
	req = zhtest.NewRequest(http.MethodGet, "/other").WithHeader(httpx.HeaderPrefer, "wait=10").Build()
	zhtest.TestMiddlewareWithHandler(New(Config{
		IncludedPaths: []string{"/api/"},
	}), handler, req)
	zhtest.AssertFalse(t, ok)
}

func TestMiddleware_ExcludedFunc(t *testing.T) {
	var ok bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok = FromContext(r.Context())
	})
	req := zhtest.NewRequest(http.MethodGet, "/").WithHeader(httpx.HeaderPrefer, "wait=10").WithHeader("X-Skip", "1").Build()
	zhtest.TestMiddlewareWithHandler(New(Config{
		ExcludedFunc: func(r *http.Request) bool { return r.Header.Get("X-Skip") == "1" },
	}), handler, req)

	zhtest.AssertFalse(t, ok)
}

func TestMiddleware_PathConfigConflict(t *testing.T) {
	zhtest.AssertPanic(t, func() {
		New(Config{
			ExcludedPaths: []string{"/a"},
			IncludedPaths: []string{"/b"},
		})
	})
}

func TestFromContext_Empty(t *testing.T) {
	_, ok := FromContext(context.Background())
	zhtest.AssertFalse(t, ok)
}

func TestFromContext_Nil(t *testing.T) {
	var ctx context.Context
	_, ok := FromContext(ctx)
	zhtest.AssertFalse(t, ok)
}

func TestIndexOutsideQuotes(t *testing.T) {
	zhtest.AssertEqual(t, 5, indexOutsideQuotes(`"a=b"=c`, '='))
	zhtest.AssertEqual(t, 7, indexOutsideQuotes(`"a\"=b"=c`, '='))
	zhtest.AssertEqual(t, -1, indexOutsideQuotes(`"a=b"`, '='))
}
