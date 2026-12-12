package market

import (
	"sync"
	"time"
)

type boardCacheEntry[T any] struct {
	value   T
	expires time.Time
}

type boardCache[T any] struct {
	mu      sync.Mutex
	entries map[string]boardCacheEntry[T]
}

func (c *boardCache[T]) get(key string) (T, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	return entry.value, ok && time.Now().Before(entry.expires)
}

func (c *boardCache[T]) set(key string, value T, ttl time.Duration) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]boardCacheEntry[T])
	}
	if len(c.entries) >= 500 {
		for k, entry := range c.entries {
			if !now.Before(entry.expires) {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= 500 {
			return
		}
	}
	c.entries[key] = boardCacheEntry[T]{value: value, expires: now.Add(ttl)}
}
