package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/earlyhints"
)

func main() {
	app := zh.New()

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"endpoints": []string{"/page", "/raw"},
		})
	}))

	// Typed links: send a 103 with preload hints before building the page.
	app.GET("/page", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		earlyhints.SendLinks(w,
			earlyhints.Link{URI: "/static/app.css", Rel: "preload", Params: []string{`as="style"`}},
			earlyhints.Link{URI: "/static/app.js", Rel: "preload", Params: []string{`as="script"`}},
		)

		// Simulate a slow response. The client can start fetching the
		// preloaded assets as soon as it receives the 103.
		time.Sleep(50 * time.Millisecond)

		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "Early Hints were sent before this response",
		})
	}))

	// Raw Link header values work too.
	app.GET("/raw", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		earlyhints.Send(w,
			`</static/font.woff2>; rel="preload"; as="font"; crossorigin`,
		)

		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "sent a raw Link header in the 103 response",
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
