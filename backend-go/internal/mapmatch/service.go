// Package mapmatch finds the roads and paths of trips with a Valhalla server, so that they are not drawn through houses.
package mapmatch

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
	"github.com/tess1o/geopulse/backend-go/internal/valhalla"
)

type Service struct {
	db         *pg.Pool
	settings   *settings.Store
	configs    *timelineconfig.Store
	valhalla   *valhalla.Client
	health     *health.Store
	background *background.Group
	worker     worker
	metrics    *metrics.Registry // or nil
}

func NewService(db *pg.Pool, settings *settings.Store, configs *timelineconfig.Store, client *valhalla.Client, background *background.Group) *Service {
	return &Service{db: db, settings: settings, configs: configs, valhalla: client, health: health.NewStore(db), background: background, worker: worker{phase: idle}}
}

// source is why a trip is matched. What a user is looking at comes first.
type source string

const (
	onDemand   source = "ON_DEMAND"
	automatic  source = "AUTOMATIC"
	historical source = "HISTORICAL"
)

func (s source) priority() int {
	switch s {
	case onDemand:
		return 100
	case automatic:
		return 50
	}
	return 10
}

const (
	pending    = "PENDING"
	processing = "PROCESSING"
	matched    = "MATCHED"
	failed     = "FAILED"
	skipped    = "SKIPPED"
)

const maxTrips = 100 // in one request

func errTooMany() error {
	return problem.BadRequest("INVALID_MAP_MATCHING_REQUEST", "Invalid map matching request")
}

// Resolve returns the ways of trips. Those that are not known yet are queued.
func (s *Service) Resolve(ctx context.Context, userID uuid.UUID, tripIDs []int64) (*Resolutions, error) {
	o, err := s.options(ctx)
	if err != nil {
		return nil, err
	}
	answer := &Resolutions{Provider: o.provider(), Trips: []Resolution{}}
	if o.enabled() {
		if answer.Enabled, err = (store{s.db}).wantsRoads(ctx, userID); err != nil {
			return nil, err
		}
	}
	if !answer.Enabled || len(tripIDs) == 0 {
		return answer, nil
	}
	if len(tripIDs) > maxTrips {
		return nil, errTooMany()
	}
	trips, err := store{s.db}.trips(ctx, userID, tripIDs)
	if err != nil {
		return nil, err
	}
	config, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range trips {
		r, err := s.resolve(ctx, o, userID, &trips[i], onDemand, config.MaxAccuracy())
		if err != nil {
			return nil, err
		}
		answer.Trips = append(answer.Trips, r)
	}
	return answer, nil
}

// resolve finds the result for the points of a trip, or queues it. After a rebuild of the timeline the trip is another one, but has the same points.
func (s *Service) resolve(ctx context.Context, o options, userID uuid.UUID, t *trip, why source, maxAccuracy *float64) (Resolution, error) {
	skip := func(key, text string) (Resolution, error) {
		return Resolution{TripID: &t.TripID, Status: skippedResult, Error: message(key, text)}, nil
	}
	profile := profileOf(t.Movement)
	switch {
	case t.Drawn || !o.enabled():
		return Resolution{TripID: &t.TripID, Status: noResult}, nil
	case !o.hasServer():
		return Resolution{TripID: &t.TripID, Status: noResult, Error: message("mapMatching.unavailable.providerNotConfigured", "Valhalla is not configured")}, nil
	case t.Seconds > o.longest():
		return skip("mapMatching.skipped.durationLimit", "Trip exceeds configured map-matching duration limit")
	case profile == "":
		return skip("mapMatching.skipped.unsupportedMovementType", "Movement type is not supported by road/path map matching")
	}
	db := store{s.db}
	points, err := db.points(ctx, userID, t, maxAccuracy)
	if err != nil {
		return Resolution{}, err
	}
	if len(points) < 2 {
		return skip("mapMatching.skipped.insufficientPoints", "Trip has fewer than two eligible GPS points")
	}
	key := cacheKey{userID, o.provider(), profile, o.hash(profile), hashOf(points, maxAccuracy)}
	known, err := db.find(ctx, key)
	if err != nil {
		return Resolution{}, err
	}
	id, err := db.queue(ctx, key, t.TripID, why)
	if err != nil || known == nil {
		return Resolution{TripID: &t.TripID, Status: queued, TargetID: &id}, err
	}
	known.TripID = &t.TripID
	return known.resolution(time.Now()), nil
}

// Status tells how far queued trips are.
func (s *Service) Status(ctx context.Context, userID uuid.UUID, targetIDs []int64) ([]Resolution, error) {
	if len(targetIDs) > maxTrips {
		return nil, errTooMany()
	}
	results, err := store{s.db}.results(ctx, userID, targetIDs)
	if err != nil {
		return nil, err
	}
	answer, now := make([]Resolution, len(results)), time.Now()
	for i := range results {
		answer[i] = results[i].resolution(now)
	}
	return answer, nil
}

// Measure lets this package count and measure its work.
func (s *Service) Measure(m *metrics.Registry) {
	s.metrics = m
	m.Read(func(add func(string, string, float64, ...string)) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var state State
		if err := (store{s.db}).state(ctx, &state); err != nil {
			return
		}
		for status, count := range state.Diagnostics.ByStatus {
			add("geopulse_map_matching_queue_depth", "Map matching queue depth", float64(count), "queue", "targets", "status", status)
		}
		add("geopulse_map_matching_queue_depth", "Map matching queue depth", float64(state.Diagnostics.Ranges), "queue", "reconciliations", "status", "PENDING")
	})
}
