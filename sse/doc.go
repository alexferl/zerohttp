// Package sse provides Server-Sent Events (SSE) support for real-time
// server-to-client streaming using Go's standard library.
//
// # Overview
//
// Server-Sent Events enable servers to push real-time updates to clients over
// a single HTTP connection. Unlike WebSockets, SSE is unidirectional (server to
// client) and works over standard HTTP.
//
// This package provides:
//   - Connection management with automatic cleanup
//   - Broadcast hubs for multi-client scenarios
//   - Event replay for missed message recovery
//   - Spec-compliant event formatting
//
// # Basic Usage
//
// Create an SSE endpoint using the server helper:
//
//	app := zh.New(zh.Config{
//	    Extensions: zh.ExtensionsConfig{
//	        SSEProvider: sse.NewDefaultProvider(),
//	    },
//	})
//
//	app.GET("/events", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    provider := app.SSEProvider()
//	    stream, err := provider.New(w, r)
//	    if err != nil {
//	        return err
//	    }
//	    defer stream.Close()
//
//	    for {
//	        select {
//	        case <-stream.Done():
//	            return nil
//	        case msg := <-messages:
//	            if err := stream.Send(sse.Event{Name: "message", Data: []byte(msg)}); err != nil {
//	                return err
//	            }
//	        }
//	    }
//	})
//
// # Broadcasting with Hubs
//
// Use a Hub to manage multiple connections and broadcast to all clients:
//
//	hub := sse.NewHub()
//
//	app.GET("/events", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    provider := app.SSEProvider()
//	    stream, err := provider.New(w, r)
//	    if err != nil {
//	        return err
//	    }
//
//	    hub.Register(r.Context(), stream)
//	    defer hub.Unregister(r.Context(), stream)
//
//	    // Done also closes when a hub or the server closes the connection.
//	    <-stream.Done()
//	    return nil
//	})
//
//	// Broadcast to all connected clients
//	hub.Broadcast(r.Context(), sse.Event{Name: "update", Data: []byte("hello")})
//
// The Broadcaster interface allows custom implementations (e.g. Redis-backed)
// for cross-instance broadcasting. The built-in Hub satisfies this interface.
// Hub accepts any Connection, including the value returned by a Provider, so a
// custom SSE implementation can be registered and broadcast to through the
// same interface. The concrete Connection value must be comparable (a pointer,
// for example), because hubs use it as a map key.
//
// Broadcasts are written to each connection concurrently. The built-in SSE
// bounds every write with Hub.WriteTimeout, so a slow client delays a broadcast
// by at most that duration. A custom Connection must bound its own Send.
//
// Hub also provides OnBroadcast and OnBroadcastTo hooks for observability
// or intercepting events before delivery.
//
// # Event Replay
//
// Enable clients to recover missed events using the Last-Event-ID header:
//
//	replayer := sse.NewMemoryReplayer(1000, time.Hour) // Keep 1000 events for 1 hour
//
//	app.GET("/events", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
//	    // Invalid Last-Event-ID values return an error before the SSE response
//	    // is committed.
//	    stream, err := sse.WithReplay(w, r, replayer)
//	    if err != nil {
//	        return err
//	    }
//	    defer stream.Close()
//
//	    // Start listening for new events
//	    for msg := range messages {
//	        event := replayer.Store(sse.Event{Name: "message", Data: []byte(msg)})
//	        if err := stream.Send(event); err != nil {
//	            return err
//	        }
//	    }
//	    return nil
//	})
//
// When the stream also participates in a hub, pass sse.WithHub. The connection
// is registered before replay, and broadcasts made during replay are buffered
// and delivered afterwards without duplicate IDs. WithHub accepts any
// ReplayRegistrar, so a custom or wrapped hub can participate as well:
//
//	stream, err := sse.WithReplay(w, r, replayer, sse.WithHub(hub))
//
// MemoryReplayer enforces its TTL on both Store and Replay, so expired events
// are never sent to a reconnecting client.
//
// # Custom Provider
//
// Implement the Provider interface to use a custom SSE implementation:
//
//	type MyProvider struct{}
//
//	func (p *MyProvider) New(w http.ResponseWriter, r *http.Request) (sse.Connection, error) {
//	    return myCustomSSE(w, r)
//	}
//
//	app := zh.New(zh.Config{
//	    Extensions: zh.ExtensionsConfig{
//	        SSEProvider: &MyProvider{},
//	    },
//	})
//
// # Event Format
//
// Events follow the SSE specification:
//
//	id: 123
//	event: message
//	retry: 5000
//	data: Hello, World!
//
// Use the Event struct to create events:
//
//	event := sse.Event{
//	    ID:    "123",
//	    Name:  "message",
//	    Data:  []byte("Hello, World!"),
//	    Retry: 5 * time.Second,
//	}
//
// # Low-Level Writer
//
// For direct control, use Writer instead of the full Connection interface:
//
//	writer, err := sse.NewWriter(w, r)
//	if err != nil {
//	    return err
//	}
//	writer.WriteEvent(sse.Event{Data: []byte("hello")})
package sse
