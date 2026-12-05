package zerohttp

import (
	"errors"
)

// ProblemDetailer is implemented by errors that carry their own RFC 9457
// Problem Details response.
//
// When a handler returns an error implementing ProblemDetailer, the router
// writes that problem detail instead of the generic 500 Internal Server Error
// response. *ProblemDetail implements ProblemDetailer, so it can be returned
// directly from a handler.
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

// IsProblemDetailError reports whether err, or any error it wraps, implements
// ProblemDetailer.
func IsProblemDetailError(err error) bool {
	var pde ProblemDetailer
	return errors.As(err, &pde)
}
