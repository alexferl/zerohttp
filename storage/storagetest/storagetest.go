// Package storagetest provides a conformance suite for storage backends.
//
// Implementations of [storage.Storage], [storage.Locker], and
// [storage.Inspector] can run the matching suite against a fresh instance:
//
//	func TestStorage(t *testing.T) {
//	    storagetest.RunAll(t, func(t *testing.T) storage.Storage {
//	        return NewStorage(...)
//	    })
//	}
//
// [Run] covers Get, Set, Delete, TTL expiry, copy semantics, and concurrent
// access. [RunLocker] covers lock acquisition, lease ownership, expiry, and
// concurrent acquisition. [RunInspector] covers TTL introspection. [RunAll]
// runs every suite and therefore requires the storage to implement all three
// interfaces.
//
// Backends with a simulated clock may implement [Advance] so expiry tests move
// the clock instead of waiting in real time.
//
// Each suite obtains a fresh store from the factory for every subtest and
// closes it when the subtest ends.
package storagetest

import (
	"bytes"
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"go.zerohttp.dev/zerohttp/v2/storage"
)

// Factory returns a new, empty storage instance for a single test. The suite
// closes the instance when the test ends. The factory must return a distinct
// instance on every call.
type Factory func(t *testing.T) storage.Storage

// Advance is an optional interface for test stores backed by a controllable
// clock, such as a simulated backend. When a store implements it, expiry tests
// advance the clock instead of waiting in real time. The wrapper must forward
// the storage methods and pass the same instance to Advance.
//
//	type testStore struct {
//	    *Storage
//	    server *miniredis.Miniredis
//	}
//
//	func (s *testStore) Advance(d time.Duration) { s.server.FastForward(d) }
type Advance interface {
	// Advance moves the backend clock forward by d. Keys whose TTL or lock
	// lease has elapsed must be treated as expired on the next access.
	Advance(d time.Duration)
}

// TestTTL is the TTL used by expiry tests. It is short enough to keep the
// suite fast and long enough for scheduling jitter.
const TestTTL = 100 * time.Millisecond

// expiryWait bounds how long an expiry test waits for a backend to report a
// key as gone. Lazy backends expire a key on the next access. Stores that
// implement [Advance] get a shorter bound because no real time needs to pass.
const (
	expiryWait   = 5 * time.Second
	advancedWait = time.Second
)

// Run runs the base [storage.Storage] conformance suite.
func Run(t *testing.T, newStore Factory) {
	t.Helper()

	t.Run("Get missing key", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()

		val, ok, err := s.Get(ctx, "missing")
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if ok {
			t.Fatalf("Get() ok = true, want false")
		}
		if val != nil {
			t.Fatalf("Get() value = %v, want nil", val)
		}
	})

	t.Run("Set and Get", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()
		want := []byte{0x00, 0x01, 0xfe, 0xff}

		mustSet(t, s, ctx, "binary", want, 0)
		got := mustGet(t, s, ctx, "binary")
		if !bytes.Equal(want, got) {
			t.Fatalf("Get() = %v, want %v", got, want)
		}
	})

	t.Run("Set overwrites", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()

		mustSet(t, s, ctx, "key", []byte("first"), 0)
		mustSet(t, s, ctx, "key", []byte("second"), 0)
		if got := mustGet(t, s, ctx, "key"); string(got) != "second" {
			t.Fatalf("Get() = %q, want %q", got, "second")
		}
	})

	t.Run("Delete", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()

		mustSet(t, s, ctx, "key", []byte("value"), 0)
		if err := s.Delete(ctx, "key"); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}

		_, ok, err := s.Get(ctx, "key")
		if err != nil {
			t.Fatalf("Get() error = %v", err)
		}
		if ok {
			t.Fatal("Get() found a deleted key")
		}

		if err := s.Delete(ctx, "key"); err != nil {
			t.Fatalf("Delete() of a missing key error = %v", err)
		}
	})

	t.Run("TTL expiry", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()

		mustSet(t, s, ctx, "expiring", []byte("value"), TestTTL)
		if got := mustGet(t, s, ctx, "expiring"); string(got) != "value" {
			t.Fatalf("Get() before expiry = %q, want %q", got, "value")
		}
		advanced := advanceClock(t, s, 2*TestTTL)
		waitForMissing(t, s, ctx, "expiring", expiryTimeout(advanced))
	})

	t.Run("Zero TTL persists", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()

		mustSet(t, s, ctx, "persistent", []byte("value"), 0)
		if !advanceClock(t, s, 2*TestTTL) {
			time.Sleep(2 * TestTTL)
		}
		if got := mustGet(t, s, ctx, "persistent"); string(got) != "value" {
			t.Fatalf("Get() = %q, want %q", got, "value")
		}
	})

	t.Run("Set copies its input", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()
		val := []byte("original")

		mustSet(t, s, ctx, "copy-input", val, 0)
		copy(val, "changed!")
		if got := mustGet(t, s, ctx, "copy-input"); string(got) != "original" {
			t.Fatalf("Get() = %q after mutating Set input, want %q", got, "original")
		}
	})

	t.Run("Get returns a copy", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()

		mustSet(t, s, ctx, "copy-output", []byte("original"), 0)
		got := mustGet(t, s, ctx, "copy-output")
		copy(got, "changed!")
		if again := mustGet(t, s, ctx, "copy-output"); string(again) != "original" {
			t.Fatalf("Get() = %q after mutating a previous result, want %q", again, "original")
		}
	})

	t.Run("Concurrent access", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		ctx := context.Background()

		const workers = 8
		const iterations = 50

		var wg sync.WaitGroup
		for worker := range workers {
			wg.Go(func() {
				for i := range iterations {
					key := "concurrent/" + strconv.Itoa(worker) + "/" + strconv.Itoa(i)
					val := []byte("value")
					if err := s.Set(ctx, key, val, 0); err != nil {
						t.Errorf("Set(%q) error = %v", key, err)
						return
					}
					got, ok, err := s.Get(ctx, key)
					if err != nil {
						t.Errorf("Get(%q) error = %v", key, err)
						return
					}
					if !ok || !bytes.Equal(got, val) {
						t.Errorf("Get(%q) = %q, %v; want %q, true", key, got, ok, val)
						return
					}
					if err := s.Delete(ctx, key); err != nil {
						t.Errorf("Delete(%q) error = %v", key, err)
						return
					}
				}
			})
		}
		wg.Wait()
	})
}

// RunLocker runs the [storage.Locker] conformance suite. The store returned by
// newStore must implement storage.Locker.
func RunLocker(t *testing.T, newStore Factory) {
	t.Helper()

	t.Run("Lock acquires exclusively", func(t *testing.T) {
		s := lockerStore(t, newStore)
		ctx := context.Background()

		token, ok, err := s.Lock(ctx, "lock", time.Second)
		if err != nil {
			t.Fatalf("Lock() error = %v", err)
		}
		if !ok || token == "" {
			t.Fatalf("Lock() = %q, %v; want a token and true", token, ok)
		}
		t.Cleanup(func() {
			if err := s.Unlock(ctx, "lock", token); err != nil {
				t.Errorf("Unlock() cleanup error = %v", err)
			}
		})

		token2, ok, err := s.Lock(ctx, "lock", time.Second)
		if err != nil {
			t.Fatalf("second Lock() error = %v", err)
		}
		if ok || token2 != "" {
			t.Fatalf("second Lock() = %q, %v; want no token and false", token2, ok)
		}
	})

	t.Run("Unlock requires the token", func(t *testing.T) {
		s := lockerStore(t, newStore)
		ctx := context.Background()

		token, ok, err := s.Lock(ctx, "lock", time.Second)
		if err != nil || !ok {
			t.Fatalf("Lock() = %q, %v, %v", token, ok, err)
		}
		t.Cleanup(func() {
			if err := s.Unlock(ctx, "lock", token); err != nil {
				t.Errorf("Unlock() cleanup error = %v", err)
			}
		})

		if err := s.Unlock(ctx, "lock", "not-"+token); !errors.Is(err, storage.ErrLockNotHeld) {
			t.Fatalf("Unlock() with a stale token error = %v, want ErrLockNotHeld", err)
		}

		if _, ok, err := s.Lock(ctx, "lock", time.Second); err != nil || ok {
			t.Fatalf("Lock() after a failed Unlock = %v, %v; want false, nil", ok, err)
		}
	})

	t.Run("Unlock releases the lease", func(t *testing.T) {
		s := lockerStore(t, newStore)
		ctx := context.Background()

		token, ok, err := s.Lock(ctx, "lock", time.Second)
		if err != nil || !ok {
			t.Fatalf("Lock() = %q, %v, %v", token, ok, err)
		}
		if err := s.Unlock(ctx, "lock", token); err != nil {
			t.Fatalf("Unlock() error = %v", err)
		}
		if err := s.Unlock(ctx, "lock", token); !errors.Is(err, storage.ErrLockNotHeld) {
			t.Fatalf("second Unlock() error = %v, want ErrLockNotHeld", err)
		}

		token2, ok, err := s.Lock(ctx, "lock", time.Second)
		if err != nil || !ok {
			t.Fatalf("Lock() after release = %q, %v, %v", token2, ok, err)
		}
		if err := s.Unlock(ctx, "lock", token2); err != nil {
			t.Fatalf("Unlock() error = %v", err)
		}
	})

	t.Run("Expired lease cannot be released by its old holder", func(t *testing.T) {
		s := lockerStore(t, newStore)
		ctx := context.Background()

		oldToken, ok, err := s.Lock(ctx, "lease", TestTTL)
		if err != nil || !ok {
			t.Fatalf("Lock() = %q, %v, %v", oldToken, ok, err)
		}

		advanced := advanceClock(t, s, 2*TestTTL)
		wait := expiryTimeout(advanced)
		var newToken storage.LockToken
		deadline := time.Now().Add(wait)
		for {
			newToken, ok, err = s.Lock(ctx, "lease", time.Minute)
			if err != nil {
				t.Fatalf("Lock() after expiry error = %v", err)
			}
			if ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("lease was not released after %s", wait)
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Cleanup(func() {
			if err := s.Unlock(ctx, "lease", newToken); err != nil {
				t.Errorf("Unlock() cleanup error = %v", err)
			}
		})

		if err := s.Unlock(ctx, "lease", oldToken); !errors.Is(err, storage.ErrLockNotHeld) {
			t.Fatalf("old holder Unlock() error = %v, want ErrLockNotHeld", err)
		}
		if _, ok, err := s.Lock(ctx, "lease", time.Second); err != nil || ok {
			t.Fatalf("new lease was released by the old holder: %v, %v", ok, err)
		}
	})

	t.Run("Concurrent acquisition", func(t *testing.T) {
		s := lockerStore(t, newStore)
		ctx := context.Background()

		const contenders = 16

		var wg sync.WaitGroup
		var mu sync.Mutex
		var tokens []storage.LockToken
		var lockErrors []error

		for range contenders {
			wg.Go(func() {
				token, ok, err := s.Lock(ctx, "contended", time.Minute)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					lockErrors = append(lockErrors, err)
				}
				if ok {
					tokens = append(tokens, token)
				}
			})
		}
		wg.Wait()

		if len(lockErrors) > 0 {
			t.Fatalf("Lock() errors = %v", lockErrors)
		}
		if len(tokens) != 1 {
			t.Fatalf("acquired %d locks, want exactly 1", len(tokens))
		}
		if err := s.Unlock(ctx, "contended", tokens[0]); err != nil {
			t.Fatalf("Unlock() error = %v", err)
		}
	})
}

// RunInspector runs the [storage.Inspector] conformance suite. The store
// returned by newStore must implement storage.Inspector.
func RunInspector(t *testing.T, newStore Factory) {
	t.Helper()

	t.Run("TTL of a missing key", func(t *testing.T) {
		inspector := inspectorStore(t, newStore)
		ctx := context.Background()

		ttl, err := inspector.TTL(ctx, "missing")
		if err != nil {
			t.Fatalf("TTL() error = %v", err)
		}
		if ttl != 0 {
			t.Fatalf("TTL() = %s, want 0", ttl)
		}
	})

	t.Run("TTL of a persistent key", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		inspector := asInspector(t, s)
		ctx := context.Background()

		mustSet(t, s, ctx, "persistent", []byte("value"), 0)
		ttl, err := inspector.TTL(ctx, "persistent")
		if err != nil {
			t.Fatalf("TTL() error = %v", err)
		}
		if ttl != 0 {
			t.Fatalf("TTL() = %s, want 0", ttl)
		}
	})

	t.Run("TTL of an expiring key", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		inspector := asInspector(t, s)
		ctx := context.Background()

		mustSet(t, s, ctx, "expiring", []byte("value"), time.Minute)
		ttl, err := inspector.TTL(ctx, "expiring")
		if err != nil {
			t.Fatalf("TTL() error = %v", err)
		}
		// Backends may round up to their time resolution.
		if ttl <= 0 || ttl > 2*time.Minute {
			t.Fatalf("TTL() = %s, want a positive duration near 1m", ttl)
		}
	})

	t.Run("TTL after expiry", func(t *testing.T) {
		s := newStoreFor(t, newStore)
		inspector := asInspector(t, s)
		ctx := context.Background()

		mustSet(t, s, ctx, "expiring", []byte("value"), TestTTL)
		advanced := advanceClock(t, s, 2*TestTTL)
		waitForMissing(t, s, ctx, "expiring", expiryTimeout(advanced))
		ttl, err := inspector.TTL(ctx, "expiring")
		if err != nil {
			t.Fatalf("TTL() error = %v", err)
		}
		if ttl != 0 {
			t.Fatalf("TTL() = %s, want 0", ttl)
		}
	})
}

// RunAll runs the base, Locker, and Inspector suites. The store returned by
// newStore must implement all three interfaces.
func RunAll(t *testing.T, newStore Factory) {
	t.Helper()
	Run(t, newStore)
	RunLocker(t, newStore)
	RunInspector(t, newStore)
}

func newStoreFor(t *testing.T, newStore Factory) storage.Storage {
	t.Helper()

	s := newStore(t)
	if s == nil {
		t.Fatal("factory returned nil storage")
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return s
}

func lockerStore(t *testing.T, newStore Factory) storage.Locker {
	t.Helper()

	s := newStoreFor(t, newStore)
	locker, ok := s.(storage.Locker)
	if !ok {
		t.Fatalf("%T does not implement storage.Locker", s)
	}
	return locker
}

func inspectorStore(t *testing.T, newStore Factory) storage.Inspector {
	t.Helper()

	s := newStoreFor(t, newStore)
	return asInspector(t, s)
}

func asInspector(t *testing.T, s storage.Storage) storage.Inspector {
	t.Helper()

	inspector, ok := s.(storage.Inspector)
	if !ok {
		t.Fatalf("%T does not implement storage.Inspector", s)
	}
	return inspector
}

func mustSet(t *testing.T, s storage.Storage, ctx context.Context, key string, val []byte, ttl time.Duration) {
	t.Helper()
	if err := s.Set(ctx, key, val, ttl); err != nil {
		t.Fatalf("Set(%q) error = %v", key, err)
	}
}

func mustGet(t *testing.T, s storage.Storage, ctx context.Context, key string) []byte {
	t.Helper()
	val, ok, err := s.Get(ctx, key)
	if err != nil {
		t.Fatalf("Get(%q) error = %v", key, err)
	}
	if !ok {
		t.Fatalf("Get(%q) ok = false, want true", key)
	}
	return val
}

func waitForMissing(t *testing.T, s storage.Storage, ctx context.Context, key string, wait time.Duration) {
	t.Helper()
	deadline := time.Now().Add(wait)
	for {
		_, ok, err := s.Get(ctx, key)
		if err != nil {
			t.Fatalf("Get(%q) error = %v", key, err)
		}
		if !ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("key %q was still present after %s", key, wait)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// advanceClock advances a controllable backend clock, if the value has one.
func advanceClock(t *testing.T, v any, d time.Duration) bool {
	t.Helper()
	if advancer, ok := v.(Advance); ok {
		advancer.Advance(d)
		return true
	}
	return false
}

func expiryTimeout(advanced bool) time.Duration {
	if advanced {
		return advancedWait
	}
	return expiryWait
}
