package bulkhead

import (
	"context"
	"sync"
	"time"
)

// waiter is a request waiting for a concurrency slot.
type waiter struct {
	ready chan struct{}
}

// limiter enforces a fixed concurrency limit with a bounded wait queue.
type limiter struct {
	mu        sync.Mutex
	limit     int
	queueSize int
	inFlight  int
	waiters   []*waiter
}

func newLimiter(limit, queueSize int) *limiter {
	return &limiter{
		limit:     limit,
		queueSize: queueSize,
	}
}

// acquire reserves a slot, waiting in the queue when the limiter is saturated.
// It returns whether a slot was acquired and whether the request waited.
func (l *limiter) acquire(ctx context.Context, wait time.Duration) (bool, bool) {
	l.mu.Lock()
	if l.inFlight < l.limit && len(l.waiters) == 0 {
		l.inFlight++
		l.mu.Unlock()
		return true, false
	}
	if l.queueSize == 0 || len(l.waiters) >= l.queueSize {
		l.mu.Unlock()
		return false, false
	}

	w := &waiter{ready: make(chan struct{})}
	l.waiters = append(l.waiters, w)
	l.mu.Unlock()

	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()

		select {
		case <-w.ready:
			return true, true
		case <-timer.C:
			if l.cancel(w) {
				return false, true
			}
			// The slot was granted concurrently with the timeout.
			return true, true
		case <-ctx.Done():
			if !l.cancel(w) {
				l.release()
			}
			return false, true
		}
	}

	select {
	case <-w.ready:
		return true, true
	case <-ctx.Done():
		if !l.cancel(w) {
			l.release()
		}
		return false, true
	}
}

// cancel removes a waiting request from the queue. It reports whether the
// request was still waiting. When it returns false, the request was already
// granted a slot and the caller must release it.
func (l *limiter) cancel(w *waiter) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	for i, queued := range l.waiters {
		if queued == w {
			l.waiters = append(l.waiters[:i], l.waiters[i+1:]...)
			return true
		}
	}
	return false
}

// release returns a slot and admits queued requests in FIFO order.
func (l *limiter) release() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inFlight > 0 {
		l.inFlight--
	}
	for l.inFlight < l.limit && len(l.waiters) > 0 {
		w := l.waiters[0]
		l.waiters = l.waiters[1:]
		l.inFlight++
		close(w.ready)
	}
}

// limiterSnapshot holds the limiter gauges captured under one lock.
type limiterSnapshot struct {
	limit    int
	inFlight int
	waiting  int
}

// snapshot returns the limiter gauges under a single lock.
func (l *limiter) snapshot() limiterSnapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return limiterSnapshot{
		limit:    l.limit,
		inFlight: l.inFlight,
		waiting:  len(l.waiters),
	}
}

// Limit returns the configured concurrency limit.
func (l *limiter) Limit() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.limit
}

// InFlight returns the number of requests currently holding a slot.
func (l *limiter) InFlight() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inFlight
}

// Waiting returns the number of requests waiting for a slot.
func (l *limiter) Waiting() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.waiters)
}

// idle reports whether the limiter has no in-flight or waiting requests and
// can therefore be evicted without bypassing its concurrency limit.
func (l *limiter) idle() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inFlight == 0 && len(l.waiters) == 0
}
