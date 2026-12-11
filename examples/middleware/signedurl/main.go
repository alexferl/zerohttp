package main

import (
	"context"
	"log"
	"net/http"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/signedurl"
)

func main() {
	// Use a 32-byte secret from your environment or secret manager.
	secret := []byte("0123456789abcdef0123456789abcdef")
	signer := signedurl.NewSigner(signedurl.Config{Secret: secret})

	app := zh.New()

	// Generate a short-lived link. This route is not protected.
	app.GET("/link", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		target := "http://" + r.Host + "/files/report.pdf?download=1"
		link, err := signer.Sign(target, http.MethodGet, time.Now().Add(time.Minute))
		if err != nil {
			return err
		}
		return zh.R.JSON(w, http.StatusOK, zh.M{"url": link})
	}))

	// Protect the file routes with the same signer.
	app.Group(func(g zh.Router) {
		g.Use(signer.Middleware())

		g.GET("/files/{name}", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
			return zh.R.Text(w, http.StatusOK, "contents of "+zh.Param(r, "name"))
		}))
	})

	log.Fatal(app.Start(context.Background()))
}
