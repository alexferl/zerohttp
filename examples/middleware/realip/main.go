package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/realip"
)

func main() {
	app := zh.New()

	// Apply RealIP middleware to extract client IP from proxy headers.
	// Forwarding headers are only trusted when the request comes from one of
	// these proxies. Adjust the ranges to match your deployment.
	app.Use(realip.New(realip.Config{
		TrustedProxies: []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
	}))

	// This endpoint shows the extracted real client IP
	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message":     "Hello!",
			"remote_addr": r.RemoteAddr,
			"real_ip":     r.RemoteAddr,
		})
	}))

	// This endpoint uses a custom IP extractor (X-Real-IP only)
	app.GET("/nginx", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message":     "Nginx style IP extraction",
			"remote_addr": r.RemoteAddr,
		})
	}),
		realip.New(realip.Config{
			IPExtractor: realip.XRealIPExtractor,
		}),
	)

	// This endpoint uses RemoteAddr only (no proxy headers)
	app.GET("/direct", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message":     "Direct connection (no proxy headers)",
			"remote_addr": r.RemoteAddr,
		})
	}),
		realip.New(realip.Config{
			IPExtractor: realip.RemoteAddrIPExtractor,
		}),
	)

	log.Fatal(app.Start(context.Background()))
}
