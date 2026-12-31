// Package remember keeps answers of other servers for a while, because pages ask for the same again and again.
package remember

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Cache has the answers to questions K. Who asks for the same at the same time waits for one answer.
type Cache[K comparable, V any] struct {
	ttl  time.Duration
	most int

	mu      sync.Mutex
	answers map[K]*answer[V]
}

type answer[V any] struct {
	ready   chan struct{} // closed when the rest is there
	value   V
	err     error
	expires time.Time // zero until then
	used    time.Time
}

// New makes a cache for at most that many answers.
func New[K comparable, V any](ttl time.Duration, most int) *Cache[K, V] {
	return &Cache[K, V]{ttl: ttl, most: most, answers: map[K]*answer[V]{}}
}

// Get returns the answer to key. If it is not known, ask gets it, and says whether to keep it; errors are never kept.
// Asking goes on when ctx ends, so that a slow answer is there for the next one who needs it.
func (c *Cache[K, V]) Get(ctx context.Context, key K, ask func(context.Context) (v V, keep bool, err error)) (V, error) {
	c.mu.Lock()
	now := time.Now()
	a := c.answers[key]
	if a == nil || !a.expires.IsZero() && now.After(a.expires) {
		a = &answer[V]{ready: make(chan struct{})}
		c.answers[key] = a
		go c.ask(context.WithoutCancel(ctx), key, a, ask)
	}
	a.used = now
	c.mu.Unlock()
	select {
	case <-a.ready:
		return a.value, a.err
	case <-ctx.Done():
		var none V
		return none, ctx.Err()
	}
}

func (c *Cache[K, V]) ask(ctx context.Context, key K, a *answer[V], ask func(context.Context) (V, bool, error)) {
	keep := false
	defer func() {
		if p := recover(); p != nil {
			keep, a.err = false, fmt.Errorf("panic: %v", p)
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		close(a.ready)
		if c.answers[key] != a {
			return
		}
		if keep && a.err == nil {
			a.expires = time.Now().Add(c.ttl)
			c.shrink(a)
		} else {
			delete(c.answers, key)
		}
	}()
	a.value, keep, a.err = ask(ctx)
}

// shrink removes what is too old, and then what was not used for the longest time. The newest answer stays.
func (c *Cache[K, V]) shrink(newest *answer[V]) {
	now := time.Now()
	for k, a := range c.answers {
		if !a.expires.IsZero() && now.After(a.expires) {
			delete(c.answers, k)
		}
	}
	for len(c.answers) > c.most {
		var oldest K
		var used time.Time
		for k, a := range c.answers {
			if a != newest && !a.expires.IsZero() && (used.IsZero() || a.used.Before(used)) {
				oldest, used = k, a.used
			}
		}
		if used.IsZero() {
			return
		}
		delete(c.answers, oldest)
	}
}
