// Package singleflight coalesces concurrent calls with the same key.
package singleflight

import (
	"context"
	"fmt"
	"sync"
)

// Group coalesces concurrent calls with the same key. The zero value is
// ready to use.
type Group[T any] struct {
	mu    sync.Mutex
	calls map[string]*call[T]
}

type call[T any] struct {
	done chan struct{}
	val  T
	err  error
}

// Do executes fn for key and returns its result. If a call with the same key
// is already in flight, Do waits for it and returns its result instead of
// calling fn. It reports whether this caller executed fn.
//
// Waiting is bounded by ctx. When ctx is canceled or its deadline expires
// before the in-flight call completes, Do returns ctx.Err() with the zero
// value and leader=false. The leader is not interrupted by ctx for the
// duration of fn.
func (g *Group[T]) Do(ctx context.Context, key string, fn func() (T, error)) (val T, err error, leader bool) {
	if ctx == nil {
		ctx = context.Background()
	}

	g.mu.Lock()
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		select {
		case <-c.done:
			return c.val, c.err, false
		case <-ctx.Done():
			return val, ctx.Err(), false
		}
	}

	if g.calls == nil {
		g.calls = make(map[string]*call[T])
	}
	c := &call[T]{done: make(chan struct{})}
	g.calls[key] = c
	g.mu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			c.err = fmt.Errorf("singleflight: panic: %v", r)
			g.finish(key, c)
			panic(r)
		}
	}()

	c.val, c.err = fn()
	g.finish(key, c)

	return c.val, c.err, true
}

func (g *Group[T]) finish(key string, c *call[T]) {
	g.mu.Lock()
	delete(g.calls, key)
	g.mu.Unlock()
	close(c.done)
}
