package generation

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

const (
	placesAtOnce       = 10_000
	areaEdgeMeters     = 15 // a stay this close to a favorite area belongs to it
	cacheRadiusMeters  = 25 // an address found this close is used again
	unknownPlace       = "Unknown Location"
	defaultMatchRadius = 75
)

// Geocoder finds the address of a coordinate and stores it in reverse_geocoding_location, where it is found the next
// time. Implementations must be safe to call while a rebuild is running.
type Geocoder interface {
	// Lookup returns the name to show, and the ID of the stored address or 0 when it was not stored.
	Lookup(ctx context.Context, userID uuid.UUID, lat, lon float64) (name string, id int64, err error)
	// Pause is how long to wait between two lookups, to respect the limits of the provider.
	Pause(ctx context.Context) time.Duration
	// MaxBoxArea is the size in km² up to which an address counts for its whole bounding box.
	MaxBoxArea(ctx context.Context) (float64, error)
	HasNormalizationRules(ctx context.Context, tx pg.DB, userID uuid.UUID) (bool, error)
	NormalizeForTimeline(ctx context.Context, tx pg.DB, userID uuid.UUID, id int64, maxArea float64) (int64, error)
}

// namePlaces sets the place of stays that have none. A stay at a favorite point moves to that point.
func (t *Session) namePlaces(ctx context.Context, events []*Event) error {
	if !slices.ContainsFunc(events, unnamed) {
		return nil
	}
	radius := matchRadius(t.o.Config)
	maxArea, err := t.geocoder.MaxBoxArea(ctx)
	if err != nil {
		return err
	}
	normalize, err := t.geocoder.HasNormalizationRules(ctx, t.Tx, t.UserID)
	if err != nil {
		return err
	}
	stays := make([]*Event, 0, placesAtOnce)
	named := &naming{job: t.job}
	for _, e := range events {
		if unnamed(e) {
			named.total++
		}
	}
	named.report("startingLocationResolution", "Starting location resolution", 0)
	normalized := map[int64]int64{}
	for i, e := range events {
		if unnamed(e) {
			stays = append(stays, e)
		}
		if len(stays) == placesAtOnce || i == len(events)-1 && len(stays) > 0 {
			if err := matchFavorites(ctx, t.Tx, t.UserID, radius, stays); err != nil {
				return err
			}
			for _, stay := range stays {
				if stay.Place.FavoriteID != 0 {
					named.favorites++
				}
			}
			if err := t.findAddresses(ctx, maxArea, stays, named); err != nil {
				return err
			}
			if normalize {
				for _, stay := range stays {
					id := stay.Place.GeocodingID
					if id == 0 {
						continue
					}
					newID, seen := normalized[id]
					if !seen {
						newID, err = t.geocoder.NormalizeForTimeline(ctx, t.Tx, t.UserID, id, maxArea)
						if err != nil {
							return err
						}
						normalized[id], normalized[newID] = newID, newID
					}
					stay.Place.GeocodingID = newID
				}
			}
			stays = stays[:0]
		}
	}
	named.finish()
	return nil
}

// PlaceName returns the name of the favorite or the address at a coordinate, as the timeline of the user would show it.
func (s *Service) PlaceName(ctx context.Context, userID uuid.UUID, lat, lon float64, at time.Time) (string, error) {
	place, err := s.PlaceOf(ctx, userID, lat, lon, at)
	return place.Name, err
}

// PlaceOf returns the place a stay at a coordinate would get.
func (s *Service) PlaceOf(ctx context.Context, userID uuid.UUID, lat, lon float64, at time.Time) (Place, error) {
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return Place{}, err
	}
	o := newOptions(&cfg)
	t := &Session{UserID: userID, Tx: s.db, o: &o, geocoder: s.geocoder}
	return t.PlaceAt(ctx, lat, lon, Micros(at.UnixMicro()))
}

// FavoritePoint returns the coordinate of a favorite, or nothing when it is an area.
func (s *Service) FavoritePoint(ctx context.Context, id int64) (lat, lon *float64, err error) {
	return favoritePoint(ctx, s.db, id)
}

// FavoriteAt returns the favorite a stay at a coordinate would get now, or 0.
func (s *Service) FavoriteAt(ctx context.Context, userID uuid.UUID, lat, lon float64) (id int64, err error) {
	cfg, err := s.configs.ForUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	stay := &Event{Kind: Stay, Start: Micros(time.Now().UnixMicro()), Lat: lat, Lon: lon}
	err = matchFavorites(ctx, s.db, userID, matchRadius(&cfg), []*Event{stay})
	return stay.Place.FavoriteID, err
}

// matchRadius is how close to a favorite point a stay must be to belong to it.
func matchRadius(cfg *timelineconfig.Config) int {
	if cfg.StaypointRadiusMeters <= 0 {
		return defaultMatchRadius
	}
	return cfg.StaypointRadiusMeters
}

func unnamed(e *Event) bool { return e.Kind == Stay && e.Place.Name == "" }

func (t *Session) findAddresses(ctx context.Context, maxArea float64, stays []*Event, named *naming) error {
	// Several stays at one coordinate need one lookup.
	type coordinate struct{ lat, lon float64 }
	places := map[coordinate][]*Event{}
	var lats, lons []float64
	for _, stay := range stays {
		if stay.Place.Name != "" {
			continue
		}
		c := coordinate{geo.Round(stay.Lat), geo.Round(stay.Lon)}
		if places[c] == nil {
			lats, lons = append(lats, c.lat), append(lons, c.lon)
		}
		places[c] = append(places[c], stay)
	}
	if len(lats) == 0 {
		return nil
	}
	named.report("resolvedFromFavorites", fmt.Sprintf("Resolved %d locations from favorites", named.favorites), len(lats))
	known, err := t.knownAddresses(ctx, maxArea, lats, lons)
	if err != nil {
		return err
	}
	named.cached += len(known)
	missing := len(lats) - len(known)
	named.report("resolvedFromCache", fmt.Sprintf("Resolved %d from cache", named.cached), missing)
	for i := range lats {
		place, found := known[i]
		if !found && named.lookups > 0 {
			// A lookup for a stay before may have found the address of this one as well.
			nearby, err := t.knownAddresses(ctx, maxArea, lats[i:i+1], lons[i:i+1])
			if err != nil {
				return err
			}
			if place, found = nearby[0]; found {
				named.cached++
				named.foundLater++
				missing--
			}
		}
		if !found {
			if place, err = t.lookUp(ctx, lats[i], lons[i], missing, named); err != nil {
				return err
			}
			missing--
		}
		for _, stay := range places[coordinate{lats[i], lons[i]}] {
			stay.Place = place
		}
	}
	return nil
}

// lookUp asks the provider, after the pause it wants between two requests. This many are left, including this one.
func (t *Session) lookUp(ctx context.Context, lat, lon float64, missing int, named *naming) (Place, error) {
	if named.lookups > 0 {
		select {
		case <-time.After(t.geocoder.Pause(ctx)):
		case <-ctx.Done():
			return Place{}, ctx.Err()
		}
	}
	named.reportLookup(missing)
	name, id, err := t.geocoder.Lookup(ctx, t.UserID, lat, lon)
	named.lookups++
	if err != nil {
		if ctx.Err() != nil {
			return Place{}, ctx.Err()
		}
		slog.Warn("no address for a stay", "error", err)
		return Place{Name: fmt.Sprintf("Address not found (%.6f, %.6f)", lat, lon)}, nil
	}
	if name == "" {
		name = unknownPlace
	}
	return Place{Name: name, GeocodingID: id}, nil
}

// naming counts how the stays of a rebuild get their places, for the progress of the job.
type naming struct {
	job                               *follower
	total, favorites, cached, lookups int
	foundLater                        int // those of cached that were stored during this rebuild
}

func (n *naming) report(key, text string, pending int) { n.reportWith(key, text, pending, nil) }

func (n *naming) reportWith(key, text string, pending int, parameters map[string]any) {
	if n.job == nil {
		return
	}
	resolved := n.favorites + n.cached + n.lookups
	if key == "geocodingComplete" || key == "allResolvedFromFavorites" {
		resolved = n.total // several stays may be at one place
	}
	counters := map[string]any{"totalLocations": n.total, "favoritesResolved": n.favorites, "cachedResolved": n.cached, "batchResolved": n.cached - n.foundLater,
		"individualResolved": n.foundLater, "externalPending": pending, "externalCompleted": n.lookups, "totalResolved": resolved}
	all := maps.Clone(counters)
	maps.Copy(all, parameters)
	n.job.reportWith(key, text, 4, 55+15*min(resolved, n.total)/n.total, counters, all)
}

// reportLookup reports a request to the provider that comes next. This many are left, including it.
func (n *naming) reportLookup(pending int) {
	current, total := n.lookups+1, n.lookups+pending
	n.reportWith("geocodingLocationProgress", fmt.Sprintf("Geocoding location %d/%d", current, total), pending, map[string]any{"current": current, "total": total})
}

func (n *naming) finish() {
	if n.cached+n.lookups == 0 {
		n.report("allResolvedFromFavorites", "All locations resolved from favorites", 0)
		return
	}
	n.report("geocodingComplete", fmt.Sprintf("Geocoding complete: %d favorites, %d cached, %d external API calls", n.favorites, n.cached, n.lookups), 0)
}
