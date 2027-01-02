package weather

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
)

const (
	idle        = "IDLE"
	fetching    = "FETCHING"
	discovering = "DISCOVERING"
	current     = "DISCOVERING_ONGOING"
	blockedNow  = "BLOCKED"
)

// worker is what administrators see of the work. It runs at most once at the same time.
type worker struct {
	mu             sync.Mutex
	running, again bool
	phase          string
	trigger        string // why it runs, or ran the last time
	blocked        string // why it stopped before everything was done
	started, ended *time.Time
	nextDiscovery  time.Time // of the places where users are now
}

func (w *worker) set(change func(w *worker)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	change(w)
}

// Wake lets the worker look for work. When it is running already it will look once more, however often it is woken.
func (s *Service) Wake(why string) (alreadyRunning bool) {
	w := &s.worker
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running {
		w.again = true
		return true
	}
	w.running, w.again, w.trigger, w.started = true, false, why, new(time.Now().UTC())
	s.background.Go(s.work)
	return false
}

func (s *Service) work(ctx context.Context) {
	w := &s.worker
	for {
		begun := s.metrics.Start()
		blocked, err := s.workOff(ctx)
		s.metrics.Since("geopulse_weather_worker_duration_seconds", begun, "component", "weather", "result", metrics.Result(err))
		if err != nil && ctx.Err() == nil {
			slog.Error("weather not fetched", "trigger", w.trigger, "error", err)
			blocked = err.Error()
		}
		w.mu.Lock()
		w.phase, w.blocked, w.ended = idle, blocked, new(time.Now().UTC())
		if blocked != "" {
			w.phase = blockedNow
		}
		if !w.again || ctx.Err() != nil {
			w.running = false
			w.mu.Unlock()
			return
		}
		w.again, w.trigger, w.started = false, "coalesced wake", new(time.Now().UTC())
		w.mu.Unlock()
	}
}

// workOff does everything that is waiting: first the current weather, then targets, and more of the past when there are none. It returns why it had to stop.
func (s *Service) workOff(ctx context.Context) (blocked string, err error) {
	o, err := s.options(ctx)
	if err != nil {
		return "", err
	}
	if !o.enabled() {
		return "Weather integration is disabled", nil
	}
	db := store{s.db}
	if err := db.recoverTargets(ctx, o.duration("weather.targets.in-progress-timeout-minutes", time.Minute), o.Bool("weather.failed-target-retry.enabled"),
		o.duration("weather.failed-target-retry.cooldown-hours", time.Hour)); err != nil {
		return "", err
	}
	for ctx.Err() == nil {
		if o, err = s.options(ctx); err != nil || !o.enabled() {
			return "", err
		}
		if err := s.discover(ctx, o); err != nil {
			return "", err
		}
		s.worker.set(func(w *worker) { w.phase = fetching })
		done, err := s.fetchNext(ctx, o)
		if err != nil || done.blocked != "" {
			return done.blocked, err
		}
		if done.claimed {
			continue
		}
		if !o.backfill() {
			return "", nil
		}
		s.worker.set(func(w *worker) { w.phase = discovering })
		if more, err := s.backfillNext(ctx, o); err != nil || !more {
			return "", err
		}
	}
	return "", ctx.Err()
}

// discover adds the places where users are now, once in an interval.
func (s *Service) discover(ctx context.Context, o options) error {
	due := false
	s.worker.set(func(w *worker) {
		if due = o.ongoing() && !time.Now().Before(w.nextDiscovery); due {
			w.phase = current
		}
	})
	if !due {
		return nil
	}
	now, interval := time.Now(), o.interval()
	seconds := int64(interval.Seconds())
	hour := time.Unix(now.Unix()-now.Unix()%seconds, 0).UTC().Truncate(time.Hour)
	start := s.metrics.Start()
	err := (store{s.db}).addCurrentPlaces(ctx, o.primary(), o.buckets(), hour, max(time.Hour, 2*interval))
	s.stage(start, "enqueue_targets", "ONGOING", metrics.Result(err))
	if err != nil {
		return err
	}
	s.worker.set(func(w *worker) { w.nextDiscovery = now.Add(interval) })
	return nil
}

// Check wakes the worker when there is something to do. It is meant to be called every minute.
func (s *Service) Check(ctx context.Context) error {
	begun := s.metrics.Start()
	due, err := s.isDue(ctx)
	result := map[bool]string{true: "wake", false: "idle"}[due]
	if err != nil {
		result = metrics.Result(err)
	}
	s.metrics.Since("geopulse_weather_watchdog_duration_seconds", begun, "component", "weather", "result", result)
	if due {
		s.Wake("watchdog")
	}
	return err
}

func (s *Service) isDue(ctx context.Context) (due bool, err error) {
	o, err := s.options(ctx)
	if err != nil || !o.enabled() {
		return false, err
	}
	s.worker.set(func(w *worker) { due = o.ongoing() && !time.Now().Before(w.nextDiscovery) })
	if !due {
		queue, err := store{s.db}.state(ctx, o.duration("weather.targets.in-progress-timeout-minutes", time.Minute))
		if err != nil {
			return false, err
		}
		blocked, err := s.blocked(ctx, o)
		if err != nil {
			return false, err
		}
		used, err := store{s.db}.requestsToday(ctx)
		if err != nil {
			return false, err
		}
		waiting := queue.Claimable
		if used >= o.limitFor(false) {
			waiting = queue.Current
		}
		due = queue.Unfinished > 0 || waiting > 0 && blocked == "" || queue.Targets["PENDING"] == 0 && queue.Ranges > 0 && o.backfill()
	}
	return due, nil
}

// Report is what administrators see of the weather.
func (s *Service) Report(ctx context.Context) (*Report, error) {
	answer := &Report{} // the worker first: when it rests, the numbers are those of the end
	s.worker.set(func(w *worker) {
		answer.Blocked, answer.LastCompletedAt = optional(w.blocked), w.ended
		answer.Processing = processing{Running: w.running, Phase: w.phase, Trigger: optional(w.trigger), Reason: optional(w.blocked), StartedAt: w.started}
		if w.running && w.again {
			answer.Processing.Waiting = 1
		}
	})
	o, err := s.options(ctx)
	if err != nil {
		return nil, err
	}
	status, err := s.statusOf(ctx)
	if err != nil {
		return nil, err
	}
	queue, err := store{s.db}.state(ctx, time.Hour)
	if err != nil {
		return nil, err
	}
	used, err := store{s.db}.requestsToday(ctx)
	if err != nil {
		return nil, err
	}
	state, err := health.NewStore(s.db).Of(ctx, health.Weather, status.Provider)
	if err != nil {
		return nil, err
	}
	answer.Enabled, answer.Configured, answer.Provider, answer.Health = status.Enabled, status.Configured, status.Provider, state
	answer.DailyLimit, answer.Reserve, answer.Used, answer.Remaining = o.dailyLimit(), o.reserve(), int64(used), int64(max(0, o.dailyLimit()-used))
	answer.Targets, answer.Claimable, answer.Oldest, answer.Newest = queue.Targets, queue.Claimable, queue.Oldest, queue.Newest
	answer.Reconciliation = ranges{queue.Ranges, queue.Ranges, queue.OldestRange, queue.OldestCursor, queue.NewestRangeEnd, time.Now().UTC()}
	return answer, nil
}

func (s *Service) statusOf(ctx context.Context) (status Status, err error) {
	o, err := s.options(ctx)
	if err != nil {
		return status, err
	}
	p, err := o.provider(o.primary())
	if err != nil {
		return status, err
	}
	return Status{o.enabled(), p.usable(), p.key, attribution(p.key)}, nil
}
