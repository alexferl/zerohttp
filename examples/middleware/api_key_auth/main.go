package main

import (
	"context"
	"log"
	"net/http"
	"slices"
	"time"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/middleware/apikeyauth"
	"go.zerohttp.dev/zerohttp/v2/middleware/cache"
)

func main() {
	app := zh.New()

	// Static keys. The two demo keys share an ID while rotating.
	keys := apikeyauth.New(apikeyauth.Config{
		Keys: []apikeyauth.Key{
			{ID: "demo", Secret: "demo-key", Scopes: []string{"read", "write"}},
			{ID: "demo", Secret: "demo-key-old", Scopes: []string{"read", "write"}},
			{ID: "reader", Secret: "read-only-key", Scopes: []string{"read"}},
		},
	})

	// API-key requests bypass the cache, so one key's response is never shared
	// through the public cache.
	publicCache := cache.New(cache.Config{
		DefaultTTL:           time.Minute,
		BypassRequestHeaders: []string{httpx.HeaderXAPIKey},
	})

	app.GET("/public", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set(httpx.HeaderCacheControl, "public, max-age=60")
		return zh.R.JSON(w, http.StatusOK, map[string]any{
			"message": "public response",
			"time":    time.Now().UTC().Format(time.RFC3339Nano),
		})
	}), publicCache)

	app.Group(func(r zh.Router) {
		r.Use(keys)
		r.GET("/me", zh.HandlerFunc(me))
		r.GET("/admin", zh.HandlerFunc(admin))
	})

	log.Fatal(app.Start(context.Background()))
}

func me(w http.ResponseWriter, r *http.Request) error {
	identity, _ := apikeyauth.GetIdentity(r)
	return zh.R.JSON(w, http.StatusOK, map[string]any{
		"key_id": identity.KeyID,
		"scopes": identity.Scopes,
	})
}

func admin(w http.ResponseWriter, r *http.Request) error {
	identity, _ := apikeyauth.GetIdentity(r)
	if !slices.Contains(identity.Scopes, "write") {
		return zh.R.JSON(w, http.StatusForbidden, map[string]string{
			"error": "write scope required",
		})
	}
	return zh.R.JSON(w, http.StatusOK, map[string]string{
		"message": "admin access granted",
	})
}
