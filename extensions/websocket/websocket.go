package websocket

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
)

// Connection represents a WebSocket connection.
// This is a minimal interface that can be implemented by wrapping
// any WebSocket library (e.g., gorilla/websocket, nhooyr/websocket).
// Implementations should honor the context passed to ReadMessage and
// WriteMessage and return promptly when it is canceled.
type Connection interface {
	// ReadMessage reads a message from the connection.
	// It blocks until a message arrives, the context is canceled, or the
	// connection fails.
	ReadMessage(ctx context.Context) (MessageType, []byte, error)

	// WriteMessage writes a message to the connection.
	// It returns when the message is written, the context is canceled, or the
	// connection fails.
	WriteMessage(ctx context.Context, messageType MessageType, data []byte) error

	// Close sends a close frame when the implementation supports it and then
	// closes the connection.
	Close() error

	// RemoteAddr returns the remote network address.
	RemoteAddr() net.Addr
}

// Upgrader handles upgrading HTTP connections to WebSocket.
// Users provide their own implementation using their preferred WebSocket library.
type Upgrader interface {
	// Upgrade upgrades the HTTP connection to WebSocket.
	// The implementation is responsible for the RFC 6455 handshake
	// and returning a Connection.
	Upgrade(w http.ResponseWriter, r *http.Request) (Connection, error)
}

// CloseCode represents a WebSocket close code as defined in RFC 6455.
type CloseCode int

// WebSocket close code constants.
const (
	CloseNormalClosure           CloseCode = 1000
	CloseGoingAway               CloseCode = 1001
	CloseProtocolError           CloseCode = 1002
	CloseUnsupportedData         CloseCode = 1003
	CloseNoStatusReceived        CloseCode = 1005
	CloseAbnormalClosure         CloseCode = 1006
	CloseInvalidFramePayloadData CloseCode = 1007
	ClosePolicyViolation         CloseCode = 1008
	CloseMessageTooBig           CloseCode = 1009
	CloseMandatoryExtension      CloseCode = 1010
	CloseInternalServerErr       CloseCode = 1011
	CloseServiceRestart          CloseCode = 1012
	CloseTryAgainLater           CloseCode = 1013
	CloseBadGateway              CloseCode = 1014
	CloseTLSHandshake            CloseCode = 1015
)

// CloseError represents a WebSocket close error.
type CloseError struct {
	Code   CloseCode
	Reason string
}

// Error implements the error interface.
func (e *CloseError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("websocket: close %d %s", e.Code, e.Reason)
	}
	return fmt.Sprintf("websocket: close %d", e.Code)
}

// MessageType represents the type of WebSocket message.
type MessageType int

// WebSocket message type constants as defined in RFC 6455.
const (
	TextMessage   MessageType = 1
	BinaryMessage MessageType = 2
	CloseMessage  MessageType = 8
	PingMessage   MessageType = 9
	PongMessage   MessageType = 10
)

// IsCloseError returns true if the error is a WebSocket close error
// with one of the specified codes.
func IsCloseError(err error, codes ...CloseCode) bool {
	if err == nil {
		return false
	}

	if ce, ok := errors.AsType[*CloseError](err); ok {
		return slices.Contains(codes, ce.Code)
	}

	return false
}

// IsUnexpectedCloseError returns true if the error is a close error
// with a code not in the expected list.
func IsUnexpectedCloseError(err error, expectedCodes ...CloseCode) bool {
	if err == nil {
		return false
	}

	if ce, ok := errors.AsType[*CloseError](err); ok {
		return !slices.Contains(expectedCodes, ce.Code)
	}

	return false
}
