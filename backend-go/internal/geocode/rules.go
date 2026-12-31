package geocode

import (
	"context"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

func missingRule() *problem.Error {
	return problem.NotFound("NORMALIZATION_RULE_NOT_FOUND", "Normalization rule not found")
}

func (g *Geocoder) ownedRule(ctx context.Context, userID uuid.UUID, id int64) (*rule, error) {
	r, err := store{g.db}.rule(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case r == nil:
		return nil, missingRule()
	case r.UserID != userID:
		return nil, problem.Forbidden("NORMALIZATION_RULE_ACCESS_DENIED", "Access denied")
	default:
		return r, nil
	}
}

func (g *Geocoder) writeRule(ctx context.Context, userID uuid.UUID, id int64, q ruleRequest) (*rule, error) {
	if id != 0 {
		if _, err := g.ownedRule(ctx, userID, id); err != nil {
			return nil, err
		}
	}
	r := rule{RuleType: q.RuleType}
	switch r.RuleType {
	case "CITY":
		r.SourceCity, r.TargetCity = optional(strings.TrimSpace(text(q.SourceCity))), optional(strings.TrimSpace(text(q.TargetCity)))
	case "COUNTRY":
		r.SourceCountry, r.TargetCountry = optional(strings.TrimSpace(text(q.SourceCountry))), optional(strings.TrimSpace(text(q.TargetCountry)))
	}
	out, err := store{g.db}.writeRule(ctx, userID, id, r)
	if conflictingRule(err) {
		return nil, invalidRequest("Invalid normalization rule")
	}
	if err == nil && out == nil {
		err = missingRule()
	}
	return out, err
}

func (g *Geocoder) removeRule(ctx context.Context, userID uuid.UUID, id int64) error {
	if _, err := g.ownedRule(ctx, userID, id); err != nil {
		return err
	}
	deleted, err := store{g.db}.deleteRule(ctx, userID, id)
	if err == nil && !deleted {
		err = missingRule()
	}
	return err
}

type Favorites interface {
	NormalizationIDs(ctx context.Context, userID uuid.UUID) ([]int64, error)
	NormalizeVersion(ctx context.Context, userID uuid.UUID, id int64, normalize func(pg.DB, *string, *string) (*string, *string, bool, error)) (bool, error)
}

func (g *Geocoder) applyRules(ctx context.Context, userID uuid.UUID, single *rule, q applyRequest) (uuid.UUID, error) {
	var geocoding, favorites []int64
	var err error
	if q.Geocoding {
		geocoding, err = store{g.db}.resultIDs(ctx, userID, "")
		if err != nil {
			return uuid.Nil(), err
		}
	}
	if q.Favorites {
		favorites, err = g.favorites.NormalizationIDs(ctx, userID)
		if err != nil {
			return uuid.Nil(), err
		}
	}
	const mode = "normalization-rules"
	metadata := map[string]any{"mode": mode, "applyToGeocoding": q.Geocoding, "applyToFavorites": q.Favorites}
	if single != nil {
		metadata["singleRule"], metadata["ruleId"] = true, single.ID
	}
	for _, kind := range []string{"geocoding", "favorites"} {
		for _, counter := range []string{"Processed", "Updated", "Failed"} {
			metadata[kind+counter] = 0
		}
	}
	id, started := g.jobs.StartBatch(userID, mode, len(geocoding)+len(favorites), metadata, func(ctx context.Context, report func(error, map[string]any)) error {
		normalize := func(tx pg.DB, oldCity, oldCountry *string) (*string, *string, bool, error) {
			city, country := strings.TrimSpace(text(oldCity)), strings.TrimSpace(text(oldCountry))
			newCity, newCountry := city, country
			if single == nil {
				var err error
				newCity, newCountry, err = store{tx}.normalize(ctx, userID, city, country)
				if err != nil {
					return nil, nil, false, err
				}
			} else {
				switch {
				case single.RuleType == "CITY" && ruleKey(city) == ruleKey(text(single.SourceCity)):
					newCity = text(single.TargetCity)
				case single.RuleType == "COUNTRY" && ruleKey(country) == ruleKey(text(single.SourceCountry)):
					newCountry = text(single.TargetCountry)
				}
			}
			return optional(newCity), optional(newCountry), city != newCity || country != newCountry, nil
		}
		tally := func(kind string, changed bool, err error) {
			metadata[kind+"Processed"] = metadata[kind+"Processed"].(int) + 1
			if err != nil {
				metadata[kind+"Failed"] = metadata[kind+"Failed"].(int) + 1
			} else if changed {
				metadata[kind+"Updated"] = metadata[kind+"Updated"].(int) + 1
			}
			report(err, metadata)
		}
		for _, id := range geocoding {
			if err := ctx.Err(); err != nil {
				return err
			}
			var changed bool
			_, err := g.change(ctx, userID, id, func(s store, row *result) (*Address, error) {
				city, country, updated, err := normalize(s.db, row.City, row.Country)
				changed = updated
				if err != nil || !changed {
					return nil, err
				}
				return &Address{Name: row.DisplayName, City: city, Country: country}, nil
			})
			tally("geocoding", changed, err)
		}
		for _, id := range favorites {
			if err := ctx.Err(); err != nil {
				return err
			}
			changed, err := g.favorites.NormalizeVersion(ctx, userID, id, normalize)
			tally("favorites", changed, err)
		}
		return nil
	})
	if !started {
		return uuid.Nil(), activeJob(id)
	}
	return id, nil
}

// HasNormalizationRules lets a rebuild skip normalization when the user has no rules.
func (g *Geocoder) HasNormalizationRules(ctx context.Context, tx pg.DB, userID uuid.UUID) (bool, error) {
	return store{tx}.hasRules(ctx, userID)
}

// NormalizeForTimeline changes metadata for a resolved address in the rebuild transaction.
func (g *Geocoder) NormalizeForTimeline(ctx context.Context, tx pg.DB, userID uuid.UUID, id int64, maxArea float64) (int64, error) {
	s := store{tx}
	row, err := s.forResolution(ctx, userID, id)
	if err != nil || row == nil {
		return id, err
	}
	oldCity, oldCountry := strings.TrimSpace(text(row.City)), strings.TrimSpace(text(row.Country))
	city, country, err := s.normalize(ctx, userID, oldCity, oldCountry)
	if err != nil || city == oldCity && country == oldCountry {
		return id, err
	}
	normalized, err := s.editable(ctx, userID, id, &Address{Name: row.DisplayName, City: optional(city), Country: optional(country)}, maxArea)
	if err != nil || normalized == nil {
		return id, err
	}
	return normalized.ID, nil
}
