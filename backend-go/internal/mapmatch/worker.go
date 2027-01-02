package mapmatch

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/valhalla"
)

const (
	idle        = "IDLE"
	discovering = "DISCOVERING"
	matching    = "MATCHING"
	stopped     = "BLOCKED" // by an error
)

// worker is what administrators see of the work in the background. It runs at most once at the same time.
type worker struct {
	mu             sync.Mutex
	running, again bool
	phase          string
	trigger        string // why it runs, or ran the last time
	failure        string
	started, ended *time.Time
}

func (w *worker) enter(phase string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.phase = phase
}

// Wake lets the worker look for work. When it is running already it will look once more, however often it is woken.
func (s *Service) Wake(why string) {
	w := &s.worker
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running {
		w.again = true
		return
	}
	w.running, w.again = true, false
	w.trigger, w.failure, w.started = why, "", new(time.Now().UTC())
	s.background.Go(s.work)
}

func (s *Service) work(ctx context.Context) {
	w := &s.worker
	for {
		begun := s.metrics.Start()
		err := s.workOff(ctx)
		s.metrics.Since("geopulse_map_matching_worker_duration_seconds", begun, "component", "map_matching", "result", metrics.Result(err))
		w.mu.Lock()
		w.phase, w.ended = idle, new(time.Now().UTC())
		if err != nil && ctx.Err() == nil {
			slog.Error("trips not matched with roads", "trigger", w.trigger, "error", err)
			w.phase, w.failure = stopped, err.Error()
		}
		if !w.again || ctx.Err() != nil {
			w.running = false
			w.mu.Unlock()
			return
		}
		w.again, w.trigger, w.failure, w.started = false, "coalesced wake", "", new(time.Now().UTC())
		w.mu.Unlock()
	}
}

// Check is the regular look for work: trips that shall be tried again, and those that have not changed for a while.
func (s *Service) Check(context.Context) error {
	s.Wake("watchdog")
	return nil
}

// workOff does everything that is waiting. It looks through more trips than it matches, because that needs no other server.
func (s *Service) workOff(ctx context.Context) error {
	o, err := s.options(ctx)
	if err != nil || !o.enabled() || !o.hasServer() {
		return err
	}
	db := store{s.db}
	recovered, err := db.recover(ctx)
	if err != nil {
		return err
	}
	s.metrics.Add("geopulse_map_matching_retry_recovered_total", recovered, "component", "map_matching")
	if err := db.recount(ctx); err != nil {
		return err
	}
	accuracies := map[uuid.UUID]*float64{}
	for ctx.Err() == nil {
		if o, err = s.options(ctx); err != nil || !o.enabled() || !o.hasServer() {
			return err
		}
		s.worker.enter(discovering)
		found, err := s.discover(ctx, o, accuracies)
		if err != nil {
			return err
		}
		s.worker.enter(matching)
		targets, err := db.claim(ctx, o.number("worker.batch-size"), o.automatic(), o.backfill())
		if err != nil {
			return err
		}
		for i := range targets {
			accuracy, err := s.maxAccuracy(ctx, targets[i].UserID, accuracies)
			if err != nil {
				return err
			}
			if err := s.match(ctx, o, &targets[i], accuracy); err != nil {
				return err
			}
		}
		if found == 0 && len(targets) == 0 {
			return nil
		}
	}
	return ctx.Err()
}

func (s *Service) maxAccuracy(ctx context.Context, userID uuid.UUID, known map[uuid.UUID]*float64) (*float64, error) {
	if accuracy, ok := known[userID]; ok {
		return accuracy, nil
	}
	config, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	known[userID] = config.MaxAccuracy()
	return known[userID], nil
}

const discoverAtOnce = 50

// discover looks through the next trips of one user and queues them. It returns how many there were.
func (s *Service) discover(ctx context.Context, o options, accuracies map[uuid.UUID]*float64) (found int, err error) {
	db := store{s.db}
	r, err := db.claimRange(ctx, o.automatic(), o.backfill())
	if err != nil || r == nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			if e := db.release(context.WithoutCancel(ctx), r); e != nil {
				slog.Error("a period of trips stays locked", "user", r.UserID, "error", e)
			}
		}
	}()
	limit := max(discoverAtOnce, o.number("worker.batch-size"))
	trips, err := db.tripsAfter(ctx, r.UserID, r.Cursor, r.CursorTrip, r.End, limit)
	if err != nil {
		return 0, err
	}
	if len(trips) == 0 {
		r.Cursor, r.CursorTrip = r.End, lastTrip
		return 0, db.advance(ctx, r, 0, true)
	}
	accuracy, err := s.maxAccuracy(ctx, r.UserID, accuracies)
	if err != nil {
		return 0, err
	}
	done := len(trips) < limit
	stable := time.Now().Add(-o.quietPeriod())
	for i := range trips {
		t := &trips[i]
		// A trip that has just ended may still change with the next point. It is looked at when it has not for a while, and those after it too.
		if t.end().After(stable) {
			r.EligibleAt, done = t.end().Add(o.quietPeriod()), false
			break
		}
		if _, err := s.resolve(ctx, o, r.UserID, t, r.Source, accuracy); err != nil {
			return 0, err
		}
		r.Cursor, r.CursorTrip = t.Start, t.TripID
		found++
	}
	return found, db.advance(ctx, r, found, done)
}

// Begin is called at the start of the server.
func (s *Service) Begin(ctx context.Context) error {
	o, err := s.options(ctx)
	if err == nil && o.backfill() {
		err = store{s.db}.addAll(ctx)
	}
	s.Wake("startup")
	return err
}

// TimelineChanged looks through a period again, because there are other trips now.
func (s *Service) TimelineChanged(ctx context.Context, userID uuid.UUID, from, to time.Time) error {
	o, err := s.options(ctx)
	if err != nil || !o.enabled() || !o.automatic() || !to.After(from) {
		return err
	}
	if err := (store{s.db}).addRange(ctx, userID, from, to, automatic); err != nil {
		return err
	}
	s.Wake("timeline changed")
	return nil
}

// SettingChanged is called after an administrator has changed a setting of the map matching. Changes that make other results do not start
// everything again: that takes a decision of the administrator, see Rebuild.
func (s *Service) SettingChanged(ctx context.Context, key string) error {
	o, err := s.options(ctx)
	if err == nil && key == "map-matching.backfill.enabled" && o.enabled() && o.backfill() {
		err = store{s.db}.addAll(ctx)
	}
	s.Wake("setting changed: " + key)
	return err
}

// DeleteOld removes results nobody needs any more.
func (s *Service) DeleteOld(ctx context.Context) error {
	n, err := store{s.db}.deleteOld(ctx)
	if n > 0 {
		slog.Info("ways of deleted trips removed", "count", n)
	}
	return err
}

//openapi:schema MapMatchingRebuildMode
type rebuildMode string

const (
	unsuccessful rebuildMode = "UNSUCCESSFUL"
	all          rebuildMode = "ALL"
)

// Rebuild matches the whole history again: only what had no result, or everything.
func (s *Service) Rebuild(ctx context.Context, mode string, adminID uuid.UUID, ip string) (*rebuilt, error) {
	o, err := s.options(ctx)
	switch {
	case err != nil:
		return nil, err
	case !o.enabled():
		return nil, problem.BadRequest("MAP_MATCHING_DISABLED", "Map matching is disabled")
	case !o.backfill():
		return nil, problem.BadRequest("MAP_MATCHING_BACKFILL_DISABLED", "Historical backfill is disabled")
	case !o.hasServer():
		return nil, problem.BadRequest("MAP_MATCHING_PROVIDER_NOT_CONFIGURED", "Valhalla is not configured")
	}
	done := &rebuilt{Mode: rebuildMode(strings.ToUpper(strings.TrimSpace(mode)))}
	entry := audit.Entry{Admin: &adminID, Action: "MAP_MATCHING_HISTORICAL_REBUILD", Target: "SETTING", TargetID: "map-matching.historical-rebuild", IP: ip}
	switch done.Mode {
	case "":
		done.Mode = unsuccessful
	case unsuccessful:
	case all:
		entry.Action, entry.TargetID = "MAP_MATCHING_CACHE_CLEARED", "map-matching.cache"
	default:
		return nil, problem.BadRequest("MAP_MATCHING_MODE_INVALID", "Unknown map matching mode: "+mode)
	}
	err = pg.InTx(ctx, s.db, func(tx pg.DB) (err error) {
		db := store{tx}
		if done.Mode == all {
			done.Affected, err = db.deleteAll(ctx)
		} else {
			done.Affected, done.Purged, err = db.retryAll(ctx)
		}
		if err != nil {
			return err
		}
		if done.Users, err = db.restartAll(ctx); err != nil {
			return err
		}
		entry.Details = map[string]any{"mode": done.Mode, "queuedUsers": done.Users, "affectedTargets": done.Affected}
		return audit.Log(ctx, tx, entry)
	})
	if err != nil {
		return nil, err
	}
	if done.Users > 0 {
		s.Wake("admin map matching re-run")
	}
	return done, nil
}

// State tells administrators how far everything is.
func (s *Service) State(ctx context.Context) (*State, error) {
	o, err := s.options(ctx)
	if err != nil {
		return nil, err
	}
	state := &State{Enabled: o.enabled(), Configured: o.url() != ""}
	if err := (store{s.db}).state(ctx, state); err != nil {
		return nil, err
	}
	state.Backfill.Enabled = o.backfill()
	state.Backfill.calculate()
	state.Queue.Queued, state.Queue.Processing = state.Diagnostics.ByStatus[pending], state.Diagnostics.ByStatus[processing]
	w := &s.worker
	w.mu.Lock()
	defer w.mu.Unlock()
	state.Worker.Running, state.Worker.Phase, state.Worker.StartedAt = w.running, w.phase, w.started
	state.Diagnostics.LastCompleted = w.ended
	if w.trigger != "" {
		state.Worker.Trigger = new(w.trigger)
	}
	if w.failure != "" {
		state.Worker.LastError = new(w.failure)
	}
	return state, nil
}

const maxDetail = 500

// Test asks the configured server whether it is there, also when the map matching is switched off.
func (s *Service) Test(ctx context.Context) (*tested, error) {
	o, err := s.options(ctx)
	if err != nil {
		return nil, err
	}
	if o.url() == "" {
		return &tested{Provider: provider, Detail: new("Valhalla base URL is not configured")}, nil
	}
	server := valhalla.NewServer(o.Values)
	result := &tested{Provider: provider, URL: server.URL + "/status"}
	if err = server.Ping(ctx); err == nil {
		s.health.Succeeded(ctx, health.MapMatching, provider)
		result.Success, result.Status = true, 200
		return result, nil
	}
	detail := "Valhalla connection failed"
	if status, text := valhalla.StatusOf(err), []rune(valhalla.TextOf(err)); status != 0 {
		result.Status, detail = status, "Valhalla endpoint returned an error"
		if len(text) > 0 {
			detail = string(text[:min(len(text), maxDetail)])
		}
	}
	result.Detail = &detail
	s.health.Failed(ctx, health.MapMatching, provider, health.Unavailable, valhalla.CodeOf(err), detail)
	return result, nil
}

// Health is what the dashboard of administrators shows.
//
//openapi:schema MapMatchingHealth
type Health struct {
	Enabled        bool          `json:"enabled"`
	Configured     bool          `json:"configured"`
	Provider       string        `json:"provider"`
	ProviderHealth *health.State `json:"providerHealth"`
	Status         *State        `json:"status"`
}

func (s *Service) Health(ctx context.Context) (*Health, error) {
	state, err := s.State(ctx)
	if err != nil {
		return nil, err
	}
	const provider = "valhalla" // there is no other
	server, err := health.NewStore(s.db).Of(ctx, health.MapMatching, provider)
	return &Health{state.Enabled, state.Configured, provider, server, state}, err
}
