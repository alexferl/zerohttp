package singleflight

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGroup_Do(t *testing.T) {
	var group Group

	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	const n = 8
	values := make([]any, n)
	errs := make([]error, n)
	leaders := make([]bool, n)

	var wg sync.WaitGroup
	begin := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-begin
			values[i], errs[i], leaders[i] = group.Do("key", func() (any, error) {
				calls.Add(1)
				once.Do(func() { close(started) })
				<-release
				return "value", nil
			})
		}(i)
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
	for i := 0; i < n; i++ {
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
	var group Group
	var calls atomic.Int32

	var wg sync.WaitGroup
	for _, key := range []string{"a", "b"} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			_, _, leader := group.Do(key, func() (any, error) {
				calls.Add(1)
				return key, nil
			})
			if !leader {
				t.Errorf("call for %q was not the leader", key)
			}
		}(key)
	}
	wg.Wait()

	if got := calls.Load(); got != 2 {
		t.Fatalf("calls = %d, want 2", got)
	}
}

func TestGroup_DoError(t *testing.T) {
	var group Group
	sentinel := errors.New("fail")

	value, err, leader := group.Do("key", func() (any, error) {
		return nil, sentinel
	})
	if !leader {
		t.Fatal("expected leader")
	}
	if value != nil {
		t.Fatalf("value = %v", value)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v", err)
	}
}

func TestGroup_DoPanic(t *testing.T) {
	var group Group

	panicked := make(chan any, 1)
	func() {
		defer func() { panicked <- recover() }()
		_, _, _ = group.Do("key", func() (any, error) {
			panic("boom")
		})
	}()
	if got := <-panicked; got != "boom" {
		t.Fatalf("panic = %v", got)
	}

	// The group must remain usable after a panic.
	value, err, leader := group.Do("key", func() (any, error) {
		return "ok", nil
	})
	if !leader || value != "ok" || err != nil {
		t.Fatalf("after panic: value = %v, err = %v, leader = %v", value, err, leader)
	}
}
