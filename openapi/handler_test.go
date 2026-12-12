package openapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/validator"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

type testUserReq struct {
	ID      int    `path:"id" json:"-" validate:"required,gte=1"`
	Verbose bool   `query:"verbose" json:"-"`
	Name    string `json:"name" validate:"required,min=2"`
}

type testUserResp struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type testIDReq struct {
	ID int `path:"id" json:"-" validate:"required,gte=1"`
}

type testOptionalReq struct {
	ID   int    `path:"id" json:"-"`
	Name string `json:"name"`
}

type testQueryReq struct {
	ID      int  `path:"id" json:"-"`
	Verbose bool `query:"verbose" json:"-"`
}

func TestHandler_StatusValidation(t *testing.T) {
	tests := []struct {
		name   string
		status int
		want   string
	}{
		{name: "below final range", status: 99, want: "not a final HTTP status code"},
		{name: "above final range", status: 600, want: "not a final HTTP status code"},
		{name: "negative", status: -1, want: "not a final HTTP status code"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zhtest.AssertPanicContains(t, func() {
				Handler[NoBody, testUserResp](Endpoint{Status: tt.status},
					func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
						return &testUserResp{}, nil
					},
				)
			}, tt.want)
		})
	}
}

func TestHandler_NoContentStatusValidation(t *testing.T) {
	zhtest.AssertPanicContains(t, func() {
		Handler[NoBody, NoContent](Endpoint{Status: http.StatusCreated},
			func(w http.ResponseWriter, r *http.Request, req *NoBody) (*NoContent, error) {
				return &NoContent{}, nil
			},
		)
	}, "conflicts with a NoContent response")

	// Zero and 204 are the only valid statuses for NoContent.
	Handler[NoBody, NoContent](Endpoint{}, func(w http.ResponseWriter, r *http.Request, req *NoBody) (*NoContent, error) {
		return &NoContent{}, nil
	})
	Handler[NoBody, NoContent](Endpoint{Status: http.StatusNoContent}, func(w http.ResponseWriter, r *http.Request, req *NoBody) (*NoContent, error) {
		return &NoContent{}, nil
	})
}

func TestHandler_BodylessStatus(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/reset", Handler[NoBody, testUserResp](
		Endpoint{Status: http.StatusResetContent},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return &testUserResp{Name: "ignored"}, nil
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reset", nil))

	if rec.Code != http.StatusResetContent {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", rec.Body.String())
	}
}

func TestHandler_BindsAndRenders(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/users/{id}", Handler[testUserReq, testUserResp](
		Endpoint{Status: http.StatusCreated},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{ID: req.ID, Name: req.Name}, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/users/42?verbose=true", strings.NewReader(`{"name":"alex"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var got testUserResp
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if got.ID != 42 || got.Name != "alex" {
		t.Fatalf("response = %+v", got)
	}
}

func TestHandler_ValidationError(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/users/{id}", Handler[testUserReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/users/1", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_BindError(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/users/{id}", Handler[testUserReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/users/1", strings.NewReader(`{invalid`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_ReturnedError(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/fail", Handler[NoBody, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*testUserResp, error) {
			return nil, zh.NewProblemDetail(http.StatusNotFound, "not found")
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/fail", nil))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Fatalf("Content-Type = %q", got)
	}
}

func TestHandler_NoContent(t *testing.T) {
	router := zh.NewRouter()
	router.DELETE("/users/{id}", Handler[testIDReq, NoContent](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testIDReq) (*NoContent, error) {
			return &NoContent{}, nil
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/users/7", nil))

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", rec.Body.String())
	}
}

func TestHandler_EmptyBody(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/ping", Handler[NoBody, map[string]string](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *NoBody) (*map[string]string, error) {
			resp := map[string]string{"pong": "ok"}
			return &resp, nil
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/ping", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"pong":"ok"}` {
		t.Fatalf("body = %s", got)
	}
}

func TestHandler_DefaultStatus(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/users/{id}", Handler[testIDReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testIDReq) (*testUserResp, error) {
			return &testUserResp{ID: req.ID}, nil
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/3", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestHandler_UnknownField(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/users/{id}", Handler[testUserReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/users/1", strings.NewReader(`{"name":"alex","extra":1}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_NonStructRequest(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/echo", Handler[map[string]any, map[string]any](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *map[string]any) (*map[string]any, error) {
			return req, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader(`{"a":"b"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"a":"b"}` {
		t.Fatalf("body = %s", got)
	}
}

func TestHandler_ChunkedEmptyBody(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/users/{id}", Handler[testOptionalReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testOptionalReq) (*testUserResp, error) {
			return &testUserResp{ID: req.ID, Name: req.Name}, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/users/1", strings.NewReader(""))
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_EmptyStructRequest(t *testing.T) {
	router := zh.NewRouter()
	router.POST("/empty", Handler[struct{}, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *struct{}) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/empty", strings.NewReader(`{"ignored":true}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_BindPathError(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/users/{id}", Handler[testIDReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testIDReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/not-an-int", nil))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_BindQueryError(t *testing.T) {
	router := zh.NewRouter()
	router.GET("/users/{id}", Handler[testQueryReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testQueryReq) (*testUserResp, error) {
			return &testUserResp{}, nil
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/users/1?verbose=notabool", nil))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_QueryBindingRequiresExplicitTags(t *testing.T) {
	type req struct {
		Tagged   string `query:"tagged" json:"-"`
		Untagged string `json:"-"`
	}

	router := zh.NewRouter()
	router.GET("/query", Handler[req, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *req) (*testUserResp, error) {
			return &testUserResp{ID: len(req.Tagged), Name: req.Untagged}, nil
		},
	))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(
		http.MethodGet, "/query?tagged=yes&untagged=no", nil))

	zhtest.AssertEqual(t, http.StatusOK, rec.Code)

	var resp testUserResp
	zhtest.AssertNoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	zhtest.AssertEqual(t, len("yes"), resp.ID)
	zhtest.AssertEqual(t, "", resp.Name)
}

type recordingValidator struct {
	called bool
	err    error
}

func (v *recordingValidator) Struct(any) error {
	v.called = true
	return v.err
}

func (v *recordingValidator) Register(string, func(reflect.Value, string) error, ...validator.RegisterOption) {
}

func TestHandler_UsesConfiguredValidator(t *testing.T) {
	v := &recordingValidator{err: validator.ValidationErrors{"": {"always fails"}}}
	app := zh.New(zh.Config{Validator: v})

	app.POST("/users/{id}", Handler[testUserReq, testUserResp](
		Endpoint{},
		func(w http.ResponseWriter, r *http.Request, req *testUserReq) (*testUserResp, error) {
			return &testUserResp{ID: req.ID, Name: req.Name}, nil
		},
	))

	req := httptest.NewRequest(http.MethodPost, "/users/42", strings.NewReader(`{"name":"alex"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	if !v.called {
		t.Fatal("configured validator was not called")
	}
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}
