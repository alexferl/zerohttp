package loadshed

import (
	"container/list"
	"sync"
	"time"

	zconfig "go.zerohttp.dev/zerohttp/v2/internal/config"
)

// registryEntry holds a per-key limiter and its LRU position.
type registryEntry struct {
	key     string
	limiter *limiter
	elem    *list.Element
	refs    int // callers holding the entry while acquiring a slot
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
		maxKeys:   zconfig.OrDefault(cfg.MaxKeys, DefaultMaxKeys),
		entries:   make(map[string]*registryEntry),
		lru:       list.New(),
	}
}

// get returns the limiter entry for key, creating it when absent. The entry
// is pinned until unpin is called, so a limiter cannot be evicted between
// lookup and slot acquisition.
func (r *registry) get(key string) *registryEntry {
	r.mu.Lock()
	defer r.mu.Unlock()

	if e, ok := r.entries[key]; ok {
		r.lru.MoveToFront(e.elem)
		e.refs++
		r.evictIdleLocked()
		return e
	}

	l := newLimiter(r.cfg, r.now, r.randFloat)
	e := &registryEntry{key: key, limiter: l, refs: 1}
	e.elem = r.lru.PushFront(e)
	r.entries[key] = e
	r.evictIdleLocked()

	return e
}

// unpin releases the pin taken by get.
func (r *registry) unpin(e *registryEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e.refs--
}

// evictIdleLocked removes least recently used limiters that have no in-flight
// requests until the registry fits within MaxKeys. A busy limiter is never
// evicted: evicting it would let a new limiter for the same key admit requests
// that bypass the concurrency limit. The registry may temporarily exceed
// MaxKeys when every limiter is busy. A MaxKeys of 0 disables eviction.
// The caller must hold r.mu.
func (r *registry) evictIdleLocked() {
	for r.maxKeys > 0 && len(r.entries) > r.maxKeys {
		var victim *registryEntry
		for elem := r.lru.Back(); elem != nil; elem = elem.Prev() {
			e := elem.Value.(*registryEntry)
			if e.refs > 0 || !e.limiter.idle() {
				continue
			}
			victim = e
			break
		}
		if victim == nil {
			return
		}
		delete(r.entries, victim.key)
		r.lru.Remove(victim.elem)
	}
}

// len returns the number of limiters currently tracked.
func (r *registry) len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}
