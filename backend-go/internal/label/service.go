// Package label manages timeline labels: named periods such as a vacation.
package label

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema TimelineLabelDto
type Label struct {
	ID           int64      `json:"id"`
	UserID       uuid.UUID  `json:"userId"`
	Name         string     `json:"name"`
	StartTime    time.Time  `json:"startTime"`
	EndTime      *time.Time `json:"endTime"` // nil while OwnTracks records it
	Source       *string    `json:"source"`
	IsActive     *bool      `json:"isActive"`
	Color        *string    `json:"color"`
	ShowAsPreset bool       `json:"showAsPreset"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

// Trips are planned trips. One can be made from a label, and then follows it.
type Trips interface {
	FollowLabel(ctx context.Context, tx pg.DB, labelID int64, name string, start, end time.Time, color *string) error
	DeleteOfLabel(ctx context.Context, tx pg.DB, labelID int64) error
}

type Service struct {
	db    *pg.Pool
	trips Trips
}

func NewService(db *pg.Pool, trips Trips) *Service { return &Service{db, trips} }

// Values are what users enter.
type Values struct {
	Name         string
	Start, End   time.Time
	Color        *string
	ShowAsPreset *bool // nil for yes, or for no change
}

func errLabel(detail string) error { return problem.BadRequest("INVALID_TIMELINE_LABEL", detail) }

func (v *Values) check() error {
	switch {
	case v.End.IsZero():
		return errLabel("End time is required")
	case !v.End.After(v.Start):
		return errLabel("End time must be after start time")
	case v.Start.Unix() < 0:
		return errLabel("Start time is too far in the past")
	}
	return nil
}

func (s *Service) Create(ctx context.Context, userID uuid.UUID, v Values) (*Label, error) {
	if err := v.check(); err != nil {
		return nil, err
	}
	return store{s.db}.insert(ctx, userID, v)
}

func (s *Service) Update(ctx context.Context, userID uuid.UUID, id int64, v Values) (label *Label, err error) {
	return label, s.change(ctx, userID, id, func(tx pg.DB) error {
		if err := v.check(); err != nil {
			return err
		}
		if label, err = (store{tx}).update(ctx, id, v); err != nil {
			return err
		}
		return s.trips.FollowLabel(ctx, tx, id, v.Name, v.Start, v.End, v.Color)
	})
}

// Delete removes a label, and the trip that was made from it if that is wanted.
func (s *Service) Delete(ctx context.Context, userID uuid.UUID, id int64, withTrip bool) error {
	return s.change(ctx, userID, id, func(tx pg.DB) error {
		if withTrip {
			if err := s.trips.DeleteOfLabel(ctx, tx, id); err != nil {
				return err
			}
		}
		return store{tx}.delete(ctx, id)
	})
}

func (s *Service) change(ctx context.Context, userID uuid.UUID, id int64, change func(tx pg.DB) error) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		l, err := store{tx}.lock(ctx, userID, id)
		switch {
		case err != nil:
			return err
		case l == nil:
			return errLabel("Timeline label not found")
		case l.IsActive != nil && *l.IsActive && l.Source != nil && *l.Source == "owntracks":
			return errLabel("OwnTracks is recording this label now. You can change it when it is completed.")
		}
		return change(tx)
	})
}

// Record follows the tag of OwnTracks, which comes with every point: while it stays the same nothing changes, another one
// begins a new label, and none (an empty name) ends the current one.
func (s *Service) Record(ctx context.Context, userID uuid.UUID, name string, at time.Time) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		current, err := store{tx}.active(ctx, userID)
		if err != nil || current != nil && current.Name == name || current == nil && name == "" {
			return err
		}
		if current != nil {
			if err := (store{tx}).end(ctx, current.ID, at); err != nil {
				return err
			}
		}
		if name == "" {
			return nil
		}
		return store{tx}.record(ctx, userID, name, at)
	})
}
