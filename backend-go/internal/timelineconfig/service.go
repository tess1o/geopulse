package timelineconfig

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Timeline is what has to change with the options.
type Timeline interface {
	// Classify gives all trips the type that fits to the options as they are in this transaction.
	Classify(ctx context.Context, tx pg.DB, userID uuid.UUID) error
	RequestRebuild(ctx context.Context, tx pg.DB, userID uuid.UUID, from time.Time) error
}

// Rebuilds does requested rebuilds in the background.
type Rebuilds interface {
	Rebuild(userID uuid.UUID, from time.Time) (job uuid.UUID, queued bool)
}

// Boats prepares what boat trips need.
type Boats interface {
	// Start returns the status as clients see it, with the job that prepares it or nil if everything is ready.
	Start(ctx context.Context, userID uuid.UUID) (status *BoatSetupStatus, job *uuid.UUID, err error)
}

// Service changes the options of users.
type Service struct {
	*Store
	pool     *pg.Pool
	timeline Timeline
	rebuilds Rebuilds
	boats    Boats
}

func NewService(db *pg.Pool, store *Store, timeline Timeline, rebuilds Rebuilds, boats Boats) *Service {
	return &Service{store, db, timeline, rebuilds, boats}
}

// Jobs are what a change has started. All are empty when nothing is left to do.
type Jobs struct {
	Rebuild    *uuid.UUID
	Boats      *uuid.UUID
	BoatStatus *BoatSetupStatus
}

// Change saves options and brings the timeline in line with them. It returns the jobs that do it. What counts is which options are sent, not whether they have another value.
func (s *Service) Change(ctx context.Context, userID uuid.UUID, changes map[string]any) (jobs Jobs, err error) {
	has := map[effect]bool{}
	for name := range changes {
		has[byName[name].effect] = true
	}
	newBoats := false
	jobs.Rebuild, err = s.apply(ctx, userID, has[structural], func(tx pg.DB) error {
		if len(changes) == 0 {
			return nil
		}
		hadBoats, err := choseBoats(ctx, tx, userID)
		if err != nil {
			return err
		}
		newBoats = !hadBoats && changes["boatEnabled"] == true && !has[structural]
		if err := save(ctx, tx, userID, changes); err != nil || newBoats || has[structural] || !has[classification] {
			return err
		}
		return s.timeline.Classify(ctx, tx, userID)
	})
	if err == nil && newBoats { // the trips get their types when it is known which points are on water
		jobs.BoatStatus, jobs.Boats, err = s.boats.Start(ctx, userID)
	}
	return jobs, err
}

// Reset brings back the defaults of all options and rebuilds the timeline.
func (s *Service) Reset(ctx context.Context, userID uuid.UUID) (job *uuid.UUID, err error) {
	return s.apply(ctx, userID, true, func(tx pg.DB) error { return reset(ctx, tx, userID) })
}

func (s *Service) apply(ctx context.Context, userID uuid.UUID, rebuild bool, change func(pg.DB) error) (*uuid.UUID, error) {
	beginning := time.Unix(0, 0)
	err := pg.InTx(ctx, s.pool, func(tx pg.DB) error {
		if err := change(tx); err != nil || !rebuild {
			return err
		}
		return s.timeline.RequestRebuild(ctx, tx, userID, beginning)
	})
	if err != nil || !rebuild {
		return nil, err
	}
	job, _ := s.rebuilds.Rebuild(userID, beginning)
	return &job, nil
}
