package trip

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

func errStop() error {
	return problem.BadRequest("INVALID_TRIP_PLAN_ITEM", "Invalid trip plan item")
}

// StopValues are what users enter for a stop.
type StopValues struct {
	Title               string
	Notes               *string
	Latitude, Longitude *float64
	Day                 *Day
	Priority            string  // "" for OPTIONAL, or for no change
	Mode                *string // nil: depends on the distance
	Order               *int    // nil: the last one, or no change
}

func (s *Service) Stops(ctx context.Context, userID uuid.UUID, tripID int64) ([]Stop, error) {
	if _, err := s.trip(ctx, s.db, userID, tripID, mayRead); err != nil {
		return nil, err
	}
	return store{s.db}.stops(ctx, tripID)
}

// changePlan changes the plan of a trip and returns the stop it was about, or nil.
func (s *Service) changePlan(ctx context.Context, userID uuid.UUID, tripID int64, work func(store, *Trip) (stop int64, err error)) (stop *Stop, err error) {
	_, err = s.change(ctx, userID, tripID, mayPlan, func(tx pg.DB, t *Trip) error {
		id, err := work(store{tx}, t)
		if err != nil || id == 0 {
			return err
		}
		stop, err = store{tx}.stop(ctx, tripID, id)
		return err
	})
	return stop, err
}

func (s *Service) AddStop(ctx context.Context, userID uuid.UUID, tripID int64, v StopValues) (*Stop, error) {
	return s.changePlan(ctx, userID, tripID, func(db store, t *Trip) (int64, error) {
		id, err := db.insertStop(ctx, tripID, v)
		if err != nil {
			return 0, err
		}
		return id, s.matchVisits(ctx, db.db, t.UserID, &tripID)
	})
}

// changeStop is for one stop that must be there.
func (s *Service) changeStop(ctx context.Context, userID uuid.UUID, tripID, id int64, work func(store, *Trip) (found bool, err error)) (*Stop, error) {
	return s.changePlan(ctx, userID, tripID, func(db store, t *Trip) (int64, error) {
		found, err := work(db, t)
		if err == nil && !found {
			err = problem.NotFound("TRIP_PLAN_ITEM_NOT_FOUND", "Trip plan item not found")
		}
		return id, err
	})
}

// UpdateStop does not touch whether the stop was visited: that is known from the timeline, or was decided by the user.
func (s *Service) UpdateStop(ctx context.Context, userID uuid.UUID, tripID, id int64, v StopValues) (*Stop, error) {
	return s.changeStop(ctx, userID, tripID, id, func(db store, t *Trip) (bool, error) {
		found, err := db.updateStop(ctx, tripID, id, v)
		if err != nil || !found {
			return found, err
		}
		return true, s.matchVisits(ctx, db.db, t.UserID, &tripID)
	})
}

func (s *Service) DeleteStop(ctx context.Context, userID uuid.UUID, tripID, id int64) error {
	_, err := s.changeStop(ctx, userID, tripID, id, func(db store, _ *Trip) (bool, error) { return db.deleteStop(ctx, tripID, id) })
	return err
}

// StopOrder is where a stop goes when the user has dragged them around.
type StopOrder struct {
	ID  int64
	Day *Day
}

// Reorder wants all stops of the trip. A list that misses one was made before somebody else has changed the plan.
func (s *Service) Reorder(ctx context.Context, userID uuid.UUID, tripID int64, order []StopOrder) (stops []Stop, err error) {
	_, err = s.changePlan(ctx, userID, tripID, func(db store, _ *Trip) (int64, error) {
		current, err := db.stops(ctx, tripID)
		if err != nil {
			return 0, err
		}
		missing := map[int64]bool{}
		for _, stop := range current {
			missing[stop.ID] = true
		}
		for _, o := range order {
			if !missing[o.ID] { // unknown, or for the second time
				return 0, errStop()
			}
			delete(missing, o.ID)
		}
		if len(missing) > 0 {
			return 0, errStop()
		}
		if err := db.reorder(ctx, tripID, order); err != nil {
			return 0, err
		}
		stops, err = db.stops(ctx, tripID)
		return 0, err
	})
	return stops, err
}

// Override lets the user decide whether a stop was visited, or leave it to the timeline again.
func (s *Service) Override(ctx context.Context, userID uuid.UUID, tripID, id int64, action string, at *time.Time) (*Stop, error) {
	var state, source *string
	switch action {
	case "CONFIRM_VISITED":
		state, source = new("CONFIRMED"), new("MANUAL")
		if at == nil {
			at = new(time.Now().UTC())
		}
	case "REJECT_VISIT":
		state, source, at = new("REJECTED"), new("MANUAL"), nil
	case "RESET_TO_AUTO":
		at = nil
	default:
		action = ""
	}
	return s.changeStop(ctx, userID, tripID, id, func(db store, _ *Trip) (bool, error) {
		if action == "" {
			if stop, err := db.stop(ctx, tripID, id); err != nil || stop == nil {
				return false, err
			}
			return true, errStop()
		}
		return db.override(ctx, tripID, id, state, source, at)
	})
}
