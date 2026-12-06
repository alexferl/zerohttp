package openapi

import (
	"net/http"
	"testing"

	zh "github.com/alexferl/zerohttp"
)

func testAuthA(next http.Handler) http.Handler { return next }
func testAuthB(next http.Handler) http.Handler { return next }

func testEndpointHandler(ep Endpoint) http.Handler {
	return Handler[NoBody, testUserResp](ep,
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	)
}

func TestSecurityHelpers(t *testing.T) {
	mw := zh.MiddlewareFunc(testAuthA)

	basic := HTTPBasic("basicAuth", mw)
	if basic.Name != "basicAuth" || basic.Scheme.Type != "http" ||
		basic.Scheme.Scheme != "basic" || basic.Middleware == nil {
		t.Fatalf("HTTPBasic = %+v", basic)
	}

	bearer := HTTPBearer("bearerAuth", mw)
	if bearer.Name != "bearerAuth" || bearer.Scheme.Type != "http" ||
		bearer.Scheme.Scheme != "bearer" {
		t.Fatalf("HTTPBearer = %+v", bearer)
	}

	apiKey := APIKey("keyAuth", mw, "header", "X-API-Key")
	if apiKey.Name != "keyAuth" || apiKey.Scheme.Type != "apiKey" ||
		apiKey.Scheme.In != "header" || apiKey.Scheme.Name != "X-API-Key" {
		t.Fatalf("APIKey = %+v", apiKey)
	}

	mtls := MutualTLS("mtls", mw)
	if mtls.Name != "mtls" || mtls.Scheme.Type != "mutualTLS" {
		t.Fatalf("MutualTLS = %+v", mtls)
	}
}

func TestCollect_SecurityInference(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.Group(func(g zh.Router) {
		g.Use(auth)
		g.GET("/private", testEndpointHandler(Endpoint{}))
	})
	router.GET("/public", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	scheme := doc.Components.SecuritySchemes["bearerAuth"]
	if scheme == nil || scheme.Type != "http" || scheme.Scheme != "bearer" {
		t.Fatalf("scheme = %+v", scheme)
	}

	private := doc.Paths["/private"].Get
	if len(private.Security) != 1 {
		t.Fatalf("private security = %+v", private.Security)
	}
	if _, ok := private.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", private.Security)
	}

	public := doc.Paths["/public"].Get
	if public.Security != nil {
		t.Fatalf("public security = %+v", public.Security)
	}
}

func TestCollect_SecurityGlobalUse(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter(auth)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBasic("basicAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 1 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["basicAuth"]; !ok {
		t.Fatalf("basicAuth missing: %+v", op.Security)
	}
}

func TestCollect_SecurityServerMiddleware(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	app := zh.New(zh.Config{ServerMiddleware: []zh.MiddlewareFunc{auth}})
	app.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(app, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 1 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", op.Security)
	}
}

func TestCollect_SecurityRouteLevel(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{}), auth)

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if len(doc.Paths["/private"].Get.Security) != 1 {
		t.Fatalf("security = %+v", doc.Paths["/private"].Get.Security)
	}
}

func TestCollect_SecurityExplicitOverride(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{Security: []string{"other"}}), auth)

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 1 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["other"]; !ok {
		t.Fatalf("explicit security should win: %+v", op.Security)
	}
	if _, ok := op.Security[0]["bearerAuth"]; ok {
		t.Fatalf("inferred security should not be present: %+v", op.Security)
	}
}

func TestCollect_SecurityExplicitEmpty(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{Security: []string{}}), auth)

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if op.Security == nil || len(op.Security) != 0 {
		t.Fatalf("security = %+v", op.Security)
	}
}

func TestCollect_SecurityNoMatch(t *testing.T) {
	used := zh.MiddlewareFunc(testAuthA)
	declared := zh.MiddlewareFunc(testAuthB)

	router := zh.NewRouter(used)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", declared)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if op := doc.Paths["/private"].Get; op.Security != nil {
		t.Fatalf("security = %+v", op.Security)
	}
}

func TestCollect_SecurityNilMiddleware(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{{
			Name:   "declared",
			Scheme: SecurityScheme{Type: "http", Scheme: "bearer"},
		}},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if doc.Components.SecuritySchemes["declared"] == nil {
		t.Fatal("declared scheme missing")
	}
	if op := doc.Paths["/private"].Get; op.Security != nil {
		t.Fatalf("security = %+v", op.Security)
	}
}

func TestCollect_SecurityMultiple(t *testing.T) {
	authA := zh.MiddlewareFunc(testAuthA)
	authB := zh.MiddlewareFunc(testAuthB)

	router := zh.NewRouter(authA, authB)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info: Info{Title: "T", Version: "1"},
		Security: []Security{
			HTTPBasic("basicAuth", authA),
			HTTPBearer("bearerAuth", authB),
		},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	op := doc.Paths["/private"].Get
	if len(op.Security) != 2 {
		t.Fatalf("security = %+v", op.Security)
	}
	if _, ok := op.Security[0]["basicAuth"]; !ok {
		t.Fatalf("basicAuth missing: %+v", op.Security)
	}
	if _, ok := op.Security[1]["bearerAuth"]; !ok {
		t.Fatalf("bearerAuth missing: %+v", op.Security)
	}
}

func TestCollect_SecurityDedupe(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)

	router := zh.NewRouter(auth)
	router.GET("/private", testEndpointHandler(Endpoint{}), auth)

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if got := doc.Paths["/private"].Get.Security; len(got) != 1 {
		t.Fatalf("security = %+v", got)
	}
}

func TestCollect_SecurityWrappedMiddleware(t *testing.T) {
	auth := zh.MiddlewareFunc(testAuthA)
	wrapped := func(next http.Handler) http.Handler { return auth(next) }

	router := zh.NewRouter(wrapped)
	router.GET("/private", testEndpointHandler(Endpoint{}))

	doc, err := Collect(router, Config{
		Info:     Info{Title: "T", Version: "1"},
		Security: []Security{HTTPBearer("bearerAuth", auth)},
	})
	if err != nil {
		t.Fatalf("Collect() error = %v", err)
	}

	if op := doc.Paths["/private"].Get; op.Security != nil {
		t.Fatalf("wrapped middleware should not be inferred: %+v", op.Security)
	}
}

func TestMiddlewarePointer(t *testing.T) {
	if got := middlewarePointer(nil); got != 0 {
		t.Fatalf("middlewarePointer(nil) = %d", got)
	}
	if got := middlewarePointer(testAuthA); got == 0 {
		t.Fatal("middlewarePointer should be non-zero")
	}
}

func TestSecurityIndex_Nil(t *testing.T) {
	var index *securityIndex
	if got := index.requirements(nil, []zh.MiddlewareFunc{testAuthA}); got != nil {
		t.Fatalf("requirements = %+v", got)
	}
}
