package generation

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"
	"uuid"
)

// CheckResult is what the safety net found for a user.
type CheckResult string

const (
	Unchanged CheckResult = "unchanged"
	Corrected CheckResult = "corrected"
	Deferred  CheckResult = "deferred" // something else is to be done for the timeline; the check is part of that now
)

// CheckAll is the safety net. Every change that may alter a timeline asks for its rebuild, so rebuilding its latest part should
// change nothing. A difference means that something was missed: it is repaired by the rebuild, and logged to be looked into.
// Users are checked one after the other, to keep the load low.
func (r *Runner) CheckAll(ctx context.Context, from time.Time) (map[CheckResult]int, error) {
	users, err := usersWithPointsSince(ctx, r.db, from)
	if err != nil {
		return nil, err
	}
	results, failed := map[CheckResult]int{}, 0
	for _, user := range users {
		result, err := r.Check(ctx, user, from)
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		if err != nil {
			failed++
			slog.Error("timeline not checked", "user", user, "error", err)
			continue
		}
		results[result]++
	}
	slog.Info("timelines checked", "users", len(users), "from", from.Format(time.DateOnly), "results", results, "failed", failed)
	for name, count := range results {
		r.service.metrics.Add("geopulse_timeline_safety_net_users_total", int64(count), "component", "timeline", "result", string(name))
	}
	r.service.metrics.Add("geopulse_timeline_safety_net_users_total", int64(failed), "component", "timeline", "result", "error")
	return results, nil
}

// Check rebuilds the timeline of a user from a moment on and compares it with what was there.
func (r *Runner) Check(ctx context.Context, userID uuid.UUID, from time.Time) (result CheckResult, err error) {
	if r.active(userID) != nil {
		return Deferred, Request(ctx, r.db, userID, from)
	}
	_, err = r.service.run(ctx, userID, nil, func(t *Session) (*Result, error) {
		pending, err := pendingRequest(ctx, t.Tx, userID)
		if err != nil {
			return nil, err
		}
		if pending != nil {
			result = Deferred
			return nil, Request(ctx, t.Tx, userID, from)
		}
		start, err := t.findRestart(ctx, Micros(from.UnixMicro()), true)
		if err != nil {
			return nil, err
		}
		before, err := t.contents(ctx, start.from)
		if err != nil {
			return nil, err
		}
		rebuilt, err := t.rebuild(ctx, Micros(from.UnixMicro()), nil, true)
		if err != nil {
			return nil, err
		}
		after, err := t.contents(ctx, start.from)
		if err != nil {
			return nil, err
		}
		if result = Unchanged; !slices.Equal(before, after) {
			result = Corrected
			slog.Warn("timeline was not correct and has been repaired", "user", userID, "from", start.from.Time(),
				"removed", missingIn(after, before), "added", missingIn(before, after))
		}
		return rebuilt, nil
	})
	if errors.Is(err, ErrBusy) {
		return Deferred, Request(ctx, r.db, userID, from)
	}
	return result, err
}

// contents describes the events from a moment on. The end of the current data gap is left out, because it is now.
func (t *Session) contents(ctx context.Context, from Micros) ([]string, error) {
	events, err := t.eventsStarting(ctx, from, endOfTime)
	if err != nil {
		return nil, err
	}
	last, err := t.LastPoint(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		if e.Kind == Gap && last != nil && e.Start >= Micros(last.UnixMicro()) {
			e.End = e.Start
		}
	}
	return describe(events), nil
}

// missingIn returns at most twenty of the lines that others do not have.
func missingIn(others, lines []string) (missing []string) {
	for _, line := range lines {
		if len(missing) < 20 && !slices.Contains(others, line) {
			missing = append(missing, line)
		}
	}
	return missing
}

// Recover is called at the start for rebuilds that ended with the server.
func (r *Runner) Recover(ctx context.Context) error {
	n, err := resetStatus(ctx, r.db)
	if n > 0 {
		slog.Warn("interrupted rebuilds of timelines will be repeated", "users", n)
	}
	return err
}
