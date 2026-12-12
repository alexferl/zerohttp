package sse

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
)

// Writer wraps an http.ResponseWriter to provide SSE capabilities.
// This is a lower-level helper for users who want to write SSE directly.
type Writer struct {
	w       http.ResponseWriter
	flusher http.Flusher
	ctx     context.Context
	mu      sync.Mutex
}

// NewWriter creates a new Writer from an http.ResponseWriter.
// This sets SSE headers and prepares the connection.
func NewWriter(w http.ResponseWriter, r *http.Request) (*Writer, error) {
	flusher, err := setupResponse(w)
	if err != nil {
		return nil, err
	}

	return &Writer{
		w:       w,
		flusher: flusher,
		ctx:     r.Context(),
	}, nil
}

// WriteEvent writes an SSE event.
func (s *Writer) WriteEvent(event Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	select {
	case <-s.ctx.Done():
		return fmt.Errorf("sse: %w", s.ctx.Err())
	default:
	}

	payload, err := formatEvent(event, 0)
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

// WriteComment writes an SSE comment.
func (s *Writer) WriteComment(comment string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	select {
	case <-s.ctx.Done():
		return fmt.Errorf("sse: %w", s.ctx.Err())
	default:
	}

	_, err := io.WriteString(s.w, formatComment(comment))
	if err != nil {
		return fmt.Errorf("sse: write error: %w", err)
	}
	s.flusher.Flush()
	return nil
}

// Flush flushes the underlying writer.
func (s *Writer) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flusher.Flush()
}
