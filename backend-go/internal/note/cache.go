package note

import (
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"
)

// cache remembers the answers of Memos servers for a while, because moving through the timeline asks for the same again
// and again.
type cache struct {
	ttl        time.Duration
	maxEntries int

	mu      sync.Mutex
	entries map[cacheKey]*cached
}

type cacheKey struct {
	userID        uuid.UUID
	from, to      int64
	limit         int
	tags, exclude string // separated by zeros
}

type cached struct {
	notes         []Note
	expires, used time.Time
}

func newCache(ttl time.Duration, maxEntries int) *cache {
	return &cache{ttl: ttl, maxEntries: maxEntries, entries: map[cacheKey]*cached{}}
}

func newCacheKey(userID uuid.UUID, from, to time.Time, limit int, include, exclude []string) cacheKey {
	return cacheKey{userID, from.UnixNano(), to.UnixNano(), limit, strings.Join(include, "\x00"), strings.Join(exclude, "\x00")}
}

// get returns a copy: the caller adds locations.
func (c *cache) get(key cacheKey) ([]Note, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	found, now := c.entries[key], time.Now()
	if found == nil || now.After(found.expires) {
		return nil, false
	}
	found.used = now
	return slices.Clone(found.notes), true
}

func (c *cache) put(key cacheKey, notes []Note) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.entries[key] = &cached{slices.Clone(notes), now.Add(c.ttl), now}
	for k, e := range c.entries {
		if now.After(e.expires) {
			delete(c.entries, k)
		}
	}
	for len(c.entries) > c.maxEntries {
		var oldest cacheKey
		var used time.Time
		for k, e := range c.entries {
			if k != key && (used.IsZero() || e.used.Before(used)) {
				oldest, used = k, e.used
			}
		}
		delete(c.entries, oldest)
	}
}

func (c *cache) forget(userID uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.entries {
		if k.userID == userID {
			delete(c.entries, k)
		}
	}
}
