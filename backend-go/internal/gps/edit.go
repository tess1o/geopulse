package gps

import (
	"context"
	"log/slog"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Edit are the new values of a point.
type Edit struct {
	ID       int64
	Lat, Lon float64
	Velocity *float64
	Accuracy *float64
}

// Refresh is what follows from a change of the points.
type Refresh struct {
	TimelineJobID                 *uuid.UUID `json:"timelineJobId"` // nil when the rebuild comes after another one
	TimelineRegenerationScheduled bool       `json:"timelineRegenerationScheduled"`
	CoverageRebuildScheduled      bool       `json:"coverageRebuildScheduled"`
}

// change changes points in one transaction, and then rebuilds the timeline from the earliest of them on. Work returns when
// that is, or nil when nothing has changed.
func (s *Service) change(ctx context.Context, userID uuid.UUID, work func(tx pg.DB) (earliest *time.Time, err error)) (refresh Refresh, err error) {
	var from *time.Time
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if from, err = work(tx); err != nil || from == nil {
			return err
		}
		return generation.Request(ctx, tx, userID, *from)
	})
	if err != nil || from == nil {
		return refresh, err
	}
	refresh.TimelineRegenerationScheduled = true
	if job, queued := s.jobs.Rebuild(userID, *from); !queued {
		refresh.TimelineJobID = &job
	}
	refresh.CoverageRebuildScheduled = s.updateCoverage(ctx, userID)
	return refresh, nil
}

// updateCoverage cannot fail: the points are changed already, and the regular job of the coverage finds what is left to do.
func (s *Service) updateCoverage(ctx context.Context, userID uuid.UUID) bool {
	scheduled, err := s.coverage.PointsChanged(ctx, userID)
	if err != nil {
		slog.Warn("coverage not updated after a change of points", "user", userID, "error", err)
	}
	return scheduled && err == nil
}

// Update changes points and returns them as they are then, in the order of the edits.
func (s *Service) Update(ctx context.Context, userID uuid.UUID, edits []Edit) ([]Point, Refresh, error) {
	ids, seen := make([]int64, len(edits)), map[int64]bool{}
	for i, e := range edits {
		if seen[e.ID] {
			return nil, Refresh{}, problem.BadRequest("INVALID_GPS_POINT_EDIT", "Each GPS point can be edited only once per request")
		}
		ids[i], seen[e.ID] = e.ID, true
	}
	var points []Point
	refresh, err := s.change(ctx, userID, func(tx pg.DB) (*time.Time, error) {
		before, err := owned(ctx, tx, userID, ids)
		if err != nil {
			return nil, err
		}
		for _, e := range edits {
			e.Lat, e.Lon = geo.Round(e.Lat), geo.Round(e.Lon)
			if free, err := (store{tx}).update(ctx, e); err != nil {
				return nil, err
			} else if !free {
				return nil, problem.Conflict("GPS_POINT_DUPLICATE", "There is a GPS point at this place and time already")
			}
		}
		times := make([]time.Time, len(before))
		for i := range before {
			times[i] = before[i].Timestamp
		}
		if err := s.water.AddPoints(ctx, tx, userID, times); err != nil {
			return nil, err
		}
		if points, err = (store{tx}).inOrder(ctx, ids); err != nil {
			return nil, err
		}
		return earliest(before), nil
	})
	if err != nil {
		return nil, Refresh{}, err
	}
	for i := range points {
		points[i].Coordinates = Coordinates{points[i].Latitude, points[i].Longitude}
	}
	return points, refresh, nil
}

func earliest(points []ownedPoint) *time.Time {
	var first *time.Time
	for i := range points {
		if first == nil || points[i].Timestamp.Before(*first) {
			first = &points[i].Timestamp
		}
	}
	return first
}

// Delete removes one point.
func (s *Service) Delete(ctx context.Context, userID uuid.UUID, id int64) (Refresh, error) {
	return s.change(ctx, userID, func(tx pg.DB) (*time.Time, error) {
		points, err := owned(ctx, tx, userID, []int64{id})
		if err != nil {
			return nil, err
		}
		return earliest(points), store{tx}.delete(ctx, []int64{id})
	})
}

// DeleteAll removes those of the points that exist, and returns how many that were.
func (s *Service) DeleteAll(ctx context.Context, userID uuid.UUID, ids []int64) (count int, refresh Refresh, err error) {
	refresh, err = s.change(ctx, userID, func(tx pg.DB) (*time.Time, error) {
		points, err := store{tx}.byIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		count = len(points)
		if err := checkOwner(points, userID); err != nil {
			return nil, err
		}
		return earliest(points), store{tx}.delete(ctx, ids)
	})
	return count, refresh, err
}

// DeleteOfSource removes all points of a kind of source.
func (s *Service) DeleteOfSource(ctx context.Context, userID uuid.UUID, sourceType string) (count int, refresh Refresh, err error) {
	refresh, err = s.change(ctx, userID, func(tx pg.DB) (first *time.Time, err error) {
		count, first, err = store{tx}.deleteOfSource(ctx, userID, sourceType)
		return first, err
	})
	return count, refresh, err
}

// DeleteEverything removes all points of a user together with the timeline that was made from them.
func (s *Service) DeleteEverything(ctx context.Context, userID uuid.UUID) error {
	err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		// Points before the request for a rebuild, as everybody who changes points: else both wait for each other.
		if err := generation.Lock(ctx, tx, userID); err != nil {
			return err
		}
		if err := (store{tx}).deleteEverything(ctx, userID); err != nil {
			return err
		}
		return generation.Clear(ctx, tx, userID)
	})
	if err == nil {
		s.updateCoverage(ctx, userID)
	}
	return err
}
