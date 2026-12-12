package zerohttp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	zh "go.zerohttp.dev/zerohttp/v2"
)

func ExampleHandlerFunc() {
	handler := zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.JSON(w, http.StatusOK, zh.M{"message": "hello"})
	})

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))

	fmt.Println(w.Code)
	fmt.Println(strings.TrimSpace(w.Body.String()))
	// Output:
	// 200
	// {"message":"hello"}
}

func ExampleParam() {
	router := zh.NewRouter()
	router.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.Render.Text(w, http.StatusOK, "user "+zh.Param(r, "id"))
	}))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/users/42", nil))

	fmt.Println(w.Code)
	fmt.Print(w.Body.String())
	// Output:
	// 200
	// user 42
}

func ExampleQueryParam() {
	req := httptest.NewRequest(http.MethodGet, "/search?q=golang&page=2", nil)

	fmt.Println(zh.QueryParam(req, "q"))
	fmt.Println(zh.QueryParamAsOrDefault(req, "page", 1))
	fmt.Println(zh.QueryParamOrDefault(req, "sort", "relevance"))
	// Output:
	// golang
	// 2
	// relevance
}

func ExampleBind() {
	type createUserRequest struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}

	var req createUserRequest
	err := zh.Bind.JSON(strings.NewReader(`{"name":"Alice","email":"alice@example.com"}`), &req)
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Printf("%s <%s>\n", req.Name, req.Email)
	// Output:
	// Alice <alice@example.com>
}

func ExampleRender_JSON() {
	w := httptest.NewRecorder()

	_ = zh.Render.JSON(w, http.StatusOK, zh.M{"message": "hello"})

	fmt.Println(w.Code)
	fmt.Println(w.Header().Get("Content-Type"))
	fmt.Println(strings.TrimSpace(w.Body.String()))
	// Output:
	// 200
	// application/json; charset=utf-8
	// {"message":"hello"}
}

func ExampleRender_Text() {
	w := httptest.NewRecorder()

	_ = zh.Render.Text(w, http.StatusOK, "hello")

	fmt.Println(w.Header().Get("Content-Type"))
	fmt.Print(w.Body.String())
	// Output:
	// text/plain; charset=utf-8
	// hello
}

func ExampleRender_ProblemDetail() {
	w := httptest.NewRecorder()
	problem := zh.NewProblemDetail(http.StatusNotFound, "user not found")

	_ = zh.Render.ProblemDetail(w, problem)

	fmt.Println(w.Code)
	fmt.Println(w.Header().Get("Content-Type"))
	// Output:
	// 404
	// application/problem+json
}

func ExampleRouter_Routes() {
	router := zh.NewRouter()
	router.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	}))
	router.POST("/users", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	}))
	router.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	}))

	for _, route := range router.Routes() {
		fmt.Printf("%s %s\n", route.Method, route.Pattern)
	}
	// Output:
	// GET /
	// HEAD /
	// POST /users
	// GET /users/{id}
	// HEAD /users/{id}
}

func ExampleRouter_RoutePattern() {
	router := zh.NewRouter()
	router.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return nil
	}))

	pattern, ok := router.RoutePattern(httptest.NewRequest(http.MethodGet, "/users/42", nil))
	fmt.Println(pattern, ok)
	// Output:
	// /users/{id} true
}
