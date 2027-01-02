// Package insight tells what somebody's whole timeline says about them: regions, habits, distances, weather and badges.
package insight

import (
	"context"
	"log/slog"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

type Service struct {
	db       *pg.Pool
	settings *settings.Store
}

func NewService(db *pg.Pool, settings *settings.Store) *Service { return &Service{db, settings} }

//openapi:schema JourneyInsights
type Insights struct {
	Geographic   Regions      `json:"geographic"`
	Patterns     Patterns     `json:"timePatterns"`
	Achievements Achievements `json:"achievements"`
	Distance     Distances    `json:"distanceTraveled"`
	Weather      *Weather     `json:"weather"` // nil without samples or when the weather is switched off
}

//openapi:schema Achievements
type Achievements struct {
	Badges []Badge `json:"badges"`
}

// Of calculates the badges of a user who has none yet. After that, the regular job does it.
func (s *Service) Of(ctx context.Context, userID uuid.UUID) (*Insights, error) {
	options, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	in, missing, err := s.read(ctx, userID, options.Bool("weather.enabled"))
	if err != nil || !missing {
		return in, err
	}
	if err := s.UpdateBadges(ctx, userID); err != nil {
		return nil, err
	}
	in.Achievements.Badges, err = store{db: s.db, userID: userID}.badges(ctx)
	return in, err
}

func (s *Service) read(ctx context.Context, userID uuid.UUID, weather bool) (in *Insights, missing bool, err error) {
	in = &Insights{}
	err = pg.InView(ctx, s.db, func(tx pg.DB) error {
		db, _, err := open(ctx, tx, userID)
		if err != nil {
			return err
		}
		if in.Geographic, err = db.regions(ctx); err != nil {
			return err
		}
		if in.Patterns, err = db.patterns(ctx); err != nil {
			return err
		}
		if in.Distance, err = db.distances(ctx); err != nil {
			return err
		}
		if weather {
			if in.Weather, err = db.weather(ctx); err != nil {
				return err
			}
		}
		in.Achievements.Badges, err = db.badges(ctx)
		missing = len(in.Achievements.Badges) == 0
		return err
	})
	return in, missing, err
}

// UpdateBadges calculates the badges somebody has not earned yet.
func (s *Service) UpdateBadges(ctx context.Context, userID uuid.UUID) error {
	return s.calculate(ctx, userID, false)
}

// RecalculateBadges calculates all of them again, because the timeline may not contain any more what a badge was earned for.
func (s *Service) RecalculateBadges(ctx context.Context, userID uuid.UUID) error {
	return s.calculate(ctx, userID, true)
}

func (s *Service) calculate(ctx context.Context, userID uuid.UUID, all bool) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db, found, err := open(ctx, tx, userID)
		if err != nil || !found { // deleted meanwhile
			return err
		}
		known, err := db.badges(ctx)
		if err != nil {
			return err
		}
		earned := map[string]bool{}
		for _, b := range known {
			earned[b.ID] = b.Earned && !all
		}
		for _, g := range groups {
			var open []goal
			for _, goal := range g.goals {
				if !earned[goal.id] {
					open = append(open, goal)
				}
			}
			if len(open) == 0 {
				continue
			}
			result, err := g.measure(ctx, db)
			if err != nil {
				return err
			}
			for _, goal := range open {
				if err := db.save(ctx, goal, result(goal)); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// UpdateAllBadges is the regular job. A failure for one user does not stop the others.
func (s *Service) UpdateAllBadges(ctx context.Context) error {
	users, err := activeUsers(ctx, s.db)
	if err != nil {
		return err
	}
	for _, id := range users {
		if err := s.UpdateBadges(ctx, id); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Error("badges not calculated", "user", id, "error", err)
		}
	}
	return nil
}
