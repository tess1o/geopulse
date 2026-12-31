package coverage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// maxSingleMonths is how many changed months may update the tiles of all time one by one.
const maxSingleMonths = 12

var errLost = errors.New("another run has taken over, or the user is being deleted")

// outcome is how a run ended.
type outcome int

const (
	failed    outcome = iota
	completed         // nothing is left to do
	stopped           // the user has switched coverage off
)

// run brings the tiles of a user up to date: it makes the marked months again, the oldest first, adds new points, and then makes the tiles of all time if they are
// outdated. Each step is a transaction, so what is done stays done.
func (s *Service) run(ctx context.Context, userID, token uuid.UUID) (outcome, error) {
	db := store{s.db, userID}
	step := func(work func(lease) error) error {
		return pg.InTx(ctx, s.db, func(tx pg.DB) error { return work(lease{store{tx, userID}, token}) })
	}
	start := func(p phase) error { return lease{db, token}.setPhase(ctx, &p) }
	st, err := db.state(ctx)
	if err != nil {
		return failed, err
	}
	if st == nil || !st.Enabled {
		return stopped, nil
	}
	if st.New || st.FullBuildRequested {
		if err := start(planning); err != nil {
			return failed, err
		}
		began := s.metrics.Start()
		err := step(func(l lease) error { return l.plan(ctx) })
		s.stage(began, "plan", "batch", "none", metrics.Result(err))
		if err != nil {
			return failed, fmt.Errorf("plan: %w", err)
		}
	}
	for {
		if on, err := db.enabled(ctx); err != nil {
			return failed, err
		} else if !on {
			return stopped, nil
		}
		m, err := db.nextMonth(ctx)
		if err != nil {
			return failed, err
		}
		if m == nil {
			break
		}
		if err := (lease{db, token}).startMonth(ctx, m.Month); err != nil {
			return failed, err
		}
		began := s.metrics.Start()
		err = step(func(l lease) error { return s.rebuildMonth(ctx, l, m.Month) })
		s.batch(began, "month", metrics.Result(err))
		if err != nil {
			return failed, fmt.Errorf("month %s: %w", m.Month.Format("2006-01"), err)
		}
	}

	if st, err = db.state(ctx); err != nil || st == nil {
		return failed, err
	}
	at := st.cursor()
	last, err := db.newest(ctx, at) // points that come later wait for the next run
	if err != nil {
		return failed, err
	}
	if last != nil {
		if err := start(appending); err != nil {
			return failed, err
		}
	}
	for last != nil && at.before(last) {
		if on, err := db.enabled(ctx); err != nil {
			return failed, err
		} else if !on {
			return stopped, nil
		}
		var next *cursor
		began := s.metrics.Start()
		err := step(func(l lease) (err error) { next, err = s.append(ctx, l, at, last); return err })
		result := metrics.Result(err)
		if err == nil && next == nil {
			result = "empty"
		}
		s.batch(began, "append", result)
		if err != nil {
			return failed, fmt.Errorf("new points: %w", err)
		}
		if next == nil {
			break
		}
		s.metrics.Add("geopulse_coverage_batches_total", 1, "component", "coverage", "mode", "append", "result", "success")
		at = next
	}

	if st, err = db.state(ctx); err != nil || st == nil {
		return failed, err
	}
	if !st.SumsOutdated {
		return completed, nil
	}
	if !st.Enabled {
		return stopped, nil
	}
	if err := start(updatingMap); err != nil {
		return failed, err
	}
	began := s.metrics.Start()
	err = step(func(l lease) error { return s.rebuildTiles(ctx, l) })
	s.stage(began, "rebuild_lifetime_tiles", "full", "none", metrics.Result(err))
	if err != nil {
		return failed, fmt.Errorf("tiles: %w", err)
	}
	return completed, nil
}

func (s *Service) stage(began time.Time, stage, mode, grid, result string) {
	s.metrics.Since("geopulse_coverage_batch_stage_duration_seconds", began,
		"component", "coverage", "stage", stage, "mode", mode, "grid_m", grid, "result", result)
}

func (s *Service) batch(began time.Time, mode, result string) {
	s.metrics.Since("geopulse_coverage_batch_duration_seconds", began, "component", "coverage", "mode", mode, "result", result)
}

// before tells whether there may be points between c and last.
func (c *cursor) before(last *cursor) bool {
	if c == nil || c.Timestamp.Before(last.Timestamp) {
		return true
	}
	return c.Timestamp.Equal(last.Timestamp) && c.ID != nil && *c.ID < *last.ID
}

// rebuildMonth makes the tiles of a month from all its points up to the cursor.
func (s *Service) rebuildMonth(ctx context.Context, l lease, month time.Time) error {
	m, err := l.marked(ctx, month) // with the version of now: later changes mark it again
	if err != nil || m == nil {
		return err
	}
	if err := l.setWorkMem(ctx, s.cfg.WorkMem); err != nil {
		return err
	}
	st, err := l.state(ctx)
	if err != nil {
		return err
	}
	if st == nil {
		return errLost
	}
	touched := map[tileKey]bool{}
	began := s.metrics.Start()
	old, err := l.deleteMonthTiles(ctx, month)
	s.stage(began, "delete_month", "batch", "none", metrics.Result(err))
	if err != nil {
		return err
	}
	add(touched, old)
	last, err := l.monthEnd(ctx, month, st.cursor())
	if err != nil {
		return err
	}
	for at := (&cursor{month, new(int64(math.MinInt64))}); last != nil && at.before(last); {
		next, err := l.batchEnd(ctx, at, last, s.cfg.MonthBatch)
		if err != nil {
			return err
		}
		if next == nil {
			break
		}
		if _, err := s.merge(ctx, l.store, at, next); err != nil {
			return err
		}
		at = next
	}
	changed := 0
	if !st.SumsOutdated {
		now, err := l.monthTiles(ctx, month)
		if err != nil {
			return err
		}
		add(touched, now)
		if changed, err = l.recompute(ctx, touched); err != nil {
			return err
		}
	}
	if err := l.unmark(ctx, m); err != nil {
		return err
	}
	return l.commit(ctx, nil, changed > 0, false)
}

// append adds the next batch of new points and returns its last one, or nil when there was none.
func (s *Service) append(ctx context.Context, l lease, at, last *cursor) (*cursor, error) {
	next, err := l.batchEnd(ctx, at, last, s.cfg.Batch)
	if err != nil || next == nil {
		return nil, err
	}
	touched, err := s.merge(ctx, l.store, at, next)
	if err != nil {
		return nil, err
	}
	st, err := l.state(ctx)
	if err != nil {
		return nil, err
	}
	changed := 0
	if st != nil && !st.SumsOutdated {
		if changed, err = l.recompute(ctx, touched); err != nil {
			return nil, err
		}
	}
	return next, l.commit(ctx, next, changed > 0, false)
}

func (s *Service) rebuildTiles(ctx context.Context, l lease) error {
	if err := l.setWorkMem(ctx, s.cfg.WorkMem); err != nil {
		return err
	}
	if err := l.rebuildTiles(ctx); err != nil {
		return err
	}
	return l.commit(ctx, nil, true, true)
}

// merge adds points to their months and returns the tiles they are in.
func (s *Service) merge(ctx context.Context, db store, after, last *cursor) (map[tileKey]bool, error) {
	touched := map[tileKey]bool{}
	for i, pass := range passes {
		began := s.metrics.Start()
		keys, err := db.mergeMonthTiles(ctx, after, *last, pass)
		if s.metrics != nil {
			grid := [...]string{"20", "50,250,1000,5000,20000,40000"}[i]
			s.stage(began, "merge_tiles_month", "batch", grid, metrics.Result(err))
			s.metrics.Add("geopulse_coverage_tiles_merged_total", int64(len(keys)), "component", "coverage", "grid_m", grid, "result", "success")
		}
		if err != nil {
			return nil, err
		}
		add(touched, keys)
	}
	return touched, nil
}

func add(to map[tileKey]bool, keys []tileKey) {
	for _, k := range keys {
		to[k] = true
	}
}

// runner starts runs. There is one for each user at a time.
type runner struct {
	slots chan struct{} // limits the runs at once

	mu    sync.Mutex
	again map[uuid.UUID]bool // somebody has asked while a run was going on
}

// start begins a run in the background. When one is going on, another one follows.
func (s *Service) start(ctx context.Context, userID uuid.UUID) error {
	token, err := store{s.db, userID}.begin(ctx)
	if err == nil && token == nil {
		s.askAgain(userID)
		if token, err = (store{s.db, userID}).begin(ctx); token != nil { // the run has ended just before
			s.takeAgain(userID)
		}
	}
	if err != nil || token == nil {
		return err
	}
	s.background.Go(func(ctx context.Context) { s.process(ctx, userID, *token) })
	return nil
}

func (s *Service) askAgain(userID uuid.UUID) {
	s.runs.mu.Lock()
	defer s.runs.mu.Unlock()
	s.runs.again[userID] = true
}

func (s *Service) takeAgain(userID uuid.UUID) (asked bool) {
	s.runs.mu.Lock()
	defer s.runs.mu.Unlock()
	asked = s.runs.again[userID]
	delete(s.runs.again, userID)
	return asked
}

// process waits for a free slot, runs, and starts another run if there is a reason. After a failure only the regular job tries again.
func (s *Service) process(ctx context.Context, userID, token uuid.UUID) {
	result, err := s.runInSlot(ctx, userID, token)
	interrupted := ctx.Err() != nil
	ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err != nil && !interrupted {
		slog.Error("coverage not updated", "user", userID, "error", err)
	}
	if err := (store{s.db, userID}).end(ending, token, result == failed && !interrupted); err != nil {
		slog.Error("the end of a coverage run was not stored", "user", userID, "error", err)
	}
	asked := s.takeAgain(userID)
	if interrupted || result == failed {
		return
	}
	st, err := store{s.db, userID}.state(ctx)
	if err == nil && st != nil && st.Enabled && (asked || result == stopped || st.MonthsLeft > 0 || st.FullBuildRequested || st.SumsOutdated) {
		err = s.start(ctx, userID)
	}
	if err != nil {
		slog.Error("coverage run not continued", "user", userID, "error", err)
	}
}

func (s *Service) runInSlot(ctx context.Context, userID, token uuid.UUID) (outcome, error) {
	select {
	case s.runs.slots <- struct{}{}:
	default:
		l := lease{store{s.db, userID}, token}
		if err := l.setPhase(ctx, new(waiting)); err != nil {
			return failed, err
		}
		select {
		case s.runs.slots <- struct{}{}:
		case <-ctx.Done():
			return failed, ctx.Err()
		}
		if err := l.setPhase(ctx, nil); err != nil {
			<-s.runs.slots
			return failed, err
		}
	}
	defer func() { <-s.runs.slots }()
	return s.run(ctx, userID, token)
}
