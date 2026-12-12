---
title: WebSocket
weight: 30
---

`extensions/websocket` defines a minimal upgrader and connection interface so handlers can use WebSockets without the framework depending on a WebSocket library.

## Interfaces

```go
type Upgrader interface {
    Upgrade(w http.ResponseWriter, r *http.Request) (Connection, error)
}

type Connection interface {
    ReadMessage(ctx context.Context) (MessageType, []byte, error)
    WriteMessage(ctx context.Context, messageType MessageType, data []byte) error
    Close() error
    RemoteAddr() net.Addr
}
```

Message types are typed `MessageType` constants: `TextMessage`, `BinaryMessage`, `CloseMessage`, `PingMessage`, and `PongMessage`. Close codes are typed `CloseCode` values, so `IsCloseError(err, websocket.CloseNormalClosure)` compiles without conversions. `RemoteAddr` returns the peer address for logging and rate limiting.

Implementations must honor the context passed to `ReadMessage` and `WriteMessage`: return promptly when it is canceled and map its deadline to the underlying connection's read or write deadline.

## Adapter

Wrap your WebSocket library in a small adapter:

```go
type GorillaUpgrader struct {
    upgrader gorillaws.Upgrader
}

func (u *GorillaUpgrader) Upgrade(w http.ResponseWriter, r *http.Request) (websocket.Connection, error) {
    conn, err := u.upgrader.Upgrade(w, r, nil)
    if err != nil {
        return nil, err
    }
    return &gorillaConn{conn: conn}, nil
}
```

`gorillaConn` implements `websocket.Connection` by converting gorilla's `int` message types to `websocket.MessageType` and mapping the context deadline or cancellation to gorilla's `SetReadDeadline` and `SetWriteDeadline`.

## Usage

```go
app := zh.New(zh.Config{
    Extensions: zh.ExtensionsConfig{
        WebSocketUpgrader: &GorillaUpgrader{},
    },
})

app.GET("/ws", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
    conn, err := app.WebSocketUpgrader().Upgrade(w, r)
    if err != nil {
        return err
    }
    defer func() { _ = conn.Close() }()

    for {
        messageType, msg, err := conn.ReadMessage(r.Context())
        if err != nil {
            return nil
        }
        if err := conn.WriteMessage(r.Context(), messageType, msg); err != nil {
            return nil
        }
    }
}))
```

Exclude WebSocket routes from middleware that assumes short-lived requests, such as `timeout` and `bulkhead`.

## Close codes

The package provides RFC 6455 close codes (`CloseNormalClosure`, `CloseGoingAway`, `CloseProtocolError`, `CloseUnsupportedData`, `CloseMessageTooBig`, `CloseInternalServerErr`) and helpers:

```go
if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
    // Client disconnected normally.
}
```

## API reference

[`extensions/websocket` on pkg.go.dev](https://pkg.go.dev/github.com/alexferl/zerohttp/extensions/websocket)
