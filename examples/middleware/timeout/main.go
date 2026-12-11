package main

import (
	"context"
	"log"
	"math/rand"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/timeout"
)

func main() {
	app := zh.New()

	app.Use(timeout.New(timeout.Config{
		Duration: 2 * time.Second,
		Message:  "Request timeout",
	}))

	app.GET("/fast", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "Fast response",
		})
	}))

	app.GET("/slow", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		processTime := time.Duration(rand.Intn(4)+1) * time.Second

		select {
		case <-ctx.Done():
			return nil
		case <-time.After(processTime):
			return zh.R.JSON(w, http.StatusOK, map[string]string{
				"message": "Slow response completed",
			})
		}
	}))

	log.Fatal(app.Start(context.Background()))
}
