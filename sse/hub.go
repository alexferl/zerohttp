package sse

import (
	"context"
	"sync"
	"time"
)

// DefaultWriteTimeout is the default per-connection write deadline used by
// Hub.Broadcast and Hub.BroadcastTo. A client that cannot accept an event
// within this duration is treated as failed and unregistered.
const DefaultWriteTimeout = 10 * time.Second

// Broadcaster is the interface for SSE broadcast hubs.
// The built-in Hub satisfies this interface, and users can provide
// their own implementations (e.g. backed by Redis) for cross-instance broadcast.
type Broadcaster interface {
	Register(ctx context.Context, s *SSE)
	Unregister(ctx context.Context, s *SSE)
	Subscribe(ctx context.Context, s *SSE, topic string)
	Unsubscribe(ctx context.Context, s *SSE, topic string)
	Broadcast(ctx context.Context, event Event)
	BroadcastTo(ctx context.Context, topic string, event Event)
	ConnectionCount() int
	TopicCount(topic string) int
}

// Ensure Hub implements Broadcaster
var _ Broadcaster = (*Hub)(nil)

// Hub manages multiple SSE connections for broadcasting.
type Hub struct {
	connections   map[*SSE]struct{}
	topics        map[string]map[*SSE]struct{}
	held          map[*SSE][]Event // connections catching up during replay
	mu            sync.RWMutex
	OnBroadcast   func(event Event)
	OnBroadcastTo func(topic string, event Event)
	// OnUnregister, if set, is called after a connection is removed from the
	// hub. It runs for explicit Unregister calls and for connections removed
	// after a failed broadcast. Set it before registering connections.
	OnUnregister func(s *SSE)

	// WriteTimeout bounds each per-connection write during Broadcast and
	// BroadcastTo. Without it, one slow client with a full TCP send buffer
	// can block the broadcast loop and stall every other subscriber.
	// Zero disables the deadline; NewHub sets DefaultWriteTimeout.
	WriteTimeout time.Duration
}

// NewHub creates a new SSE broadcast hub.
func NewHub() *Hub {
	return &Hub{
		connections:  make(map[*SSE]struct{}),
		topics:       make(map[string]map[*SSE]struct{}),
		held:         make(map[*SSE][]Event),
		WriteTimeout: DefaultWriteTimeout,
	}
}

// send delivers an event to a connection, bounded by WriteTimeout.
func (h *Hub) send(conn *SSE, event Event) error {
	if h.WriteTimeout <= 0 {
		return conn.Send(event)
	}
	return conn.sendWithWriteTimeout(event, h.WriteTimeout)
}

// Register adds an SSE connection to the hub.
func (h *Hub) Register(_ context.Context, s *SSE) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.connections[s] = struct{}{}
}

// Unregister removes an SSE connection from the hub.
func (h *Hub) Unregister(_ context.Context, s *SSE) {
	h.mu.Lock()
	delete(h.connections, s)
	delete(h.held, s)
	for topic, subs := range h.topics {
		delete(subs, s)
		if len(subs) == 0 {
			delete(h.topics, topic)
		}
	}
	onUnregister := h.OnUnregister
	h.mu.Unlock()

	if onUnregister != nil {
		onUnregister(s)
	}
}

// RegisterWithReplay registers s with the hub and replays events after afterID
// before live broadcast delivery starts. Broadcasts made during the replay are
// buffered and flushed afterwards, and events whose IDs were already replayed
// are skipped. With an empty afterID it is equivalent to Register.
//
// On error the connection is unregistered and the caller should close s.
func (h *Hub) RegisterWithReplay(ctx context.Context, s *SSE, replayer Replayer, afterID string) error {
	if err := validateReplayPrerequisites(replayer, afterID); err != nil {
		return err
	}
	return h.registerWithReplay(ctx, s, replayer, afterID)
}

func (h *Hub) registerWithReplay(ctx context.Context, s *SSE, replayer Replayer, afterID string) error {
	if afterID == "" {
		h.Register(ctx, s)
		return nil
	}

	h.mu.Lock()
	if h.held == nil {
		h.held = make(map[*SSE][]Event)
	}
	h.connections[s] = struct{}{}
	h.held[s] = nil
	h.mu.Unlock()

	replayed := make(map[string]struct{})
	_, err := replayer.Replay(afterID, func(event Event) error {
		if event.ID != "" {
			replayed[event.ID] = struct{}{}
		}
		return s.Send(event)
	})
	if err != nil {
		h.Unregister(ctx, s)
		return err
	}
	if err := h.flushHeld(s, replayed); err != nil {
		h.Unregister(ctx, s)
		return err
	}
	return nil
}

// flushHeld sends buffered broadcasts until the connection is no longer held.
// Events with a replayed ID are skipped so a broadcast that raced with the
// replay does not deliver the same event twice.
func (h *Hub) flushHeld(s *SSE, replayed map[string]struct{}) error {
	for {
		h.mu.Lock()
		events, ok := h.held[s]
		if !ok {
			h.mu.Unlock()
			return nil
		}
		if len(events) == 0 {
			delete(h.held, s)
			h.mu.Unlock()
			return nil
		}
		h.held[s] = nil
		h.mu.Unlock()

		for _, event := range events {
			if _, seen := replayed[event.ID]; seen && event.ID != "" {
				continue
			}
			if err := h.send(s, event); err != nil {
				return err
			}
		}
	}
}

// Subscribe adds an SSE connection to a topic.
func (h *Hub) Subscribe(_ context.Context, s *SSE, topic string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.topics[topic] == nil {
		h.topics[topic] = make(map[*SSE]struct{})
	}
	h.topics[topic][s] = struct{}{}
}

// Unsubscribe removes an SSE connection from a topic.
func (h *Hub) Unsubscribe(_ context.Context, s *SSE, topic string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if subs, ok := h.topics[topic]; ok {
		delete(subs, s)
		if len(subs) == 0 {
			delete(h.topics, topic)
		}
	}
}

// defaultBroadcastConcurrency bounds how many connections are written to in
// parallel during a broadcast. A blocked write occupies one worker, so a small
// number of slow clients cannot delay every other subscriber.
const defaultBroadcastConcurrency = 64

// Broadcast sends an event to all registered connections.
// Connections are written to concurrently in bounded parallel workers, so a
// slow client does not delay the rest. Connections that fail to receive the
// event are automatically unregistered.
func (h *Hub) Broadcast(ctx context.Context, event Event) {
	if h.OnBroadcast != nil {
		h.OnBroadcast(event)
	}

	h.mu.RLock()
	connections := make([]*SSE, 0, len(h.connections))
	for conn := range h.connections {
		connections = append(connections, conn)
	}
	h.mu.RUnlock()

	h.deliver(ctx, connections, event)
}

// BroadcastTo sends an event to all connections subscribed to a topic.
// Connections are written to concurrently in bounded parallel workers, so a
// slow client does not delay the rest. Connections that fail to receive the
// event are automatically unregistered.
func (h *Hub) BroadcastTo(ctx context.Context, topic string, event Event) {
	if h.OnBroadcastTo != nil {
		h.OnBroadcastTo(topic, event)
	}

	h.mu.RLock()
	var connections []*SSE
	if subs, ok := h.topics[topic]; ok {
		connections = make([]*SSE, 0, len(subs))
		for conn := range subs {
			connections = append(connections, conn)
		}
	}
	h.mu.RUnlock()

	h.deliver(ctx, connections, event)
}

// deliver sends event to connections using a bounded worker pool. Each write
// is bounded by WriteTimeout, so one slow client occupies one worker instead
// of delaying every subscriber behind it.
func (h *Hub) deliver(ctx context.Context, connections []*SSE, event Event) {
	if len(connections) == 0 {
		return
	}

	// Connections catching up during replay buffer broadcasts instead of
	// receiving them, so replay and live delivery cannot interleave.
	h.mu.Lock()
	live := make([]*SSE, 0, len(connections))
	for _, conn := range connections {
		if held, ok := h.held[conn]; ok {
			h.held[conn] = append(held, event)
			continue
		}
		live = append(live, conn)
	}
	h.mu.Unlock()
	connections = live
	if len(connections) == 0 {
		return
	}

	workers := min(len(connections), defaultBroadcastConcurrency)
	jobs := make(chan *SSE)
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed []*SSE
	)

	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for conn := range jobs {
				if err := h.send(conn, event); err != nil {
					mu.Lock()
					failed = append(failed, conn)
					mu.Unlock()
				}
			}
		}()
	}

	for _, conn := range connections {
		jobs <- conn
	}
	close(jobs)
	wg.Wait()

	// Unregister failed connections
	for _, conn := range failed {
		h.Unregister(ctx, conn)
		_ = conn.Close()
	}
}

// ConnectionCount returns the number of registered connections.
func (h *Hub) ConnectionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.connections)
}

// TopicCount returns the number of connections subscribed to a topic.
func (h *Hub) TopicCount(topic string) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.topics[topic])
}
