package sse

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/httpx"
	"go.zerohttp.dev/zerohttp/v2/zhtest"
)

func TestMemoryReplayer(t *testing.T) {
	t.Run("stores and replays events", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)

		// Store some events
		replay.Store(Event{Name: "test1", Data: []byte("data1")})
		replay.Store(Event{Name: "test2", Data: []byte("data2")})
		replay.Store(Event{Name: "test3", Data: []byte("data3")})

		// Replay from event 1
		var replayed []Event
		count, err := replay.Replay("1", func(e Event) error {
			replayed = append(replayed, e)
			return nil
		})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 2, count)
		zhtest.AssertEqual(t, 2, len(replayed))
	})

	t.Run("respects max events limit", func(t *testing.T) {
		replay := NewMemoryReplayer(2, 0)

		replay.Store(Event{Data: []byte("data1")})
		replay.Store(Event{Data: []byte("data2")})
		replay.Store(Event{Data: []byte("data3")}) // Should evict data1

		count, _ := replay.Replay("", func(e Event) error {
			return nil
		})
		zhtest.AssertEqual(t, 2, count)
	})

	t.Run("respects TTL", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 50*time.Millisecond)

		replay.Store(Event{Data: []byte("old")})
		time.Sleep(100 * time.Millisecond)
		replay.Store(Event{Data: []byte("new")})

		count, _ := replay.Replay("", func(e Event) error {
			return nil
		})
		zhtest.AssertEqual(t, 1, count)
	})

	t.Run("enforces TTL on replay without a later store", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 50*time.Millisecond)

		replay.Store(Event{Data: []byte("expired")})
		time.Sleep(100 * time.Millisecond)

		// No Store call after the event expired: Replay itself must enforce
		// the TTL instead of returning the stale event.
		count, err := replay.Replay("", func(Event) error {
			t.Fatal("expired event was replayed")
			return nil
		})
		zhtest.AssertNoError(t, err)
		zhtest.AssertEqual(t, 0, count)
	})

	t.Run("auto-assigns IDs", func(t *testing.T) {
		replay := NewMemoryReplayer(100, 0)

		event := Event{Data: []byte("test")}
		returnedEvent := replay.Store(event)

		// Check that returned event has ID assigned
		zhtest.AssertNotEmpty(t, returnedEvent.ID)

		// Check that ID is accessible immediately without replay
		zhtest.AssertEqual(t, "1", returnedEvent.ID)

		// Also verify it's stored correctly
		var replayed Event
		_, _ = replay.Replay("", func(e Event) error {
			replayed = e
			return nil
		})
		zhtest.AssertNotEmpty(t, replayed.ID)
		zhtest.AssertEqual(t, returnedEvent.ID, replayed.ID)
	})
}

func TestWithReplay(t *testing.T) {
	t.Run("creates stream without replay when no header", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		replay := NewMemoryReplayer(100, 0)

		stream, err := WithReplay(w, r, replay)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		// Should not replay anything
	})

	t.Run("replays events when Last-Event-ID present", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		replay := NewMemoryReplayer(100, 0)

		replay.Store(Event{Data: []byte("event1")})
		replay.Store(Event{Data: []byte("event2")})

		stream, err := WithReplay(w, r, replay)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()

		zhtest.AssertWith(t, w).
			BodyContains("event1").
			BodyContains("event2")
	})

	t.Run("returns error for invalid Last-Event-ID", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "not-a-number")
		replay := NewMemoryReplayer(100, 0)

		_, err := WithReplay(w, r, replay)
		zhtest.AssertError(t, err)
	})

	t.Run("returns error when Last-Event-ID present but replayer is nil", func(t *testing.T) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "1")

		_, err := WithReplay(w, r, nil)
		zhtest.AssertError(t, err)
		zhtest.AssertTrue(t, strings.Contains(err.Error(), "no replayer configured"))
	})
}

// commitWriter records whether an SSE response committed any bytes.
type commitWriter struct {
	header    http.Header
	committed bool
	body      strings.Builder
}

func (w *commitWriter) Header() http.Header { return w.header }

func (w *commitWriter) WriteHeader(int) { w.committed = true }

func (w *commitWriter) Write(p []byte) (int, error) {
	w.committed = true
	return w.body.Write(p)
}

func (w *commitWriter) Flush() {}

func TestWithReplay_PreflightBeforeCommit(t *testing.T) {
	t.Run("invalid Last-Event-ID does not commit", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "not-a-number")
		replay := NewMemoryReplayer(100, 0)

		_, err := WithReplay(w, r, replay)
		zhtest.AssertError(t, err)
		zhtest.AssertFalse(t, w.committed)
		zhtest.AssertEqual(t, "", w.body.String())
	})

	t.Run("missing replayer does not commit", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "1")

		_, err := WithReplay(w, r, nil)
		zhtest.AssertError(t, err)
		zhtest.AssertFalse(t, w.committed)
		zhtest.AssertEqual(t, "", w.body.String())
	})

	t.Run("valid replay commits and writes events", func(t *testing.T) {
		w := &commitWriter{header: make(http.Header)}
		r := httptest.NewRequest(http.MethodGet, "/sse", nil)
		r.Header.Set(httpx.HeaderLastEventId, "0")
		replay := NewMemoryReplayer(100, 0)
		replay.Store(Event{Data: []byte("event1")})

		stream, err := WithReplay(w, r, replay)
		zhtest.AssertNoError(t, err)
		defer func() { _ = stream.Close() }()
		zhtest.AssertTrue(t, w.committed)
		zhtest.AssertTrue(t, strings.Contains(w.body.String(), "event1"))
	})
}

func TestWithReplay_WithHubRegistersBeforeReplay(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	r.Header.Set(httpx.HeaderLastEventId, "0")
	replay := NewMemoryReplayer(100, 0)
	replay.Store(Event{Data: []byte("event1")})

	stream, err := WithReplay(w, r, replay, WithHub(hub))
	zhtest.AssertNoError(t, err)
	defer func() { _ = stream.Close() }()
	defer hub.Unregister(context.Background(), stream)

	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	zhtest.AssertWith(t, w).BodyContains("event1")
}

type registrarWrapper struct {
	hub *Hub
}

func (w registrarWrapper) RegisterWithReplay(ctx context.Context, conn Connection, replayer Replayer, afterID string) error {
	return w.hub.RegisterWithReplay(ctx, conn, replayer, afterID)
}

func TestWithReplay_CustomRegistrar(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	r.Header.Set(httpx.HeaderLastEventId, "0")
	replay := NewMemoryReplayer(100, 0)
	replay.Store(Event{Data: []byte("event1")})

	stream, err := WithReplay(w, r, replay, WithHub(registrarWrapper{hub: hub}))
	zhtest.AssertNoError(t, err)
	defer func() { _ = stream.Close() }()
	defer hub.Unregister(context.Background(), stream)

	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
	zhtest.AssertWith(t, w).BodyContains("event1")
}

func TestWithReplay_TypedNilHubDoesNotRegister(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	replay := NewMemoryReplayer(100, 0)

	var hub *Hub
	stream, err := WithReplay(w, r, replay, WithHub(hub))
	zhtest.AssertNoError(t, err)
	_ = stream.Close()
}

type broadcastDuringReplay struct {
	*MemoryReplayer
	hub       *Hub
	broadcast []Event
}

func (r *broadcastDuringReplay) Replay(afterID string, send func(Event) error) (int, error) {
	for _, event := range r.broadcast {
		r.hub.Broadcast(context.Background(), event)
	}
	return r.MemoryReplayer.Replay(afterID, send)
}

func TestHub_RegisterWithReplayBuffersAndDeduplicates(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)
	defer hub.Unregister(context.Background(), stream)
	defer func() { _ = stream.Close() }()

	memory := NewMemoryReplayer(100, 0)
	replay := &broadcastDuringReplay{
		MemoryReplayer: memory,
		hub:            hub,
		broadcast: []Event{
			{ID: "1", Data: []byte("replayed")}, // duplicates the stored event
			{ID: "", Data: []byte("live")},      // arrives only through the broadcast
		},
	}
	memory.Store(Event{Data: []byte("replayed")})

	err = hub.RegisterWithReplay(context.Background(), stream, replay, "0")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())

	body := w.Body.String()
	if got := strings.Count(body, "data: replayed"); got != 1 {
		t.Errorf("replayed event count = %d, want 1\nbody: %s", got, body)
	}
	if got := strings.Count(body, "data: live"); got != 1 {
		t.Errorf("live event count = %d, want 1\nbody: %s", got, body)
	}
}

func TestHub_RegisterWithReplayConcurrentBroadcasts(t *testing.T) {
	const events = 100

	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)
	defer hub.Unregister(context.Background(), stream)
	defer func() { _ = stream.Close() }()

	memory := NewMemoryReplayer(1000, 0)

	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range events {
			event := memory.Store(Event{Data: []byte(fmt.Sprintf("event-%d", i))})
			hub.Broadcast(context.Background(), event)
		}
	})

	// Broadcasts race with registration, replay, and flush. Each stored event
	// must reach the client exactly once: replayed if stored before the replay
	// snapshot, or flushed from the held buffer otherwise.
	err = hub.RegisterWithReplay(context.Background(), stream, memory, "0")
	zhtest.AssertNoError(t, err)
	wg.Wait()

	body := w.Body.String()
	for i := range events {
		marker := fmt.Sprintf("data: event-%d\n", i)
		if got := strings.Count(body, marker); got != 1 {
			t.Errorf("event %d delivered %d times, want 1\nbody: %s", i, got, body)
		}
	}
}

func TestHub_RegisterWithReplayEmptyIDRegisters(t *testing.T) {
	hub := NewHub()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	stream, err := New(w, r)
	zhtest.AssertNoError(t, err)
	defer hub.Unregister(context.Background(), stream)
	defer func() { _ = stream.Close() }()

	err = hub.RegisterWithReplay(context.Background(), stream, nil, "")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())
}

func TestMemoryReplayer_ClonesEventData(t *testing.T) {
	replay := NewMemoryReplayer(100, 0)
	data := []byte("original")
	replay.Store(Event{Data: data})
	data[0] = 'X'

	var got Event
	_, err := replay.Replay("", func(e Event) error {
		got = e
		return nil
	})
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "original", string(got.Data))
}

func TestMemoryReplayer_ReplayIsolatedFromCallbackMutation(t *testing.T) {
	replay := NewMemoryReplayer(100, 0)
	replay.Store(Event{Data: []byte("original")})

	_, err := replay.Replay("", func(e Event) error {
		e.Data[0] = 'X'
		return nil
	})
	zhtest.AssertNoError(t, err)

	var got Event
	_, err = replay.Replay("", func(e Event) error {
		got = e
		return nil
	})
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, "original", string(got.Data))
}

// blockingReplayer blocks inside Replay until released, so broadcasts made
// during the replay are held.
type blockingReplayer struct {
	started chan struct{}
	release chan struct{}
}

func (r *blockingReplayer) Store(event Event) Event { return event }

func (r *blockingReplayer) Replay(string, func(Event) error) (int, error) {
	close(r.started)
	<-r.release
	return 0, nil
}

func TestHub_BroadcastClonesHeldEventData(t *testing.T) {
	hub := NewHub()
	conn := newRecordingConnection()
	replayer := &blockingReplayer{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}

	done := make(chan error, 1)
	go func() {
		done <- hub.RegisterWithReplay(context.Background(), conn, replayer, "1")
	}()

	<-replayer.started
	data := []byte("original")
	hub.Broadcast(context.Background(), Event{Data: data})
	data[0] = 'X'
	close(replayer.release)
	zhtest.AssertNoError(t, <-done)

	events := conn.received()
	zhtest.AssertEqual(t, 1, len(events))
	zhtest.AssertEqual(t, "original", string(events[0].Data))
}

func TestHub_ZeroValueRegisterWithReplay(t *testing.T) {
	var hub Hub
	conn := newRecordingConnection()
	err := hub.RegisterWithReplay(context.Background(), conn, nil, "")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 1, hub.ConnectionCount())

	conn2 := newRecordingConnection()
	err = hub.RegisterWithReplay(context.Background(), conn2, NewMemoryReplayer(10, 0), "0")
	zhtest.AssertNoError(t, err)
	zhtest.AssertEqual(t, 2, hub.ConnectionCount())
}
