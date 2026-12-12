---
title: Server-Sent Events
weight: 100
---

`sse` implements Server-Sent Events: one-way server-to-client streaming over a regular HTTP response. It provides connection management, broadcast hubs, event replay, heartbeats, and spec-compliant framing.

## Setup

Register the standard library provider on the server:

```go
app := zh.New(zh.Config{
    Extensions: zh.ExtensionsConfig{
        SSEProvider: sse.NewDefaultProvider(),
    },
})
```

Long-lived connections need a server without a write timeout:

```go
app := zh.New(zh.Config{
    HTTP: zh.HTTPConfig{
        Server: &http.Server{
            Addr:         ":8080",
            WriteTimeout: 0,
            IdleTimeout:  120 * time.Second,
        },
    },
})
```

If you install the `timeout` or `bulkhead` middleware, exclude SSE routes from them, since both assume short-lived requests.

## Sending events

Use the configured provider in a handler:

```go
app.GET("/events", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    provider := app.SSEProvider()
    stream, err := provider.New(w, r)
    if err != nil {
        return err
    }
    defer func() { _ = stream.Close() }()

    if err := stream.SetRetry(5 * time.Second); err != nil {
        return err
    }

    for {
        select {
        case <-stream.Done():
            return nil
        case msg := <-messages:
            err := stream.Send(sse.Event{
                ID:    msg.ID,
                Name:  "message",
                Data:  []byte(msg.Text),
                Retry: 5 * time.Second,
            })
            if err != nil {
                return err
            }
        }
    }
}))
```

`Event` fields:

| Field | Meaning |
|---|---|
| `ID` | Event ID, echoed by clients as `Last-Event-ID` on reconnect |
| `Name` | Event name, defaults to `message` when empty |
| `Data` | Event payload |
| `Retry` | Reconnection delay hint |

`SendComment` writes a comment line for heartbeats through proxies. `sse.IsClientDisconnected(r)` checks whether the peer went away.

For direct use without a provider, `sse.New(w, r)` creates the standard library connection.

## Broadcast hubs

`Hub` tracks connections and broadcasts to all of them, or to a topic:

```go
hub := sse.NewHub()

app.GET("/events", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    provider := app.SSEProvider()
    stream, err := provider.New(w, r)
    if err != nil {
        return err
    }
    hub.Register(r.Context(), stream)
    defer hub.Unregister(r.Context(), stream)

    // Done also closes when a hub or the server closes the connection.
    <-stream.Done()
    return nil
}))

hub.Broadcast(ctx, sse.Event{Name: "update", Data: []byte("hello")})
hub.BroadcastTo(ctx, "orders", sse.Event{Name: "update", Data: []byte("new order")})
```

The `Broadcaster` interface allows custom implementations, for example a Redis-backed hub for multi-instance deployments. Hubs accept any `Connection`, including the value returned by a `Provider`, so custom SSE implementations work with the same hub API. The concrete connection value must be comparable (typically a pointer) because hubs use it as a map key.

Broadcasts are written to each connection concurrently. The built-in `SSE` bounds every write with `Hub.WriteTimeout`, so a slow client delays a broadcast by at most that duration regardless of how many clients are connected. A custom `Connection` must bound its own `Send`. `Hub` also exposes `OnBroadcast` and `OnBroadcastTo` hooks.

`Connection.Done` returns a channel closed when the connection ends. Unlike
`r.Context().Done()`, it also unblocks the handler when the hub or server closes
the connection, for example after a failed broadcast, so hub handlers should
wait on `stream.Done()`.

## Event replay

`MemoryReplayer` keeps a bounded ring of recent events so reconnecting clients can catch up:

```go
replayer := sse.NewMemoryReplayer(1000, time.Hour)

app.GET("/events", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    stream, err := sse.WithReplay(w, r, replayer)
    if err != nil {
        return err
    }
    defer func() { _ = stream.Close() }()

    for msg := range messages {
        event := replayer.Store(sse.Event{Name: "message", Data: []byte(msg)})
        if err := stream.Send(event); err != nil {
            return err
        }
    }
    return nil
}))
```

`WithReplay` validates the replay prerequisites, including the `Last-Event-ID`
format, before committing the SSE response, so an invalid request can still
return a normal HTTP error. It then replays newer events before the handler
continues. `Store` assigns an ID and returns the event so it can be broadcast.
`MemoryReplayer` enforces its TTL on both `Store` and `Replay`, so expired
events are never sent to a reconnecting client.

When the stream also joins a hub, pass `sse.WithHub`:

```go
stream, err := sse.WithReplay(w, r, replayer, sse.WithHub(hub))
```

`WithHub` accepts any `ReplayRegistrar`, so a custom or wrapped hub can implement `RegisterWithReplay` and participate in the same atomic registration. The connection is registered before replay starts. Broadcasts made during the replay are buffered and delivered afterwards, and events whose IDs were already replayed are skipped, so live events are neither lost nor duplicated.

## Low-level writer

For direct control over framing, `sse.NewWriter(w, r)` returns a `Writer` with `WriteEvent`, `WriteComment`, and `Flush`.

## API reference

[`sse` on pkg.go.dev](https://pkg.go.dev/go.zerohttp.dev/zerohttp/v2/sse)
