package mcpserver

import (
	"container/list"
	"sync"
	"time"
)

// Default limits of the result cache.
const (
	DefaultCacheTTL  = 5 * time.Minute
	DefaultCacheSize = 200
)

// lru is a small cache with a maximum size and a time to live. It is safe for
// concurrent use.
type lru struct {
	mu    sync.Mutex
	max   int
	ttl   time.Duration
	now   func() time.Time
	order *list.List // front = most recently used
	items map[string]*list.Element
}

type lruEntry struct {
	key     string
	value   any
	expires time.Time
}

func newLRU(max int, ttl time.Duration, now func() time.Time) *lru {
	if max <= 0 {
		max = DefaultCacheSize
	}
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	if now == nil {
		now = time.Now
	}
	return &lru{max: max, ttl: ttl, now: now, order: list.New(), items: map[string]*list.Element{}}
}

// Get returns the value of key if it is there and not expired.
func (c *lru) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	e := el.Value.(*lruEntry)
	if !c.now().Before(e.expires) {
		c.remove(el)
		return nil, false
	}
	c.order.MoveToFront(el)
	return e.value, true
}

// Put stores value under key and drops the least recently used entry if the
// cache is full.
func (c *lru) Put(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	expires := c.now().Add(c.ttl)
	if el, ok := c.items[key]; ok {
		e := el.Value.(*lruEntry)
		e.value, e.expires = value, expires
		c.order.MoveToFront(el)
		return
	}
	c.items[key] = c.order.PushFront(&lruEntry{key: key, value: value, expires: expires})
	for c.order.Len() > c.max {
		c.remove(c.order.Back())
	}
}

// Len returns the number of entries, expired ones included.
func (c *lru) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

func (c *lru) remove(el *list.Element) {
	c.order.Remove(el)
	delete(c.items, el.Value.(*lruEntry).key)
}
