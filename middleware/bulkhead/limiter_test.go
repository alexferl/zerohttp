package bulkhead

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alexferl/zerohttp/zhtest"
)

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not met before deadline")
}

func TestLimiter_AdmitsUpToLimit(t *testing.T) {
	l := newLimiter(2, 0)
	ctx := context.Background()

	admitted, waited := l.acquire(ctx, 0)
	zhtest.AssertTrue(t, admitted)
	zhtest.AssertFalse(t, waited)

	admitted, waited = l.acquire(ctx, 0)
	zhtest.AssertTrue(t, admitted)
	zhtest.AssertFalse(t, waited)

	admitted, waited = l.acquire(ctx, 0)
	zhtest.AssertFalse(t, admitted)
	zhtest.AssertFalse(t, waited)

	zhtest.AssertEqual(t, 2, l.InFlight())
	l.release()
	l.release()
	zhtest.AssertEqual(t, 0, l.InFlight())
}

func TestLimiter_QueueAndAdmit(t *testing.T) {
	l := newLimiter(1, 1)
	ctx := context.Background()

	admitted, _ := l.acquire(ctx, 0)
	zhtest.AssertTrue(t, admitted)

	admittedCh := make(chan bool, 1)
	waitedCh := make(chan bool, 1)
	go func() {
		ok, waited := l.acquire(ctx, time.Second)
		admittedCh <- ok
		waitedCh <- waited
	}()
	waitFor(t, func() bool { return l.Waiting() == 1 })

	l.release()

	select {
	case ok := <-admittedCh:
		zhtest.AssertTrue(t, ok)
	case <-time.After(time.Second):
		t.Fatal("queued request was not admitted")
	}
	zhtest.AssertTrue(t, <-waitedCh)
	zhtest.AssertEqual(t, 1, l.InFlight())
	l.release()
}

func TestLimiter_Timeout(t *testing.T) {
	l := newLimiter(1, 1)
	ctx := context.Background()

	admitted, _ := l.acquire(ctx, 0)
	zhtest.AssertTrue(t, admitted)

	start := time.Now()
	admitted, waited := l.acquire(ctx, 20*time.Millisecond)
	elapsed := time.Since(start)

	zhtest.AssertFalse(t, admitted)
	zhtest.AssertTrue(t, waited)
	zhtest.AssertTrue(t, elapsed >= 19*time.Millisecond)
	zhtest.AssertEqual(t, 0, l.Waiting())
	zhtest.AssertEqual(t, 1, l.InFlight())

	l.release()
}

func TestLimiter_ContextCanceled(t *testing.T) {
	l := newLimiter(1, 1)

	admitted, _ := l.acquire(context.Background(), 0)
	zhtest.AssertTrue(t, admitted)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()

	admitted, waited := l.acquire(ctx, 0)
	zhtest.AssertFalse(t, admitted)
	zhtest.AssertTrue(t, waited)
	zhtest.AssertEqual(t, 0, l.Waiting())
	zhtest.AssertEqual(t, 1, l.InFlight())

	l.release()
}

func TestLimiter_QueueFull(t *testing.T) {
	l := newLimiter(1, 1)
	ctx := context.Background()

	admitted, _ := l.acquire(ctx, 0)
	zhtest.AssertTrue(t, admitted)

	var wg sync.WaitGroup
	wg.Go(func() {
		ok, _ := l.acquire(ctx, time.Second)
		if ok {
			l.release()
		}
	})
	waitFor(t, func() bool { return l.Waiting() == 1 })

	admitted, waited := l.acquire(ctx, time.Second)
	zhtest.AssertFalse(t, admitted)
	zhtest.AssertFalse(t, waited)

	l.release()
	wg.Wait()
}

func TestLimiter_FIFO(t *testing.T) {
	l := newLimiter(1, 2)
	ctx := context.Background()

	admitted, _ := l.acquire(ctx, 0)
	zhtest.AssertTrue(t, admitted)

	first := make(chan struct{})
	second := make(chan struct{})
	holdFirst := make(chan struct{})

	go func() {
		ok, _ := l.acquire(ctx, 0)
		if ok {
			close(first)
			<-holdFirst
			l.release()
		}
	}()
	waitFor(t, func() bool { return l.Waiting() == 1 })

	go func() {
		ok, _ := l.acquire(ctx, 0)
		if ok {
			close(second)
			l.release()
		}
	}()
	waitFor(t, func() bool { return l.Waiting() == 2 })

	l.release()
	<-first

	select {
	case <-second:
		t.Fatal("second request was admitted before the first released its slot")
	default:
	}

	close(holdFirst)
	select {
	case <-second:
	case <-time.After(time.Second):
		t.Fatal("second request was not admitted")
	}
	zhtest.AssertEqual(t, 0, l.InFlight())
}

func TestLimiter_Accessors(t *testing.T) {
	l := newLimiter(3, 5)
	zhtest.AssertEqual(t, 3, l.Limit())
	zhtest.AssertEqual(t, 0, l.InFlight())
	zhtest.AssertEqual(t, 0, l.Waiting())
}

func TestRegistry_LRU(t *testing.T) {
	reg := newRegistry(normalizeConfig(Config{MaxKeys: 2}))

	a := reg.get("a")
	b := reg.get("b")
	zhtest.AssertEqual(t, 2, reg.len())

	_ = reg.get("a")
	_ = reg.get("c")
	zhtest.AssertEqual(t, 2, reg.len())

	// "b" was the least recently used and should have been evicted.
	newB := reg.get("b")
	zhtest.AssertTrue(t, newB != b)

	// Adding "b" evicted "a", which was the next least recently used.
	newA := reg.get("a")
	zhtest.AssertTrue(t, newA != a)
}

func TestRegistry_Isolation(t *testing.T) {
	reg := newRegistry(normalizeConfig(Config{Limit: 1}))

	a := reg.get("a")
	b := reg.get("b")

	admitted, _ := a.acquire(context.Background(), 0)
	zhtest.AssertTrue(t, admitted)

	admitted, _ = b.acquire(context.Background(), 0)
	zhtest.AssertTrue(t, admitted)

	a.release()
	b.release()
}
