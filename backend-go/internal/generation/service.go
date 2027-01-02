package generation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/memory"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// ErrBusy means that the timeline of the user is being rebuilt already, maybe by the Java backend.
var ErrBusy = errors.New("timeline is being rebuilt already")

type Service struct {
	db       *pg.Pool
	configs  *timelineconfig.Store
	geocoder Geocoder
	water    Water

	visits  Visits // nil until the trips are there
	changed func(ctx context.Context, userID uuid.UUID, from, to time.Time) error

	// sessions has a place for each Read and Change at the same time. All of them keep a connection until they are done and may need a second one, to
	// store an address or to find it. With as many as the pool has connections, all would wait for each other, and everybody else for them.
	// As many are left to the rebuilds, which have a limit of their own, and one to the rest.
	sessions chan struct{}

	logMemory bool              // write to the log how much memory each part of a rebuild needs
	metrics   *metrics.Registry // or nil
}

func NewService(db *pg.Pool, configs *timelineconfig.Store, geocoder Geocoder, water Water, logMemory bool) *Service {
	return &Service{db: db, configs: configs, geocoder: geocoder, water: water, logMemory: logMemory, sessions: make(chan struct{}, max(1, (db.Config().MaxConns-1)/2))}
}

// enter waits until another session may begin.
func (s *Service) enter(ctx context.Context) (leave func(), err error) {
	select {
	case s.sessions <- struct{}{}:
		return func() { <-s.sessions }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Visits compares the plans of trips with the timeline, after stays have been made again.
type Visits interface {
	MatchVisits(ctx context.Context, userID uuid.UUID) error
}

func (s *Service) MatchesVisits(v Visits) { s.visits = v }

// OnChange calls work after each rebuild with the time in which the timeline may be another one. Its errors are only logged.
func (s *Service) OnChange(work func(ctx context.Context, userID uuid.UUID, from, to time.Time) error) {
	s.changed = work
}

// Session is the work on the timeline of one user in one transaction.
type Session struct {
	UserID uuid.UUID
	Tx     pg.DB
	// Addresses is where addresses are found that were stored since the work began. The geocoder does that in a transaction of its own, which a view
	// of the timeline does not show.
	Addresses pg.DB

	o        *options
	geocoder Geocoder
	job      *follower // nil when nobody follows this work

	waterMap   Water
	water      string // the version of the water map that is used, or "" without boat trips
	waterReady bool   // nothing has to be prepared any more

	logMemory bool
	metrics   *metrics.Registry
}

func (t *Session) pointsBetween(ctx context.Context, from, to Micros) ([]Point, error) {
	return pointsBetween(ctx, t.Tx, t.UserID, t.water, from, to)
}

// checkpoint logs the memory in use, if that is switched on.
func (t *Session) checkpoint(stage string, counts ...any) {
	if t.logMemory {
		logMemory(t.UserID, stage, counts...)
	}
}

func logMemory(userID uuid.UUID, stage string, counts ...any) {
	slog.Info("timeline memory", "user", userID, "stage", stage, slog.Group("counts", counts...), "memory", memory.Details())
}

// Read calls work with a view of the timeline that does not change meanwhile.
func (s *Service) Read(ctx context.Context, userID uuid.UUID, work func(*Session) error) error {
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return err
	}
	if cfg.BoatEnabled { // in the view it would not be seen any more
		if _, err := s.water.Prepare(ctx, s.db, userID, Micros(0).Time(), endOfTime.Time(), nil); err != nil {
			return fmt.Errorf("boat trips: %w", err)
		}
	}
	leave, err := s.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	return pg.InView(ctx, s.db, func(tx pg.DB) error {
		t, err := s.open(ctx, tx, userID)
		if err != nil {
			return err
		}
		t.waterReady, t.Addresses = true, s.db
		return work(t)
	})
}

// Change calls work while nothing else can change the timeline. It fails with ErrBusy when something else does.
func (s *Service) Change(ctx context.Context, userID uuid.UUID, work func(*Session) error) error {
	leave, err := s.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if locked, err := tryLockTimeline(ctx, tx, userID); err != nil {
			return err
		} else if !locked {
			return ErrBusy
		}
		t, err := s.open(ctx, tx, userID)
		if err != nil {
			return err
		}
		return work(t)
	})
}

// In is a session in the transaction of an import, which adds the points and the corrections of the timeline.
func (s *Service) In(ctx context.Context, tx pg.DB, userID uuid.UUID) (*Session, error) {
	if err := lockTimeline(ctx, tx, userID); err != nil {
		return nil, err
	}
	return s.open(ctx, tx, userID)
}

func (s *Service) open(ctx context.Context, tx pg.DB, userID uuid.UUID) (*Session, error) {
	cfg, err := s.configs.In(tx).ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	var water string
	if cfg.BoatEnabled {
		if water, err = s.water.Version(ctx, tx); err != nil {
			return nil, err
		}
	}
	o := newOptions(&cfg)
	return &Session{UserID: userID, Tx: tx, Addresses: tx, o: &o, geocoder: s.geocoder, waterMap: s.water, water: water, logMemory: s.logMemory}, nil
}

// Result describes a finished run.
type Result struct {
	Points, Stays, Trips, Gaps int
	From                       time.Time
	To                         time.Time // zero: until now
}

func (r *Result) to() time.Time {
	if r.To.IsZero() {
		return time.Now()
	}
	return r.To
}

func (r *Result) count(events []*Event) {
	r.Stays, r.Trips, r.Gaps = 0, 0, 0
	for _, e := range events {
		switch e.Kind {
		case Stay:
			r.Stays++
		case Trip:
			r.Trips++
		case Gap:
			r.Gaps++
		}
	}
}

// Update brings the timeline of a user up to date: it does the pending rebuild, or else only extends the data gap that
// is going on.
func (s *Service) Update(ctx context.Context, userID uuid.UUID) (*Result, error) {
	return s.update(ctx, userID, nil)
}

func (s *Service) update(ctx context.Context, userID uuid.UUID, job *follower) (*Result, error) {
	return s.run(ctx, userID, job, func(t *Session) (*Result, error) {
		if err := renamePlaces(ctx, t.Tx, userID); err != nil {
			return nil, err
		}
		pending, err := pendingRequest(ctx, t.Tx, userID)
		if err != nil {
			return nil, err
		}
		switch {
		case pending == nil:
			return nil, t.extendGap(ctx)
		case pending.parked():
			// The rebuild fails again and again. The latest stays must not suffer from that.
			return t.rebuild(ctx, Micros(time.Now().UnixMicro()), nil, true)
		case pending.WindowTo != nil:
			if result, err := t.rebuildWindow(ctx, pending); err != nil || result != nil {
				return result, err
			}
		}
		return t.rebuild(ctx, pending.RebuildFrom, pending, true)
	})
}

// RebuildAll replaces the whole timeline of a user.
func (s *Service) RebuildAll(ctx context.Context, userID uuid.UUID) (*Result, error) {
	return s.RebuildFrom(ctx, userID, time.Unix(0, 0))
}

// RebuildFrom replaces the timeline from the last stay before a moment on, or from earlier if that is requested as well.
func (s *Service) RebuildFrom(ctx context.Context, userID uuid.UUID, from time.Time) (*Result, error) {
	return s.rebuildFrom(ctx, userID, from, nil)
}

func (s *Service) rebuildFrom(ctx context.Context, userID uuid.UUID, from time.Time, job *follower) (*Result, error) {
	return s.run(ctx, userID, job, func(t *Session) (*Result, error) {
		pending, err := pendingRequest(ctx, t.Tx, userID)
		if err != nil {
			return nil, err
		}
		start := max(0, Micros(from.UnixMicro()))
		if pending != nil {
			start = min(start, pending.RebuildFrom)
		}
		return t.rebuild(ctx, start, pending, false)
	})
}

// Measure lets this package count and measure its work.
func (s *Service) Measure(m *metrics.Registry) { s.metrics = m }

// metricTrigger names what started a rebuild as the Java backend does, because dashboards filter by it.
func metricTrigger(job *follower) string {
	switch {
	case job == nil:
		return "realtime"
	case job.job.Type == fullRebuild || job.job.Type == partialRebuild:
		return "manual"
	}
	return strings.ToLower(string(job.job.Type))
}

func (t *Session) stage(begun time.Time, name string, err error) {
	if t.metrics != nil {
		t.metrics.Since("geopulse_timeline_regeneration_stage_duration_seconds", begun,
			"component", "timeline", "trigger", metricTrigger(t.job), "stage", name, "result", metrics.Result(err))
	}
}

func (s *Service) measure(begun time.Time, job *follower, result *Result, err error) {
	trigger, outcome := metricTrigger(job), metrics.Result(err)
	if errors.Is(err, ErrBusy) {
		outcome = "skipped"
	}
	labels := []string{"component", "timeline", "trigger", trigger, "result", outcome}
	s.metrics.Since("geopulse_timeline_regeneration_duration_seconds", begun, labels...)
	s.metrics.Add("geopulse_timeline_regeneration_runs_total", 1, labels...)
	if err == nil && result != nil {
		s.metrics.Add("geopulse_timeline_regeneration_gps_points_total", int64(result.Points), "component", "timeline", "trigger", trigger, "result", "processed")
		s.metrics.Add("geopulse_timeline_regeneration_events_total", int64(result.Stays+result.Trips+result.Gaps), "component", "timeline", "trigger", trigger, "stage", "final", "result", "processed")
	}
}

func (s *Service) run(ctx context.Context, userID uuid.UUID, job *follower, work func(*Session) (*Result, error)) (result *Result, err error) {
	defer func(begun time.Time) { s.measure(begun, job, result, err) }(s.metrics.Start())
	if err = s.ensureWater(ctx, userID, job); err == nil {
		err = s.Change(ctx, userID, func(t *Session) (err error) {
			t.job, t.metrics = job, s.metrics
			t.checkpoint("start")
			result, err = work(t)
			t.checkpoint("before_commit")
			return err
		})
	}
	if s.logMemory {
		logMemory(userID, "after_transaction", "committed", err == nil)
	}
	if err == nil && result != nil && s.visits != nil {
		start := s.metrics.Start()
		e := s.visits.MatchVisits(ctx, userID)
		s.metrics.Since("geopulse_timeline_regeneration_stage_duration_seconds", start,
			"component", "timeline", "trigger", metricTrigger(job), "stage", "visit_matching", "result", metrics.Result(e))
		if e != nil { // the timeline is right all the same
			slog.Error("planned visits not compared with the timeline", "user", userID, "error", e)
		}
	}
	if err == nil && result != nil && s.changed != nil {
		start := s.metrics.Start()
		e := s.changed(ctx, userID, result.From, result.to())
		s.metrics.Since("geopulse_timeline_regeneration_stage_duration_seconds", start,
			"component", "timeline", "trigger", metricTrigger(job), "stage", "timeline_changed_event", "result", metrics.Result(e))
		if e != nil {
			slog.Error("nobody was told about a change of the timeline", "user", userID, "error", e)
		}
	}
	if err != nil && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
		if e := recordFailure(ctx, s.db, userID, err); e != nil {
			slog.Error("cannot record a failed rebuild", "user", userID, "error", e)
		}
	}
	return result, err
}

// rebuild replaces the timeline from a stay before the given moment on. With twoStays it starts one stay earlier, which
// is needed when the latest stay itself may change. A nil pending leaves the request as it is.
func (t *Session) rebuild(ctx context.Context, from Micros, pending *request, twoStays bool) (*Result, error) {
	began := time.Now()
	t.job.report("cleaningUp", "Cleaning up old timeline data", 2, 10, nil)
	start, err := t.findRestart(ctx, from, twoStays)
	if err != nil {
		return nil, err
	}
	err = deleteBetween(ctx, t.Tx, t.UserID, start.from, endOfTime)
	t.stage(began, "cleanup", err)
	if err != nil {
		return nil, err
	}
	t.checkpoint("cleanup_end")
	t.job.report("preparingGpsProcessing", "Preparing GPS data processing", 3, 25, nil)
	t.job.summarize(map[string]any{"rebuiltFrom": start.date()})
	d, err := t.detect(ctx, start, endOfTime)
	if err != nil {
		return nil, err
	}
	if d.lost {
		slog.Warn("the stay a rebuild started from is gone; the whole timeline will be rebuilt", "user", t.UserID)
		if err := Request(ctx, t.Tx, t.UserID, time.Unix(0, 0)); err != nil {
			return nil, err
		}
	}
	events, end, err := t.appendCurrentGap(ctx, d.events)
	if err != nil {
		return nil, err
	}
	result, folded, err := t.finish(ctx, events, start.from, max(end, start.from+1))
	if err != nil {
		return nil, err
	}
	if err := t.save(ctx, folded, start.from); err != nil {
		return nil, err
	}
	t.job.summarize(map[string]any{"stays": result.Stays, "trips": result.Trips, "dataGaps": result.Gaps})
	if pending != nil {
		if err := finishRequest(ctx, t.Tx, t.UserID, pending, false); err != nil {
			return nil, err
		}
	}
	if err := t.retryPlace(ctx, folded); err != nil {
		return nil, err
	}
	result.Points = d.points
	t.job.report("finalizing", "Finalizing timeline generation", 9, 95, nil)
	slog.Info("timeline rebuilt", "user", t.UserID, "from", result.From.Format(time.DateOnly), "points", result.Points, "stays", result.Stays,
		"trips", result.Trips, "gaps", result.Gaps, "edits", len(folded.Applied), "took", time.Since(began).Round(time.Millisecond))
	return result, nil
}

// finish applies the user's edits to what was detected and connects trips to favorites.
func (t *Session) finish(ctx context.Context, events []*Event, from, to Micros) (*Result, *Folded, error) {
	t.job.report("applyingCorrections", "Applying corrections", 6, 78, nil)
	stage := t.metrics.Start()
	folded, err := t.applyActive(ctx, events, from, to)
	t.stage(stage, "timeline_edits", err)
	if err != nil {
		return nil, nil, err
	}
	t.job.summarize(map[string]any{"correctionsApplied": len(folded.Applied), "correctionsNotApplied": len(folded.Unapplied)})
	if err := t.namePlaces(ctx, folded.Events); err != nil {
		return nil, nil, err
	}
	// Cutting a gap may leave less than a second of it, which cannot be stored.
	folded.Events = keep(folded.Events, func(e *Event) bool { return e.Kind != Gap || e.End.Seconds() > e.Start.Seconds() })
	snapTrips(folded.Events)
	result := &Result{From: from.Time()}
	result.count(folded.Events)
	return result, folded, nil
}

// save stores new events, and everything that refers to the rows they replace.
func (t *Session) save(ctx context.Context, folded *Folded, from Micros) error {
	if len(folded.Events) > 0 {
		t.job.report("persistingTimeline", "Persisting timeline events to database", 7, 80, nil)
	}
	t.checkpoint("before_persist", "events", len(folded.Events))
	stage := t.metrics.Start()
	err := save(ctx, t.Tx, t.UserID, folded.Events)
	t.stage(stage, "persist", err)
	if err != nil {
		return err
	}
	t.checkpoint("persist_end")
	stage = t.metrics.Start()
	err = saveEffects(ctx, t.Tx, t.UserID, folded, from)
	t.stage(stage, "timeline_correction_effects", err)
	if err != nil {
		return err
	}
	stage = t.metrics.Start()
	err = reattachNotes(ctx, t.Tx, t.UserID)
	t.stage(stage, "notes", err)
	if err != nil {
		return err
	}
	return renamePlaces(ctx, t.Tx, t.UserID)
}

// retryPlace asks for another rebuild when the latest stay has no address, because the provider did not know it or was
// down. A place the user entered needs none.
func (t *Session) retryPlace(ctx context.Context, folded *Folded) error {
	var latest *Event
	for _, e := range folded.Events {
		if e.Kind == Stay {
			latest = e
		}
	}
	if latest == nil || latest.Place.FavoriteID != 0 || latest.Place.GeocodingID != 0 {
		return nil
	}
	for _, effect := range folded.Applied {
		for _, e := range effect.Events {
			if e == latest && effect.Edit.namesPlace() {
				return nil
			}
		}
	}
	return Request(ctx, t.Tx, t.UserID, latest.Start.Time())
}

// detected is what follows from the recorded points alone.
type detected struct {
	events []*Event
	points int
	lost   bool // the stay detection started from did not come out again
}

// detect reads the points before until, without changing the stored timeline.
func (t *Session) detect(ctx context.Context, start restart, until Micros) (result detected, err error) {
	areas, err := loadAreas(ctx, t.Tx, t.UserID)
	if err != nil {
		return result, err
	}
	d := NewDetector(t.o.Config, areas)
	pointsFrom := start.from
	if start.replayFrom != 0 {
		pointsFrom = start.replayFrom
		d.ContinueTrip(start.replayReason)
	}
	stage := t.metrics.Start()
	err = t.prepareWater(ctx, pointsFrom, until)
	t.stage(stage, "boat_prepare", err)
	if err != nil {
		return result, err
	}
	stage = t.metrics.Start()
	progress, err := t.countPoints(ctx, pointsFrom, until)
	t.stage(stage, "count_points", err)
	if err != nil {
		return result, err
	}
	stage = t.metrics.Start()
	result.points, err = eachPoint(ctx, t.Tx, t.UserID, t.water, pointsFrom, until, pointsAtOnce, func(p Point) {
		d.Add(p)
		progress.processed()
	})
	if err != nil {
		t.stage(stage, "state_machine", err)
		return result, err
	}
	progress.report()
	events := d.Finish()
	t.stage(stage, "state_machine", nil)
	t.checkpoint("state_machine_end", "processedPoints", result.points, "events", len(events))
	if start.replayFrom != 0 {
		events = keep(events, func(e *Event) bool { return e.Start >= start.from })
	}
	stage = t.metrics.Start()
	err = t.namePlaces(ctx, events)
	t.stage(stage, "location_resolution", err)
	if err != nil {
		return result, err
	}
	t.checkpoint("location_resolution_end")
	t.job.report("postProcessingTrips", "Post-processing trips and validating detections", 5, 70, nil)
	joiner := newTripJoiner(*t.o, func(from, to Micros) ([]Point, error) { return t.pointsBetween(ctx, from, to) })
	stage = t.metrics.Start()
	events, err = joiner.process(events)
	t.stage(stage, "trip_postprocess", err)
	if err != nil {
		return result, err
	}
	t.checkpoint("trip_postprocess_end", "events", len(events))
	result.events, result.lost = start.keepStay(events)
	if t.o.IsMergeEnabled && len(result.events) > 0 {
		t.job.report("mergingTimeline", "Merging timeline", 6, 75, nil)
		stage = t.metrics.Start()
		result.events = t.o.mergeStays(result.events)
		t.stage(stage, "merge", nil)
		t.checkpoint("merge_end", "events", len(result.events))
	}
	return result, nil
}

// appendCurrentGap adds the time since the last point when it is long enough. It also returns until when the timeline
// may reach: the last event or point, or the end of an event the user inserted after them.
func (t *Session) appendCurrentGap(ctx context.Context, events []*Event) ([]*Event, Micros, error) {
	point, inserted, err := latestInput(ctx, t.Tx, t.UserID)
	if err != nil {
		return nil, 0, err
	}
	var end Micros
	for _, e := range events {
		end = max(end, e.End)
	}
	if point != nil {
		last, now := max(end, Micros(point.UnixMicro())), Micros(time.Now().UnixMicro())
		end = max(end, Micros(point.UnixMicro())+1)
		if t.o.isGap(now - last) {
			events = append(events, &Event{Kind: Gap, Start: last, End: now, Explanation: Explanation{Start: t.o.noPointsSinceLast()}})
			end = now
		}
	}
	if inserted != nil {
		end = max(end, Micros(inserted.UnixMicro()))
	}
	return events, end, nil
}

func (o *options) noPointsSinceLast() Reason {
	return reason("NO_POINTS_SINCE_LAST", param{"thresholdSeconds", float64(o.DataGapThresholdSeconds)})
}

// extendGap moves the end of the current data gap to now, or begins one.
func (t *Session) extendGap(ctx context.Context) error {
	latest, gapStart, err := latestEnd(ctx, t.Tx, t.UserID)
	if err != nil || latest == nil {
		return err
	}
	start, now := Micros(latest.UnixMicro()), time.Now()
	if !t.o.isGap(Micros(now.UnixMicro()) - start) {
		return nil
	}
	if gapStart != nil && gapStart.Equal(*latest) {
		return moveGapEnd(ctx, t.Tx, t.UserID, *latest, now)
	}
	return save(ctx, t.Tx, t.UserID, []*Event{{Kind: Gap, Start: start, End: Micros(now.UnixMicro()), Explanation: Explanation{Start: t.o.noPointsSinceLast()}}})
}
