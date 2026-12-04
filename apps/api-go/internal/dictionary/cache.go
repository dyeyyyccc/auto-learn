package dictionary

import (
	"container/list"
	"sync"
	"time"
)

// cache keeps the most recently used values, each for a fixed time.
type cache[V any] struct {
	mu      sync.Mutex
	max     int
	ttl     time.Duration
	now     func() time.Time
	order   *list.List // most recently used first
	entries map[string]*list.Element
}

type cached[V any] struct {
	key     string
	value   V
	expires time.Time
}

func newCache[V any](max int, ttl time.Duration) *cache[V] {
	return &cache[V]{
		max:     max,
		ttl:     ttl,
		now:     time.Now,
		order:   list.New(),
		entries: map[string]*list.Element{},
	}
}

func (c *cache[V]) get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	entry := element.Value.(*cached[V])
	if !c.now().Before(entry.expires) {
		c.order.Remove(element)
		delete(c.entries, key)
		var zero V
		return zero, false
	}
	c.order.MoveToFront(element)
	return entry.value, true
}

func (c *cache[V]) set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := &cached[V]{key: key, value: value, expires: c.now().Add(c.ttl)}
	if element, ok := c.entries[key]; ok {
		element.Value = entry
		c.order.MoveToFront(element)
		return
	}
	c.entries[key] = c.order.PushFront(entry)
	for c.order.Len() > c.max {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*cached[V]).key)
	}
}
