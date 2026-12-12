// Package idempotency provides idempotent request handling middleware.
//
// Prevents duplicate processing of requests by tracking idempotency keys
// and returning cached responses for duplicate requests.
//
// # Usage
//
//	import "go.zerohttp.dev/zerohttp/v2/middleware/idempotency"
//
//	// Use defaults (in-memory store)
//	app.Use(idempotency.New())
//
//	// Custom configuration
//	app.Use(idempotency.New(idempotency.Config{
//	    HeaderName: "Idempotency-Key",
//	    TTL:        24 * time.Hour,
//	}))
//
// # Custom Store
//
// Use Redis or other backends for distributed systems:
//
//	app.Use(idempotency.New(idempotency.Config{
//	    Store: myRedisIdempotencyStore,
//	}))
//
// # Storage Adapter
//
// Use [NewStorageAdapter] to wrap a [storage.Storage] implementation:
//
//	import (
//	    "go.zerohttp.dev/zerohttp/v2/middleware/idempotency"
//	    "go.zerohttp.dev/zerohttp/v2/storage"
//	)
//
//	myStore := redis.New("localhost:6379") // implements storage.Storage and storage.Locker
//	adapter, err := idempotency.NewStorageAdapter(myStore)
//	if err != nil {
//	    log.Fatal(err)
//	}
//	app.Use(idempotency.New(idempotency.Config{
//	    Store: adapter,
//	}))
//
// With custom lock TTL for long-running handlers:
//
//	adapter, err := idempotency.NewStorageAdapter(myStore, idempotency.StorageAdapterConfig{
//	    LockTTL: 5 * time.Minute,
//	})
//
// # Store Lifecycle
//
// The middleware never calls Close. The caller that created the store owns it
// and calls Close once, after in-flight requests. The in-memory store created
// internally by New needs no close.
//
// # Behavior
//
// Only responses with a final 2xx status are recorded. A replayed response
// carries the X-Idempotency-Replay header, and reusing an idempotency key with
// a different request body returns 422 Unprocessable Entity without executing
// the handler again. The record is persisted before the buffered response is
// written to the client, so a client that saw success can retry safely. A
// response larger than MaxResponseSize, or one that flushes, is streamed and
// not recorded. Store failures fail open: the request is processed without
// replay and the error is logged. Lock contention that outlasts LockMaxRetries
// returns 409 Conflict.
package idempotency
