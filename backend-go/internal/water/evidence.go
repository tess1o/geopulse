// Package water finds out which GPS points were on water, so that trips by boat can be told from others. It needs a map of the
// oceans, lakes and rivers of the world, which is downloaded when the first user wants boat trips.
package water

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

const (
	docsURL    = "https://geopulse.cc/docs/user-guide/timeline/boat-setup"
	datasetKey = "water_surfaces_v1"

	pageSize       = 25_000
	repairPatience = 5 * time.Second // for a lock; after that the user is left for later
	readPatience   = 2 * time.Second
	busyPatience   = 3 * time.Hour // of a job somebody waits for
	mostPeriods    = 64            // with more of them, going through all at once is faster
	mostReplaced   = 3             // how often the map may change under a reader
)

var (
	beginning   = time.Unix(0, 0).UTC()
	endOfTime   = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	errNoMap    = errors.New("the water dataset is not installed. See " + docsURL)
	errReplaced = errors.New("the water dataset kept changing while GPS water evidence was classified")
)

// Trips gives the trips of a user the types that fit to the evidence.
type Trips interface {
	Classify(ctx context.Context, tx pg.DB, userID uuid.UUID) error
}

type Service struct {
	store
	db         *pg.Pool
	settings   *settings.Store
	options    *timelineconfig.Store
	cfg        config.Water
	background *background.Group
	trips      Trips
	poll       time.Duration     // between two looks at what others are doing
	metrics    *metrics.Registry // or nil
}

func NewService(db *pg.Pool, settings *settings.Store, options *timelineconfig.Store, cfg config.Water, background *background.Group) *Service {
	return &Service{store: store{db}, db: db, settings: settings, options: options, cfg: cfg, background: background, poll: 2 * time.Second}
}

// Classifies connects the service with the trips, which need it themselves.
func (s *Service) Classifies(trips Trips) { s.trips = trips }

// Version names the installed map, or is "" without one.
func (s *Service) Version(ctx context.Context, tx pg.DB) (string, error) {
	return store{tx}.version(ctx)
}

// AddPoints finds the evidence of points that were just saved in this transaction, so that the user's timeline does not have to wait
// for the repair. A failure must not lose the points: the repair will do it then.
func (s *Service) AddPoints(ctx context.Context, tx pg.DB, userID uuid.UUID, times []time.Time) error {
	if len(times) == 0 {
		return nil
	}
	version, err := s.Version(ctx, tx)
	if err != nil || version == "" {
		return err
	}
	if uses, err := (store{tx}).usesBoats(ctx, userID, s.byDefault()); err != nil || !uses {
		return err
	}
	if err := pg.Try(ctx, tx, func(tx pg.DB) error { return store{tx}.classifyPoints(ctx, userID, version, times) }); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		slog.Warn("no water evidence for new points", "user", userID, "error", err)
	}
	return nil
}

func (s *Service) byDefault() bool { return s.options.Defaults().BoatEnabled }

// Prepare makes sure that all points of a period have evidence, and returns the version of the map it comes from.
//
// It works in short transactions of its own, so that a long rebuild does not hold locks on the user's points. Only when
// somebody else holds such a lock for long, it goes on in the caller's transaction, which waits for it.
//
// If there is something to do, it tells after each step how many points of how many it has looked at. tell may be nil.
func (s *Service) Prepare(ctx context.Context, tx pg.DB, userID uuid.UUID, from, until time.Time, tell func(done, all int64)) (_ string, err error) {
	defer func(begun time.Time) {
		s.metrics.Since("geopulse_boat_evidence_duration_seconds", begun, "component", "boat", "operation", "ensure_range", "result", metrics.Result(err))
	}(s.metrics.Start())
	if until.After(endOfTime) {
		until = endOfTime
	}
	for range mostReplaced {
		version, err := s.Version(ctx, tx)
		if err != nil {
			return "", err
		}
		if version == "" {
			return "", errNoMap
		}
		replaced, err := s.classify(ctx, tx, userID, version, from, until, tell)
		if err != nil || !replaced {
			return version, err
		}
	}
	return "", errReplaced
}

func (s *Service) classify(ctx context.Context, tx pg.DB, userID uuid.UUID, version string, from, until time.Time, tell func(done, all int64)) (replaced bool, err error) {
	st := store{tx}
	pending, err := st.pending(ctx, userID, version, from, until)
	if err != nil || len(pending) == 0 {
		return false, err
	}
	// Before the first repair everything counts as pending, although after an upgrade it often has evidence already.
	if started, err := st.started(ctx, userID, version); err != nil {
		return false, err
	} else if !started {
		if found, err := st.anyMissing(ctx, userID, version, from, until); err != nil || !found {
			return false, err
		}
	}
	pending = few(pending)
	var examined, all int64
	if tell != nil {
		if all, err = st.countBetween(ctx, userID, pending[0].From, pending[len(pending)-1].Through); err != nil {
			return false, err
		}
		tell(0, all)
	}
	waiting := false // for a lock, in the transaction of the caller
	for _, p := range pending {
		next, after := p.From, int64(-1)
		for {
			var done *page
			if !waiting {
				err = pg.InTx(ctx, s.db, func(own pg.DB) (err error) {
					if err := (store{own}).limitWaiting(ctx, readPatience); err != nil {
						return err
					}
					done, err = store{own}.classifyPage(ctx, userID, version, next, after, p, pageSize)
					return err
				})
				waiting = pg.IsLockConflict(err)
			}
			if waiting {
				done, err = st.classifyPage(ctx, userID, version, next, after, p, pageSize)
			}
			if err != nil || done.Replaced {
				return done != nil && done.Replaced, err
			}
			if examined += int64(done.Examined); tell != nil {
				tell(examined, max(all, examined))
			}
			if done.Examined < pageSize {
				break
			}
			next, after = *done.Last, *done.LastID
		}
	}
	return false, nil
}

// few joins the periods when there are many, as after an import in portions.
func few(periods []period) []period {
	if len(periods) <= mostPeriods {
		return periods
	}
	all := periods[0]
	for _, p := range periods {
		if p.Through.After(all.Through) || p.Through.Equal(all.Through) && p.Inclusive {
			all.Through, all.Inclusive = p.Through, p.Inclusive
		}
	}
	return []period{all}
}

// result is what a step of the repair has done.
type result struct {
	Examined int
	Ready    bool // all points of the user have evidence
	Busy     bool // somebody else works on the user
	Replaced bool // there is another map
}

var errKeepChanges = errors.New("the map was replaced")

// repairNext takes the changes of a user over into the state of the repair, and finds the evidence of the next points. With a size of 0 it
// only does the first, which is enough for a user who has all evidence already.
func (s *Service) repairNext(ctx context.Context, userID uuid.UUID, version string, size int) (r result, err error) {
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		r, err = store{tx}.repair(ctx, userID, version, size)
		if err == nil && r.Replaced {
			return errKeepChanges
		}
		return err
	})
	switch {
	case errors.Is(err, errKeepChanges):
		return result{Replaced: true}, nil
	case pg.IsLockConflict(err): // the other transaction may take hours
		return result{Busy: true}, nil
	}
	return r, err
}

func (s store) repair(ctx context.Context, userID uuid.UUID, version string, size int) (result, error) {
	if installed, err := s.version(ctx); err != nil || installed != version {
		return result{Replaced: true}, err
	}
	state, err := s.lockState(ctx, userID)
	if err != nil || state == nil {
		return result{Busy: true}, err
	}
	from, through, err := s.takeChanges(ctx, userID, version)
	if err != nil {
		return result{}, err
	}
	if state.Version == nil || *state.Version != version {
		state.Version, state.Next, state.NextID, state.Through = &version, nil, nil, nil
		missing, err := s.anyMissing(ctx, userID, version, beginning, endOfTime)
		if err != nil {
			return result{}, err
		}
		if missing {
			state.Next = &beginning
			if state.Through, err = s.lastPoint(ctx, userID); err != nil {
				return result{}, err
			}
		}
	} else if from != nil {
		if state.Next == nil || !from.After(*state.Next) {
			state.Next, state.NextID = from, nil
		}
		if state.Through == nil || through.After(*state.Through) {
			state.Through = through
		}
	}
	if state.Next == nil || state.Through == nil {
		return result{Ready: true}, s.finish(ctx, userID, version)
	}
	if size == 0 {
		return result{}, s.saveState(ctx, userID, *state)
	}
	after := int64(-1)
	if state.NextID != nil {
		after = *state.NextID
	}
	done, err := s.classifyPage(ctx, userID, version, *state.Next, after, period{*state.Next, *state.Through, true}, size)
	if err != nil || done.Replaced {
		return result{Replaced: true}, err
	}
	if done.Examined < size {
		return result{Examined: done.Examined, Ready: true}, s.finish(ctx, userID, version)
	}
	state.Next, state.NextID = done.Last, done.LastID
	return result{Examined: done.Examined}, s.saveState(ctx, userID, *state)
}

func (s store) finish(ctx context.Context, userID uuid.UUID, version string) error {
	return s.saveState(ctx, userID, state{Version: &version})
}

// repair finds all missing evidence of a user, in short transactions. A job somebody waits for is patient when others work on
// the user; else it returns false then, and is tried again later.
func (s *Service) repair(ctx context.Context, userID uuid.UUID, version string, jobID *uuid.UUID) (ready bool, err error) {
	if ready, err := s.ready(ctx, userID, version); err != nil || ready {
		return ready, err
	}
	var total, processed int64
	if jobID != nil {
		if total, err = s.countPending(ctx, userID, version); err != nil {
			return false, err
		}
	}
	report := func(phase string, points bool) error {
		if jobID == nil {
			return nil
		}
		p := progress{evidence: running, phase: phase, percent: 72}
		if points {
			total = max(total, processed)
			p.percent += int(27 * math.Min(1, float64(processed)/float64(max(1, total))))
			p.processed, p.points = &processed, &total
		}
		return s.updateJob(ctx, *jobID, p)
	}
	if err := report("Classifying GPS water evidence", true); err != nil {
		return false, err
	}
	for deadline := time.Now().Add(busyPatience); ; {
		r, err := s.repairNext(ctx, userID, version, pageSize)
		if err != nil {
			return false, err
		}
		waitFor := ""
		if r.Busy {
			waitFor = "Waiting for GPS water evidence"
		}
		if r.Replaced {
			current, err := s.version(ctx)
			if err != nil {
				return false, err
			}
			if current == "" {
				waitFor = "Waiting for water dataset import"
			} else {
				version = current
			}
		}
		if (r.Busy || r.Replaced) && jobID == nil {
			slog.Info("water evidence of a user is completed later, because others work on it", "user", userID)
			return false, nil
		}
		if waitFor != "" {
			if time.Now().After(deadline) {
				return false, errors.New("timed out: " + waitFor)
			}
			if err := report(waitFor, false); err != nil {
				return false, err
			}
			if err := s.wait(ctx); err != nil {
				return false, err
			}
			continue
		}
		processed += int64(r.Examined)
		if err := report("Classifying GPS water evidence", true); err != nil || r.Ready {
			return r.Ready, err
		}
	}
}

func (s *Service) wait(ctx context.Context) error {
	select {
	case <-time.After(s.poll):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Maintain is the regular job. Points can lose their evidence or never get it: when they are moved or imported, or when
// there is a new map.
func (s *Service) Maintain(ctx context.Context) (err error) {
	defer func(begun time.Time) {
		s.metrics.Since("geopulse_boat_evidence_duration_seconds", begun, "component", "boat", "operation", "maintenance", "result", metrics.Result(err))
	}(s.metrics.Start())
	if err := s.forget(ctx, 40*s.cfg.UsersPerRun); err != nil {
		return err
	}
	version, err := s.version(ctx)
	if err != nil || version == "" {
		return err
	}
	if err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (store{tx}).limitWaiting(ctx, repairPatience); err != nil {
			return err
		}
		return store{tx}.dropClassified(ctx, version)
	}); err != nil && !pg.IsLockConflict(err) {
		return err
	}
	users, err := s.unready(ctx, version, s.byDefault(), s.cfg.UsersPerRun)
	if err != nil {
		return err
	}
	for _, user := range users {
		ready, err := s.repair(ctx, user, version, nil)
		result := metrics.Result(err)
		if err == nil && !ready {
			result = "deferred"
		}
		s.metrics.Add("geopulse_boat_evidence_maintenance_users_total", 1, "component", "boat", "result", result)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("water evidence of a user is not complete", "user", user, "error", err)
		}
	}
	return nil
}

// forget drops the changes of users without boat trips, which would grow for ever. If they want boats later, the repair begins
// from the start.
func (s *Service) forget(ctx context.Context, most int) error {
	users, err := s.withoutBoats(ctx, s.byDefault(), most)
	if err != nil {
		return err
	}
	for _, user := range users {
		err := pg.InTx(ctx, s.db, func(tx pg.DB) error { return store{tx}.forgetUser(ctx, user, s.byDefault()) })
		if err != nil && !pg.IsLockConflict(err) {
			return err
		}
	}
	return nil
}

func (s store) forgetUser(ctx context.Context, userID uuid.UUID, byDefault bool) error {
	locked, err := s.lockState(ctx, userID)
	if err != nil || locked == nil {
		return err
	}
	// They may have switched boats on since.
	if uses, err := s.usesBoats(ctx, userID, byDefault); err != nil || uses {
		return err
	}
	if err := s.dropChanges(ctx, userID); err != nil {
		return err
	}
	return s.saveState(ctx, userID, state{})
}

// Measure lets this package count and measure its work.
func (s *Service) Measure(m *metrics.Registry) { s.metrics = m }
