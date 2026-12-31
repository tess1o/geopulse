package mapmatch

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/valhalla"
)

const longGap = 10 * time.Minute // without points: nobody knows the way

// match asks Valhalla for the roads of one trip and saves the result, also when there is none.
func (s *Service) match(ctx context.Context, o options, t *target, maxAccuracy *float64) error {
	db := store{s.db}
	if err := db.attempt(ctx, t.ID); err != nil {
		return err
	}
	if t.Seconds > o.longest() {
		return db.skip(ctx, t.ID, "Trip exceeds configured map-matching duration limit")
	}
	points, err := db.points(ctx, t.UserID, &t.trip, maxAccuracy)
	if err != nil {
		return err
	}
	if len(points) < 2 {
		return db.skip(ctx, t.ID, "Trip has fewer than two eligible GPS points")
	}
	parts := split(points, max(2, o.number("max-input-points")))
	if len(parts) == 0 {
		return db.skip(ctx, t.ID, "Trip has no contiguous GPS segment with at least two points")
	}
	server, err := s.valhalla.Server(ctx)
	if err != nil {
		return err
	}
	if server == nil { // switched off in this moment
		return db.fail(ctx, t.ID, "Valhalla base URL is not configured", true, o.number("max-attempts"))
	}
	var ways [][]position
	for _, part := range parts {
		found, err := s.trace(ctx, server, t.Profile, part)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("trip not matched with roads", "target", t.ID, "error", err)
			return db.fail(ctx, t.ID, err.Error(), valhalla.Temporary(err), o.number("max-attempts"))
		}
		if len(found) == 0 {
			return db.skip(ctx, t.ID, "Valhalla returned fewer than two matched points")
		}
		if !o.plausible(part, found) {
			return db.skip(ctx, t.ID, "Valhalla matched only a disconnected or partial route; retaining raw GPS path")
		}
		ways = append(ways, found...)
	}
	return db.matched(ctx, t.ID, ways)
}

func (s *Service) trace(ctx context.Context, server *valhalla.Server, profile string, points []point) (ways [][]position, err error) {
	fixes := make([]valhalla.Fix, len(points))
	for i, p := range points {
		fixes[i] = valhalla.Fix{Position: valhalla.Position{Lat: p.Lat, Lon: p.Lon}, Time: p.Time, Accuracy: p.Accuracy}
	}
	start := s.metrics.Start()
	found, err := server.Trace(ctx, profile, fixes)
	labels := []string{"component", "map_matching", "profile", profile, "result", metrics.Result(err)}
	s.metrics.Since("geopulse_map_matching_valhalla_duration_seconds", start, labels...)
	s.metrics.Add("geopulse_map_matching_valhalla_requests_total", 1, labels...)
	for _, way := range found {
		positions := make([]position, len(way))
		for i, p := range way {
			positions[i] = position{Lat: p.Lat, Lon: p.Lon}
		}
		ways = append(ways, positions)
	}
	switch {
	case err == nil:
		s.health.Succeeded(ctx, health.MapMatching, provider)
	case valhalla.StatusOf(err) == 400 || ctx.Err() != nil: // this is about the trip, not about the server
	case slices.Contains([]int{401, 403, 404}, valhalla.StatusOf(err)):
		s.health.Failed(ctx, health.MapMatching, provider, health.Misconfigured, valhalla.CodeOf(err), err.Error())
	default:
		s.health.Failed(ctx, health.MapMatching, provider, health.Unavailable, valhalla.CodeOf(err), err.Error())
	}
	return ways, err
}

// split makes parts of at most that many points. A part begins with the last point of the one before, unless there is a long gap between them.
func split(points []point, most int) (parts [][]point) {
	begin := 0
	add := func(end int) {
		if end-begin >= 2 {
			parts = append(parts, points[begin:end])
		}
	}
	for i := 1; i < len(points); i++ {
		if points[i].Time.Sub(points[i-1].Time) > longGap {
			add(i)
			begin = i
		} else if i-begin >= most {
			add(i)
			begin = i - 1
		}
	}
	add(len(points))
	return parts
}

// plausible tells whether the ways are about as long as the path of the points, and have no large holes.
func (o options) plausible(points []point, ways [][]position) bool {
	var recorded, matched, holes float64
	for i := 1; i < len(points); i++ {
		recorded += geo.Distance(points[i-1].Lat, points[i-1].Lon, points[i].Lat, points[i].Lon)
	}
	if recorded < float64(o.number("quality.min-raw-distance-meters")) {
		return true
	}
	distance := func(a, b position) float64 { return geo.Distance(a.Lat, a.Lon, b.Lat, b.Lon) }
	for n, way := range ways {
		for i := 1; i < len(way); i++ {
			matched += distance(way[i-1], way[i])
		}
		if n > 0 {
			before := ways[n-1]
			holes += distance(before[len(before)-1], way[0])
		}
	}
	allowed := max(float64(o.number("quality.max-short-discontinuity-meters")), recorded*float64(o.number("quality.max-discontinuity-percent"))/100)
	return matched > 0 && matched*100/recorded >= float64(o.number("quality.min-distance-coverage-percent")) && holes <= allowed
}
