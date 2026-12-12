package main

import (
	"context"
	"log"
	"os"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/pprof"
)

func main() {
	app := zh.New()

	// Load credentials from the environment so the example never logs a
	// password. In production, load them from a secret manager.
	username := os.Getenv("PPROF_USERNAME")
	password := os.Getenv("PPROF_PASSWORD")
	if username == "" || password == "" {
		log.Fatal("set PPROF_USERNAME and PPROF_PASSWORD to enable pprof authentication")
	}

	pp := pprof.New(app, pprof.Config{
		Auth: &pprof.AuthConfig{
			Username: username,
			Password: password,
		},
	})
	log.Printf("pprof endpoints available at http://localhost:8080%s/", pp.Config.Prefix)

	log.Fatal(app.Start(context.Background()))
}
