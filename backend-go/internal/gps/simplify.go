package gps

import (
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// span is a stay or a trip. Each is simplified on its own, so that every one stays visible on the map.
type span struct {
	Trip     bool
	Start    time.Time
	Duration int64 // seconds
}

// simplify removes points that hardly change the shape of the path. Points outside every stay and trip are dropped.
// points must be sorted by time.
func simplify(points []PathPoint, spans []span, cfg *timelineconfig.Config) []PathPoint {
	if !cfg.PathSimplificationEnabled || cfg.PathSimplificationTolerance <= 0 {
		return points
	}
	if len(spans) == 0 {
		if len(points) <= 2 {
			return points
		}
		return simplifySpan(nil, points, length(points)/1000, cfg)
	}
	result := make([]PathPoint, 0, len(points)/4)
	for _, s := range spans {
		end := s.Start.Add(time.Duration(s.Duration) * time.Second)
		first, _ := slices.BinarySearchFunc(points, s.Start, func(p PathPoint, t time.Time) int { return p.Timestamp.Compare(t) })
		last := first
		for last < len(points) && !points[last].Timestamp.After(end) {
			last++
		}
		result = appendSpan(result, points[first:last], s.Trip, cfg)
	}
	return result
}

// appendSpan simplifies one stay or trip but keeps a minimum number of points.
func appendSpan(result, points []PathPoint, trip bool, cfg *timelineconfig.Config) []PathPoint {
	km := length(points) / 1000
	minimum := minimumPoints(km, trip)
	if len(points) <= minimum {
		return append(result, points...)
	}
	start := len(result)
	result = simplifySpan(result, points, km, cfg)
	for tolerance := cfg.PathSimplificationTolerance * 0.5; len(result)-start < minimum && tolerance > 1; tolerance *= 0.7 {
		result = douglasPeucker(result[:start], points, tolerance)
	}
	if len(result)-start < minimum {
		return append(result[:start], points...)
	}
	return result
}

func minimumPoints(km float64, trip bool) int {
	switch {
	case !trip:
		return 3
	case km < 0.5:
		return 5
	case km < 2:
		return 10
	case km < 10:
		return 15
	case km < 50:
		return 20
	default:
		return 30
	}
}

// simplifySpan appends the simplified points to result. Longer paths tolerate larger deviations.
func simplifySpan(result, points []PathPoint, km float64, cfg *timelineconfig.Config) []PathPoint {
	tolerance := cfg.PathSimplificationTolerance
	limit := tolerance * 10
	if cfg.PathAdaptiveSimplification {
		tolerance = tripTolerance(km, tolerance)
		limit = tolerance * 10
		tolerance *= lengthFactor(km)
	}
	start := len(result)
	result = douglasPeucker(result, points, tolerance)
	for cfg.PathMaxPoints > 0 && len(result)-start > cfg.PathMaxPoints && tolerance < limit {
		tolerance *= 1.5
		result = douglasPeucker(result[:start], points, tolerance)
	}
	return result
}

func tripTolerance(km, base float64) float64 {
	switch {
	case km < 1:
		return max(base*0.4, 5)
	case km < 2:
		return base * 0.6
	case km < 5:
		return base * 0.8
	case km < 10:
		return base
	case km < 25:
		return base * 1.4
	case km < 50:
		return base * 2
	default:
		return base * 2.5
	}
}

func lengthFactor(km float64) float64 {
	switch {
	case km < 1:
		return 0.5
	case km < 5:
		return 1
	case km < 20:
		return 1.5
	default:
		return 2
	}
}

func douglasPeucker(result, points []PathPoint, tolerance float64) []PathPoint {
	return geo.Simplify(result, points, func(p *PathPoint) (lat, lon float64) { return p.Latitude, p.Longitude }, tolerance)
}

func length(points []PathPoint) float64 {
	total := 0.0
	for i := 1; i < len(points); i++ {
		total += geo.Distance(points[i-1].Latitude, points[i-1].Longitude, points[i].Latitude, points[i].Longitude)
	}
	return total
}
