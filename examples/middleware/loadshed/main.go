package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/loadshed"
)

func main() {
	app := zh.New()

	// Allow between 1 and 10 concurrent requests per tenant. The limit starts
	// at 2 and grows while the estimated queue stays small. Slow responses and
	// 5xx failures reduce it only when the limiter is saturated. High-priority
	// requests may use the reserved slot while low-priority traffic is shed.
	app.Use(loadshed.New(loadshed.Config{
		InitialLimit:     2,
		MinLimit:         1,
		MaxLimit:         10,
		TargetLatency:    50 * time.Millisecond,
		Window:           time.Second,
		LongWindow:       10 * time.Second,
		MaxProbes:        1,
		ProbeProbability: 0.1,
		FailureThreshold: 0.5,
		Warmup:           5 * time.Second,
		WarmupFactor:     2,
		Jitter:           0.1,
		ReservedSlots:    1,
		MaxKeys:          new(100),
		KeyExtractor: func(r *http.Request) string {
			return r.Header.Get("X-Tenant")
		},
		PriorityFunc: func(r *http.Request) bool {
			return r.Header.Get("X-Priority") == "high"
		},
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

	app.GET("/fail", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return errors.New("upstream failure")
	}))

	log.Fatal(app.Start(context.Background()))
}
