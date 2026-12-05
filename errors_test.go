package zerohttp

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexferl/zerohttp/httpx"
	"github.com/alexferl/zerohttp/zhtest"
)

// customProblemError implements ProblemDetailer without using ProblemError.
type customProblemError struct{}

func (e *customProblemError) Error() string { return "short and stout" }

func (e *customProblemError) ProblemDetail() *ProblemDetail {
	return NewProblemDetail(http.StatusTeapot, "short and stout")
}

func TestHandleHandlerError_ProblemDetail(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantDetail string
	}{
		{
			name:       "problem error",
			err:        NewProblemError(http.StatusConflict, "User already exists"),
			wantStatus: http.StatusConflict,
			wantDetail: "User already exists",
		},
		{
			name:       "wrapped problem error",
			err:        fmt.Errorf("lookup failed: %w", NewProblemError(http.StatusForbidden, "Forbidden")),
			wantStatus: http.StatusForbidden,
			wantDetail: "Forbidden",
		},
		{
			name:       "custom problem detailer",
			err:        &customProblemError{},
			wantStatus: http.StatusTeapot,
			wantDetail: "short and stout",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			handleHandlerError(w, tt.err)

			zhtest.AssertWith(t, w).
				Status(tt.wantStatus).
				Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
				JSONPathEqual("status", tt.wantStatus).
				JSONPathEqual("detail", tt.wantDetail)
		})
	}
}

func TestHandleHandlerError_ProblemDetailInvalidStatus(t *testing.T) {
	w := httptest.NewRecorder()
	handleHandlerError(w, &ProblemError{Problem: NewProblemDetail(0, "bad status")})

	zhtest.AssertWith(t, w).
		Status(http.StatusInternalServerError).
		JSONPathEqual("detail", "An unexpected error occurred")
}

func TestProblemError(t *testing.T) {
	t.Run("error string uses detail", func(t *testing.T) {
		zhtest.AssertEqual(t, "User not found", NewProblemError(http.StatusNotFound, "User not found").Error())
	})

	t.Run("error string falls back to title", func(t *testing.T) {
		err := &ProblemError{Problem: NewProblemDetail(http.StatusNotFound, "")}
		zhtest.AssertEqual(t, "Not Found", err.Error())
	})

	t.Run("set adds extension", func(t *testing.T) {
		err := NewProblemError(http.StatusBadRequest, "bad").Set("code", "E1")
		zhtest.AssertEqual(t, "E1", err.Problem.Extensions["code"])
	})

	t.Run("nil problem", func(t *testing.T) {
		var err *ProblemError
		zhtest.AssertEqual(t, "problem detail error", err.Error())
		zhtest.AssertNil(t, err.ProblemDetail())
	})
}

func TestIsProblemDetailError(t *testing.T) {
	zhtest.AssertTrue(t, IsProblemDetailError(NewProblemError(http.StatusBadRequest, "bad")))
	zhtest.AssertTrue(t, IsProblemDetailError(fmt.Errorf("wrapped: %w", NewProblemError(http.StatusConflict, "conflict"))))
	zhtest.AssertFalse(t, IsProblemDetailError(errors.New("plain error")))
}

func TestRouter_TypedErrors(t *testing.T) {
	router := NewRouter()
	router.GET("/missing", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return NewProblemError(http.StatusNotFound, "missing")
	}))
	router.GET("/conflict", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return NewProblemError(http.StatusConflict, "already exists").Set("resource", "user")
	}))

	t.Run("problem detail", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/missing", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusNotFound).
			Header(httpx.HeaderContentType, httpx.MIMEApplicationProblemJSON).
			JSONPathEqual("detail", "missing")
	})

	t.Run("problem error with extension", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/conflict", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		zhtest.AssertWith(t, w).
			Status(http.StatusConflict).
			JSONPathEqual("resource", "user")
	})
}
