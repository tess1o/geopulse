// Package background runs work that no request waits for.
package background

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Group is all background work of the server. It ends together with the context the group was made with.
type Group struct {
	ctx     context.Context
	running sync.WaitGroup

	mu     sync.Mutex
	paused chan struct{} // closed when work goes on, or nil
}

func NewGroup(ctx context.Context) *Group { return &Group{ctx: ctx} }

// Go runs work once. The context ends when the server stops; work should then return soon.
func (g *Group) Go(work func(context.Context)) {
	g.running.Go(func() { work(g.ctx) })
}

// Every runs work after a delay and then again and again, always an interval after it has finished. Errors are logged.
func (g *Group) Every(name string, delay, interval time.Duration, work func(context.Context) error) {
	g.Go(func(ctx context.Context) {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			if g.Ready(ctx) != nil {
				return
			}
			if err := work(ctx); err != nil && ctx.Err() == nil {
				slog.Error("background job failed", "job", name, "error", err)
			}
			timer.Reset(interval)
		}
	})
}

// Pause lets no regular work begin until resume is called. What runs already goes on.
func (g *Group) Pause() (resume func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	paused := make(chan struct{})
	g.paused = paused
	return sync.OnceFunc(func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		close(paused)
		if g.paused == paused {
			g.paused = nil
		}
	})
}

// Ready waits while work is paused. It returns an error when the server stops.
func (g *Group) Ready(ctx context.Context) error {
	g.mu.Lock()
	paused := g.paused
	g.mu.Unlock()
	if paused == nil {
		return ctx.Err()
	}
	select {
	case <-paused:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Wait returns when all work has ended.
func (g *Group) Wait() { g.running.Wait() }
