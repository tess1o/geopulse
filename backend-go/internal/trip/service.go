// Package trip manages planned and taken trips, such as a vacation: their dates, the stops of the plan, who may see and change them, and which stops were
// visited. The movements between two stays, also called trips, are in package timeline.
package trip

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/timeline"
	"github.com/tess1o/geopulse/backend-go/internal/valhalla"
)

// Labels are the timeline labels. A trip with dates has one, and both follow each other.
type Labels interface {
	CreateForTrip(ctx context.Context, tx pg.DB, userID uuid.UUID, name string, start, end time.Time, color *string) (id int64, err error)
	FollowTrip(ctx context.Context, tx pg.DB, labelID int64, name string, start, end time.Time, color *string) (ok bool, err error)
	DeleteForTrip(ctx context.Context, tx pg.DB, labelID int64) error
	Period(ctx context.Context, tx pg.DB, userID uuid.UUID, labelID int64) (name string, start time.Time, end *time.Time, color *string, found bool, err error)
}

// Timelines shows what really happened.
type Timelines interface {
	Between(ctx context.Context, userID uuid.UUID, from, to time.Time, owner, withZones bool) (*timeline.Timeline, error)
}

type Paths interface {
	WholePath(ctx context.Context, userID uuid.UUID, from, to time.Time) (*gps.Path, error)
}

type Service struct {
	db        *pg.Pool
	labels    Labels
	timelines Timelines
	paths     Paths
	router    *router
	cfg       config.Trips
}

func NewService(db *pg.Pool, labels Labels, timelines Timelines, paths Paths, roads *valhalla.Client, cfg config.Trips) *Service {
	return &Service{db, labels, timelines, paths, newRouter(roads), cfg}
}

const (
	unplanned = "UNPLANNED" // without dates
	cancelled = "CANCELLED"
)

func errInvalid() error { return problem.BadRequest("INVALID_TRIP_REQUEST", "Invalid trip request") }

func errNotFound() error { return problem.NotFound("TRIP_NOT_FOUND", "Trip not found") }

// access is what somebody may do with a trip.
type access int

const (
	mayRead access = iota
	mayPlan        // change the stops
	mayManage
)

// trip returns a trip if the user may do what they want with it. To others it does not exist.
func (s *Service) trip(ctx context.Context, db pg.DB, userID uuid.UUID, id int64, wanted access) (*Trip, error) {
	t, err := store{db}.trip(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if t == nil || wanted == mayManage && !t.IsOwner || wanted == mayPlan && !t.IsOwner && t.AccessRole != "EDIT" {
		return nil, errNotFound()
	}
	return t, nil
}

// change changes a trip in a transaction, one after another, and returns it as it is then.
func (s *Service) change(ctx context.Context, userID uuid.UUID, id int64, wanted access, work func(tx pg.DB, t *Trip) error) (t *Trip, err error) {
	return t, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if _, err := s.trip(ctx, tx, userID, id, wanted); err != nil {
			return err
		}
		if err := (store{tx}).lock(ctx, id); err != nil {
			return err
		}
		before, err := s.trip(ctx, tx, userID, id, wanted) // it may have changed while this waited
		if err != nil {
			return err
		}
		if err := work(tx, before); err != nil {
			return err
		}
		t, err = store{tx}.trip(ctx, userID, id)
		return err
	})
}

// Values are what users enter for a trip.
type Values struct {
	Name         string
	Start, End   *time.Time // both or none
	Color, Notes *string
	Status       string // only CANCELLED has a meaning; the dates decide about the others
}

func (v *Values) hasDates() bool { return v.Start != nil }

func (v *Values) check() error {
	if (v.Start == nil) != (v.End == nil) || v.Start != nil && !v.End.After(*v.Start) {
		return errInvalid()
	}
	return nil
}

func (s *Service) Create(ctx context.Context, userID uuid.UUID, v Values) (t *Trip, err error) {
	if err := v.check(); err != nil {
		return nil, err
	}
	return t, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		var label *int64
		if v.hasDates() {
			id, err := s.labels.CreateForTrip(ctx, tx, userID, v.Name, *v.Start, *v.End, v.Color)
			if err != nil {
				return err
			}
			label = &id
		}
		id, err := store{tx}.insert(ctx, userID, v, label)
		if err != nil {
			return err
		}
		t, err = store{tx}.trip(ctx, userID, id)
		return err
	})
}

// CreateFromLabel makes a trip of a label. A label belongs to one trip at most.
func (s *Service) CreateFromLabel(ctx context.Context, userID uuid.UUID, labelID int64) (t *Trip, err error) {
	return t, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		name, start, end, color, found, err := s.labels.Period(ctx, tx, userID, labelID)
		if err != nil {
			return err
		}
		if !found {
			return problem.NotFound("TIMELINE_LABEL_NOT_FOUND", "Timeline label not found")
		}
		used, err := store{tx}.hasTrip(ctx, labelID)
		if err != nil {
			return err
		}
		if used || end == nil {
			return errInvalid()
		}
		id, err := store{tx}.insert(ctx, userID, Values{Name: name, Start: &start, End: end, Color: color}, &labelID)
		if err != nil {
			return err
		}
		t, err = store{tx}.trip(ctx, userID, id)
		return err
	})
}

// Update changes a trip and its label. A trip that has dates keeps some, and one that was cancelled stays so.
func (s *Service) Update(ctx context.Context, userID uuid.UUID, id int64, v Values) (*Trip, error) {
	if err := v.check(); err != nil {
		return nil, err
	}
	return s.change(ctx, userID, id, mayManage, func(tx pg.DB, t *Trip) error {
		label := t.TimelineLabelID
		switch {
		case !v.hasDates():
			if t.Status != unplanned || v.Status != "" && v.Status != unplanned {
				return errInvalid()
			}
			label = nil
		case label != nil:
			if ok, err := s.labels.FollowTrip(ctx, tx, *label, v.Name, *v.Start, *v.End, v.Color); err != nil {
				return err
			} else if !ok {
				return errInvalid()
			}
		case t.Status == unplanned:
			created, err := s.labels.CreateForTrip(ctx, tx, userID, v.Name, *v.Start, *v.End, v.Color)
			if err != nil {
				return err
			}
			label = &created
		}
		if t.Status == cancelled {
			v.Status = cancelled
		}
		if err := (store{tx}).update(ctx, id, v, label); err != nil {
			return err
		}
		return s.matchVisits(ctx, tx, userID, &id)
	})
}

// Unlink keeps both the trip and its label, but they do not follow each other any more.
func (s *Service) Unlink(ctx context.Context, userID uuid.UUID, id int64) (*Trip, error) {
	return s.change(ctx, userID, id, mayManage, func(tx pg.DB, _ *Trip) error { return store{tx}.unlink(ctx, id) })
}

func (s *Service) Delete(ctx context.Context, userID uuid.UUID, id int64, withLabel bool) error {
	_, err := s.change(ctx, userID, id, mayManage, func(tx pg.DB, t *Trip) error {
		if err := (store{tx}).delete(ctx, id); err != nil || !withLabel || t.TimelineLabelID == nil {
			return err
		}
		return s.labels.DeleteForTrip(ctx, tx, *t.TimelineLabelID)
	})
	return err
}

func (s *Service) Collaborators(ctx context.Context, userID uuid.UUID, id int64) ([]Collaborator, error) {
	if _, err := s.trip(ctx, s.db, userID, id, mayManage); err != nil {
		return nil, err
	}
	return store{s.db}.collaborators(ctx, id, nil)
}

// Share lets a friend see a trip (VIEW) or also change its plan (EDIT).
func (s *Service) Share(ctx context.Context, userID uuid.UUID, id int64, friend uuid.UUID, role string) (*Collaborator, error) {
	if _, err := s.trip(ctx, s.db, userID, id, mayManage); err != nil {
		return nil, err
	}
	shared, err := store{s.db}.share(ctx, userID, id, friend, role)
	if err != nil {
		return nil, err
	}
	if !shared { // they are no friends
		return nil, errInvalid()
	}
	all, err := store{s.db}.collaborators(ctx, id, &friend)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	return &all[0], nil
}

func (s *Service) StopSharing(ctx context.Context, userID uuid.UUID, id int64, friend uuid.UUID) error {
	if _, err := s.trip(ctx, s.db, userID, id, mayManage); err != nil {
		return err
	}
	return store{s.db}.stopSharing(ctx, id, friend)
}

// Timeline returns what happened during a trip, or during a part of it.
func (s *Service) Timeline(ctx context.Context, userID uuid.UUID, id int64, from, to *time.Time, withZones bool) (*timeline.Timeline, error) {
	t, err := s.during(ctx, userID, id, &from, &to)
	if err != nil {
		return nil, err
	}
	if from == nil {
		return &timeline.Timeline{UserID: t.UserID}, nil
	}
	return s.timelines.Between(ctx, t.UserID, *from, *to, t.IsOwner, withZones)
}

// Path returns the way during a trip, or during a part of it.
func (s *Service) Path(ctx context.Context, userID uuid.UUID, id int64, from, to *time.Time) (*gps.Path, error) {
	t, err := s.during(ctx, userID, id, &from, &to)
	if err != nil {
		return nil, err
	}
	if from == nil {
		return &gps.Path{UserID: t.UserID}, nil
	}
	return s.paths.WholePath(ctx, t.UserID, *from, *to)
}

// during completes a period within a trip. Both stay nil when the trip has no dates.
func (s *Service) during(ctx context.Context, userID uuid.UUID, id int64, from, to **time.Time) (*Trip, error) {
	t, err := s.trip(ctx, s.db, userID, id, mayRead)
	if err != nil {
		return nil, err
	}
	if t.StartTime == nil {
		*from, *to = nil, nil
		return t, nil
	}
	if *from == nil {
		*from = t.StartTime
	}
	if *to == nil {
		*to = t.EndTime
	}
	if !(*to).After(**from) || (*from).Before(*t.StartTime) || (*to).After(*t.EndTime) {
		return nil, errPeriod()
	}
	return t, nil
}

func errPeriod() error {
	return problem.BadRequest("INVALID_TRIP_REQUEST", "Invalid trip workspace range")
}

func (s *Service) Summary(ctx context.Context, userID uuid.UUID, id int64) (*Summary, error) {
	t, err := s.trip(ctx, s.db, userID, id, mayRead)
	if err != nil {
		return nil, err
	}
	summary, err := store{s.db}.summary(ctx, t, s.cfg.SummaryMinVisits, min(max(s.cfg.SummaryMaxPlaces, 1), 10_000))
	if err == nil && summary.PlanItemsTotal > 0 {
		summary.PlanCompletionRate = float64(summary.PlanItemsVisited) * 100 / float64(summary.PlanItemsTotal)
	}
	return summary, err
}
