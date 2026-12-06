package loadshed_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/alexferl/zerohttp/middleware/loadshed"
)

func ExampleNew() {
	mw := loadshed.New(loadshed.Config{
		MinLimit:     1,
		MaxLimit:     1,
		InitialLimit: 1,
		Window:       time.Hour,
		LongWindow:   time.Hour,
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	fmt.Println(rec.Code)

	// Output:
	// 200
}
