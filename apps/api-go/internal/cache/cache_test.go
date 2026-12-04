package cache

import (
	"testing"
	"time"
)

func TestForgetsTheLeastRecentlyUsedAndTheExpired(t *testing.T) {
	now := time.Unix(0, 0)
	c := New[int](2, time.Hour)
	c.SetClock(func() time.Time { return now })

	c.Set("a", 1)
	c.Set("b", 2)
	c.Get("a")
	c.Set("c", 3)
	if _, ok := c.Get("b"); ok {
		t.Error("the least recently used entry survived")
	}
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Error("a recently used entry was dropped")
	}

	now = now.Add(time.Hour)
	if _, ok := c.Get("a"); ok {
		t.Error("an entry outlived its hour")
	}
	if len(c.entries) != 1 || c.order.Len() != 1 {
		t.Errorf("%d entries left, %d in order", len(c.entries), c.order.Len())
	}
}

func TestWeighedCacheIsBoundedByWeight(t *testing.T) {
	c := NewWeighed(10, time.Hour, func(s string) int { return len(s) })

	c.Set("a", "1234")
	c.Set("b", "1234")
	c.Set("c", "1234")
	if _, ok := c.Get("a"); ok {
		t.Error("the cache held more than its weight")
	}
	if _, ok := c.Get("c"); !ok {
		t.Error("the newest entry was dropped")
	}

	c.Set("b", "12")
	if c.weight != 6 {
		t.Errorf("weight %d after replacing an entry, want 6", c.weight)
	}

	c.Set("huge", "12345678901")
	if _, ok := c.Get("huge"); ok {
		t.Error("a value heavier than the cache was held")
	}
	if _, ok := c.Get("c"); !ok {
		t.Error("a value too heavy to hold pushed others out")
	}
}
