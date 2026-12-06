package loadshed

import (
	"container/list"
	"sync"
	"time"
)

// registryEntry holds a per-key limiter and its LRU position.
type registryEntry struct {
	key     string
	limiter *limiter
	elem    *list.Element
}

// registry manages per-key limiters with LRU eviction.
type registry struct {
	mu        sync.Mutex
	cfg       Config
	now       func() time.Time
	randFloat func() float64
	maxKeys   int
	entries   map[string]*registryEntry
	lru       *list.List
}

func newRegistry(cfg Config, now func() time.Time, randFloat func() float64) *registry {
	return &registry{
		cfg:       cfg,
		now:       now,
		randFloat: randFloat,
		maxKeys:   cfg.MaxKeys,
		entries:   make(map[string]*registryEntry),
		lru:       list.New(),
	}
}

// get returns the limiter for key, creating it when absent and evicting the
// least recently used limiter when the registry is full.
func (r *registry) get(key string) *limiter {
	r.mu.Lock()
	defer r.mu.Unlock()

	if e, ok := r.entries[key]; ok {
		r.lru.MoveToFront(e.elem)
		return e.limiter
	}

	l := newLimiter(r.cfg, r.now, r.randFloat)
	e := &registryEntry{key: key, limiter: l}
	e.elem = r.lru.PushFront(e)
	r.entries[key] = e

	if len(r.entries) > r.maxKeys {
		if back := r.lru.Back(); back != nil {
			old := back.Value.(*registryEntry)
			delete(r.entries, old.key)
			r.lru.Remove(back)
		}
	}

	return l
}

// len returns the number of limiters currently tracked.
func (r *registry) len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}
