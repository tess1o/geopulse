package favorite

import (
	"math"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

const (
	maxVertices  = 500
	invalidShape = "VALID_AREA_BOUNDS"
)

type pointRequest struct {
	Name       string     `json:"name"`
	Lat        float64    `json:"lat"`
	Lon        float64    `json:"lon"`
	ValidFrom  *time.Time `json:"validFrom"`
	ValidUntil *time.Time `json:"validUntil"`
}

func (q *pointRequest) Validate(c *problem.Check) {
	checkName(c, q.Name)
	checkLatitude(c, "lat", &q.Lat)
	checkLongitude(c, "lon", &q.Lon)
}

func (q *pointRequest) favorite() New {
	return New{q.Name, *position(q.Lat, q.Lon), q.ValidFrom, q.ValidUntil}
}

type areaRequest struct {
	Name string `json:"name"`
	shape
	ValidFrom  *time.Time `json:"validFrom"`
	ValidUntil *time.Time `json:"validUntil"`
}

func (q *areaRequest) Validate(c *problem.Check) {
	checkName(c, q.Name)
	c.Between("northEastLat", q.NorthEastLat, -90, 90, "North-East latitude must be between -90 and 90")
	c.Between("northEastLon", q.NorthEastLon, -180, 180, "North-East longitude must be between -180 and 180")
	c.Between("southWestLat", q.SouthWestLat, -90, 90, "South-West latitude must be between -90 and 90")
	c.Between("southWestLon", q.SouthWestLon, -180, 180, "South-West longitude must be between -180 and 180")
	if _, err := q.area(); err != nil {
		c.Invalid("", invalidShape, err.Detail)
	}
}

func (q *areaRequest) favorite() New {
	area, _ := q.area() // Validate has checked it
	return New{q.Name, *area, q.ValidFrom, q.ValidUntil}
}

// details are what can be changed about a version.
type details struct {
	Name      string   `json:"name"`
	City      *string  `json:"city"`
	Country   *string  `json:"country"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	shape
}

func (q *details) Validate(c *problem.Check) {
	checkName(c, q.Name)
	checkCity(c, q.City)
	checkCountry(c, q.Country)
	checkLatitude(c, "latitude", q.Latitude)
	checkLongitude(c, "longitude", q.Longitude)
	checkLatitude(c, "northEastLat", q.NorthEastLat)
	checkLongitude(c, "northEastLon", q.NorthEastLon)
	checkLatitude(c, "southWestLat", q.SouthWestLat)
	checkLongitude(c, "southWestLon", q.SouthWestLon)
}

func (q *details) changes() (Changes, error) {
	changes := Changes{Name: q.Name, City: q.City, Country: q.Country}
	switch {
	case (q.Latitude == nil) != (q.Longitude == nil):
		return changes, invalid("Give both latitude and longitude").With(map[string]any{"reason": "INCOMPLETE_POSITION"})
	case q.Latitude != nil:
		changes.Location = position(*q.Latitude, *q.Longitude)
	case q.shape != (shape{}):
		area, err := q.area()
		if err != nil {
			return changes, err
		}
		changes.Location = area
	}
	return changes, nil
}

type updateRequest struct {
	details
	ExpectedRevision *int64 `json:"expectedRevision"`
}

type splitRequest struct {
	details
	EffectiveFrom    *time.Time `json:"effectiveFrom"`
	ExpectedRevision *int64     `json:"expectedRevision"`
}

func (q *splitRequest) Validate(c *problem.Check) {
	q.details.Validate(c)
	c.Given("effectiveFrom", q.EffectiveFrom != nil, "The date the change applies from is required")
	checkRevision(c, q.ExpectedRevision)
}

type periodRequest struct {
	ValidFrom        web.Optional[time.Time] `json:"validFrom"`
	ValidUntil       web.Optional[time.Time] `json:"validUntil"`
	ExpectedRevision *int64                  `json:"expectedRevision"`
}

func (q *periodRequest) Validate(c *problem.Check) {
	c.True("bothBoundsGiven", q.ValidFrom.Given && q.ValidUntil.Given, "Both validFrom and validUntil must be given; use null for an unbounded side")
	checkRevision(c, q.ExpectedRevision)
}

type resumeRequest struct {
	At               *time.Time `json:"at"`
	ExpectedRevision *int64     `json:"expectedRevision"`
}

func (q *resumeRequest) Validate(c *problem.Check) {
	c.Given("at", q.At != nil, "The date is required")
	checkRevision(c, q.ExpectedRevision)
}

type undoRequest struct {
	ExpectedRevision *int64 `json:"expectedRevision"`
}

func (q *undoRequest) Validate(c *problem.Check) { checkRevision(c, q.ExpectedRevision) }

type batchRequest struct {
	Points  []pointRequest `json:"points"`
	Areas   []areaRequest  `json:"areas"`
	Updates []struct {
		FavoriteID int64    `json:"favoriteId"`
		Changes    *details `json:"changes"`
	} `json:"updates"`
	Operations []struct {
		Type       OperationType           `json:"type"`
		FavoriteID int64                   `json:"favoriteId"`
		At         *time.Time              `json:"at"`
		ValidFrom  web.Optional[time.Time] `json:"validFrom"`
		ValidUntil web.Optional[time.Time] `json:"validUntil"`
		details
	} `json:"operations"`
	DeleteIDs        []int64             `json:"deleteIds"`
	HistoryRevisions map[uuid.UUID]int64 `json:"historyRevisions"`
}

func (q *batchRequest) Validate(c *problem.Check) {
	problem.Each(c, "points", q.Points, (*pointRequest).Validate)
	problem.Each(c, "areas", q.Areas, (*areaRequest).Validate)
	for i, u := range q.Updates {
		c.In("updates["+strconv.Itoa(i)+"]", func(c *problem.Check) {
			c.Positive("favoriteId", u.FavoriteID)
			c.Given("changes", u.Changes != nil, "must not be null")
			if u.Changes != nil {
				c.In("changes", u.Changes.Validate)
			}
		})
	}
	for i, o := range q.Operations {
		c.In("operations["+strconv.Itoa(i)+"]", func(c *problem.Check) {
			c.Positive("favoriteId", o.FavoriteID)
			c.Given("type", o.Type != "", "must not be null")
			switch o.Type {
			case SetPeriod:
				c.True("bothBoundsGiven", o.ValidFrom.Given && o.ValidUntil.Given, "PERIOD requires both validFrom and validUntil; use null for an unbounded side")
			case Split:
				o.details.Validate(c)
			}
		})
	}
	for i, id := range q.DeleteIDs {
		c.Positive("deleteIds["+strconv.Itoa(i)+"]", id)
	}
}

func (q *batchRequest) batch() (Batch, error) {
	b := Batch{Add: newFavorites(q.Points, q.Areas), Delete: q.DeleteIDs, Revisions: q.HistoryRevisions}
	for _, u := range q.Updates {
		changes, err := u.Changes.changes()
		if err != nil {
			return b, err
		}
		b.Updates = append(b.Updates, BatchUpdate{u.FavoriteID, changes})
	}
	for i, o := range q.Operations {
		changes, err := o.details.changes()
		if err != nil {
			return b, atOperation(err, i)
		}
		b.Operations = append(b.Operations, Operation{o.Type, o.FavoriteID, o.At, o.ValidFrom.Value, o.ValidUntil.Value, changes})
	}
	return b, nil
}

type addAllRequest struct {
	Points []pointRequest `json:"points"`
	Areas  []areaRequest  `json:"areas"`
}

func (q *addAllRequest) Validate(c *problem.Check) {
	c.Given("points", q.Points != nil, "Points list cannot be null")
	c.Given("areas", q.Areas != nil, "Areas list cannot be null")
	problem.Each(c, "points", q.Points, (*pointRequest).Validate)
	problem.Each(c, "areas", q.Areas, (*areaRequest).Validate)
}

func (q *addAllRequest) favorites() []New { return newFavorites(q.Points, q.Areas) }

func newFavorites(points []pointRequest, areas []areaRequest) []New {
	var favorites []New
	for i := range points {
		favorites = append(favorites, points[i].favorite())
	}
	for i := range areas {
		favorites = append(favorites, areas[i].favorite())
	}
	return favorites
}

type citiesRequest struct {
	FavoriteIDs   []int64 `json:"favoriteIds"`
	UpdateCity    bool    `json:"updateCity"`
	City          string  `json:"city"`
	UpdateCountry bool    `json:"updateCountry"`
	Country       string  `json:"country"`
}

func (q *citiesRequest) Validate(c *problem.Check) {
	c.Given("favoriteIds", q.FavoriteIDs != nil, "Favorite IDs cannot be null")
	c.NotEmpty("favoriteIds", len(q.FavoriteIDs), "Favorite IDs cannot be empty")
	checkCity(c, &q.City)
	checkCountry(c, &q.Country)
	c.True("cityValid", !q.UpdateCity || strings.TrimSpace(q.City) != "", "City value is required when updateCity is true")
	c.True("countryValid", !q.UpdateCountry || strings.TrimSpace(q.Country) != "", "Country value is required when updateCountry is true")
	c.True("atLeastOneFieldSelected", q.UpdateCity || q.UpdateCountry, "At least one field must be selected for update")
}

// values returns nil for what stays as it is.
func (q *citiesRequest) values() (city, country *string) {
	if q.UpdateCity {
		city = new(strings.TrimSpace(q.City))
	}
	if q.UpdateCountry {
		country = new(strings.TrimSpace(q.Country))
	}
	return city, country
}

type reconcileRequest struct {
	// ProviderName is only shown with the job. The Java backend does not ask this provider either, but the usual one.
	ProviderName       string  `json:"providerName"`
	FavoriteIDs        []int64 `json:"favoriteIds"`
	ReconcileAll       bool    `json:"reconcileAll"`
	FilterByType       Type    `json:"filterByType"`
	FilterBySearchText string  `json:"filterBySearchText"`
}

func (q *reconcileRequest) Validate(c *problem.Check) {
	c.NotBlank("providerName", q.ProviderName, "Provider name is required")
	c.Given("favoriteIds", q.FavoriteIDs != nil, "Favorite IDs list is required")
}

func (q *reconcileRequest) selection() Selection {
	return Selection{q.FavoriteIDs, q.ReconcileAll, q.FilterByType, q.FilterBySearchText}
}

func (t *Type) UnmarshalText(text []byte) error { return web.OneOf(t, text, Point, Area) }

func (t *OperationType) UnmarshalText(text []byte) error {
	return web.OneOf(t, text, SetPeriod, Split, Resume, UndoChange)
}

func checkName(c *problem.Check, name string) {
	c.NotBlank("name", name, "Favorite name cannot be empty")
	c.MaxLength("name", name, 100, "Favorite name cannot exceed 100 characters")
}

func checkCity(c *problem.Check, city *string) {
	if city != nil {
		c.MaxLength("city", *city, 200, "City name cannot exceed 200 characters")
	}
}

func checkCountry(c *problem.Check, country *string) {
	if country != nil {
		c.MaxLength("country", *country, 100, "Country name cannot exceed 100 characters")
	}
}

func checkLatitude(c *problem.Check, field string, value *float64) {
	c.Between(field, value, -90, 90, "Latitude must be between -90 and 90")
}

func checkLongitude(c *problem.Check, field string, value *float64) {
	c.Between(field, value, -180, 180, "Longitude must be between -180 and 180")
}

func checkRevision(c *problem.Check, revision *int64) {
	c.Given("expectedRevision", revision != nil, "expectedRevision is required")
}

func position(lat, lon float64) *Location {
	lat, lon = geo.Round(lat), geo.Round(lon)
	return &Location{Point, geoJSON("Point", []float64{lon, lat}), lat, lon}
}

// shape is an area as a polygon, or as the corners of a rectangle.
type shape struct {
	NorthEastLat *float64 `json:"northEastLat"`
	NorthEastLon *float64 `json:"northEastLon"`
	SouthWestLat *float64 `json:"southWestLat"`
	SouthWestLon *float64 `json:"southWestLon"`
	Geometry     *polygon `json:"geometry"`
}

// polygon is GeoJSON.
type polygon struct {
	Type        string         `json:"type"`
	Coordinates [][][]*float64 `json:"coordinates"`
}

// area checks everything but whether the edges cross, for which the service asks PostGIS.
func (s *shape) area() (*Location, *problem.Error) {
	north, east, south, west := s.NorthEastLat, s.NorthEastLon, s.SouthWestLat, s.SouthWestLon
	corners := 0
	for _, v := range []*float64{north, east, south, west} {
		if v != nil {
			corners++
		}
	}
	switch {
	case s.Geometry != nil && corners > 0:
		return nil, invalid("Provide geometry or rectangle bounds, not both")
	case s.Geometry != nil:
		return s.Geometry.area()
	case corners < 4:
		return nil, invalid("Provide geometry or all four rectangle bounds")
	case !inRange(*east, *north) || !inRange(*west, *south) || *north <= *south || *east <= *west:
		return nil, invalid("Invalid rectangle bounds: north/east must exceed south/west within geographic ranges")
	}
	ring := [][]float64{{*west, *north}, {*east, *north}, {*east, *south}, {*west, *south}, {*west, *north}}
	return &Location{Type: Area, Geometry: geoJSON("Polygon", [][][]float64{ring})}, nil
}

func (p *polygon) area() (*Location, *problem.Error) {
	if p.Type != "Polygon" || len(p.Coordinates) != 1 {
		return nil, invalid("Area geometry must be a Polygon with one ring and no holes")
	}
	ring := p.Coordinates[0]
	if len(ring) < 4 || len(ring) > maxVertices+1 {
		return nil, invalid("Area must have between 3 and 500 vertices")
	}
	for i, position := range ring {
		if len(position) != 2 || position[0] == nil || position[1] == nil || !inRange(*position[0], *position[1]) {
			return nil, invalid("Area coordinates must be finite longitude/latitude pairs in range")
		}
		if i == 0 {
			continue
		}
		before := ring[i-1]
		if *before[0] == *position[0] && *before[1] == *position[1] {
			return nil, invalid("Adjacent area vertices must be distinct")
		}
		if math.Abs(*before[0]-*position[0]) > 180 {
			return nil, invalid("Areas crossing the antimeridian are not supported")
		}
	}
	if first, last := ring[0], ring[len(ring)-1]; *first[0] != *last[0] || *first[1] != *last[1] {
		return nil, invalid("Area polygon must be closed")
	}
	return &Location{Type: Area, Geometry: geoJSON("Polygon", p.Coordinates)}, nil
}

func inRange(lon, lat float64) bool { return math.Abs(lon) <= 180 && math.Abs(lat) <= 90 }
