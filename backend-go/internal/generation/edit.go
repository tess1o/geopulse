package generation

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/lenient"
)

// Edit is a change the user made to the timeline by hand. Edits are kept apart from the timeline: every rebuild applies
// the active ones again to what it detected (fold.go).
type Edit struct {
	ID           int64
	GroupID      uuid.UUID
	Seq          int64 // edits are applied in this order
	Kind         EditKind
	AnchorStart  Micros // the event that was edited, or the time an inserted event takes
	AnchorEnd    Micros
	AffectedFrom Micros // what may look different because of the edit
	AffectedTo   Micros
	Payload      Payload
	BeforeValues *BeforeValues
	Status       string // ACTIVE, REVERTED or SUPERSEDED
	SupersededBy *int64

	// The place of an inserted or changed stay. The references are lost when the place is deleted.
	PlaceFavoriteID  *int64
	PlaceGeocodingID *int64
	PlaceLatitude    *float64
	PlaceLongitude   *float64
	PlaceName        *string
	FavoriteName     *string // the current names of the references
	GeocodingName    *string
}

type EditKind string

const (
	SetMovementType EditKind = "SET_MOVEMENT_TYPE"
	SetPlace        EditKind = "SET_PLACE"
	SetVisitName    EditKind = "SET_VISIT_NAME"
	SetRoute        EditKind = "SET_ROUTE"
	ForceStay       EditKind = "FORCE_STAY"
	ForceTrip       EditKind = "FORCE_TRIP"
	SetTimes        EditKind = "SET_TIMES"
	SplitStay       EditKind = "SPLIT_STAY" // only in old data; now a stay is inserted over the second half
	Merge           EditKind = "MERGE"
	RemoveEvent     EditKind = "REMOVE_EVENT"
)

// Structural edits change which events there are, or their times. The others only change details of one event.
func (k EditKind) Structural() bool {
	switch k {
	case SetMovementType, SetPlace, SetVisitName, SetRoute:
		return false
	}
	return true
}

// Inserts tells whether the edit adds an event at its anchor instead of changing one that is there.
func (k EditKind) Inserts() bool { return k == ForceStay || k == ForceTrip }

// target is the kind of event the edit is for, if there is only one.
func (k EditKind) target() (kind Kind, any bool) {
	switch k {
	case SetMovementType, SetRoute:
		return Trip, false
	case SetPlace, SetVisitName, SplitStay:
		return Stay, false
	}
	return 0, true
}

// Payload holds the new values. Which fields are set depends on the kind.
//
//openapi:schema CorrectionPayload
//openapi:opaque object
type Payload struct {
	Type string `json:"payloadType,omitzero"`

	PlaceRef
	LocationNameCustom  bool    `json:"locationNameCustom,omitzero"` // a name for this visit only
	VisitName           *string `json:"visitName,omitzero"`          // also SET_VISIT_NAME
	ResolveLocationName bool    `json:"resolveLocationName,omitzero"`
	Explanation         string  `json:"explanation,omitzero"`
	CarveExplanation    string  `json:"carveExplanation,omitzero"`

	ActivityCorrection bool   `json:"activityCorrection,omitzero"`
	Reconstruction     bool   `json:"reconstruction,omitzero"`
	TripID             *int64 `json:"tripId,omitzero"` // a planned trip

	MovementType      TripType   `json:"movementType,omitzero" openapi:"as=string"`
	DistanceMeters    *int64     `json:"distanceMeters,omitzero"`
	Waypoints         []Waypoint `json:"waypoints,omitzero"`
	StartFavoriteID   *int64     `json:"startFavoriteId,omitzero"`
	StartGeocodingID  *int64     `json:"startGeocodingId,omitzero"`
	StartLatitude     *float64   `json:"startLatitude,omitzero"`
	StartLongitude    *float64   `json:"startLongitude,omitzero"`
	StartLocationName *string    `json:"startLocationName,omitzero"`
	EndFavoriteID     *int64     `json:"endFavoriteId,omitzero"`
	EndGeocodingID    *int64     `json:"endGeocodingId,omitzero"`
	EndLatitude       *float64   `json:"endLatitude,omitzero"`
	EndLongitude      *float64   `json:"endLongitude,omitzero"`
	EndLocationName   *string    `json:"endLocationName,omitzero"`

	Start Micros `json:"start,omitzero"`
	End   Micros `json:"end,omitzero"`

	Direction  string `json:"direction,omitzero"`  // MERGE: PREVIOUS or NEXT
	Resolution string `json:"resolution,omitzero"` // REMOVE_EVENT: what takes its time

	SplitAt           Micros   `json:"splitAt,omitzero"`
	RightLocationName *string  `json:"rightLocationName,omitzero"`
	RightLatitude     *float64 `json:"rightLatitude,omitzero"`
	RightLongitude    *float64 `json:"rightLongitude,omitzero"`
	RightFavoriteID   *int64   `json:"rightFavoriteId,omitzero"`
	RightGeocodingID  *int64   `json:"rightGeocodingId,omitzero"`
}

// UnmarshalJSONFrom also reads what old versions have stored and Java can read, such as a number as the name of a visit.
func (p *Payload) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	type plain Payload
	return jsonv2.UnmarshalDecode(d, (*plain)(p), lenient.Values)
}

// PlaceRef is a favorite, a known address or only a coordinate, with the name to show.
//
//openapi:schema Place1
type PlaceRef struct {
	LocationName *string  `json:"locationName,omitzero"`
	Latitude     *float64 `json:"latitude,omitzero"`
	Longitude    *float64 `json:"longitude,omitzero"`
	FavoriteID   *int64   `json:"favoriteId,omitzero"`
	GeocodingID  *int64   `json:"geocodingId,omitzero"`
}

func (p *Payload) StartPlace() PlaceRef {
	return PlaceRef{p.StartLocationName, p.StartLatitude, p.StartLongitude, p.StartFavoriteID, p.StartGeocodingID}
}

func (p *Payload) SetStartPlace(r PlaceRef) {
	p.StartLocationName, p.StartLatitude, p.StartLongitude, p.StartFavoriteID, p.StartGeocodingID =
		r.LocationName, r.Latitude, r.Longitude, r.FavoriteID, r.GeocodingID
}

func (p *Payload) EndPlace() PlaceRef {
	return PlaceRef{p.EndLocationName, p.EndLatitude, p.EndLongitude, p.EndFavoriteID, p.EndGeocodingID}
}

func (p *Payload) SetEndPlace(r PlaceRef) {
	p.EndLocationName, p.EndLatitude, p.EndLongitude, p.EndFavoriteID, p.EndGeocodingID =
		r.LocationName, r.Latitude, r.Longitude, r.FavoriteID, r.GeocodingID
}

// EventType is what a part of the timeline is.
//
//openapi:schema TimelineEventType
type EventType string

const (
	stayEvent EventType = "STAY"
	tripEvent EventType = "TRIP"
	gapEvent  EventType = "DATA_GAP"
)

// BeforeValues is what the event looked like when it was edited, for the history. It also remembers which edits belong
// together: those this one was made on top of, and those that were undone with it.
//
//openapi:schema BeforeValues
type BeforeValues struct {
	Type                   EventType `json:"type,omitzero"`
	Start                  Micros    `json:"start,omitzero"`
	End                    Micros    `json:"end,omitzero"`
	VisitName              *string   `json:"visitName,omitzero"`
	LocationName           *string   `json:"locationName,omitzero"`
	FavoriteID             *int64    `json:"favoriteId,omitzero"`
	GeocodingID            *int64    `json:"geocodingId,omitzero"`
	Latitude               *float64  `json:"latitude,omitzero"`
	Longitude              *float64  `json:"longitude,omitzero"`
	MovementType           TripType  `json:"movementType,omitzero" openapi:"as=TripType"`
	StartLatitude          *float64  `json:"startLatitude,omitzero"`
	StartLongitude         *float64  `json:"startLongitude,omitzero"`
	EndLatitude            *float64  `json:"endLatitude,omitzero"`
	EndLongitude           *float64  `json:"endLongitude,omitzero"`
	PrerequisiteSequences  []int64   `json:"prerequisiteSequences,omitzero"`
	CascadeUndoneSequences []int64   `json:"cascadeUndoneSequences,omitzero"`
}

func (b *BeforeValues) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	type plain BeforeValues
	return jsonv2.UnmarshalDecode(d, (*plain)(b), lenient.Values)
}

// Prerequisites are the numbers (Seq) of the edits this one was made on top of.
func (e *Edit) Prerequisites() []int64 {
	if e.BeforeValues == nil {
		return nil
	}
	return e.BeforeValues.PrerequisiteSequences
}

// sourceKind is the kind of event the edit was made on, if it is known.
func (e *Edit) sourceKind() (Kind, bool) {
	b := e.BeforeValues
	switch {
	case b == nil:
	case string(b.Type) == Stay.String():
		return Stay, true
	case string(b.Type) == Trip.String():
		return Trip, true
	case string(b.Type) == Gap.String():
		return Gap, true
	case b.MovementType != "": // old rows have no type
		return Trip, true
	case b.LocationName != nil:
		return Stay, true
	}
	return 0, false
}

// The Java backend stored times in JSON as seconds, and its API sends them as text; both are read.

func (Micros) SchemaOf() any { return time.Time{} }

func (m Micros) MarshalJSON() ([]byte, error) { return json.Marshal(m.Time()) }

func (m *Micros) UnmarshalJSON(data []byte) error {
	text := string(data)
	if text == "null" {
		return nil
	}
	if strings.HasPrefix(text, `"`) {
		var t time.Time
		if err := json.Unmarshal(data, &t); err != nil {
			return err
		}
		*m = Micros(t.UnixMicro())
		return nil
	}
	whole, fraction, _ := strings.Cut(text, ".")
	var seconds, part int64
	if _, err := fmt.Sscan(whole, &seconds); err != nil {
		return errors.New("invalid time")
	}
	if fraction != "" {
		if _, err := fmt.Sscan((fraction + "000000")[:6], &part); err != nil {
			return errors.New("invalid time")
		}
	}
	*m = Micros(seconds)*second + Micros(part)
	return nil
}

// Waypoint is a point of a route the user drew.
//
//openapi:schema TripReconstructionWaypointDto
type Waypoint struct {
	Latitude  *float64 `json:"latitude" example:"49.8397" openapi:"required"`
	Longitude *float64 `json:"longitude" example:"24.0297" openapi:"required"`
}

func waypoint(lat, lon float64) Waypoint { return Waypoint{&lat, &lon} }

// Route is a line the user drew for a trip.
type Route []Waypoint

func (r Route) Validate() error {
	if len(r) < 2 || len(r) > 1000 {
		return InvalidEdit("A manual route requires 2 to 1000 points")
	}
	for _, p := range r {
		if p.Latitude == nil || p.Longitude == nil || !ValidCoordinate(*p.Latitude, *p.Longitude) {
			return InvalidEdit("A manual route requires valid coordinates")
		}
	}
	return nil
}

func ValidCoordinate(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

func (r Route) Distance() float64 {
	total := 0.0
	for i := 1; i < len(r); i++ {
		total += r.segment(i)
	}
	return total
}

func (r Route) segment(i int) float64 {
	return geo.Distance(*r[i-1].Latitude, *r[i-1].Longitude, *r[i].Latitude, *r[i].Longitude)
}

// slice returns the part between two fractions of the distance.
func (r Route) slice(from, to float64) Route {
	total := r.Distance()
	lower, upper := min(max(from, 0), 1)*total, min(max(to, 0), 1)*total
	part := Route{r.at(lower)}
	travelled := 0.0
	for i := 1; i < len(r); i++ {
		travelled += r.segment(i)
		if travelled > lower && travelled < upper {
			part = append(part, r[i])
		}
	}
	return append(part, r.at(upper))
}

func (r Route) at(distance float64) Waypoint {
	for i := 1; i < len(r); i++ {
		length := r.segment(i)
		if distance <= length && length > 0 {
			f := distance / length
			a, b := r[i-1], r[i]
			return waypoint(*a.Latitude+f*(*b.Latitude-*a.Latitude),
				math.Remainder(*a.Longitude+f*math.Remainder(*b.Longitude-*a.Longitude, 360), 360))
		}
		distance -= length
	}
	return r[len(r)-1]
}

// InvalidEdit is why an edit cannot be applied, in words for the user.
type InvalidEdit string

func (e InvalidEdit) Error() string { return string(e) }
