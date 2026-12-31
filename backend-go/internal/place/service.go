// Package place shows what a user has done at a place, which is a favorite or a found address, and in a city or a country. It also finds places for the plan of
// a trip.
package place

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/favorite"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

type Service struct {
	db        *pg.Pool
	favorites *favorite.Service
	timeline  *generation.Service
	addresses *geocode.Geocoder
	zones     *geonames.Zones
}

func NewService(db *pg.Pool, favorites *favorite.Service, timeline *generation.Service, addresses *geocode.Geocoder, zones *geonames.Zones) *Service {
	return &Service{db, favorites, timeline, addresses, zones}
}

// Kind is what stays are looked up by.
type Kind string

const (
	Favorite Kind = "favorite"
	Address  Kind = "geocoding"
	City     Kind = "city"
	Country  Kind = "country"
)

// Where is a place, which has an ID, or a city or country, which has a name.
type Where struct {
	Kind Kind
	ID   int64
	Name string
}

func errPlaceNotFound() error {
	return problem.NotFound("PLACE_NOT_FOUND", "Place not found or access denied")
}

func (w Where) errNotFound() error {
	switch w.Kind {
	case City:
		return problem.NotFound("CITY_NOT_FOUND", "City not found or no visits recorded")
	case Country:
		return problem.NotFound("COUNTRY_NOT_FOUND", "Country not found or no visits recorded")
	}
	return errPlaceNotFound()
}

// Details describes a favorite or an address with all visits to it.
func (s *Service) Details(ctx context.Context, userID uuid.UUID, where Where, withZone bool) (*Details, error) {
	db := store{s.db, userID}
	p, err := db.place(ctx, where)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errPlaceNotFound()
	}
	d := &Details{Type: where.Kind, ID: where.ID, LocationName: p.Name, CanEdit: where.Kind == Favorite,
		City: p.City, Country: p.Country, ProviderName: p.Provider, Geometry: p.geometry()}
	stats, err := db.statistics(ctx, where)
	if err != nil {
		return nil, err
	}
	d.Statistics.Statistics = stats.Statistics
	if stats.TotalVisits >= visitsForPatterns {
		if d.Statistics.VisitPatterns, err = s.patterns(ctx, db, where); err != nil {
			return nil, err
		}
	}
	if p.HistoryID != nil {
		history, err := s.favorites.History(ctx, userID, *p.HistoryID)
		if err != nil {
			return nil, err
		}
		d.History = &history
	} else if stats.TotalVisits == 0 {
		if d.RelatedFavorite, err = s.related(ctx, db, p); err != nil {
			return nil, err
		}
	}
	if withZone {
		zones, err := s.zones.At(ctx, []float64{p.Latitude}, []float64{p.Longitude})
		if err != nil {
			return nil, err
		}
		d.LocationTimezone = zones[0]
	}
	return d, nil
}

func (s *Service) patterns(ctx context.Context, db store, where Where) (*Patterns, error) {
	arrivals, err := db.arrivals(ctx, where)
	if err != nil {
		return nil, err
	}
	local, err := timezone(ctx, db)
	if err != nil {
		return nil, err
	}
	return patternsOf(arrivals, local), nil
}

// timezone returns the one of the user, or UTC when nobody knows it.
func timezone(ctx context.Context, db store) (*time.Location, error) {
	name, err := db.timezone(ctx)
	if err != nil {
		return nil, err
	}
	local, err := zone.Load(name)
	if err != nil {
		return time.UTC, nil
	}
	return local, nil
}

// related finds the favorite that explains why an address has no visits: stays there are named after the favorite.
func (s *Service) related(ctx context.Context, db store, p *place) (*RelatedFavorite, error) {
	id, err := s.timeline.FavoriteAt(ctx, db.userID, p.Latitude, p.Longitude)
	if err != nil || id == 0 {
		return nil, err
	}
	near, err := db.nearFavorite(ctx, id, p.Latitude, p.Longitude)
	if err != nil || near == nil {
		return nil, err
	}
	// The nearest point is found on a plane, which is good enough over this distance. The distance itself is not: a degree of
	// longitude gets shorter towards the poles.
	r := &RelatedFavorite{ID: id, Name: near.Name, Reason: "nearby", TotalVisits: near.TotalVisits,
		DistanceMeters: geo.Distance(p.Latitude, p.Longitude, near.Latitude, near.Longitude)}
	if near.Inside {
		r.Reason, r.DistanceMeters = "contains_point", 0
	}
	return r, nil
}

const maxPhotoRadius = 5000

// PhotoWindow returns when the user was at or near a place, to search for photos taken there.
func (s *Service) PhotoWindow(ctx context.Context, userID uuid.UUID, where Where, radius float64) (*PhotoWindow, error) {
	if !(radius > 0 && radius <= maxPhotoRadius) {
		return nil, problem.BadRequest("INVALID_PLACE_REQUEST", "radiusMeters must be between 0 and 5000")
	}
	window, err := store{s.db, userID}.photoWindow(ctx, where, radius)
	if err == nil && window == nil {
		err = errPlaceNotFound()
	}
	return window, err
}

// Rename changes the name of a favorite. What it returns for a favorite of somebody else does not tell that it exists.
func (s *Service) Rename(ctx context.Context, userID uuid.UUID, where Where, name string, revision *int64) error {
	if where.Kind == Favorite {
		p, err := store{s.db, userID}.place(ctx, where)
		if err != nil {
			return err
		}
		if p != nil {
			return s.favorites.Rename(ctx, userID, where.ID, name, revision)
		}
	}
	return problem.Conflict("PLACE_RENAME_NOT_ALLOWED", "Only favorite locations can be renamed")
}

// Page is a part of a list of visits.
type Page struct {
	Number, Size int
	SortBy       string
	Ascending    bool
}

const maxPageSize = 200

// Visits returns a page of visits and how many there are in all.
func (s *Service) Visits(ctx context.Context, userID uuid.UUID, where Where, page *Page, withZones bool) (visits []Visit, total int64, err error) {
	if page.Number < 0 {
		return nil, 0, problem.BadRequest("INVALID_PAGE", "Page number must be non-negative")
	}
	page.Size = min(max(page.Size, 1), maxPageSize)
	db := store{s.db, userID}
	if visits, err = db.visits(ctx, where, *page); err != nil {
		return nil, 0, err
	}
	if total, err = db.count(ctx, where); err != nil || !withZones {
		return visits, total, err
	}
	lats, lons := make([]float64, len(visits)), make([]float64, len(visits))
	for i, v := range visits {
		lats[i], lons[i] = v.Latitude, v.Longitude
	}
	zones, err := s.zones.At(ctx, lats, lons)
	if err != nil {
		return nil, 0, err
	}
	for i := range visits {
		visits[i].LocationTimezone = zones[i]
	}
	return visits, total, nil
}

const topPlaces = 5

// Region describes a city or a country with all visits to it.
func (s *Service) Region(ctx context.Context, userID uuid.UUID, where Where) (*Region, error) {
	db := store{s.db, userID}
	stats, err := db.statistics(ctx, where)
	if err != nil {
		return nil, err
	}
	if stats.TotalVisits == 0 {
		return nil, where.errNotFound()
	}
	r := &Region{Statistics: RegionStatistics{Statistics: stats.Statistics, UniquePlaces: stats.UniquePlaces},
		Geometry: Geometry{Type: "point", Latitude: stats.Latitude, Longitude: stats.Longitude}}
	r.TopPlaces, err = db.topPlaces(ctx, where, topPlaces)
	if err != nil {
		return nil, err
	}
	if where.Kind == City {
		r.CityName, r.Country = where.Name, stats.Country
		return r, nil
	}
	r.CountryName = where.Name
	cities, err := db.citiesIn(ctx, where.Name)
	r.Cities = &cities
	return r, err
}

// maxMatches is how many results a search has: for each kind, and in all.
const (
	maxMatchesOfKind = 10
	maxMatches       = 20
)

// Search finds places, cities and countries the user has visited by a part of their name. With a time, versions of
// favorites that did not apply then come last.
func (s *Service) Search(ctx context.Context, userID uuid.UUID, text, only string, at *time.Time) ([]Match, error) {
	kinds := []Kind{Favorite, Address, City, Country}
	if only != "" {
		kinds = slices.DeleteFunc(kinds, func(k Kind) bool { return !strings.EqualFold(only, k.group()) })
	}
	matches := []Match{}
	for _, kind := range kinds {
		found, err := store{s.db, userID}.search(ctx, kind, text, at, maxMatchesOfKind)
		if err != nil {
			return nil, err
		}
		matches = append(matches, found...)
	}
	slices.SortStableFunc(matches, func(a, b Match) int {
		return cmp.Or(cmp.Compare(a.outdated(at), b.outdated(at)), cmp.Compare(b.VisitCount, a.VisitCount))
	})
	return matches[:min(len(matches), maxMatches)], nil
}

// group is what clients call a kind when they search.
func (k Kind) group() string {
	if k == Favorite || k == Address {
		return "place"
	}
	return string(k)
}

// outdated is 1 when a version of a favorite does not apply at a time, otherwise 0.
func (m *Match) outdated(at *time.Time) int {
	if at != nil && (m.ValidFrom != nil && at.Before(*m.ValidFrom) || m.ValidUntil != nil && !at.Before(*m.ValidUntil)) {
		return 1
	}
	return 0
}

// MapFilter selects places on a map. Nil means no limit.
type MapFilter struct {
	From, To  *time.Time
	View      *View
	MinVisits int
	Limit     int
}

// View is the visible part of a map. A map that was moved around the world has longitudes beyond 180 degrees.
type View struct{ South, North, West, East float64 }

const maxMapPlaces = 10_000

func (s *Service) MapPlaces(ctx context.Context, userID uuid.UUID, f MapFilter) ([]MapPlace, error) {
	if f.From != nil && f.To != nil && f.From.After(*f.To) {
		return nil, problem.BadRequest("INVALID_DATE_RANGE", "'from' must be before 'to'")
	}
	if v := f.View; v != nil {
		if !(v.South >= -90 && v.North <= 90 && v.South <= v.North && v.West <= v.East) {
			return nil, problem.BadRequest("INVALID_BOUNDING_BOX", "Invalid viewport bounds")
		}
		if v.East-v.West >= 360 {
			v.West, v.East = -180, 180
		} else {
			v.West, v.East = normalLongitude(v.West), normalLongitude(v.East)
		}
	}
	f.MinVisits, f.Limit = max(f.MinVisits, 1), min(max(f.Limit, 1), maxMapPlaces)
	return store{s.db, userID}.mapPlaces(ctx, f)
}

// errNoVisits is for a file that would be empty.
func (w Where) errNoVisits() error {
	return problem.NotFound("LOCATION_VISITS_NOT_FOUND", "No visits found for this "+string(w.Kind))
}
