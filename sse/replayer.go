package sse

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"sync"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
)

// Replayer defines the interface for event replay storage.
// Implementations can use in-memory storage, Redis, databases, etc.
type Replayer interface {
	// Store saves an event to the replay buffer and returns the event with assigned ID.
	Store(event Event) Event
	// Replay sends all events after the given ID to the provided send function.
	// Returns the number of events replayed and any error.
	Replay(afterID string, send func(Event) error) (int, error)
}

// ReplayIDValidator is an optional interface for Replayer implementations
// that can validate a Last-Event-ID without sending events. WithReplay calls
// it before writing the SSE response, so an invalid ID can still return a
// normal HTTP error.
type ReplayIDValidator interface {
	ValidateReplayID(afterID string) error
}

// Ensure MemoryReplayer implements Replayer and ReplayIDValidator
var (
	_ Replayer          = (*MemoryReplayer)(nil)
	_ ReplayIDValidator = (*MemoryReplayer)(nil)
)

// validateReplayPrerequisites checks everything WithReplay needs before any
// response bytes are written.
func validateReplayPrerequisites(replayer Replayer, afterID string) error {
	if afterID == "" {
		return nil
	}
	if replayer == nil {
		return fmt.Errorf("sse: Last-Event-ID header present but no replayer configured")
	}
	if validator, ok := replayer.(ReplayIDValidator); ok {
		return validator.ValidateReplayID(afterID)
	}
	return nil
}

// MemoryReplayer stores events in memory with a circular buffer.
// Events can be limited by max count and/or TTL. The TTL is enforced on both
// Store and Replay, so expired events are never replayed.
type MemoryReplayer struct {
	events    []storedEvent
	maxEvents int
	ttl       time.Duration
	mu        sync.RWMutex
	lastID    int64
}

type storedEvent struct {
	id        int64
	event     Event
	timestamp time.Time
}

// NewMemoryReplayer creates a new in-memory event replayer.
// maxEvents is the maximum number of events to keep (0 = unlimited).
// ttl is how long to keep events (0 = no expiration).
func NewMemoryReplayer(maxEvents int, ttl time.Duration) *MemoryReplayer {
	if maxEvents < 0 {
		maxEvents = 0
	}
	return &MemoryReplayer{
		events:    make([]storedEvent, 0),
		maxEvents: maxEvents,
		ttl:       ttl,
	}
}

// Store saves an event to the replay buffer with an auto-generated ID.
// Returns the event with the assigned ID so it can be used for broadcasting.
func (r *MemoryReplayer) Store(event Event) Event {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	r.pruneExpiredLocked(now)

	r.lastID++
	event.ID = strconv.FormatInt(r.lastID, 10)

	r.events = append(r.events, storedEvent{
		id:        r.lastID,
		event:     cloneEvent(event),
		timestamp: now,
	})

	if r.maxEvents > 0 && len(r.events) > r.maxEvents {
		r.events = r.events[len(r.events)-r.maxEvents:]
	}

	return event
}

// pruneExpiredLocked drops events older than the TTL. The caller must hold mu.
// Expiration runs on both Store and Replay so a replay cannot return events
// that outlived their TTL while no new events were being stored.
func (r *MemoryReplayer) pruneExpiredLocked(now time.Time) {
	if r.ttl <= 0 {
		return
	}

	valid := make([]storedEvent, 0, len(r.events))
	for _, e := range r.events {
		if now.Sub(e.timestamp) < r.ttl {
			valid = append(valid, e)
		}
	}
	r.events = valid
}

// ValidateReplayID reports whether afterID is a valid numeric event ID.
func (r *MemoryReplayer) ValidateReplayID(afterID string) error {
	if afterID == "" {
		return nil
	}
	if _, err := strconv.ParseInt(afterID, 10, 64); err != nil {
		return fmt.Errorf("sse: invalid Last-Event-ID: %w", err)
	}
	return nil
}

// Replay sends all events after the given ID to the provided send function.
// Events older than the TTL are pruned first, so they are never replayed.
func (r *MemoryReplayer) Replay(afterID string, send func(Event) error) (int, error) {
	if err := r.ValidateReplayID(afterID); err != nil {
		return 0, err
	}
	startID := int64(0)
	if afterID != "" {
		startID, _ = strconv.ParseInt(afterID, 10, 64)
	}

	// Prune and snapshot under the write lock, then release before I/O.
	r.mu.Lock()
	r.pruneExpiredLocked(time.Now())
	var snapshot []Event
	for _, se := range r.events {
		if se.id > startID {
			snapshot = append(snapshot, cloneEvent(se.event))
		}
	}
	r.mu.Unlock()

	count := 0
	for _, event := range snapshot {
		if err := send(event); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

// ReplayRegistrar registers a connection and replays missed events as a single
// atomic step, buffering broadcasts made during the replay. Hub implements it;
// custom broadcasters can implement it to participate in [WithReplay] without
// losing atomicity.
type ReplayRegistrar interface {
	RegisterWithReplay(ctx context.Context, conn Connection, replayer Replayer, afterID string) error
}

// ReplayOption configures WithReplay.
type ReplayOption func(*replayOptions)

type replayOptions struct {
	registrar ReplayRegistrar
}

// WithHub registers the connection with h as part of WithReplay. Broadcasts
// made while events are replayed are buffered and delivered after the replay,
// skipping events whose IDs were already replayed. Any ReplayRegistrar can be
// passed; the built-in Hub and types that wrap it work. Without WithHub the
// caller is responsible for registering the returned stream.
func WithHub(h ReplayRegistrar) ReplayOption {
	return func(o *replayOptions) { o.registrar = h }
}

// registrarIsNil reports whether r is nil, including a typed nil pointer. A
// nil registrar disables registration, as WithHub(nil) did before the
// parameter was widened to an interface.
func registrarIsNil(r ReplayRegistrar) bool {
	if r == nil {
		return true
	}
	v := reflect.ValueOf(r)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

// WithReplay creates a new SSE connection and replays missed events if the
// Last-Event-ID header is present. Replay prerequisites, including the ID
// itself when the replayer implements ReplayIDValidator, are checked before
// the SSE response is committed, so an invalid request can still return a
// normal HTTP error.
//
// Use WithHub to register the connection before replaying. Broadcasts made
// during replay are then buffered instead of interleaving with replayed
// events.
func WithReplay(w http.ResponseWriter, r *http.Request, replayer Replayer, opts ...ReplayOption) (*SSE, error) {
	lastEventID := r.Header.Get(httpx.HeaderLastEventId)
	if err := validateReplayPrerequisites(replayer, lastEventID); err != nil {
		return nil, err
	}

	var options replayOptions
	for _, opt := range opts {
		opt(&options)
	}

	stream, err := New(w, r)
	if err != nil {
		return nil, err
	}

	if !registrarIsNil(options.registrar) {
		if err := options.registrar.RegisterWithReplay(r.Context(), stream, replayer, lastEventID); err != nil {
			_ = stream.Close()
			return nil, fmt.Errorf("sse: replay failed: %w", err)
		}
		return stream, nil
	}

	if lastEventID != "" {
		if _, err := replayer.Replay(lastEventID, stream.Send); err != nil {
			_ = stream.Close()
			return nil, fmt.Errorf("sse: replay failed: %w", err)
		}
	}

	return stream, nil
}
