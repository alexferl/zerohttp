package ratelimit

import (
	"container/list"
	"context"
	"sync"
	"time"
)

// bucketEntry represents a token bucket for rate limiting.
type bucketEntry struct {
	tokens     float64
	capacity   float64
	rate       float64
	lastRefill time.Time
	lastAccess time.Time
	elem       *list.Element
	mutex      sync.Mutex
}

// counterEntry represents a fixed window counter.
type counterEntry struct {
	count       int
	windowStart time.Time
	lastAccess  time.Time
	elem        *list.Element
	mutex       sync.Mutex
}

// windowEntry represents a sliding window with timestamps.
type windowEntry struct {
	timestamps []time.Time
	lastAccess time.Time
	elem       *list.Element
	mutex      sync.Mutex
}

// lruEntry is implemented by every entry type so entryTable can maintain
// least-recently-used order without scanning the map.
type lruEntry interface {
	element() *list.Element
	setElement(*list.Element)
}

func (e *bucketEntry) element() *list.Element      { return e.elem }
func (e *bucketEntry) setElement(el *list.Element) { e.elem = el }

func (e *counterEntry) element() *list.Element      { return e.elem }
func (e *counterEntry) setElement(el *list.Element) { e.elem = el }

func (e *windowEntry) element() *list.Element      { return e.elem }
func (e *windowEntry) setElement(el *list.Element) { e.elem = el }

// entryTable pairs a map of entries with an LRU list. The front of the list is
// the most recently used entry, so eviction removes the back element in O(1)
// instead of scanning every map entry while the store lock is held.
type entryTable[E lruEntry] struct {
	entries map[string]E
	order   *list.List
}

func newEntryTable[E lruEntry]() *entryTable[E] {
	return &entryTable[E]{
		entries: make(map[string]E),
		order:   list.New(),
	}
}

func (t *entryTable[E]) len() int {
	return len(t.entries)
}

// touch marks e as the most recently used entry.
func (t *entryTable[E]) touch(e E) {
	if elem := e.element(); elem != nil {
		t.order.MoveToFront(elem)
	}
}

// add inserts e and marks it as the most recently used entry.
func (t *entryTable[E]) add(key string, e E) {
	e.setElement(t.order.PushFront(key))
	t.entries[key] = e
}

// remove deletes e from both the map and the LRU list.
func (t *entryTable[E]) remove(key string, e E) {
	if elem := e.element(); elem != nil {
		t.order.Remove(elem)
		e.setElement(nil)
	}
	delete(t.entries, key)
}

// evictOldest removes the least recently used entry in O(1).
func (t *entryTable[E]) evictOldest() {
	back := t.order.Back()
	if back == nil {
		return
	}
	key, _ := back.Value.(string)
	if e, ok := t.entries[key]; ok {
		e.setElement(nil)
	}
	t.order.Remove(back)
	delete(t.entries, key)
}

// MemoryStore is a secure in-memory implementation of Store
// with automatic expiration and max keys limit.
type MemoryStore struct {
	algorithm Algorithm
	window    time.Duration
	rate      int
	maxKeys   int

	// Only the table for the configured algorithm is allocated.
	buckets  *entryTable[*bucketEntry]
	counters *entryTable[*counterEntry]
	windows  *entryTable[*windowEntry]

	mu sync.Mutex
}

// NewMemoryStore creates a new in-memory rate limit store.
// Rate and window must be positive, and maxKeys must not be negative. It
// panics otherwise. A maxKeys of 0 means unlimited capacity (not recommended
// for production).
func NewMemoryStore(algorithm Algorithm, window time.Duration, rate, maxKeys int) *MemoryStore {
	if rate <= 0 {
		panic("ratelimit: rate must be positive")
	}
	if window <= 0 {
		panic("ratelimit: window must be positive")
	}
	validateAlgorithm(algorithm)
	if maxKeys < 0 {
		panic("ratelimit: maxKeys must not be negative")
	}

	store := &MemoryStore{
		algorithm: algorithm,
		window:    window,
		rate:      rate,
		maxKeys:   maxKeys,
	}
	switch algorithm {
	case TokenBucket:
		store.buckets = newEntryTable[*bucketEntry]()
	case FixedWindow:
		store.counters = newEntryTable[*counterEntry]()
	case SlidingWindow:
		store.windows = newEntryTable[*windowEntry]()
	}
	return store
}

// CheckAndRecord implements Store.
func (s *MemoryStore) CheckAndRecord(_ context.Context, req CheckRequest) (CheckResult, error) {
	var result CheckResult
	switch s.algorithm {
	case TokenBucket:
		result.Allowed, result.Remaining, result.Reset = s.checkTokenBucket(req.Key, req.Now)
	case FixedWindow:
		result.Allowed, result.Remaining, result.Reset = s.checkFixedWindow(req.Key, req.Now)
	case SlidingWindow:
		result.Allowed, result.Remaining, result.Reset = s.checkSlidingWindow(req.Key, req.Now)
	}
	return result, nil
}

func (s *MemoryStore) checkTokenBucket(key string, now time.Time) (bool, int, time.Time) {
	s.mu.Lock()

	entry, exists := s.buckets.entries[key]
	if !exists || now.Sub(entry.lastAccess) > s.window {
		// Entry doesn't exist or expired - create new
		if exists {
			s.buckets.remove(key, entry)
		}
		if s.maxKeys > 0 && s.buckets.len() >= s.maxKeys {
			s.buckets.evictOldest()
		}
		entry = &bucketEntry{
			tokens:     float64(s.rate),
			capacity:   float64(s.rate),
			rate:       float64(s.rate) / s.window.Seconds(),
			lastRefill: now,
			lastAccess: now,
		}
		s.buckets.add(key, entry)
	} else {
		entry.lastAccess = now
		s.buckets.touch(entry)
	}

	// Release store lock before acquiring entry lock to maintain consistent
	// lock ordering and prevent potential deadlocks
	s.mu.Unlock()

	entry.mutex.Lock()
	defer entry.mutex.Unlock()

	elapsed := now.Sub(entry.lastRefill).Seconds()
	entry.tokens = min(entry.capacity, entry.tokens+elapsed*entry.rate)
	entry.lastRefill = now

	resetTime := now.Add(time.Duration((entry.capacity-entry.tokens)/entry.rate) * time.Second)

	if entry.tokens >= 1.0 {
		entry.tokens--
		return true, int(entry.tokens), resetTime
	}

	return false, 0, resetTime
}

func (s *MemoryStore) checkFixedWindow(key string, now time.Time) (bool, int, time.Time) {
	s.mu.Lock()

	entry, exists := s.counters.entries[key]
	if !exists || now.Sub(entry.windowStart) >= s.window {
		// Window expired or new entry
		if exists {
			s.counters.remove(key, entry)
		}
		if s.maxKeys > 0 && s.counters.len() >= s.maxKeys {
			s.counters.evictOldest()
		}
		entry = &counterEntry{
			count:       1,
			windowStart: now,
			lastAccess:  now,
		}
		s.counters.add(key, entry)
		s.mu.Unlock()
		return true, s.rate - 1, now.Add(s.window)
	}

	entry.lastAccess = now
	s.counters.touch(entry)

	// Release store lock before acquiring entry lock to maintain consistent
	// lock ordering and prevent potential deadlocks
	s.mu.Unlock()

	entry.mutex.Lock()
	defer entry.mutex.Unlock()

	if entry.count < s.rate {
		entry.count++
		return true, s.rate - entry.count, entry.windowStart.Add(s.window)
	}

	return false, 0, entry.windowStart.Add(s.window)
}

func (s *MemoryStore) checkSlidingWindow(key string, now time.Time) (bool, int, time.Time) {
	s.mu.Lock()

	entry, exists := s.windows.entries[key]
	if !exists || now.Sub(entry.lastAccess) > s.window {
		// Entry expired or new
		if exists {
			s.windows.remove(key, entry)
		}
		if s.maxKeys > 0 && s.windows.len() >= s.maxKeys {
			s.windows.evictOldest()
		}
		entry = &windowEntry{
			timestamps: []time.Time{now},
			lastAccess: now,
		}
		s.windows.add(key, entry)
		s.mu.Unlock()
		return true, s.rate - 1, now.Add(s.window)
	}

	entry.lastAccess = now
	s.windows.touch(entry)

	// Release store lock before acquiring entry lock to maintain consistent
	// lock ordering and prevent potential deadlocks
	s.mu.Unlock()

	entry.mutex.Lock()
	defer entry.mutex.Unlock()

	// Remove expired timestamps
	cutoff := now.Add(-s.window)
	newTimestamps := entry.timestamps[:0]
	for _, t := range entry.timestamps {
		if t.After(cutoff) {
			newTimestamps = append(newTimestamps, t)
		}
	}

	if len(newTimestamps) < s.rate {
		newTimestamps = append(newTimestamps, now)
		entry.timestamps = newTimestamps
		remaining := s.rate - len(newTimestamps)
		resetTime := now.Add(s.window)
		if len(newTimestamps) > 0 {
			resetTime = newTimestamps[0].Add(s.window)
		}
		return true, remaining, resetTime
	}

	entry.timestamps = newTimestamps
	resetTime := newTimestamps[0].Add(s.window)
	return false, 0, resetTime
}

// Close releases resources associated with the store.
// For MemoryStore, this is a no-op.
func (s *MemoryStore) Close() error {
	return nil
}

var _ Store = (*MemoryStore)(nil)
