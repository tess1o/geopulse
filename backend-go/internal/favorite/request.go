package favorite

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

const (
	maxVertices  = 500
	invalidShape = "VALID_AREA_BOUNDS"
)

//openapi:schema AddPointToFavoritesDto
type pointRequest struct {
	Name string  `json:"name" example:"Home"`
	Lat  float64 `json:"lat" example:"50.4501"`
	Lon  float64 `json:"lon" example:"30.5234"`
	// When the favorite starts to apply, inclusive. Absent for a favorite that has always applied.
	ValidFrom *time.Time `json:"validFrom" example:"2026-11-06T00:00:00Z"`
	// When the favorite stops applying, exclusive. Absent for a favorite that still applies.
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

//openapi:schema AddAreaToFavoritesDto
type areaRequest struct {
	Name string `json:"name" example:"Office campus"`
	shape
	// When the favorite starts to apply, inclusive. Absent for a favorite that has always applied.
	ValidFrom *time.Time `json:"validFrom" example:"2026-11-06T00:00:00Z"`
	// When the favorite stops applying, exclusive. Absent for a favorite that still applies.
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
	Name    string  `json:"name"`
	City    *string `json:"city"`
	Country *string `json:"country"`
	shape
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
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

type editDetails struct {
	Name    string  `json:"name" example:"Home"`
	City    *string `json:"city" example:"Kyiv"`
	Country *string `json:"country" example:"Ukraine"`
	shape
	// New position of a point favorite, with longitude; absent to keep it.
	Latitude *float64 `json:"latitude" example:"50.4501"`
	// New position of a point favorite, with latitude; absent to keep it.
	Longitude *float64 `json:"longitude" example:"30.5234"`
}

//openapi:schema EditFavoriteDto
type updateRequest struct {
	editDetails
	// Revision of the favorite's history the change is based on. When given, the change is refused if the history was changed since.
	ExpectedRevision *int64 `json:"expectedRevision"`
}

//openapi:schema SplitFavoriteDto
type splitRequest struct {
	// When the new version starts to apply; must fall inside the version's period.
	EffectiveFrom *time.Time `json:"effectiveFrom" example:"2026-11-06T00:00:00Z"`
	Name          string     `json:"name" example:"Vanilla Hair & Beauty"`
	// City of the new version; the current one's when absent.
	City *string `json:"city"`
	// Country of the new version; the current one's when absent.
	Country *string `json:"country"`
	// Position of a point's new version, with longitude; the current one when absent.
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	// Shape of an area's new version; the current one when absent.
	Geometry *polygon `json:"geometry"`
	// Revision of the favorite's history the change is based on.
	ExpectedRevision *int64 `json:"expectedRevision"`
}

func (q *splitRequest) details() details {
	return details{Name: q.Name, City: q.City, Country: q.Country, Latitude: q.Latitude, Longitude: q.Longitude,
		shape: shape{Geometry: q.Geometry}}
}

func (q *splitRequest) Validate(c *problem.Check) {
	details := q.details()
	details.Validate(c)
	c.Given("effectiveFrom", q.EffectiveFrom != nil, "The date the change applies from is required")
	checkRevision(c, q.ExpectedRevision)
}

//openapi:schema FavoritePeriodDto
type periodRequest struct {
	// Start, inclusive; null when the version has always applied. Required key.
	ValidFrom web.Optional[time.Time] `json:"validFrom" example:"2025-03-01T00:00:00Z" openapi:"nullable"`
	// End, exclusive; null when the version still applies. Required key.
	ValidUntil web.Optional[time.Time] `json:"validUntil" openapi:"nullable"`
	// Revision of the favorite's history the change is based on.
	ExpectedRevision *int64 `json:"expectedRevision"`
}

func (q *periodRequest) Validate(c *problem.Check) {
	c.True("bothBoundsGiven", q.ValidFrom.Given && q.ValidUntil.Given, "Both validFrom and validUntil must be given; use null for an unbounded side")
	checkRevision(c, q.ExpectedRevision)
}

//openapi:schema FavoriteHistoryDateDto
type resumeRequest struct {
	At *time.Time `json:"at" example:"2026-11-06T00:00:00Z"`
	// Revision of the favorite's history the change is based on.
	ExpectedRevision *int64 `json:"expectedRevision"`
}

func (q *resumeRequest) Validate(c *problem.Check) {
	c.Given("at", q.At != nil, "The date is required")
	checkRevision(c, q.ExpectedRevision)
}

//openapi:schema FavoriteRevisionDto
type undoRequest struct {
	// Revision of the favorite's history the change is based on.
	ExpectedRevision *int64 `json:"expectedRevision"`
}

func (q *undoRequest) Validate(c *problem.Check) { checkRevision(c, q.ExpectedRevision) }

//openapi:schema BulkApplyFavoritesDto
type batchRequest struct {
	Points  []pointRequest `json:"points"`
	Areas   []areaRequest  `json:"areas"`
	Updates []batchUpdate  `json:"updates"`
	// Changes of favorite histories, applied in this order after the edits.
	Operations []batchOperation `json:"operations"`
	DeleteIDs  []int64          `json:"deleteIds"`
	// Loaded revisions to check. Required for every history targeted by temporal operations. For updates and deletions, omitted histories are locked without
	// a revision check.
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
				o.details().Validate(c)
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
		changes, err := o.details().changes()
		if err != nil {
			return b, atOperation(err, i)
		}
		b.Operations = append(b.Operations, Operation{o.Type, o.FavoriteID, o.At, o.ValidFrom.Value, o.ValidUntil.Value, changes})
	}
	return b, nil
}

//openapi:schema BulkAddFavoritesDto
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

//openapi:schema BulkUpdateFavoritesDto
type citiesRequest struct {
	FavoriteIDs   []int64 `json:"favoriteIds" example:"[12, 15]"`
	UpdateCity    bool    `json:"updateCity" example:"true"`
	City          string  `json:"city" example:"Kyiv"`
	UpdateCountry bool    `json:"updateCountry" example:"false"`
	Country       string  `json:"country" example:"Ukraine"`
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

//openapi:schema FavoriteReconcileRequest
type reconcileRequest struct {
	ProviderName       string  `json:"providerName" example:"Nominatim"`
	FavoriteIDs        []int64 `json:"favoriteIds" example:"[12, 15]"`
	ReconcileAll       bool    `json:"reconcileAll" example:"false"`
	FilterByType       Type    `json:"filterByType" example:"POINT"`
	FilterBySearchText string  `json:"filterBySearchText" example:"Kyiv"`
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
	NorthEastLat *float64 `json:"northEastLat" example:"50.452"`
	NorthEastLon *float64 `json:"northEastLon" example:"30.526"`
	SouthWestLat *float64 `json:"southWestLat" example:"50.449"`
	SouthWestLon *float64 `json:"southWestLon" example:"30.521"`
	Geometry     *polygon `json:"geometry"`
}

// polygon is GeoJSON.
//
//openapi:schema AreaGeometry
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

//openapi:schema Update
type batchUpdate struct {
	FavoriteID int64         `json:"favoriteId" openapi:"required"`
	Changes    *batchChanges `json:"changes" openapi:"required,as=EditFavoriteDto"`
}

//openapi:schema Operation
type batchOperation struct {
	Type OperationType `json:"type" openapi:"required"`
	// The version the change applies to; an existing favorite.
	FavoriteID int64                   `json:"favoriteId" openapi:"required"`
	At         *time.Time              `json:"at"`
	ValidFrom  web.Optional[time.Time] `json:"validFrom"`
	ValidUntil web.Optional[time.Time] `json:"validUntil"`
	Name       string                  `json:"name"`
	City       *string                 `json:"city"`
	Country    *string                 `json:"country"`
	Latitude   *float64                `json:"latitude"`
	Longitude  *float64                `json:"longitude"`
	Geometry   *polygon                `json:"geometry"`
}

func (q *batchOperation) details() *details {
	return &details{Name: q.Name, City: q.City, Country: q.Country, Latitude: q.Latitude, Longitude: q.Longitude, shape: shape{Geometry: q.Geometry}}
}

type batchChanges updateRequest

func (q *batchChanges) UnmarshalJSONFrom(in *jsontext.Decoder) error {
	// Batch revisions are supplied in historyRevisions, so ignore a single-edit revision here.
	return json.UnmarshalDecode(in, &q.editDetails, lenient.Values)
}

func (q *batchChanges) changes() (Changes, error) { return (*details)(&q.editDetails).changes() }

func (q *batchChanges) Validate(c *problem.Check) { (*updateRequest)(q).Validate(c) }

func (q *updateRequest) Validate(c *problem.Check) { (*details)(&q.editDetails).Validate(c) }
