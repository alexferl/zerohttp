package zerohttp

import (
	"errors"
	"net/http"
)

// ProblemDetailer is implemented by errors that carry their own RFC 9457
// Problem Details response.
//
// When a handler returns an error implementing ProblemDetailer, the router
// writes that problem detail instead of the generic 500 Internal Server Error
// response. ProblemError is a ready-made implementation.
//
// Example:
//
//	type NotFoundError struct {
//	    Resource string
//	}
//
//	func (e *NotFoundError) Error() string {
//	    return e.Resource + " not found"
//	}
//
//	func (e *NotFoundError) ProblemDetail() *zh.ProblemDetail {
//	    return zh.NewProblemDetail(http.StatusNotFound, e.Error())
//	}
//
//	app.GET("/users/{id}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    return &NotFoundError{Resource: "user"}
//	}))
type ProblemDetailer interface {
	// ProblemDetail returns the Problem Details response to write.
	ProblemDetail() *ProblemDetail
}

// ProblemError is an error that carries a Problem Details response.
//
// Return it directly from a handler:
//
//	return zh.NewProblemError(http.StatusNotFound, "User not found")
//
// The router finds it even when wrapped with fmt.Errorf and %w.
type ProblemError struct {
	// Problem is the Problem Details response written when the error is
	// returned from a handler. It should not be nil.
	Problem *ProblemDetail
}

// NewProblemError creates a ProblemError with the given status code and detail
// message. The title is derived from the status code.
func NewProblemError(statusCode int, detail string) *ProblemError {
	return &ProblemError{Problem: NewProblemDetail(statusCode, detail)}
}

// Error implements the error interface.
func (e *ProblemError) Error() string {
	if e == nil || e.Problem == nil {
		return "problem detail error"
	}
	if e.Problem.Detail != "" {
		return e.Problem.Detail
	}
	if e.Problem.Title != "" {
		return e.Problem.Title
	}
	if text := http.StatusText(e.Problem.Status); text != "" {
		return text
	}
	return "problem detail error"
}

// ProblemDetail implements ProblemDetailer.
func (e *ProblemError) ProblemDetail() *ProblemDetail {
	if e == nil {
		return nil
	}
	return e.Problem
}

// Set adds an extension field to the underlying problem detail and returns the
// ProblemError for chaining.
func (e *ProblemError) Set(key string, value any) *ProblemError {
	if e.Problem == nil {
		e.Problem = NewProblemDetail(http.StatusInternalServerError, "")
	}
	e.Problem.Set(key, value)
	return e
}

// IsProblemDetailError reports whether err, or any error it wraps, implements
// ProblemDetailer.
func IsProblemDetailError(err error) bool {
	var pde ProblemDetailer
	return errors.As(err, &pde)
}
