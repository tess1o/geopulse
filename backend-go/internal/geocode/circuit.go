package geocode

import (
	"sync"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

// circuit notices when most of the latest requests to a server have failed. The server is then left alone for a while.
// After that a few requests are a trial: when they succeed all is well again, and when one fails the pause begins anew.
type circuit struct {
	cfg config.Geocoding

	mu         sync.Mutex
	latest     []bool // whether they succeeded, the oldest first
	until      time.Time
	trials     int // that were allowed since the pause; only counts while open
	good       int // of them
	open       bool
	waiting    bool // the pause is not over
	generation uint64
}

// allow tells whether a request may be sent now. Its result must be reported with done.
func (c *circuit) allow(now time.Time) (bool, uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open {
		return true, c.generation
	}
	if c.waiting && now.Before(c.until) {
		return false, c.generation
	}
	if c.waiting {
		c.waiting, c.trials, c.good = false, 0, 0
	}
	if c.trials >= c.cfg.CircuitTrials {
		return false, c.generation
	}
	c.trials++
	return true, c.generation
}

func (c *circuit) done(generation uint64, ok bool, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case generation != c.generation:
	case c.open && !ok:
		c.pause(now)
	case c.open:
		if c.good++; c.good >= c.cfg.CircuitTrials {
			c.open, c.latest = false, nil
		}
	default:
		if c.latest = append(c.latest, ok); len(c.latest) > c.cfg.CircuitWindow {
			c.latest = c.latest[1:]
		}
		failed := 0
		for _, ok := range c.latest {
			if !ok {
				failed++
			}
		}
		if len(c.latest) == c.cfg.CircuitWindow && float64(failed) >= c.cfg.CircuitRatio*float64(c.cfg.CircuitWindow) {
			c.pause(now)
		}
	}
}

func (c *circuit) pause(now time.Time) {
	c.open, c.waiting, c.until = true, true, now.Add(c.cfg.CircuitDelay)
	c.generation++
}
