package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/value"
)

var (
	userIDKey = value.NewKey[int]("userID")
	roleKey   = value.NewKey[string]("role")
)

func main() {
	app := zh.New()

	app.GET("/user", zh.HandlerFunc(userHandler),
		value.With(userIDKey, 123),
		value.With(roleKey, "admin"),
	)

	log.Fatal(app.Start(context.Background()))
}

func userHandler(w http.ResponseWriter, r *http.Request) error {
	userID, _ := value.Get(r, userIDKey)
	role, _ := value.Get(r, roleKey)

	return zh.R.JSON(w, http.StatusOK, zh.M{
		"user_id": userID,
		"role":    role,
	})
}
