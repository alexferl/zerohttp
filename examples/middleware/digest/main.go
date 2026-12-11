package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/digest"
)

func main() {
	app := zh.New()

	// Compute Content-Digest and Repr-Digest with SHA-256.
	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "check the Content-Digest and Repr-Digest headers",
		})
	}), digest.New())

	// Use SHA-512 for this route.
	app.GET("/sha512", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "this response uses SHA-512",
		})
	}),
		digest.New(digest.Config{
			Algorithms: []digest.Algorithm{digest.SHA512},
		}),
	)

	// Only send Content-Digest.
	app.GET("/content-only", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.JSON(w, http.StatusOK, map[string]string{
			"message": "this response only has Content-Digest",
		})
	}),
		digest.New(digest.Config{
			Fields: []digest.Field{digest.ContentDigest},
		}),
	)

	log.Fatal(app.Start(context.Background()))
}
