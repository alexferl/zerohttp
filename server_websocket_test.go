package zerohttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.zerohttp.dev/zerohttp/v2/extensions/websocket"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

// mockWebSocketConn is a mock implementation of WebSocketConn for testing.
type mockWebSocketConn struct {
	readMessages []struct {
		msgType websocket.MessageType
		data    []byte
		err     error
	}
	writeMessages []struct {
		msgType websocket.MessageType
		data    []byte
	}
	closed     bool
	remoteAddr net.Addr
	readIndex  int
	writeErr   error
	closeErr   error
}

func (m *mockWebSocketConn) ReadMessage(context.Context) (websocket.MessageType, []byte, error) {
	if m.readIndex >= len(m.readMessages) {
		return 0, nil, errors.New("no more messages")
	}
	msg := m.readMessages[m.readIndex]
	m.readIndex++
	return msg.msgType, msg.data, msg.err
}

func (m *mockWebSocketConn) WriteMessage(_ context.Context, messageType websocket.MessageType, data []byte) error {
	if m.writeErr != nil {
		return m.writeErr
	}
	m.writeMessages = append(m.writeMessages, struct {
		msgType websocket.MessageType
		data    []byte
	}{messageType, data})
	return nil
}

func (m *mockWebSocketConn) Close() error {
	m.closed = true
	return m.closeErr
}

func (m *mockWebSocketConn) RemoteAddr() net.Addr {
	return m.remoteAddr
}

// mockWebSocketUpgrader is a mock implementation of WebSocketUpgrader for testing.
type mockWebSocketUpgrader struct {
	conn websocket.Connection
	err  error
}

func (m *mockWebSocketUpgrader) Upgrade(w http.ResponseWriter, r *http.Request) (websocket.Connection, error) {
	return m.conn, m.err
}

func TestWebSocketConnInterface(t *testing.T) {
	// Verify mock implements the interface
	var _ websocket.Connection = (*mockWebSocketConn)(nil)
	var _ websocket.Upgrader = (*mockWebSocketUpgrader)(nil)
}

func TestServerWebSocketUpgraderDefault(t *testing.T) {
	app := New()
	zhtest.AssertNil(t, app.WebSocketUpgrader())
}

func TestServerWithWebSocketUpgrader(t *testing.T) {
	// Test that WebSocket upgrader configured at construction is retrievable
	mockUpgrader := &mockWebSocketUpgrader{}
	app := New(Config{Extensions: ExtensionsConfig{WebSocketUpgrader: mockUpgrader}})

	zhtest.AssertEqual(t, mockUpgrader, app.WebSocketUpgrader())
}

func TestWebSocketHandler(t *testing.T) {
	// Create mock connection
	mockConn := &mockWebSocketConn{
		readMessages: []struct {
			msgType websocket.MessageType
			data    []byte
			err     error
		}{
			{msgType: websocket.TextMessage, data: []byte("hello")},
			{msgType: websocket.TextMessage, data: []byte("world")},
			{err: errors.New("connection closed")},
		},
	}

	mockUpgrader := &mockWebSocketUpgrader{conn: mockConn}

	app := New(Config{Extensions: ExtensionsConfig{WebSocketUpgrader: mockUpgrader}})

	app.GET("/ws", HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		ws, err := app.WebSocketUpgrader().Upgrade(w, r)
		if err != nil {
			return err
		}
		defer func() { _ = ws.Close() }()

		// Echo loop
		for {
			mt, msg, err := ws.ReadMessage(r.Context())
			if err != nil {
				break
			}
			if err := ws.WriteMessage(r.Context(), mt, msg); err != nil {
				break
			}
		}

		return nil
	}))

	// Create test request
	req := httptest.NewRequest(http.MethodGet, "/ws", nil)
	rec := httptest.NewRecorder()

	// Serve request
	app.ServeHTTP(rec, req)

	// Verify connection was closed
	zhtest.AssertTrue(t, mockConn.closed)

	// Verify messages were echoed
	zhtest.AssertEqual(t, 2, len(mockConn.writeMessages))
}
