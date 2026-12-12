package sse

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Connection represents an active Server-Sent Events connection.
// Users can implement this interface with their own SSE library, or use
// the built-in SSE implementation.
type Connection interface {
	// Send writes an event to the client.
	// Returns error if the connection is closed or write fails.
	Send(event Event) error

	// SendComment sends a comment (heartbeat/keepalive).
	// Comments are ignored by the client but keep connections alive through proxies.
	SendComment(comment string) error

	// Close signals the SSE connection is done.
	// No further events should be sent after Close.
	Close() error

	// SetRetry sets the default reconnection time for this connection.
	// Affects subsequent events without explicit Retry value.
	SetRetry(d time.Duration) error

	// Done returns a channel that is closed when the connection is closed,
	// including a close initiated by the server, a hub, or the client
	// disconnecting. Handlers should select on it instead of only
	// r.Context().Done(), which is not cancelled by a hub-initiated close.
	Done() <-chan struct{}
}

// Event represents a single SSE event
type Event struct {
	ID    string
	Name  string
	Data  []byte
	Retry time.Duration
}

// Ensure SSE implements Connection
var _ Connection = (*SSE)(nil)

// SSE is the built-in SSE implementation using Go's standard library.
type SSE struct {
	w       http.ResponseWriter
	flusher http.Flusher
	ctx     context.Context
	cancel  context.CancelFunc
	closed  chan struct{}
	done    chan struct{} // Closed when monitor goroutine exits
	mu      sync.Mutex
	retry   time.Duration
}

// lineEndingReplacer normalizes CR, LF, and CRLF to LF for SSE spec compliance.
// The SSE spec allows lines to be terminated by CRLF, LF, or bare CR.
var lineEndingReplacer = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func normalizeLineEndings(s string) string {
	return lineEndingReplacer.Replace(s)
}

// setupResponse prepares the response for SSE streaming.
// This is a helper shared between New and NewWriter.
//
// The response is not committed here: headers are sent by the first event.
// Writers that expose HeaderWritten, such as zerohttp's response writer, are
// checked so a response that was already committed is rejected. A plain
// http.ResponseWriter does not expose that state.
func setupResponse(w http.ResponseWriter) (http.Flusher, error) {
	if hw, ok := w.(interface{ HeaderWritten() bool }); ok && hw.HeaderWritten() {
		return nil, fmt.Errorf("sse: response headers already sent")
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, fmt.Errorf("sse: streaming not supported (ResponseWriter type: %T)", w)
	}

	w.Header().Set(httpx.HeaderContentType, httpx.MIMETextEventStream)
	w.Header().Set(httpx.HeaderCacheControl, httpx.CacheControlNoCache)

	return flusher, nil
}

// New creates a new SSE connection using stdlib.
// This sets the appropriate headers and prepares the connection for streaming.
func New(w http.ResponseWriter, r *http.Request) (*SSE, error) {
	flusher, err := setupResponse(w)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(r.Context())

	stream := &SSE{
		w:       w,
		flusher: flusher,
		ctx:     ctx,
		cancel:  cancel,
		closed:  make(chan struct{}),
		done:    make(chan struct{}),
	}

	// Monitor context cancellation
	go func() {
		defer close(stream.done) // Signal goroutine exit
		select {
		case <-ctx.Done():
			_ = stream.Close()
		case <-stream.closed:
		}
	}()

	return stream, nil
}

// Send writes an event to the client.
func (s *SSE) Send(event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sendLocked(event)
}

// sendWithWriteTimeout writes an event with a bounded write deadline so a
// slow client cannot block the write indefinitely. The deadline is cleared
// afterwards so later writes are not affected.
func (s *SSE) sendWithWriteTimeout(event Event, timeout time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if timeout > 0 {
		rc := http.NewResponseController(s.w)
		if err := rc.SetWriteDeadline(time.Now().Add(timeout)); err == nil {
			defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
		}
	}
	return s.sendLocked(event)
}

func (s *SSE) sendLocked(event Event) error {
	select {
	case <-s.closed:
		return fmt.Errorf("sse: connection closed")
	case <-s.ctx.Done():
		return fmt.Errorf("sse: context cancelled")
	default:
	}

	payload, err := formatEvent(event, s.retry)
	if err != nil {
		return err
	}

	_, err = io.WriteString(s.w, payload)
	if err != nil {
		return fmt.Errorf("sse: write error: %w", err)
	}

	s.flusher.Flush()
	return nil
}

// SendComment sends a comment (heartbeat/keepalive).
func (s *SSE) SendComment(comment string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	select {
	case <-s.closed:
		return fmt.Errorf("sse: connection closed")
	case <-s.ctx.Done():
		return fmt.Errorf("sse: context cancelled")
	default:
	}

	// Comments start with colon
	_, err := io.WriteString(s.w, formatComment(comment))
	if err != nil {
		return fmt.Errorf("sse: write error: %w", err)
	}

	s.flusher.Flush()
	return nil
}

// Done returns a channel that is closed when the connection is closed.
// It is closed by Close, including a close initiated by a hub after a failed
// broadcast, and when the request context is cancelled.
func (s *SSE) Done() <-chan struct{} {
	return s.closed
}

// Close signals the SSE connection is done.
func (s *SSE) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	select {
	case <-s.closed:
		return nil
	default:
		close(s.closed)
		s.cancel()
		return nil
	}
}

// WaitDone blocks until the monitor goroutine exits.
// This is primarily used for testing to verify goroutine cleanup.
func (s *SSE) WaitDone() {
	<-s.done
}

// SetRetry sets the default reconnection time for this connection.
func (s *SSE) SetRetry(d time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retry = d
	return nil
}

// IsClientDisconnected checks if the client has disconnected.
// This checks if the request context is done.
func IsClientDisconnected(r *http.Request) bool {
	select {
	case <-r.Context().Done():
		return true
	default:
		return false
	}
}
