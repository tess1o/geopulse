package trip

import (
	"context"
	"regexp"
	"strings"
	"unicode"
	"uuid"

	"golang.org/x/text/unicode/norm"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// How sure it is that a stay was the visit of a stop depends mostly on the distance, and on how long it lasted.
const (
	distanceWeight  = 0.7
	durationWeight  = 0.3
	fullVisit       = 1800.0 // seconds; longer ones do not count more
	sameNameMinimum = 0.99

	autoMatched = "AUTO_MATCHED"
	suggested   = "SUGGESTED"
	noMatch     = "NO_MATCH"
)

// match is what is stored about a stop: the best stay, or none.
type match struct {
	stop       int64
	stay       *stay
	distance   float64
	confidence float64
	decision   string
}

// MatchVisits compares the plans of a user with the timeline. A rebuild makes new stays, so it must be done after each.
func (s *Service) MatchVisits(ctx context.Context, userID uuid.UUID) error {
	if !s.cfg.MatchAfterRebuild {
		return nil
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error { return s.matchVisits(ctx, tx, userID, nil) })
}

// matchVisits is for one trip of the owner, or for all. Stops the user has decided about stay as they are.
//
// It does not wait for stays that a rebuild is replacing at the moment: they are gone soon, and it is done again after the rebuild.
func (s *Service) matchVisits(ctx context.Context, tx pg.DB, owner uuid.UUID, tripID *int64) error {
	db := store{tx}
	stops, err := db.openStops(ctx, owner, tripID)
	if err != nil || len(stops) == 0 {
		return err
	}
	stays, err := db.staysNear(ctx, owner, stops, s.cfg.VisitDistance)
	if err != nil {
		return err
	}
	matches := make([]match, len(stops))
	for i := range stops {
		matches[i] = s.bestStay(&stops[i], stays[stops[i].ID])
	}
	return db.saveMatches(ctx, matches)
}

func (s *Service) bestStay(stop *openStop, stays []stay) match {
	best := match{stop: stop.ID, decision: noMatch}
	for i := range stays {
		distance := geo.Distance(stop.Latitude, stop.Longitude, stays[i].Latitude, stays[i].Longitude)
		if distance > s.cfg.VisitDistance {
			continue
		}
		confidence := s.confidence(distance, stays[i].Duration, stop.Title, stays[i].Name)
		if confidence > best.confidence || confidence == best.confidence && best.stay != nil && distance < best.distance {
			best.stay, best.distance, best.confidence = &stays[i], distance, confidence
		}
	}
	switch {
	case best.stay == nil || best.confidence < s.cfg.SuggestThreshold:
		return match{stop: stop.ID, decision: noMatch}
	case best.confidence >= s.cfg.AutoThreshold:
		best.decision = autoMatched
	default:
		best.decision = suggested
	}
	return best
}

func (s *Service) confidence(distance float64, seconds int64, title, name string) float64 {
	near := max(0, 1-distance/s.cfg.VisitDistance)
	long := min(1, float64(seconds)/fullVisit)
	confidence := min(1, near*distanceWeight+long*durationWeight)
	if wanted := plain(title); wanted != "" && wanted == plain(name) && distance <= s.cfg.ExactNameDistance {
		return max(confidence, sameNameMinimum)
	}
	return confidence
}

var notInNames = regexp.MustCompile(`[^\p{L}\p{Nd}]+`)

// plain is a name without accents, punctuation and capital letters.
func plain(name string) string {
	letters := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(name))
	return strings.TrimSpace(notInNames.ReplaceAllString(letters, " "))
}

// Suggestions returns what the last comparison has found for each stop.
func (s *Service) Suggestions(ctx context.Context, userID uuid.UUID, tripID int64) ([]Suggestion, error) {
	t, err := s.trip(ctx, s.db, userID, tripID, mayRead)
	if err != nil {
		return nil, err
	}
	found, err := store{s.db}.matches(ctx, tripID)
	if err != nil {
		return nil, err
	}
	suggestions := make([]Suggestion, len(found))
	for i, f := range found {
		none := func(decision, reason string) Suggestion {
			return Suggestion{PlanItemID: f.PlanItemID, PlanItemTitle: f.PlanItemTitle, Decision: decision, Reason: &reason}
		}
		switch {
		case t.StartTime == nil:
			suggestions[i] = none(noMatch, "Trip has no scheduled date range")
		case !f.HasPosition:
			suggestions[i] = none("NO_COORDINATES", "Plan item has no coordinates")
		case f.Decided:
			suggestions[i] = none("MANUAL_OVERRIDE", "Manual override is set")
		case f.Decision == "":
			suggestions[i] = none(noMatch, "No matching stay found")
		default:
			suggestions[i] = f.Suggestion
			suggestions[i].Applied = f.Decision == autoMatched && f.VisitedByMatch
			if f.Decision == noMatch {
				suggestions[i].Reason = new("No matching stay found")
			}
		}
	}
	return suggestions, nil
}
