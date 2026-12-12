package singleflight

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGroup_Do(t *testing.T) {
	var group Group[string]

	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	const n = 8
	values := make([]string, n)
	errs := make([]error, n)
	leaders := make([]bool, n)

	var wg sync.WaitGroup
	begin := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-begin
			values[i], errs[i], leaders[i] = group.Do(context.Background(), "key", func() (string, error) {
				calls.Add(1)
				once.Do(func() { close(started) })
				<-release
				return "value", nil
			})
		})
	}

	close(begin)
	<-started
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("calls = %d, want 1", got)
	}

	leaderCount := 0
	for i := range n {
		if values[i] != "value" {
			t.Fatalf("value %d = %v", i, values[i])
		}
		if errs[i] != nil {
			t.Fatalf("err %d = %v", i, errs[i])
		}
		if leaders[i] {
			leaderCount++
		}
	}
	if leaderCount != 1 {
		t.Fatalf("leader count = %d, want 1", leaderCount)
	}
}

func TestGroup_DoDifferentKeys(t *testing.T) {
	var group Group[string]
	var calls atomic.Int32

	var wg sync.WaitGroup
	for _, key := range []string{"a", "b"} {
		wg.Go(func() {
			_, _, leader := group.Do(context.Background(), key, func() (string, error) {
				calls.Add(1)
				return key, nil
			})
			if !leader {
				t.Errorf("call for %q was not the leader", key)
			}
		})
	}
	wg.Wait()

	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}

func TestGroup_DoError(t *testing.T) {
	var group Group[string]
	sentinel := errors.New("fail")

	value, err, leader := group.Do(context.Background(), "key", func() (string, error) {
		return "", sentinel
	})
	if !leader {
		t.Fatal("expected leader")
	}
	if value != "" {
		t.Fatalf("value = %q", value)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v", err)
	}
}

func TestGroup_DoPanic(t *testing.T) {
	var group Group[string]

	panicked := make(chan any, 1)
	func() {
		defer func() { panicked <- recover() }()
		_, _, _ = group.Do(context.Background(), "key", func() (string, error) {
			panic("boom")
		})
	}()
	if got := <-panicked; got != "boom" {
		t.Fatalf("panic = %v", got)
	}

	// The group must remain usable after a panic.
	value, err, leader := group.Do(context.Background(), "key", func() (string, error) {
		return "ok", nil
	})
	if !leader || value != "ok" || err != nil {
		t.Fatalf("after panic: value = %v, err = %v, leader = %v", value, err, leader)
	}
}

func TestGroup_WaiterContextCanceled(t *testing.T) {
	var group Group[string]
	started := make(chan struct{})
	release := make(chan struct{})
	leaderDone := make(chan struct{})

	go func() {
		defer close(leaderDone)
		_, _, _ = group.Do(context.Background(), "key", func() (string, error) {
			close(started)
			<-release
			return "value", nil
		})
	}()
	<-started

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	value, err, leader := group.Do(ctx, "key", func() (string, error) {
		t.Fatal("waiter must not execute fn")
		return "", nil
	})
	if leader {
		t.Fatal("waiter reported as leader")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if value != "" {
		t.Fatalf("value = %q, want zero value", value)
	}

	close(release)
	<-leaderDone
}
