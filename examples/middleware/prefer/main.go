package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/prefer"
)

func main() {
	app := zh.New()

	// Parse the Prefer header into the request context.
	app.Use(prefer.New())

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"endpoints": []string{"/items", "/jobs"},
		})
	}))

	// return=minimal skips the response body.
	app.GET("/items", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		p, _ := prefer.FromContext(r.Context())

		if p.Return == prefer.ReturnMinimal {
			prefer.Apply(w, p, prefer.Return)
			w.WriteHeader(http.StatusNoContent)
			return nil
		}

		prefer.Apply(w, p, prefer.Wait, prefer.Return)

		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"items": []map[string]string{
				{"id": "1", "name": "Alice"},
				{"id": "2", "name": "Bob"},
			},
			"wait_seconds": int(p.Wait / time.Second),
			"handling":     p.Handling,
		})
	}))

	// respond-async asks the server to process the job in the background.
	app.POST("/jobs", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		p, _ := prefer.FromContext(r.Context())

		if p.RespondAsync {
			prefer.Apply(w, p, prefer.RespondAsync)
			return zh.R.JSON(w, http.StatusAccepted, map[string]string{
				"status": "queued",
			})
		}

		return zh.R.JSON(w, http.StatusCreated, map[string]string{
			"status": "completed",
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
