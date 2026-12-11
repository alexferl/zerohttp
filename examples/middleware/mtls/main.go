package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"log"
	"net/http"
	"os"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/mtls"
)

func main() {
	caPEM, err := os.ReadFile("certs/ca.pem")
	if err != nil {
		log.Fatal(err)
	}

	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(caPEM) {
		log.Fatal("failed to load CA certificates")
	}

	app := zh.New(zh.Config{
		HTTP: zh.HTTPConfig{Addr: "localhost:8080"},
		TLS: zh.TLSConfig{
			Addr:     "localhost:8443",
			CertFile: "certs/server.pem",
			KeyFile:  "certs/server.key",

			// Require a client certificate and verify it against the CA.
			ClientAuth: tls.RequireAndVerifyClientCert,
			ClientCAs:  clientCAs,

			// Reload the server certificate when the files change.
			ReloadCertificates: new(true),
		},
	})

	// Enforce the certificate in the middleware, check the CRL, and reload
	// the CRL when the file changes.
	app.Use(mtls.New(mtls.Config{
		CRLFile:           "certs/crl.pem",
		CRLReloadInterval: 5 * time.Second,
	}))

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		cert, _ := mtls.CertificateFromContext(r.Context())
		commonName, _ := mtls.CommonNameFromContext(r.Context())

		return zh.R.JSON(w, http.StatusOK, zh.M{
			"message":   "hello " + commonName,
			"common":    commonName,
			"serial":    cert.SerialNumber.String(),
			"issuer":    cert.Issuer.CommonName,
			"not_after": cert.NotAfter,
		})
	}))

	log.Fatal(app.Start(context.Background()))
}
