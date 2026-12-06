package main

import (
	"log"
	"net/http"
	"time"

	zh "github.com/alexferl/zerohttp"
	"github.com/alexferl/zerohttp/middleware/loadshed"
)

func main() {
	app := zh.New()

	// Allow between 1 and 10 concurrent requests. The limit starts at 2 and
	// grows while the estimated queue stays small. Slow responses reduce it
	// only when the limiter is saturated.
	app.Use(loadshed.New(loadshed.Config{
		InitialLimit:  2,
		MinLimit:      1,
		MaxLimit:      10,
		TargetLatency: 50 * time.Millisecond,
		Window:        time.Second,
		LongWindow:    10 * time.Second,
		MaxProbes:     1,
	}))

	app.GET("/fast", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "fast response",
		})
	}))

	app.GET("/slow", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		time.Sleep(100 * time.Millisecond)
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "slow response",
		})
	}))

	log.Fatal(app.Start())
}
