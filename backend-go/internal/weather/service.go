// Package weather stores the weather at the places of the timeline. Targets, a place and an hour each, wait in a queue in the database; the worker of this
// package fetches them from Open-Meteo or Pirate Weather.
package weather

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Notice is a message for the administrators.
type Notice struct {
	Type, Title, Text string
	About, Key        string // a second one with the same key is not sent
	Metadata          map[string]any
}

type Service struct {
	db         *pg.Pool
	settings   *settings.Store
	background *background.Group
	notify     func(ctx context.Context, tx pg.DB, n Notice) error

	worker  worker
	metrics *metrics.Registry // or nil
}

func NewService(db *pg.Pool, settings *settings.Store, background *background.Group, notify func(ctx context.Context, tx pg.DB, n Notice) error) *Service {
	return &Service{db: db, settings: settings, background: background, notify: notify, worker: worker{phase: idle}}
}

func (s *Service) options(ctx context.Context) (options, error) {
	v, err := s.settings.Get(ctx)
	return options{v}, err
}

// Backfill looks for the weather of a period, of one user or of all.
func (s *Service) Backfill(ctx context.Context, userID *uuid.UUID, from, to *time.Time) (users int64, err error) {
	if from == nil || to == nil || !to.After(*from) {
		return 0, problem.BadRequest("WEATHER_BACKFILL_INVALID", "Weather backfill invalid")
	}
	o, err := s.options(ctx)
	if err != nil {
		return 0, err
	}
	if userID != nil && o.backfill() {
		if exists, err := (store{s.db}).userExists(ctx, *userID); err != nil {
			return 0, err
		} else if !exists {
			return 0, problem.NotFound("WEATHER_TARGET_NOT_FOUND", "Weather target not found")
		}
	}
	return s.queueBackfill(ctx, userID, *from, *to)
}

// DeleteOld removes targets that are finished.
func (s *Service) DeleteOld(ctx context.Context) (err error) {
	defer func(start time.Time) {
		s.metrics.Since("geopulse_weather_job_duration_seconds", start, "component", "weather", "job", "cleanup", "trigger", "scheduled", "result", metrics.Result(err))
	}(s.metrics.Start())
	o, err := s.options(ctx)
	if err != nil || !o.enabled() {
		return err
	}
	const day = 24 * time.Hour
	return store{s.db}.deleteOld(ctx, o.duration("weather.targets.completed-retention-days", day), o.duration("weather.targets.failed-retention-days", day))
}

const (
	afterBadConfiguration = 15 * time.Minute
	tlsAttempts           = 3
)

// afterFailures is how long a server is left alone after its first, second and later failures.
var afterFailures = []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour}

// tomorrow is when a daily limit is over, everywhere.
func tomorrow() time.Time {
	return time.Now().UTC().Truncate(24 * time.Hour).Add(24*time.Hour + 10*time.Minute)
}

var errDailyLimit = errors.New("daily limit of requests")

// reserveUsed is why the past has to wait while the current weather is still fetched.
const reserveUsed = "Daily weather backfill reserve exhausted"

// step is what became of the next targets.
type step struct {
	claimed bool
	saved   int
	blocked string // why nothing more can be fetched now
}

// fetchNext fetches the most important targets.
func (s *Service) fetchNext(ctx context.Context, o options) (step, error) {
	db := store{s.db}
	queue, err := db.state(ctx, time.Hour)
	if err != nil || queue.Targets["PENDING"] == 0 {
		return step{}, err
	}
	primary, err := o.provider(o.primary())
	if err != nil {
		return step{}, err
	}
	if !primary.usable() {
		text := "Primary weather provider is not configured"
		_, err := s.failed(ctx, primary.key, &failure{kind: misconfigured, text: text})
		return step{blocked: text}, err
	}
	if blocked, err := s.blocked(ctx, o); err != nil || blocked != "" {
		return step{blocked: blocked}, err
	}
	used, err := db.requestsToday(ctx)
	if err != nil {
		return step{}, err
	}
	onlyCurrent := used >= o.limitFor(false)
	targets, err := db.claim(ctx, onlyCurrent)
	if err != nil {
		return step{}, err
	}
	if len(targets) == 0 {
		if onlyCurrent && queue.Claimable > 0 {
			return step{blocked: reserveUsed}, nil
		}
		return step{}, nil
	}
	stage := s.metrics.Start()
	saved, err := s.fetch(ctx, o, targets)
	source := requestSource(targets)
	s.stage(stage, "provider_fetch_group", source, weatherResult(err))
	s.metrics.Add("geopulse_weather_targets_total", int64(len(targets)), "component", "weather", "source", source, "result", "claimed")
	s.metrics.Add("geopulse_weather_targets_total", int64(saved), "component", "weather", "source", source, "result", "completed")
	if err == nil {
		return step{claimed: true, saved: saved}, nil
	}
	if ctx.Err() != nil { // the server stops; another one continues
		return step{}, errors.Join(ctx.Err(), db.release(context.WithoutCancel(ctx), targets, time.Now(), "Interrupted"))
	}
	if errors.Is(err, errDailyLimit) {
		if !ongoing(targets) { // somebody else was faster
			return step{claimed: true, blocked: reserveUsed}, db.release(ctx, targets, time.Now(), reserveUsed)
		}
		text, until := "Daily weather request limit exhausted", tomorrow()
		return step{claimed: true, blocked: text}, errors.Join(s.block(ctx, o.primary(), health.OwnQuota, "INTERNAL_QUOTA", text, until), db.release(ctx, targets, until, text))
	}
	f, ok := errors.AsType[*blockedFailure](err)
	if ok {
		return step{claimed: true, blocked: f.text}, db.release(ctx, targets, f.until, f.text)
	}
	if f, ok := errors.AsType[*failure](err); ok && f.kind == noData {
		return step{claimed: true}, db.skip(ctx, targets, "Weather provider has no data: "+f.text)
	} else if ok {
		return step{claimed: true}, db.retryLater(ctx, targets, f.text)
	}
	return step{claimed: true}, errors.Join(err, db.retryLater(ctx, targets, err.Error()))
}

func ongoing(targets []target) bool {
	for _, t := range targets {
		if t.Source == "ONGOING" {
			return true
		}
	}
	return false
}

// blockedFailure is the failure of a provider that is left alone for a while.
type blockedFailure struct {
	*failure
	until time.Time
}

// fetch asks one provider after another for targets of the same place and day, and stores what it gets.
func (s *Service) fetch(ctx context.Context, o options, targets []target) (saved int, err error) {
	providers, err := o.providers(targets[0].Provider)
	if err != nil {
		return 0, err
	}
	at := position{targets[0].Latitude, targets[0].Longitude}
	var hours []time.Time
	for _, t := range targets {
		if hour := t.TargetAt.UTC().Truncate(time.Hour); len(hours) == 0 || !hours[len(hours)-1].Equal(hour) {
			hours = append(hours, hour)
		}
	}
	err = &blockedFailure{&failure{kind: unavailable, text: "No weather provider can be asked at the moment"}, time.Now().Add(afterFailures[0])}
	for _, p := range providers {
		state, e := health.NewStore(s.db).Of(ctx, health.Weather, p.key)
		if e != nil {
			return 0, e
		}
		if state.Blocked(time.Now()) {
			continue
		}
		samples, e := s.ask(ctx, o, p, at, hours, requestSource(targets))
		if e == nil {
			return s.save(ctx, p, at, targets, samples)
		}
		f, ok := errors.AsType[*failure](e)
		if !ok {
			return 0, e
		}
		slog.Warn("no weather from a provider", "provider", p.key, "kind", f.kind, "error", f)
		err = f
		if f.kind != noData && f.kind != invalidAnswer {
			until, e := s.failed(ctx, p.key, f)
			if e != nil {
				return 0, e
			}
			err = &blockedFailure{f, until}
		}
	}
	return 0, err
}

// ask counts each request. A handshake that failed is tried again at once.
func (s *Service) ask(ctx context.Context, o options, p *provider, at position, hours []time.Time, source string) (samples map[time.Time]*sample, err error) {
	ongoing := source == "ONGOING"
	for range tlsAttempts {
		allowed, e := store{s.db}.reserveRequest(ctx, o.limitFor(ongoing), ongoing)
		if e != nil {
			return nil, e
		}
		if !allowed {
			s.metrics.Add("geopulse_weather_quota_blocks_total", 1, "component", "weather", "type", "internal", "provider", p.key)
			return nil, errDailyLimit
		}
		stage := s.metrics.Start()
		samples, err = p.ask(ctx, at, hours)
		result := weatherResult(err)
		s.stage(stage, "provider_request", source, result)
		s.metrics.Add("geopulse_weather_provider_requests_total", 1, "component", "weather", "provider", p.key, "source", source, "result", result)
		if result == string(overQuota) {
			s.metrics.Add("geopulse_weather_quota_blocks_total", 1, "component", "weather", "type", "provider", "provider", p.key)
		}
		if err == nil {
			return samples, s.recovered(ctx, p.key)
		}
		if f, ok := errors.AsType[*failure](err); !ok || !f.badTLS {
			return nil, err
		}
	}
	return nil, err
}

// save stores the weather of each target. A target the provider did not answer is asked for once more, then on its own.
func (s *Service) save(ctx context.Context, p *provider, at position, targets []target, samples map[time.Time]*sample) (saved int, err error) {
	return saved, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db := store{tx}
		var missing []target
		for i := range targets {
			hour := targets[i].TargetAt.UTC().Truncate(time.Hour)
			if samples[hour] == nil {
				missing = append(missing, targets[i])
				continue
			}
			if err := db.save(ctx, &targets[i], p.key, at, hour, samples[hour]); err != nil {
				return err
			}
			saved++
		}
		if len(missing) == 0 {
			return nil
		}
		return db.release(ctx, missing, time.Now(), "Provider response did not include this hour; retrying as the next batch anchor")
	})
}

// blocked tells why no provider can be asked now, or "" when one can.
func (s *Service) blocked(ctx context.Context, o options) (reason string, err error) {
	providers, err := o.providers(o.primary())
	if err != nil {
		return "", err
	}
	for _, p := range providers {
		state, err := health.NewStore(s.db).Of(ctx, health.Weather, p.key)
		if err != nil {
			return "", err
		}
		if state != nil && state.Status == health.OwnQuota { // the limit may be higher now
			used, err := store{s.db}.requestsToday(ctx)
			if err != nil {
				return "", err
			}
			if used < o.dailyLimit() {
				if err := s.recovered(ctx, p.key); err != nil {
					return "", err
				}
				state = nil
			}
		}
		if !state.Blocked(time.Now()) {
			return "", nil
		}
		if reason == "" {
			reason = fmt.Sprintf("Provider health blocks fetch: provider=%s, status=%s, until %s, failures=%d", p.key, state.Status, state.BlockedUntil.UTC().Format(time.RFC3339), state.Failures)
			if state.LastErrorMessage != nil {
				reason += ", last error: " + *state.LastErrorMessage
			}
		}
	}
	return reason, nil
}

// failed leaves a provider alone for a while, how long depends on what went wrong.
func (s *Service) failed(ctx context.Context, provider string, f *failure) (until time.Time, err error) {
	switch f.kind {
	case overQuota:
		until = tomorrow()
		if f.retryAt != nil && f.retryAt.After(time.Now()) {
			until = *f.retryAt
		}
		return until, s.block(ctx, provider, health.ProviderQuota, f.code(), f.text, until)
	case misconfigured:
		until = time.Now().Add(afterBadConfiguration)
		return until, s.block(ctx, provider, health.Misconfigured, "CONFIG_ERROR", f.text, until)
	}
	state, err := health.NewStore(s.db).Of(ctx, health.Weather, provider)
	if err != nil {
		return until, err
	}
	failures := 0
	if state != nil {
		failures = state.Failures
	}
	until = time.Now().Add(afterFailures[min(failures, len(afterFailures)-1)])
	return until, s.block(ctx, provider, health.Unavailable, f.code(), f.text, until)
}

// block and recovered tell the administrators when the quota of Open-Meteo is used up, and when it is not any more.
func (s *Service) block(ctx context.Context, provider string, status health.Status, code, text string, until time.Time) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		states := health.NewStore(tx)
		before, err := states.Block(ctx, health.Weather, provider, status, code, text, until)
		if err != nil {
			return err
		}
		if before == nil || before.Status == health.Healthy {
			slog.Error("no more weather from a provider", "provider", provider, "status", status, "code", code, "until", until)
		}
		now, err := states.Of(ctx, health.Weather, provider)
		if err != nil || !now.OverQuota() || before != nil && before.Status == status && before.IncidentStartedAt != nil {
			return err
		}
		n := Notice{Type: "WEATHER_QUOTA_REACHED", Title: "Weather provider quota reached", Text: "Open-Meteo reported quota or rate-limit exhaustion."}
		if status == health.OwnQuota {
			n.Title, n.Text = "Weather internal quota reached", "GeoPulse has reached the configured daily weather request limit."
		}
		return s.tell(ctx, tx, n, now, map[string]any{"circuitOpenUntil": until.UTC(), "nextProbeAt": until.UTC()})
	})
}

func (s *Service) recovered(ctx context.Context, provider string) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		before, err := health.NewStore(tx).Recovered(ctx, health.Weather, provider)
		if err != nil || before == nil || before.Status == health.Healthy {
			return err
		}
		slog.Info("weather comes from a provider again", "provider", provider, "before", before.Status)
		if !before.OverQuota() || before.IncidentStartedAt == nil {
			return nil
		}
		return s.tell(ctx, tx, Notice{Type: "WEATHER_QUOTA_RESTORED", Title: "Weather provider quota restored", Text: "Weather collection has resumed for " + provider + "."},
			before, map[string]any{"restoredAt": time.Now().UTC()})
	})
}

func (s *Service) tell(ctx context.Context, tx pg.DB, n Notice, state *health.State, metadata map[string]any) error {
	if state.Provider != openMeteo {
		return nil
	}
	began := state.IncidentStartedAt.UTC().Format(time.RFC3339Nano)
	n.About = string(health.Weather) + ":" + state.Provider
	n.Key = "integration-health:" + plain(n.Type) + ":" + n.About + ":" + began
	metadata["integrationType"], metadata["providerKey"], metadata["status"] = health.Weather, state.Provider, state.Status
	metadata["incidentStartedAt"], metadata["targetRoute"] = began, "/app/admin/dashboard"
	n.Metadata = metadata
	return s.notify(ctx, tx, n)
}

//openapi:schema WeatherEndpointTestResponse
type Test struct {
	Success bool   `json:"success"`
	Status  int    `json:"statusCode"`
	Message string `json:"message"`
	URL     string `json:"url"`
}

//openapi:schema WeatherTestResponse
type TestResult struct {
	Success  bool   `json:"success"`
	Status   int    `json:"statusCode"`
	Message  string `json:"message"`
	Provider string `json:"provider"`
	URL      string `json:"url"`
	Forecast Test   `json:"forecast"`
	Archive  Test   `json:"archive"`
}

// TestConnection asks both addresses of the provider with the saved settings. That counts as requests of today.
func (s *Service) TestConnection(ctx context.Context) (*TestResult, error) {
	o, err := s.options(ctx)
	if err != nil {
		return nil, err
	}
	p, err := o.provider(o.primary())
	if err != nil {
		return nil, err
	}
	forecast, archive, forecastQuery, archiveQuery := p.tests(p)
	try := func(base, what, address string, get func() (int, error)) (Test, error) {
		t := Test{URL: base}
		switch {
		case base == "":
			t.Message = p.name + " " + what + " URL is empty"
			return t, nil
		case p.needsSecret && p.secret == "":
			t.Message = p.name + " API key is empty"
			return t, nil
		}
		for range tlsAttempts {
			allowed, err := store{s.db}.reserveRequest(ctx, o.dailyLimit(), true)
			if err != nil {
				return t, err
			}
			if !allowed {
				t.Status, t.Message = 429, "Daily weather request limit exhausted"
				return t, s.block(ctx, p.key, health.OwnQuota, "INTERNAL_QUOTA", t.Message, tomorrow())
			}
			if t.Status, err = get(); err == nil {
				t.Success, t.Message = true, p.name+" "+what+" endpoint is reachable"
				return t, nil
			}
			t.Message = err.Error()
			if f, ok := errors.AsType[*failure](err); !ok || !f.badTLS {
				break
			}
		}
		return t, ctx.Err()
	}
	result := &TestResult{Provider: p.key}
	if result.Forecast, err = try(p.forecast, "forecast", forecast, func() (int, error) { _, status, err := p.get(ctx, forecast, forecastQuery); return status, err }); err != nil {
		return nil, err
	}
	if result.Archive, err = try(p.archive, p.archiveName(), archive, func() (int, error) { _, status, err := p.get(ctx, archive, archiveQuery); return status, err }); err != nil {
		return nil, err
	}
	switch {
	case !result.Forecast.Success:
		result.Success, result.Status, result.Message, result.URL = result.Forecast.Success, result.Forecast.Status, result.Forecast.Message, result.Forecast.URL
		result.Message = p.name + " forecast endpoint failed: " + result.Forecast.Message
	case !result.Archive.Success:
		result.Success, result.Status, result.Message, result.URL = result.Archive.Success, result.Archive.Status, result.Archive.Message, result.Archive.URL
		result.Message = p.name + " " + p.archiveName() + " endpoint failed: " + result.Archive.Message
	default:
		result.Success, result.Status, result.Message, result.URL = result.Forecast.Success, result.Forecast.Status, result.Forecast.Message, result.Forecast.URL
		result.Message = p.name + " forecast and " + p.archiveName() + " endpoints are reachable"
		return result, s.recovered(ctx, p.key)
	}
	return result, nil
}

// Measure lets this package count and measure its work.
func (s *Service) Measure(m *metrics.Registry) {
	s.metrics = m
	m.Read(func(add func(string, string, float64, ...string)) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		state, err := (store{s.db}).state(ctx, time.Hour)
		if err != nil {
			return
		}
		for status, count := range state.Targets {
			add("geopulse_weather_queue_depth", "Weather queue depth", float64(count), "queue", "targets", "status", status)
		}
		add("geopulse_weather_queue_depth", "Weather queue depth", float64(state.Ranges), "queue", "dirty_ranges", "status", "PENDING")
	})
}

func (s *Service) stage(start time.Time, stage, source, result string) {
	s.metrics.Since("geopulse_weather_stage_duration_seconds", start, "component", "weather", "stage", stage, "source", source, "result", result)
}

func requestSource(targets []target) string {
	if ongoing(targets) {
		return "ONGOING"
	}
	return targets[0].Source
}

func weatherResult(err error) string {
	if f, ok := errors.AsType[*failure](err); ok {
		return string(f.kind)
	}
	return metrics.Result(err)
}
