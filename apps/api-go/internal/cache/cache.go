// Package cache keeps recently used values in memory for a fixed time.
package cache

import (
	"container/list"
	"sync"
	"time"
)

// Cache keeps the most recently used values, each for a fixed time. It is
// safe for concurrent use.
type Cache[V any] struct {
	mu  sync.Mutex
	max int
	ttl time.Duration
	// What one value counts for against max. Nil means one each.
	weigh   func(V) int
	weight  int
	now     func() time.Time
	order   *list.List // most recently used first
	entries map[string]*list.Element
}

type cached[V any] struct {
	key     string
	value   V
	weight  int
	expires time.Time
}

// New keeps up to max values.
func New[V any](max int, ttl time.Duration) *Cache[V] {
	return &Cache[V]{
		max:     max,
		ttl:     ttl,
		now:     time.Now,
		order:   list.New(),
		entries: map[string]*list.Element{},
	}
}

// NewWeighed keeps values up to a total weight of max, for values whose cost
// in memory varies: audio, where a count of entries says nothing.
func NewWeighed[V any](max int, ttl time.Duration, weigh func(V) int) *Cache[V] {
	c := New[V](max, ttl)
	c.weigh = weigh
	return c
}

// SetClock replaces the clock, for tests.
func (c *Cache[V]) SetClock(now func() time.Time) { c.now = now }

// Get returns a value that is held and has not expired.
func (c *Cache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	entry := element.Value.(*cached[V])
	if !c.now().Before(entry.expires) {
		c.remove(element)
		var zero V
		return zero, false
	}
	c.order.MoveToFront(element)
	return entry.value, true
}

// Set holds a value, dropping the least recently used to make room. A value
// heavier than the whole cache is not held at all.
func (c *Cache[V]) Set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		c.remove(element)
	}
	weight := 1
	if c.weigh != nil {
		weight = c.weigh(value)
	}
	if weight > c.max {
		return
	}
	entry := &cached[V]{key: key, value: value, weight: weight, expires: c.now().Add(c.ttl)}
	c.entries[key] = c.order.PushFront(entry)
	c.weight += weight
	for c.weight > c.max {
		c.remove(c.order.Back())
	}
}

func (c *Cache[V]) remove(element *list.Element) {
	entry := c.order.Remove(element).(*cached[V])
	delete(c.entries, entry.key)
	c.weight -= entry.weight
}
