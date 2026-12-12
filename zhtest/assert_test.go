package zhtest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/problem"
)

func TestAssert_Status(t *testing.T) {
	t.Run("passes when status matches", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		// Just verify it doesn't panic and chains correctly
		result := Assert(w).Status(http.StatusOK)
		AssertNotNil(t, result)
	})
}

func TestAssert_StatusNot(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).StatusNot(http.StatusNotFound)
	AssertNotNil(t, result)
}

func TestAssert_StatusBetween(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).StatusBetween(200, 299)
	AssertNotNil(t, result)
}

func TestAssert_Header(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).Header(httpx.HeaderContentType, "application/json")
	AssertNotNil(t, result)
}

func TestAssert_HeaderContains(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).HeaderContains(httpx.HeaderContentType, "json")
	AssertNotNil(t, result)
}

func TestAssert_HeaderExists(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Custom", "value")
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).HeaderExists("X-Custom")
	AssertNotNil(t, result)
}

func TestAssert_HeaderNotExists(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).HeaderNotExists("X-Custom")
	AssertNotNil(t, result)
}

func TestAssert_Body(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte("hello"))
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).Body("hello")
	AssertNotNil(t, result)
}

func TestAssert_BodyContains(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte("hello world"))
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).BodyContains("world")
	AssertNotNil(t, result)
}

func TestAssert_BodyNotContains(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte("hello world"))
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).BodyNotContains("error")
	AssertNotNil(t, result)
}

func TestAssert_BodyEmpty(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).BodyEmpty()
	AssertNotNil(t, result)
}

func TestAssert_BodyNotEmpty(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write([]byte("content"))
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).BodyNotEmpty()
	AssertNotNil(t, result)
}

func TestAssert_JSON(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, err := w.Write([]byte(`{"name": "John", "age": 30}`))
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	var result struct {
		Name string `json:"name"`
		Age  int    `json:"age"`
	}

	a := Assert(w).JSON(&result)
	AssertNotNil(t, a)
	AssertEqual(t, "John", result.Name)
	AssertEqual(t, 30, result.Age)
}

func TestAssert_JSONEq(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, err := w.Write([]byte(`{"name": "John"}`))
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).JSONEq(`{"name": "John"}`)
	AssertNotNil(t, result)
}

func TestAssert_JSONPathEqual(t *testing.T) {
	t.Run("works with nested object", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathEqual("user.name", "John")
		AssertNotNil(t, result)
	})

	t.Run("works with array index", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"items": [{"id": 1}, {"id": 2}]}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathEqual("items.0.id", 1)
		AssertNotNil(t, result)
	})
}

func TestAssert_JSONPathNotEqual(t *testing.T) {
	t.Run("value is not equal", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathNotEqual("user.name", "Jane")
		AssertNotNil(t, result)
	})

	t.Run("works with array index", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"items": [{"id": 1}, {"id": 2}]}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathNotEqual("items.0.id", "999")
		AssertNotNil(t, result)
	})
}

func TestAssert_JSONPathExists(t *testing.T) {
	t.Run("path exists", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathExists("user.name")
		AssertNotNil(t, result)
	})

	t.Run("nested path exists", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"user": {"profile": {"name": "John"}}}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathExists("user.profile.name")
		AssertNotNil(t, result)
	})

	t.Run("array index exists", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"items": [{"id": 1}]}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathExists("items.0.id")
		AssertNotNil(t, result)
	})
}

func TestAssert_JSONPathNotExists(t *testing.T) {
	t.Run("path does not exist", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathNotExists("user.password")
		AssertNotNil(t, result)
	})

	t.Run("nested path does not exist", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"user": {"profile": {"name": "John"}}}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathNotExists("user.profile.email")
		AssertNotNil(t, result)
	})

	t.Run("array index out of bounds", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"items": [{"id": 1}]}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		result := Assert(w).JSONPathNotExists("items.5.id")
		AssertNotNil(t, result)
	})

	t.Run("invalid JSON", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte("not json"))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		w := Serve(handler, req)

		// This fails to decode JSON, and Assert without a *testing.T panics.
		AssertPanicContains(t, func() {
			Assert(w).JSONPathNotExists("any.path")
		}, "failed to decode JSON")
	})
}

func TestAssert_Cookie(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc123"})
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).Cookie("session", "abc123")
	AssertNotNil(t, result)
}

func TestAssert_CookieExists(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc123"})
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).CookieExists("session")
	AssertNotNil(t, result)
}

func TestAssert_CookieNotExists(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).CookieNotExists("session")
	AssertNotNil(t, result)
}

func TestAssert_Redirect(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).Redirect("/login")
	AssertNotNil(t, result)
}

func TestAssert_IsSuccess(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).IsSuccess()
	AssertNotNil(t, result)
}

func TestAssert_IsClientError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).IsClientError()
	AssertNotNil(t, result)
}

func TestAssert_IsServerError(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).IsServerError()
	AssertNotNil(t, result)
}

func TestAssert_Chaining(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		w.WriteHeader(http.StatusCreated)
		_, err := w.Write([]byte(`{"message": "created"}`))
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodPost, "/").Build()
	w := Serve(handler, req)

	// Test chaining multiple assertions
	result := Assert(w).
		Status(http.StatusCreated).
		Header(httpx.HeaderContentType, "application/json").
		BodyContains("created")

	AssertNotNil(t, result)
}

func TestAssertWith(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	// This will use the actual testing.T - just verify it doesn't panic
	result := AssertWith(t, w).Status(http.StatusOK)
	AssertNotNil(t, result)
}

// Test failure paths - these use t.Errorf but we can't easily capture that,
// so we just verify they don't panic and the chain continues

func TestAssert_FailurePaths(t *testing.T) {
	// Test all failure paths to ensure they don't panic and chain continues
	t.Run("Status failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusNotFound)

		AssertPanic(t, func() {
			Assert(w).Status(http.StatusOK)
		})
	})

	t.Run("StatusNot failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusNotFound)

		AssertPanic(t, func() {
			Assert(w).StatusNot(http.StatusNotFound)
		})
	})

	t.Run("StatusBetween failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusNotFound)

		AssertPanic(t, func() {
			Assert(w).StatusBetween(200, 299)
		})
	})

	t.Run("Header failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)

		AssertPanic(t, func() {
			Assert(w).Header(httpx.HeaderContentType, "application/json")
		})
	})

	t.Run("HeaderContains failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, httpx.MIMETextPlain)

		AssertPanic(t, func() {
			Assert(w).HeaderContains(httpx.HeaderContentType, "json")
		})
	})

	t.Run("HeaderExists failure", func(t *testing.T) {
		w := httptest.NewRecorder()

		AssertPanic(t, func() {
			Assert(w).HeaderExists("X-Missing")
		})
	})

	t.Run("HeaderNotExists failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set("X-Custom", "value")

		AssertPanic(t, func() {
			Assert(w).HeaderNotExists("X-Custom")
		})
	})

	t.Run("Body failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("hello"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).Body("world")
		})
	})

	t.Run("BodyContains failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("hello"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).BodyContains("world")
		})
	})

	t.Run("BodyNotContains failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("hello world"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).BodyNotContains("hello")
		})
	})

	t.Run("BodyEmpty failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("content"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).BodyEmpty()
		})
	})

	t.Run("BodyNotEmpty failure", func(t *testing.T) {
		w := httptest.NewRecorder()

		AssertPanic(t, func() {
			Assert(w).BodyNotEmpty()
		})
	})

	t.Run("JSON decode failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		var result map[string]string
		AssertPanic(t, func() {
			Assert(w).JSON(&result)
		})
	})

	t.Run("JSONEq failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"name": "John"}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONEq(`{"name": "Jane"}`)
		})
	})

	t.Run("JSONEq unmarshal failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONEq(`{}`)
		})
	})

	t.Run("JSONPathEqual failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathEqual("user.name", "Jane")
		})
	})

	t.Run("JSONPathEqual invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathEqual("user", "value")
		})
	})

	t.Run("JSONPathEqual missing key", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"user": {}}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathEqual("user.name", "John")
		})
	})

	t.Run("JSONPathNotEqual failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathNotEqual("user.name", "John")
		})
	})

	t.Run("JSONPathNotEqual invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathNotEqual("user", "value")
		})
	})

	t.Run("JSONPathNotEqual missing key", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"user": {}}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathNotEqual("user.name", "John")
		})
	})

	t.Run("JSONPathExists failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"user": {}}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathExists("user.name")
		})
	})

	t.Run("JSONPathExists invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathExists("user")
		})
	})

	t.Run("JSONPathNotExists failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathNotExists("user.name")
		})
	})

	t.Run("JSONPathNotExists invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathNotExists("user")
		})
	})

	t.Run("Cookie wrong value", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "wrong"})
			w.WriteHeader(http.StatusOK)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).Cookie("session", "expected")
		})
	})

	t.Run("Cookie missing", func(t *testing.T) {
		w := httptest.NewRecorder()

		AssertPanic(t, func() {
			Assert(w).Cookie("session", "value")
		})
	})

	t.Run("CookieExists failure", func(t *testing.T) {
		w := httptest.NewRecorder()

		AssertPanic(t, func() {
			Assert(w).CookieExists("session")
		})
	})

	t.Run("CookieNotExists failure", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "abc"})
			w.WriteHeader(http.StatusOK)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).CookieNotExists("session")
		})
	})

	t.Run("Redirect not a redirect", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusOK)

		AssertPanic(t, func() {
			Assert(w).Redirect("/other")
		})
	})

	t.Run("Redirect wrong location", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/actual", http.StatusFound)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).Redirect("/expected")
		})
	})

	t.Run("IsSuccess failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusNotFound)

		AssertPanic(t, func() {
			Assert(w).IsSuccess()
		})
	})

	t.Run("IsClientError failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusOK)

		AssertPanic(t, func() {
			Assert(w).IsClientError()
		})
	})

	t.Run("IsServerError failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.WriteHeader(http.StatusOK)

		AssertPanic(t, func() {
			Assert(w).IsServerError()
		})
	})
}

// Test jsonValuesEqual edge cases
func TestJSONValuesEqual(t *testing.T) {
	t.Run("different length maps", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"x": 1}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		// This should fail because expected has 2 fields but actual has 1
		AssertPanic(t, func() {
			Assert(rec).JSONEq(`{"x": 1, "y": 2}`)
		})
	})

	t.Run("different values in maps", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"x": 1}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).JSONEq(`{"x": 2}`)
		})
	})

	t.Run("different length arrays", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`[1, 2]`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).JSONEq(`{"items": [1, 2, 3]}`)
		})
	})

	t.Run("nested map with missing key", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`{"user": {"name": "John"}}`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).JSONEq(`{"user": {"name": "John", "age": 30}}`)
		})
	})

	t.Run("array element mismatch", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
			_, err := w.Write([]byte(`[1, 2, 4]`))
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).JSONEq(`[1, 2, 3]`)
		})
	})
}

// Test JSONPathEqual edge cases
func TestJSONPathEqual_EdgeCases(t *testing.T) {
	t.Run("traverse into non-map", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"value": "string"}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathEqual("value.property", "x")
		})
	})

	t.Run("invalid array index", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"items": [1, 2, 3]}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathEqual("items.invalid", "x")
		})
	})

	t.Run("out of bounds array index", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"items": [1, 2, 3]}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathEqual("items.99", "x")
		})
	})

	t.Run("deep path", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"a": {"b": {"c": {"d": "deep"}}}}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).JSONPathEqual("a.b.c.d", "wrong")
		})
	})
}

// Test Problem ProblemDetail failure paths
func TestProblemDetail_FailurePaths(t *testing.T) {
	t.Run("IsProblemDetail failure", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, httpx.MIMEApplicationJSON)
		_, err := w.Write([]byte(`{}`))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).IsProblemDetail()
		})
	})

	t.Run("ProblemDetailStatus invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, "application/problem+json")
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).ProblemDetailStatus(http.StatusBadRequest)
		})
	})

	t.Run("ProblemDetailStatus wrong status", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			detail := problem.NewDetail(http.StatusBadRequest, "Invalid")
			err := detail.Render(w)
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).ProblemDetailStatus(http.StatusInternalServerError)
		})
	})

	t.Run("ProblemDetailTitle invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, "application/problem+json")
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).ProblemDetailTitle("Bad Request")
		})
	})

	t.Run("ProblemDetailTitle wrong title", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			detail := problem.NewDetail(http.StatusBadRequest, "Invalid")
			err := detail.Render(w)
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).ProblemDetailTitle("Wrong Title")
		})
	})

	t.Run("ProblemDetailDetail invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, "application/problem+json")
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).ProblemDetailDetail("detail")
		})
	})

	t.Run("ProblemDetailDetail wrong detail", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			detail := problem.NewDetail(http.StatusBadRequest, "Actual detail")
			err := detail.Render(w)
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).ProblemDetailDetail("Expected detail")
		})
	})

	t.Run("ProblemDetailType invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, "application/problem+json")
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).ProblemDetailType("type")
		})
	})

	t.Run("ProblemDetailType wrong type", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			detail := problem.NewDetail(http.StatusBadRequest, "Invalid")
			detail.Type = "https://api.example.com/actual"
			err := detail.Render(w)
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).ProblemDetailType("https://api.example.com/expected")
		})
	})

	t.Run("ProblemDetailExtension invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, "application/problem+json")
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		AssertPanic(t, func() {
			Assert(w).ProblemDetailExtension("key", "value")
		})
	})

	t.Run("ProblemDetailExtension missing key", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			detail := problem.NewDetail(http.StatusBadRequest, "Invalid")
			err := detail.Render(w)
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).ProblemDetailExtension("missing", "value")
		})
	})

	t.Run("ProblemDetailExtension wrong value", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			detail := problem.NewDetail(http.StatusBadRequest, "Invalid")
			detail.Set("key", "actual")
			err := detail.Render(w)
			AssertNoError(t, err)
		})
		req := NewRequest(http.MethodGet, "/").Build()
		rec := Serve(handler, req)

		AssertPanic(t, func() {
			Assert(rec).ProblemDetailExtension("key", "expected")
		})
	})

	t.Run("ProblemDetail invalid JSON", func(t *testing.T) {
		w := httptest.NewRecorder()
		w.Header().Set(httpx.HeaderContentType, "application/problem+json")
		_, err := w.Write([]byte("not json"))
		AssertNoError(t, err)

		var detail problem.Detail

		AssertPanic(t, func() {
			Assert(w).ProblemDetail(detail)
		})
	})
}

func TestAssert_IsProblemDetail(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusBadRequest, "Invalid request")
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).IsProblemDetail()
	AssertNotNil(t, result)
}

func TestAssert_IsProblemDetail_ContentTypeParameters(t *testing.T) {
	w := httptest.NewRecorder()
	w.Header().Set(httpx.HeaderContentType, "Application/Problem+JSON; charset=utf-8")

	result := Assert(w).IsProblemDetail()
	AssertNotNil(t, result)
}

func TestAssert_ProblemDetailStatus(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusBadRequest, "Invalid request")
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).ProblemDetailStatus(http.StatusBadRequest)
	AssertNotNil(t, result)
}

func TestAssert_ProblemDetailTitle(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusBadRequest, "Invalid request")
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).ProblemDetailTitle("Bad Request")
	AssertNotNil(t, result)
}

func TestAssert_ProblemDetailDetail(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusBadRequest, "Invalid request")
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).ProblemDetailDetail("Invalid request")
	AssertNotNil(t, result)
}

func TestAssert_ProblemDetailType(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusBadRequest, "Invalid request")
		detail.Type = "https://api.example.com/errors/invalid-request"
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).ProblemDetailType("https://api.example.com/errors/invalid-request")
	AssertNotNil(t, result)
}

func TestAssert_ProblemDetailExtension(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusUnprocessableEntity, "Validation failed")
		detail.Set("errors", []string{"field1 is required", "field2 is invalid"})
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).ProblemDetailExtension("errors", []string{"field1 is required", "field2 is invalid"})
	AssertNotNil(t, result)
}

func TestAssert_ProblemDetail(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusBadRequest, "Invalid request")
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	var detail problem.Detail
	result := Assert(w).ProblemDetail(&detail)
	AssertNotNil(t, result)
	AssertEqual(t, http.StatusBadRequest, detail.Status)
	AssertEqual(t, "Invalid request", detail.Detail)
}

func TestAssert_ProblemDetailChaining(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detail := problem.NewDetail(http.StatusBadRequest, "Invalid request")
		detail.Type = "https://api.example.com/errors/invalid-request"
		err := detail.Render(w)
		AssertNoError(t, err)
	})
	req := NewRequest(http.MethodGet, "/").Build()
	w := Serve(handler, req)

	result := Assert(w).
		IsProblemDetail().
		ProblemDetailStatus(http.StatusBadRequest).
		ProblemDetailTitle("Bad Request").
		ProblemDetailDetail("Invalid request").
		ProblemDetailType("https://api.example.com/errors/invalid-request")

	AssertNotNil(t, result)
}

func TestAssertNoError(t *testing.T) {
	AssertNoError(t, nil)
}

func TestAssertError(t *testing.T) {
	AssertError(t, errors.New("some error"))
}

func TestAssertErrorIs(t *testing.T) {
	err := fmt.Errorf("wrapped: %w", os.ErrNotExist)
	AssertErrorIs(t, err, os.ErrNotExist)
}

func TestAssertErrorContains(t *testing.T) {
	AssertErrorContains(t, errors.New("connection refused"), "refused")
}

func TestAnError(t *testing.T) {
	t.Run("AnError is not nil", func(t *testing.T) {
		AssertNotNil(t, AnError)
	})

	t.Run("AnError message", func(t *testing.T) {
		AssertEqual(t, "an error", AnError.Error())
	})

	t.Run("AnError can be used with AssertError", func(t *testing.T) {
		AssertError(t, AnError)
	})

	t.Run("AnError can be used with AssertErrorIs", func(t *testing.T) {
		wrapped := fmt.Errorf("wrapped: %w", AnError)
		AssertErrorIs(t, wrapped, AnError)
	})
}

func TestAssertNil(t *testing.T) {
	t.Run("passes with nil", func(t *testing.T) {
		AssertNil(t, nil)
	})

	t.Run("passes with nil pointer", func(t *testing.T) {
		var ptr *int
		AssertNil(t, ptr)
	})

	t.Run("passes with nil slice", func(t *testing.T) {
		var slice []int
		AssertNil(t, slice)
	})

	t.Run("passes with nil map", func(t *testing.T) {
		var m map[string]int
		AssertNil(t, m)
	})
}

func TestAssertNotNil(t *testing.T) {
	t.Run("passes with non-nil value", func(t *testing.T) {
		AssertNotNil(t, "not nil")
	})

	t.Run("passes with non-nil pointer", func(t *testing.T) {
		val := 42
		AssertNotNil(t, &val)
	})

	t.Run("passes with non-nil slice", func(t *testing.T) {
		AssertNotNil(t, []int{1, 2, 3})
	})

	t.Run("passes with empty but non-nil slice", func(t *testing.T) {
		AssertNotNil(t, []int{})
	})
}

func TestAssertEqual(t *testing.T) {
	AssertEqual(t, 42, 42)
	AssertEqual(t, "hello", "hello")
	AssertEqual(t, true, true)
}

func TestAssertEqual_NumericTypes(t *testing.T) {
	// Mixed int types
	t.Run("int vs int64", func(t *testing.T) {
		var int64Val int64 = 42
		AssertEqual(t, 42, int64Val)
		AssertEqual(t, int64Val, 42)
	})

	t.Run("int vs int32", func(t *testing.T) {
		var int32Val int32 = 100
		AssertEqual(t, 100, int32Val)
		AssertEqual(t, int32Val, 100)
	})

	t.Run("int64 vs uint64", func(t *testing.T) {
		var int64Val int64 = 1024
		var uint64Val uint64 = 1024
		AssertEqual(t, int64Val, uint64Val)
	})

	t.Run("int vs float64", func(t *testing.T) {
		floatVal := 42.0
		AssertEqual(t, 42, floatVal)
		AssertEqual(t, floatVal, 42)
	})

	t.Run("float32 vs float64", func(t *testing.T) {
		var float32Val float32 = 3.5
		float64Val := 3.5
		AssertEqual(t, float32Val, float64Val)
	})

	t.Run("uint vs int", func(t *testing.T) {
		var uintVal uint = 999
		AssertEqual(t, 999, uintVal)
		AssertEqual(t, uintVal, 999)
	})

	t.Run("byte vs uint8", func(t *testing.T) {
		var byteVal byte = 255
		var uint8Val uint8 = 255
		AssertEqual(t, byteVal, uint8Val)
	})
}

func TestAssertNotEqual(t *testing.T) {
	AssertNotEqual(t, 42, 43)
	AssertNotEqual(t, "hello", "world")
}

func TestAssertNotEqual_NumericTypes(t *testing.T) {
	// Mixed int types that are not equal
	t.Run("int vs int64 different values", func(t *testing.T) {
		var int64Val int64 = 43
		AssertNotEqual(t, 42, int64Val)
		AssertNotEqual(t, int64Val, 42)
	})

	t.Run("int vs float64 different values", func(t *testing.T) {
		floatVal := 42.5
		AssertNotEqual(t, 42, floatVal)
		AssertNotEqual(t, floatVal, 42)
	})

	t.Run("int64 vs uint64 different values", func(t *testing.T) {
		var int64Val int64 = 100
		var uint64Val uint64 = 200
		AssertNotEqual(t, int64Val, uint64Val)
	})
}

func TestAssertDeepEqual(t *testing.T) {
	t.Run("equal slices", func(t *testing.T) {
		AssertDeepEqual(t, []int{1, 2, 3}, []int{1, 2, 3})
	})

	t.Run("equal structs", func(t *testing.T) {
		type User struct {
			Name string
			Age  int
		}
		AssertDeepEqual(t, User{Name: "John", Age: 30}, User{Name: "John", Age: 30})
	})

	t.Run("equal maps", func(t *testing.T) {
		AssertDeepEqual(t, map[string]int{"a": 1}, map[string]int{"a": 1})
	})
}

func TestAssertTrue(t *testing.T) {
	AssertTrue(t, true)
	AssertTrue(t, len([]int{1, 2, 3}) > 0)
}

func TestAssertFalse(t *testing.T) {
	AssertFalse(t, false)
	AssertFalse(t, len([]int{}) > 0)
}

func TestAssertEmpty(t *testing.T) {
	t.Run("empty string", func(t *testing.T) {
		AssertEmpty(t, "")
	})

	t.Run("empty slice", func(t *testing.T) {
		AssertEmpty(t, []int{})
	})

	t.Run("nil slice", func(t *testing.T) {
		AssertEmpty(t, []int(nil))
	})

	t.Run("empty map", func(t *testing.T) {
		AssertEmpty(t, map[string]int{})
	})
}

func TestAssertNotEmpty(t *testing.T) {
	t.Run("non-empty string", func(t *testing.T) {
		AssertNotEmpty(t, "hello")
	})

	t.Run("non-empty slice", func(t *testing.T) {
		AssertNotNil(t, []int{1, 2, 3})
	})
}

func TestAssertLen(t *testing.T) {
	t.Run("slice length", func(t *testing.T) {
		AssertLen(t, []int{1, 2, 3}, 3)
	})

	t.Run("string length", func(t *testing.T) {
		AssertLen(t, "hello", 5)
	})

	t.Run("map length", func(t *testing.T) {
		AssertLen(t, map[string]int{"a": 1, "b": 2}, 2)
	})

	t.Run("empty slice", func(t *testing.T) {
		AssertLen(t, []int{}, 0)
	})
}

func TestAssertContains(t *testing.T) {
	t.Run("int slice", func(t *testing.T) {
		AssertContains(t, []int{1, 2, 3}, 2)
	})

	t.Run("string slice", func(t *testing.T) {
		AssertContains(t, []string{"a", "b", "c"}, "b")
	})

	t.Run("string contains substring", func(t *testing.T) {
		AssertContains(t, "hello world", "world")
	})

	t.Run("string contains substring at start", func(t *testing.T) {
		AssertContains(t, "hello world", "hello")
	})
}

func TestAssertNotContains(t *testing.T) {
	t.Run("int slice", func(t *testing.T) {
		AssertNotContains(t, []int{1, 2, 3}, 4)
	})

	t.Run("string slice", func(t *testing.T) {
		AssertNotContains(t, []string{"a", "b", "c"}, "d")
	})

	t.Run("string does not contain substring", func(t *testing.T) {
		AssertNotContains(t, "hello world", "goodbye")
	})
}

func TestAssertIsType(t *testing.T) {
	t.Run("matching int type", func(t *testing.T) {
		x := 42
		AssertIsType(t, 0, x)
	})

	t.Run("matching string type", func(t *testing.T) {
		AssertIsType(t, "", "hello")
	})

	t.Run("matching pointer type", func(t *testing.T) {
		val := 42
		AssertIsType(t, (*int)(nil), &val)
	})
}

func TestAssertImplements(t *testing.T) {
	t.Run("bytes.Buffer implements io.Reader", func(t *testing.T) {
		var buf bytes.Buffer
		AssertImplements(t, (*io.Reader)(nil), &buf)
	})

	t.Run("bytes.Buffer implements io.Writer", func(t *testing.T) {
		var buf bytes.Buffer
		AssertImplements(t, (*io.Writer)(nil), &buf)
	})
}

func TestGeneralAssert_FailurePaths(t *testing.T) {
	t.Run("AssertNoError fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNoError(nil, errors.New("some error"))
		})
	})

	t.Run("AssertError fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertError(nil, nil)
		})
	})

	t.Run("AssertErrorIs fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertErrorIs(nil, errors.New("wrong error"), os.ErrNotExist)
		})
	})

	t.Run("AssertErrorContains with nil", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertErrorContains(nil, nil, "anything")
		})
	})

	t.Run("AssertErrorContains wrong substring", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertErrorContains(nil, errors.New("hello"), "world")
		})
	})

	t.Run("AssertNil fails with non-nil", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNil(nil, "not nil")
		})
	})

	t.Run("AssertNil fails with non-nil pointer", func(t *testing.T) {
		val := 42
		AssertPanic(t, func() {
			AssertNil(nil, &val)
		})
	})

	t.Run("AssertNotNil fails with nil", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNotNil(nil, nil)
		})
	})

	t.Run("AssertNotNil fails with nil pointer", func(t *testing.T) {
		var ptr *int
		AssertPanic(t, func() {
			AssertNotNil(nil, ptr)
		})
	})

	t.Run("AssertEqual fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertEqual(nil, 42, 43)
		})
	})

	t.Run("AssertNotEqual fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNotEqual(nil, 42, 42)
		})
	})

	t.Run("AssertDeepEqual fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertDeepEqual(nil, []int{1, 2}, []int{1, 3})
		})
	})

	t.Run("AssertTrue fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertTrue(nil, false)
		})
	})

	t.Run("AssertFalse fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertFalse(nil, true)
		})
	})

	t.Run("AssertEmpty fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertEmpty(nil, "not empty")
		})
	})

	t.Run("AssertNotEmpty fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNotEmpty(nil, "")
		})
	})

	t.Run("AssertLen fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertLen(nil, []int{1, 2, 3}, 2)
		})
	})

	t.Run("AssertLen with non-collection", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertLen(nil, 42, 1)
		})
	})

	t.Run("AssertContains fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertContains(nil, []int{1, 2, 3}, 4)
		})
	})

	t.Run("AssertContains with non-slice", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertContains(nil, 42, 1)
		})
	})

	t.Run("AssertNotContains fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNotContains(nil, []int{1, 2, 3}, 2)
		})
	})

	t.Run("AssertNotContains with non-slice", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNotContains(nil, 42, 1)
		})
	})

	t.Run("AssertIsType fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertIsType(nil, 0, "string")
		})
	})

	t.Run("AssertImplements fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertImplements(nil, (*io.Reader)(nil), 42)
		})
	})

	t.Run("AssertImplements with invalid interfaceType", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertImplements(nil, 42, "test")
		})
	})

	t.Run("AssertGreater fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertGreater(nil, 5, 10)
		})
	})

	t.Run("AssertGreater with equal values", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertGreater(nil, 5, 5)
		})
	})

	t.Run("AssertGreater with non-numeric", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertGreater(nil, "hello", "world")
		})
	})

	t.Run("AssertLess fails", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertLess(nil, 10, 5)
		})
	})

	t.Run("AssertLess with equal values", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertLess(nil, 5, 5)
		})
	})

	t.Run("AssertLess with non-numeric", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertLess(nil, "hello", "world")
		})
	})

	t.Run("AssertPanic does not panic", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertPanic(nil, func() {
				// This function does not panic
			})
		})
	})

	t.Run("AssertNoPanic panics", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertNoPanic(nil, func() {
				panic("intentional panic")
			})
		})
	})

	t.Run("AssertWithin below range", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertWithin(nil, 10.0, 8.0, 1.0)
		})
	})

	t.Run("AssertWithin above range", func(t *testing.T) {
		AssertPanic(t, func() {
			AssertWithin(nil, 10.0, 12.0, 1.0)
		})
	})
}

// Test AssertGreater and AssertLess
func TestAssertGreater(t *testing.T) {
	t.Run("int greater", func(t *testing.T) {
		AssertGreater(t, 10, 5)
	})

	t.Run("int64 greater", func(t *testing.T) {
		AssertGreater(t, int64(10), int64(5))
	})

	t.Run("uint greater", func(t *testing.T) {
		AssertGreater(t, uint(10), uint(5))
	})

	t.Run("float64 greater", func(t *testing.T) {
		AssertGreater(t, 10.5, 5.2)
	})

	t.Run("float32 greater", func(t *testing.T) {
		AssertGreater(t, float32(10.5), float32(5.2))
	})

	t.Run("mixed int types", func(t *testing.T) {
		AssertGreater(t, 10, int64(5))
	})

	t.Run("int and float", func(t *testing.T) {
		AssertGreater(t, 10.5, 5)
	})
}

func TestAssertLess(t *testing.T) {
	t.Run("int less", func(t *testing.T) {
		AssertLess(t, 5, 10)
	})

	t.Run("int64 less", func(t *testing.T) {
		AssertLess(t, int64(5), int64(10))
	})

	t.Run("uint less", func(t *testing.T) {
		AssertLess(t, uint(5), uint(10))
	})

	t.Run("float64 less", func(t *testing.T) {
		AssertLess(t, 5.2, 10.5)
	})

	t.Run("float32 less", func(t *testing.T) {
		AssertLess(t, float32(5.2), float32(10.5))
	})

	t.Run("mixed int types", func(t *testing.T) {
		AssertLess(t, 5, int64(10))
	})

	t.Run("int and float", func(t *testing.T) {
		AssertLess(t, 5, 10.5)
	})
}

func TestAssertWithin(t *testing.T) {
	t.Run("value within range", func(t *testing.T) {
		AssertWithin(t, 10.0, 10.05, 0.1)
	})

	t.Run("value exactly at lower bound", func(t *testing.T) {
		AssertWithin(t, 10.0, 9.9, 0.1)
	})

	t.Run("value exactly at upper bound", func(t *testing.T) {
		AssertWithin(t, 10.0, 10.1, 0.1)
	})

	t.Run("value in middle of range", func(t *testing.T) {
		AssertWithin(t, 0.5, 0.5, 0.01)
	})

	t.Run("int values", func(t *testing.T) {
		AssertWithin(t, 100, 101, 5)
	})

	t.Run("mixed int and float", func(t *testing.T) {
		AssertWithin(t, 10, 10.5, 1.0)
	})

	t.Run("very small delta", func(t *testing.T) {
		AssertWithin(t, 0.333333, 0.333334, 0.00001)
	})
}

func TestAssertPanic(t *testing.T) {
	t.Run("function panics", func(t *testing.T) {
		AssertPanic(t, func() {
			panic("intentional panic")
		})
	})

	t.Run("function panics with different types", func(t *testing.T) {
		AssertPanic(t, func() {
			panic(errors.New("error panic"))
		})
	})
}

func TestAssertNoPanic(t *testing.T) {
	t.Run("function does not panic", func(t *testing.T) {
		AssertNoPanic(t, func() {
			// Normal execution
			_ = 1 + 1
		})
	})

	t.Run("function returns normally", func(t *testing.T) {
		result := 0
		AssertNoPanic(t, func() {
			result = 42
		})
		AssertEqual(t, 42, result)
	})
}

func TestAssertPanicContains(t *testing.T) {
	t.Run("panic message contains substring", func(t *testing.T) {
		AssertPanicContains(t, func() {
			panic("this is an intentional panic message")
		}, "intentional panic")
	})

	t.Run("panic with error containing substring", func(t *testing.T) {
		AssertPanicContains(t, func() {
			panic(errors.New("connection refused: database is down"))
		}, "database is down")
	})

	t.Run("panic with formatted message", func(t *testing.T) {
		AssertPanicContains(t, func() {
			panic(fmt.Sprintf("error code: %d, message: %s", 500, "internal server error"))
		}, "error code: 500")
	})

	t.Run("non-string panic value", func(t *testing.T) {
		AssertPanicContains(t, func() {
			panic(42)
		}, "42")
	})

	t.Run("panic with struct that has String() method", func(t *testing.T) {
		type stringer struct {
			msg string
		}
		AssertPanicContains(t, func() {
			panic(stringer{msg: "custom message"})
		}, "custom message")
	})
}

func TestAssertEqual_NonInt64Types(t *testing.T) {
	t.Run("non-numeric type comparison", func(t *testing.T) {
		// Compare strings (should use DeepEqual)
		AssertEqual(t, "hello", "hello")
		AssertNotEqual(t, "hello", "world")
	})

	t.Run("mixed numeric comparisons", func(t *testing.T) {
		AssertGreater(t, int16(100), int8(50))
		AssertLess(t, uint32(100), uint64(200))
	})
}

func TestAssertContains_TypeCoverage(t *testing.T) {
	t.Run("slice contains int", func(t *testing.T) {
		AssertContains(t, []int{1, 2, 3}, 2)
	})

	t.Run("slice contains string", func(t *testing.T) {
		AssertContains(t, []string{"a", "b", "c"}, "b")
	})

	t.Run("slice does not contain", func(t *testing.T) {
		AssertNotContains(t, []int{1, 2, 3}, 4)
	})

	t.Run("string does not contain substring", func(t *testing.T) {
		AssertNotContains(t, "hello world", "foo")
	})
}

func TestAssertImplements_Coverage(t *testing.T) {
	t.Run("strings.Reader implements io.Reader", func(t *testing.T) {
		AssertImplements(t, (*io.Reader)(nil), &strings.Reader{})
	})

	t.Run("bytes.Buffer implements io.Writer", func(t *testing.T) {
		AssertImplements(t, (*io.Writer)(nil), &bytes.Buffer{})
	})
}

func TestAssertIsType_Pointers(t *testing.T) {
	t.Run("pointer type", func(t *testing.T) {
		var ptr *int
		AssertIsType(t, ptr, new(int))
	})

	t.Run("value type matches pointer actual", func(t *testing.T) {
		AssertIsType(t, 0, new(int))
	})

	t.Run("pointer type matches double pointer actual", func(t *testing.T) {
		var ptr *int
		AssertIsType(t, ptr, &ptr)
	})

	t.Run("double pointer type matches pointer actual", func(t *testing.T) {
		var ptr *int
		AssertIsType(t, &ptr, new(int))
	})

	t.Run("two pointer levels do not match", func(t *testing.T) {
		var ptr **int
		AssertPanic(t, func() {
			AssertIsType(nil, &ptr, new(int))
		})
	})

	t.Run("slice type", func(t *testing.T) {
		AssertIsType(t, []int{}, []int{1, 2, 3})
	})

	t.Run("map type", func(t *testing.T) {
		AssertIsType(t, map[string]int{}, map[string]int{"a": 1})
	})
}

func TestAssertLen_Types(t *testing.T) {
	t.Run("array length", func(t *testing.T) {
		var arr [5]int
		AssertLen(t, arr, 5)
	})

	t.Run("channel length", func(t *testing.T) {
		ch := make(chan int, 3)
		ch <- 1
		ch <- 2
		AssertLen(t, ch, 2)
	})

	t.Run("string length", func(t *testing.T) {
		AssertLen(t, "hello", 5)
	})
}

func TestAssertEmpty_Channels(t *testing.T) {
	t.Run("empty channel", func(t *testing.T) {
		ch := make(chan int)
		AssertEmpty(t, ch)
	})

	t.Run("non-empty channel", func(t *testing.T) {
		ch := make(chan int, 1)
		ch <- 1
		AssertNotEmpty(t, ch)
	})
}

func TestAssertEqual_NonNumericFallback(t *testing.T) {
	t.Run("struct comparison", func(t *testing.T) {
		type User struct {
			Name string
			Age  int
		}
		u1 := User{Name: "John", Age: 30}
		u2 := User{Name: "John", Age: 30}
		AssertEqual(t, u1, u2)
		AssertNotEqual(t, u1, User{Name: "Jane", Age: 25})
	})
}

// Test AssertFail and AssertFailf - these can't test the failure case
// since they call t.Fatal, but we can at least verify they exist and compile
func TestAssertFail(t *testing.T) {
	// We can't actually test the failure path (it would kill the test)
	// but we verify the function signature is correct by calling it conditionally
	shouldFail := false
	if shouldFail {
		AssertFail(t, "this should not be called")
	}
}

func TestAssertFailf(t *testing.T) {
	// We can't actually test the failure path (it would kill the test)
	// but we verify the function signature is correct by calling it conditionally
	shouldFail := false
	if shouldFail {
		AssertFailf(t, "formatted message: %s, %d", "test", 42)
	}
}

func TestAssertEqual_NumericTypeCoverage(t *testing.T) {
	t.Run("int8", func(t *testing.T) {
		var a int8 = 5
		var b int8 = 5
		AssertEqual(t, a, b)
	})

	t.Run("int16", func(t *testing.T) {
		var a int16 = 100
		var b int16 = 100
		AssertEqual(t, a, b)
	})

	t.Run("int32", func(t *testing.T) {
		var a int32 = 1000
		var b int32 = 1000
		AssertEqual(t, a, b)
	})

	t.Run("uint8", func(t *testing.T) {
		var a uint8 = 255
		var b uint8 = 255
		AssertEqual(t, a, b)
	})

	t.Run("uint16", func(t *testing.T) {
		var a uint16 = 65535
		var b uint16 = 65535
		AssertEqual(t, a, b)
	})

	t.Run("uint32", func(t *testing.T) {
		var a uint32 = 100000
		var b uint32 = 100000
		AssertEqual(t, a, b)
	})

	t.Run("uint64", func(t *testing.T) {
		var a uint64 = 1000000
		var b uint64 = 1000000
		AssertEqual(t, a, b)
	})

	t.Run("float32", func(t *testing.T) {
		var a float32 = 3.14
		var b float32 = 3.14
		AssertEqual(t, a, b)
	})
}

func TestAssertNotEqual_NumericTypeCoverage(t *testing.T) {
	t.Run("int8 vs int8 different", func(t *testing.T) {
		var a int8 = 5
		var b int8 = 6
		AssertNotEqual(t, a, b)
	})

	t.Run("int16 vs int16 different", func(t *testing.T) {
		var a int16 = 100
		var b int16 = 101
		AssertNotEqual(t, a, b)
	})

	t.Run("uint8 vs uint8 different", func(t *testing.T) {
		var a uint8 = 255
		var b uint8 = 254
		AssertNotEqual(t, a, b)
	})

	t.Run("mixed numeric types", func(t *testing.T) {
		AssertNotEqual(t, int8(5), int16(6))
		AssertNotEqual(t, uint8(5), uint16(6))
		AssertNotEqual(t, float32(5.0), float64(6.0))
	})
}

func TestAssertGreater_NumericTypeCoverage(t *testing.T) {
	t.Run("int8 greater", func(t *testing.T) {
		AssertGreater(t, int8(10), int8(5))
	})

	t.Run("int16 greater", func(t *testing.T) {
		AssertGreater(t, int16(100), int16(50))
	})

	t.Run("uint8 greater", func(t *testing.T) {
		AssertGreater(t, uint8(255), uint8(128))
	})

	t.Run("float32 greater", func(t *testing.T) {
		AssertGreater(t, float32(10.5), float32(5.2))
	})
}

func TestAssertLess_NumericTypeCoverage(t *testing.T) {
	t.Run("int8 less", func(t *testing.T) {
		AssertLess(t, int8(5), int8(10))
	})

	t.Run("int16 less", func(t *testing.T) {
		AssertLess(t, int16(50), int16(100))
	})

	t.Run("uint8 less", func(t *testing.T) {
		AssertLess(t, uint8(128), uint8(255))
	})

	t.Run("float32 less", func(t *testing.T) {
		AssertLess(t, float32(5.2), float32(10.5))
	})
}

func TestAssertEmpty_WithPointers(t *testing.T) {
	t.Run("nil pointer is empty", func(t *testing.T) {
		var ptr *int
		AssertEmpty(t, ptr)
	})

	t.Run("non-nil pointer to empty string", func(t *testing.T) {
		s := ""
		AssertEmpty(t, &s)
	})

	t.Run("non-nil pointer to non-empty string", func(t *testing.T) {
		s := "hello"
		AssertNotEmpty(t, &s)
	})
}

func TestAssertWithoutT_Panics(t *testing.T) {
	w := httptest.NewRecorder()
	w.WriteHeader(http.StatusNotFound)

	AssertPanicContains(t, func() {
		Assert(w).Status(http.StatusOK)
	}, "zhtest: assertion failed")

	AssertPanicContains(t, func() {
		AssertEqual(nil, 1, 2)
	}, "zhtest: assertion failed")
}

func TestJSONEq_TypeStrict(t *testing.T) {
	t.Run("string and number are not equal", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"id": 1}`))
		AssertNoError(t, err)

		AssertPanicContains(t, func() {
			Assert(w).JSONEq(`{"id": "1"}`)
		}, "expected JSON")
	})

	t.Run("bool and string are not equal", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"active": true}`))
		AssertNoError(t, err)

		AssertPanicContains(t, func() {
			Assert(w).JSONEq(`{"active": "true"}`)
		}, "expected JSON")
	})

	t.Run("numeric spelling differences compare by value", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"id": 1}`))
		AssertNoError(t, err)

		AssertNoPanic(t, func() {
			Assert(w).JSONEq(`{"id": 1.0}`)
		})
	})

	t.Run("large integers keep precision", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"id": 9007199254740993}`))
		AssertNoError(t, err)

		AssertNoPanic(t, func() {
			Assert(w).JSONEq(`{"id": 9007199254740993}`)
		})
		AssertPanicContains(t, func() {
			Assert(w).JSONEq(`{"id": 9007199254740992}`)
		}, "expected JSON")
	})

	t.Run("trailing data is rejected", func(t *testing.T) {
		w := httptest.NewRecorder()
		_, err := w.Write([]byte(`{"id": 1}`))
		AssertNoError(t, err)

		AssertPanicContains(t, func() {
			Assert(w).JSONEq(`{"id": 1} {}`)
		}, "unmarshal expected JSON")
	})
}

func TestJSONPath_TypeStrict(t *testing.T) {
	w := httptest.NewRecorder()
	_, err := w.Write([]byte(`{"id": 1}`))
	AssertNoError(t, err)

	AssertNoPanic(t, func() {
		Assert(w).JSONPathEqual("id", 1)
	})
	AssertPanicContains(t, func() {
		Assert(w).JSONPathEqual("id", "1")
	}, "expected JSON path")

	// A string and a number are different, so NotEqual passes.
	AssertNoPanic(t, func() {
		Assert(w).JSONPathNotEqual("id", "1")
	})
}

func TestAssertEqual_IntegerPrecision(t *testing.T) {
	const large = uint64(1) << 53
	AssertEqual(t, large, large)
	AssertPanicContains(t, func() {
		AssertEqual(nil, large, large+1)
	}, "expected")

	AssertEqual(t, uint64(math.MaxUint64), uint64(math.MaxUint64))
	AssertPanicContains(t, func() {
		AssertEqual(nil, int64(-1), uint64(math.MaxUint64))
	}, "expected")
}

func TestAssertGreater_Uint64Precision(t *testing.T) {
	AssertGreater(t, uint64(math.MaxUint64), int64(0))
	AssertGreater(t, uint64(math.MaxUint64), int64(-1))
	AssertGreater(t, uint64(math.MaxUint64), uint64(math.MaxUint64)-1)
	AssertLess(t, int64(-1), uint64(math.MaxUint64))
	AssertLess(t, uint64(0), uint64(math.MaxUint64))
}

func TestAssertGreater_Less_InvalidInputs(t *testing.T) {
	AssertPanicContains(t, func() {
		AssertGreater(nil, "1", 2)
	}, "requires numeric types")
	AssertPanicContains(t, func() {
		AssertLess(nil, 1, "2")
	}, "requires numeric types")
	AssertPanicContains(t, func() {
		AssertGreater(nil, math.NaN(), 1.0)
	}, "NaN")
	AssertPanicContains(t, func() {
		AssertLess(nil, 1.0, math.NaN())
	}, "NaN")
}

func TestAssertWithin_InvalidInputs(t *testing.T) {
	AssertWithin(t, uint64(10), uint64(11), uint64(1))

	AssertPanicContains(t, func() {
		AssertWithin(nil, "10", 10.0, 1.0)
	}, "requires numeric types")
	AssertPanicContains(t, func() {
		AssertWithin(nil, 10.0, "10", 1.0)
	}, "requires numeric types")
	AssertPanicContains(t, func() {
		AssertWithin(nil, 10.0, 10.0, "1")
	}, "requires numeric types")
	AssertPanicContains(t, func() {
		AssertWithin(nil, 10.0, 10.0, -1.0)
	}, "delta must be non-negative")
	AssertPanicContains(t, func() {
		AssertWithin(nil, math.NaN(), 10.0, 1.0)
	}, "NaN")
}
