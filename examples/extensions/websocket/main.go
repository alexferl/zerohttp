package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
	zh "go.zerohttp.dev/zerohttp/v2"
	zws "go.zerohttp.dev/zerohttp/v2/extensions/websocket"
)

// myUpgrader wraps gorilla/websocket to implement zws.Upgrader
type myUpgrader struct {
	upgrader *websocket.Upgrader
}

func (m *myUpgrader) Upgrade(w http.ResponseWriter, r *http.Request) (zws.Connection, error) {
	conn, err := m.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return nil, err
	}
	return &myConn{conn: conn}, nil
}

// myConn wraps gorilla/websocket.Conn to implement zws.Connection.
// gorilla has no context-aware reads or writes, so the context deadline is
// mapped to the connection deadline and cancellation sets a deadline in the
// past to unblock the call.
type myConn struct {
	conn *websocket.Conn
}

func (c *myConn) ReadMessage(ctx context.Context) (zws.MessageType, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	stop := context.AfterFunc(ctx, func() {
		_ = c.conn.SetReadDeadline(time.Now())
	})
	defer stop()

	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetReadDeadline(deadline)
	} else {
		_ = c.conn.SetReadDeadline(time.Time{})
	}

	mt, data, err := c.conn.ReadMessage()
	return zws.MessageType(mt), data, err
}

func (c *myConn) WriteMessage(ctx context.Context, messageType zws.MessageType, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() {
		_ = c.conn.SetWriteDeadline(time.Now())
	})
	defer stop()

	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(deadline)
	} else {
		_ = c.conn.SetWriteDeadline(time.Time{})
	}

	return c.conn.WriteMessage(int(messageType), data)
}

func (c *myConn) Close() error {
	return c.conn.Close()
}

func (c *myConn) RemoteAddr() net.Addr {
	return c.conn.RemoteAddr()
}

func main() {
	gupgrader := &websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return true // Allow all origins for demo
		},
	}

	// Create zerohttp server with WebSocket support
	// Disable built-in middlewares to avoid CSP blocking inline styles/scripts in the demo
	app := zh.New(
		zh.Config{
			DisableBuiltinMiddlewares: true,
			Extensions: zh.ExtensionsConfig{
				WebSocketUpgrader: &myUpgrader{upgrader: gupgrader},
			},
		},
	)

	app.GET("/", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		return zh.R.File(w, r, "static/index.html")
	}))

	app.GET("/ws", zh.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		upgrader := app.WebSocketUpgrader()
		if upgrader == nil {
			return fmt.Errorf("websocket upgrader not configured")
		}

		ws, err := upgrader.Upgrade(w, r)
		if err != nil {
			return err
		}
		defer ws.Close()

		clientAddr := ws.RemoteAddr().String()
		log.Printf("WebSocket client connected: %s", clientAddr)

		for {
			mt, msg, err := ws.ReadMessage(r.Context())
			if err != nil {
				log.Printf("WebSocket client disconnected: %s (%v)", clientAddr, err)
				break
			}

			log.Printf("Received from %s: %s", clientAddr, string(msg))

			response := fmt.Appendf(nil, "Echo: %s", msg)
			if err := ws.WriteMessage(r.Context(), mt, response); err != nil {
				log.Printf("Write error: %v", err)
				break
			}
		}

		return nil
	}))

	log.Fatal(app.ListenAndServe())
}
