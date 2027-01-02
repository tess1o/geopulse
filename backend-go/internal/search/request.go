package search

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

const (
	defaultLimit = 25
	maxLimit     = 50
	maxList      = 20
	maxText      = 200
)

//openapi:schema TimelineSearchRequest
type request struct {
	Query  *Query  `json:"query"`
	Cursor *string `json:"cursor"`
	Limit  *int    `json:"limit"`
}

//openapi:schema TimelineSearchQuery
type Query struct {
	Version  *int         `json:"version"`
	FromDate *string      `json:"fromDate,omitzero"`
	ToDate   *string      `json:"toDate,omitzero"`
	Text     *string      `json:"text,omitzero"`
	Places   list[Place]  `json:"places,omitzero"`
	Stay     *Stay        `json:"stay,omitzero"`
	Trip     *Trip        `json:"trip,omitzero"`
	LabelIDs list[int64]  `json:"labelIds,omitzero"`
	HasNote  *bool        `json:"hasNote,omitzero"`
	Weather  *Weather     `json:"weather,omitzero"`
	Photos   *PhotoFilter `json:"photos,omitzero"`
}

//openapi:schema Place
type Place struct {
	Type    placeType `json:"type,omitzero"`
	ID      int64     `json:"id,omitzero"`
	Name    string    `json:"name,omitzero"`
	Country string    `json:"country,omitzero"`
	noID    bool
}

//openapi:schema Stay1
type Stay struct {
	MinSeconds *int64 `json:"minDurationSeconds,omitzero"`
}

//openapi:schema Trip
type Trip struct {
	Types      list[tripType] `json:"types,omitzero"`
	MinMeters  *int64         `json:"minDistanceMeters,omitzero"`
	MinSeconds *int64         `json:"minDurationSeconds,omitzero"`
}

//openapi:schema Weather
type Weather struct {
	Conditions list[condition] `json:"conditions,omitzero"`
	MinTemp    *float64        `json:"minTempC,omitzero"`
	MaxTemp    *float64        `json:"maxTempC,omitzero"`
}

//openapi:schema Photos
type PhotoFilter struct {
	HasPhotos *bool   `json:"hasPhotos,omitzero"`
	Text      *string `json:"text,omitzero"`
}

//openapi:schema PlaceType
type placeType string

//openapi:schema TripType
type tripType string

//openapi:schema WeatherCondition
type condition string

const (
	walking         tripType = "WALK"
	cycling         tripType = "BICYCLE"
	running         tripType = "RUNNING"
	driving         tripType = "CAR"
	motorcycling    tripType = "MOTORCYCLE"
	publicTransport tripType = "PUBLIC_TRANSPORT"
	train           tripType = "TRAIN"
	flight          tripType = "FLIGHT"
	boat            tripType = "BOAT"
	unknownTrip     tripType = "UNKNOWN"
)

const (
	favorite  placeType = "FAVORITE"
	geocoding placeType = "GEOCODING"
	city      placeType = "CITY"
	country   placeType = "COUNTRY"
)

const (
	sunny        condition = "SUNNY"
	partlyCloudy condition = "PARTLY_CLOUDY"
	cloudy       condition = "CLOUDY"
	rain         condition = "RAIN"
	snow         condition = "SNOW"
)

func (p *placeType) UnmarshalText(text []byte) error {
	return web.OneOf(p, text, favorite, geocoding, city, country)
}

func (c *condition) UnmarshalText(text []byte) error {
	return web.OneOf(c, text, sunny, partlyCloudy, cloudy, rain, snow)
}

func (t *tripType) UnmarshalText(text []byte) error {
	return web.OneOf(t, text, walking, cycling, running, driving, motorcycling, publicTransport, train, flight, boat, unknownTrip)
}

// list has every value once, and is nil when it is empty.
type list[T comparable] []T

func (l *list[T]) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	field := strings.TrimPrefix(fieldName(d.StackPointer()), "query.")
	var values []*T
	if err := json.UnmarshalDecode(d, &values); err != nil {
		return err
	}
	if len(values) > maxList {
		return invalid(field, fmt.Sprintf("%s must contain at most %d entries", field, maxList))
	}
	*l = nil
	for _, v := range values {
		if v == nil {
			return invalid(field, field+" must not contain null")
		}
		*l = append(*l, *v)
	}
	*l = distinct(*l)
	return nil
}

func distinct[T comparable](values []T) (all []T) {
	for _, v := range values {
		if !slices.Contains(all, v) {
			all = append(all, v)
		}
	}
	return all
}

func (p *Place) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	var v struct {
		Type    placeType `json:"type"`
		ID      *int64    `json:"id"`
		Name    string    `json:"name"`
		Country string    `json:"country"`
	}
	if err := json.UnmarshalDecode(d, &v); err != nil {
		return err
	}
	*p = Place{Type: v.Type, Name: v.Name, Country: v.Country, noID: v.ID == nil}
	if v.ID != nil {
		p.ID = *v.ID
	}
	return nil
}

func invalid(field, detail string) error {
	return problem.BadRequest("INVALID_TIMELINE_REQUEST", detail).With(map[string]any{"field": field})
}

type searchInput struct{ Body request }

func (q *searchInput) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, q.read)
}

func (q *searchInput) read(w http.ResponseWriter, r *http.Request) error {
	// Reject misspelled and invalid filters so the result does not look valid.
	_, err := web.ReadStrictJSON(w, r, &q.Body)
	if p, ok := errors.AsType[*problem.Error](err); ok {
		return p
	}
	if e, ok := errors.AsType[*json.SemanticError](err); ok {
		field := fieldName(e.JSONPointer)
		if field == "" {
			field = "request"
		}
		return invalid(field, field+" has an invalid value")
	}
	if err != nil {
		return problem.BadRequest("BAD_REQUEST", "Malformed request body")
	}
	return nil
}

// fieldName turns /query/places/0/type into query.places.type.
func fieldName(pointer jsontext.Pointer) string {
	var names []string
	for token := range pointer.Tokens() {
		if _, err := strconv.Atoi(token); err != nil {
			names = append(names, token)
		}
	}
	return strings.Join(names, ".")
}

// normalize brings a query into the form that is searched, sent back and compared with the one of a cursor.
func (q *Query) normalize() error {
	if q.Version != nil && *q.Version != 1 {
		return invalid("version", "version must be 1")
	}
	q.Version = new(1)
	if err := trim(q.Text, "text"); err != nil {
		return err
	}
	for i := range q.Places {
		if err := q.Places[i].normalize(); err != nil {
			return err
		}
	}
	q.Places = distinct(q.Places)
	if q.Stay != nil {
		if err := notNegative(q.Stay.MinSeconds, "stay.minDurationSeconds"); err != nil {
			return err
		}
		if *q.Stay == (Stay{}) {
			q.Stay = nil
		}
	}
	if t := q.Trip; t != nil {
		if err := errors.Join(notNegative(t.MinSeconds, "trip.minDurationSeconds"), notNegative(t.MinMeters, "trip.minDistanceMeters")); err != nil {
			return err
		}
		if t.Types == nil && t.MinMeters == nil && t.MinSeconds == nil {
			q.Trip = nil
		}
	}
	if w := q.Weather; w != nil {
		switch {
		case w.MinTemp != nil && math.IsInf(*w.MinTemp, 0):
			return invalid("weather.minTempC", "weather.minTempC must be finite")
		case w.MaxTemp != nil && math.IsInf(*w.MaxTemp, 0):
			return invalid("weather.maxTempC", "weather.maxTempC must be finite")
		case w.MinTemp != nil && w.MaxTemp != nil && *w.MinTemp > *w.MaxTemp:
			return invalid("weather.minTempC", "weather.minTempC must be at most maxTempC")
		case w.Conditions == nil && w.MinTemp == nil && w.MaxTemp == nil:
			q.Weather = nil
		}
	}
	if p := q.Photos; p != nil {
		if p.Text != nil && p.HasPhotos != nil && !*p.HasPhotos {
			return invalid("photos.hasPhotos", "photos.hasPhotos cannot be false together with photos.text")
		}
		if err := trim(p.Text, "photos.text"); err != nil {
			return err
		}
		if p.Text != nil {
			p.HasPhotos = new(true)
		}
		if p.HasPhotos == nil {
			q.Photos = nil
		}
	}
	return nil
}

func trim(text *string, field string) error {
	if text == nil {
		return nil
	}
	*text = strings.TrimSpace(*text)
	if n := utf8.RuneCountInString(*text); n < 1 || n > maxText {
		return invalid(field, fmt.Sprintf("%s must be between 1 and %d characters", field, maxText))
	}
	return nil
}

func notNegative(n *int64, field string) error {
	if n != nil && *n < 0 {
		return invalid(field, field+" must be non-negative")
	}
	return nil
}

func (p *Place) normalize() error {
	name, of := strings.TrimSpace(p.Name), strings.TrimSpace(p.Country)
	switch p.Type {
	case favorite, geocoding:
		if p.noID {
			return invalid("places.id", "places.id is required")
		}
		*p = Place{Type: p.Type, ID: p.ID}
	case city, country:
		if name == "" {
			return invalid("places.name", "places.name is required")
		}
		if p.Type == country {
			of = ""
		}
		*p = Place{Type: p.Type, Name: name, Country: of}
	default:
		return invalid("places.type", "places.type is required")
	}
	return nil
}

var dateFormat = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

func parseDate(text *string, field string) (*date, error) {
	if text == nil {
		return nil, nil
	}
	var d date
	if !dateFormat.MatchString(*text) || strings.HasPrefix(*text, "0000") || d.UnmarshalText([]byte(*text)) != nil {
		return nil, invalid(field, field+" must be a date in YYYY-MM-DD format")
	}
	return &d, nil
}

func (q *Query) conditions() []condition {
	if q.Weather == nil {
		return nil
	}
	return q.Weather.Conditions
}

// smart tells whether Immich is asked what is on the photos.
func (q *Query) smart() bool { return q.Photos != nil && q.Photos.Text != nil }
