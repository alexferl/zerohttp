// Package singleflight coalesces concurrent calls with the same key.
package singleflight

import (
	"fmt"
	"sync"
)

// Group coalesces concurrent calls with the same key. The zero value is
// ready to use.
type Group struct {
	mu    sync.Mutex
	calls map[string]*call
}

type call struct {
	wg  sync.WaitGroup
	val any
	err error
}

// Do executes fn for key and returns its result. If a call with the same key
// is already in flight, Do waits for it and returns its result instead of
// calling fn. It reports whether this caller executed fn.
func (g *Group) Do(key string, fn func() (any, error)) (val any, err error, leader bool) {
	g.mu.Lock()
	if c, ok := g.calls[key]; ok {
		g.mu.Unlock()
		c.wg.Wait()
		return c.val, c.err, false
	}

	if g.calls == nil {
		g.calls = make(map[string]*call)
	}
	c := &call{}
	c.wg.Add(1)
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

func (g *Group) finish(key string, c *call) {
	g.mu.Lock()
	delete(g.calls, key)
	g.mu.Unlock()
	c.wg.Done()
}
