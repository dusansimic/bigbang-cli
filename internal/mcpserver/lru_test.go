package mcpserver

import (
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestLRUExpiry(t *testing.T) {
	clk := &fakeClock{t: time.Unix(1000, 0)}
	c := newLRU(10, 5*time.Minute, clk.now)
	c.Put("a", 1)
	clk.advance(4*time.Minute + 59*time.Second)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Fatalf("Get before expiry = %v, %v", v, ok)
	}
	clk.advance(time.Second)
	if _, ok := c.Get("a"); ok {
		t.Fatal("entry still there at TTL")
	}
	if c.Len() != 0 {
		t.Errorf("expired entry not removed, len = %d", c.Len())
	}
}

func TestLRUEvictsLeastRecentlyUsed(t *testing.T) {
	clk := &fakeClock{t: time.Unix(1000, 0)}
	c := newLRU(3, time.Hour, clk.now)
	c.Put("a", 1)
	c.Put("b", 2)
	c.Put("c", 3)
	c.Get("a") // b is now the oldest
	c.Put("d", 4)
	if _, ok := c.Get("b"); ok {
		t.Error("b should be evicted")
	}
	for _, k := range []string{"a", "c", "d"} {
		if _, ok := c.Get(k); !ok {
			t.Errorf("%s missing", k)
		}
	}
	if c.Len() != 3 {
		t.Errorf("len = %d", c.Len())
	}
}

func TestLRUOverwriteRefreshesTTL(t *testing.T) {
	clk := &fakeClock{t: time.Unix(1000, 0)}
	c := newLRU(3, time.Minute, clk.now)
	c.Put("a", 1)
	clk.advance(50 * time.Second)
	c.Put("a", 2)
	clk.advance(50 * time.Second)
	if v, ok := c.Get("a"); !ok || v != 2 {
		t.Fatalf("Get = %v, %v", v, ok)
	}
	if c.Len() != 1 {
		t.Errorf("len = %d", c.Len())
	}
}

func TestLRUDefaults(t *testing.T) {
	c := newLRU(0, 0, nil)
	if c.max != DefaultCacheSize || c.ttl != DefaultCacheTTL || c.now == nil {
		t.Errorf("defaults = %d %v", c.max, c.ttl)
	}
	for i := range DefaultCacheSize + 50 {
		c.Put(string(rune('a'+i%26))+string(rune(i)), i)
	}
	if c.Len() != DefaultCacheSize {
		t.Errorf("len = %d, want %d", c.Len(), DefaultCacheSize)
	}
}
