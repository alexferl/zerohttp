package openapi

import (
	"errors"
	"io"
	"net/http"
	"reflect"

	zh "github.com/alexferl/zerohttp"
	"github.com/alexferl/zerohttp/validator"
)

// Endpoint configures the OpenAPI operation for a typed handler.
type Endpoint struct {
	OperationID string
	Summary     string
	Description string
	Tags        []string
	Deprecated  bool

	// Status is the success response status code. It defaults to 200, or 204
	// when Resp is [NoContent].
	Status int

	// Security lists the security scheme names that apply to the operation.
	// A nil slice leaves security unset; a non-nil slice marks the operation
	// as using those schemes.
	Security []string
}

// NoBody is a request type for typed handlers that take no request body.
type NoBody struct{}

// NoContent is a response type for typed handlers that return no body.
// The handler responds with 204 No Content.
type NoContent struct{}

// HandlerFunc is the function signature used by [Handler].
type HandlerFunc[Req, Resp any] func(w http.ResponseWriter, r *http.Request, req *Req) (*Resp, error)

// Handler returns an http.Handler for a typed endpoint. The handler binds
// path parameters (path tags), query parameters (query tags), and a JSON
// request body (json tags) into Req, validates Req with the server's
// configured validator (falling back to zerohttp.Validate), renders Resp as
// JSON using the endpoint's status code, and converts returned errors into
// RFC 9457 Problem Details responses.
//
// The returned handler carries its operation metadata, which [Collect] uses
// to build the OpenAPI document.
//
// Example:
//
//	app.POST("/users", openapi.Handler[CreateUserRequest, User](
//	    openapi.Endpoint{Summary: "Create a user", Status: http.StatusCreated},
//	    func(w http.ResponseWriter, r *http.Request, req *CreateUserRequest) (*User, error) {
//	        return createUser(req)
//	    },
//	))
func Handler[Req, Resp any](ep Endpoint, fn HandlerFunc[Req, Resp]) http.Handler {
	return &typedHandler[Req, Resp]{endpoint: ep, fn: fn}
}

type typedHandler[Req, Resp any] struct {
	endpoint Endpoint
	fn       HandlerFunc[Req, Resp]
}

var (
	noBodyType      = reflect.TypeFor[NoBody]()
	noContentType   = reflect.TypeFor[NoContent]()
	emptyStructType = reflect.TypeFor[struct{}]()
)

func (h *typedHandler[Req, Resp]) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		reqType := reflect.TypeFor[Req]()

		var req Req
		if reqType != noBodyType {
			if reqType.Kind() == reflect.Struct {
				if err := bindError(zh.BindPath(r, &req)); err != nil {
					return err
				}
				if err := bindError(zh.Bind.Query(r, &req)); err != nil {
					return err
				}
			}
			if hasRequestBody(r.Method, reqType) && r.Body != nil && r.ContentLength != 0 {
				if err := zh.Bind.JSON(r.Body, &req); err != nil && !errors.Is(err, io.EOF) {
					return bindError(err)
				}
			}
			if reqType.Kind() == reflect.Struct {
				if err := zh.ValidatorForRequest(r).Struct(&req); err != nil {
					return err
				}
			}
		}

		resp, err := h.fn(w, r, &req)
		if err != nil {
			return err
		}
		return h.render(w, resp)
	}).ServeHTTP(w, r)
}

func (h *typedHandler[Req, Resp]) render(w http.ResponseWriter, resp *Resp) error {
	if reflect.TypeFor[Resp]() == noContentType {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}

	status := h.endpoint.Status
	if status == 0 {
		status = http.StatusOK
	}
	return zh.Render.JSON(w, status, resp)
}

// bindError wraps binding failures so the framework renders them as 400 Bad
// Request. Unknown-field errors are returned unchanged because they map to
// 422 Unprocessable Entity.
func bindError(err error) error {
	if err == nil {
		return nil
	}
	if validator.IsUnknownFieldError(err) {
		return err
	}
	return &validator.BindError{Err: err}
}

// hasRequestBody reports whether the method and request type take a JSON body.
func hasRequestBody(method string, t reflect.Type) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace, http.MethodConnect:
		return false
	}
	if t == noBodyType || t == emptyStructType {
		return false
	}
	if t.Kind() == reflect.Struct {
		return hasJSONFields(t)
	}
	return true
}

// hasJSONFields reports whether t has at least one field that encoding/json
// would encode or decode.
func hasJSONFields(t reflect.Type) bool {
	visited := map[reflect.Type]bool{t: true}

	var walk func(reflect.Type) bool
	walk = func(rt reflect.Type) bool {
		for field := range rt.Fields() {
			name, _ := parseJSONTag(field.Tag.Get("json"))
			if name == "-" {
				continue
			}

			ft := field.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if field.Anonymous && name == "" && ft.Kind() == reflect.Struct {
				if !visited[ft] {
					visited[ft] = true
					if walk(ft) {
						return true
					}
				}
				continue
			}
			if field.PkgPath != "" {
				continue
			}
			return true
		}
		return false
	}

	return walk(t)
}

type operationInfo struct {
	Endpoint Endpoint
	Req      reflect.Type
	Resp     reflect.Type
}

func (h *typedHandler[Req, Resp]) openAPIOperation() operationInfo {
	return operationInfo{
		Endpoint: h.endpoint,
		Req:      reflect.TypeFor[Req](),
		Resp:     reflect.TypeFor[Resp](),
	}
}

// operationProvider is implemented by handlers created with [Handler]. The
// unexported method keeps unrelated handlers from satisfying it.
type operationProvider interface {
	openAPIOperation() operationInfo
}
