package main

import (
	"context"
	"log"
	"net/http"

	zh "go.zerohttp.dev/zerohttp/v2"
	"go.zerohttp.dev/zerohttp/v2/middleware/value"
)

func main() {
	app := zh.New()

	app.GET("/user", zh.HandlerFunc(userHandler),
		value.With("userID", 123),
		value.With("role", "admin"),
	)

	log.Fatal(app.Start(context.Background()))
}

func userHandler(w http.ResponseWriter, r *http.Request) error {
	userID, _ := value.Get[int](r, "userID")
	role, _ := value.Get[string](r, "role")

	return zh.R.JSON(w, http.StatusOK, zh.M{
		"user_id": userID,
		"role":    role,
	})
}
