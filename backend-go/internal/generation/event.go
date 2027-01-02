// Package generation turns recorded GPS points into a timeline of stays, trips and data gaps.
//
// The steps are: detect events from the points (detect.go, gap.go), name the stays (places.go), join trip segments
// (trips.go), merge stays at the same place (merge.go) and save the result (store.go). service.go runs them, job.go
// decides when. The rules are those of the Java backend, so both produce the same timeline from the same points.
package generation

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"strconv"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Micros is a moment in microseconds since 1970, the precision of PostgreSQL. The difference of two is a duration.
type Micros int64

const (
	second Micros = 1_000_000
	minute        = 60 * second
	hour          = 60 * minute
)

func (m Micros) Time() time.Time { return time.UnixMicro(int64(m)).UTC() }

func micros(d time.Duration) Micros { return Micros(d.Microseconds()) }

// Seconds returns whole seconds.
func (m Micros) Seconds() int64 { return int64(m / second) }

// fraction returns seconds with millisecond precision.
func (m Micros) fraction() float64 { return float64(m/1000) / 1000 }

// Point is a recorded GPS point. Timelines are built from millions, so it is small and has no pointers.
type Point struct {
	ID       int64
	Time     Micros
	Lat, Lon float64
	Speed    float64 // m/s, 0 when unknown
	Accuracy float64 // meters, 0 when unknown
	Altitude pg.Float
	Photo    bool // placed from a photo's location, not recorded by a tracker
	Surface  surface
}

func (p *Point) distance(q *Point) float64 { return geo.Distance(p.Lat, p.Lon, q.Lat, q.Lon) }

type Kind uint8

const (
	Stay Kind = iota
	Trip
	Gap
)

func (k Kind) String() string { return [...]string{"STAY", "TRIP", "DATA_GAP"}[k] }

// Event is a stay, a trip or a data gap.
type Event struct {
	ID          int64 // of the stored row; 0 for an event that is not saved yet
	Kind        Kind
	Start       Micros
	End         Micros
	Lat, Lon    float64 // of a stay, or the start of a trip
	Explanation Explanation

	Place Place // of a stay

	// Of a trip
	EndLat, EndLon float64
	Distance       float64 // meters
	Type           TripType
	Speed          SpeedStats
	Altitude       AltitudeStats
	Water          *WaterStats // nil when unknown

	Manual *Manual // nil for most events
}

// Manual is what the user set by hand, apart from the place and the times.
type Manual struct {
	VisitName string // a label for one stay
	Type      bool   // the type of a trip was chosen, not detected
	Route     Route  // a line that was drawn for a trip
}

func (e *Event) duration() Micros { return e.End - e.Start }

func (e *Event) copy() *Event {
	c := *e
	if e.Manual != nil {
		c.Manual = new(*e.Manual)
	}
	return &c
}

// changeManual returns the manual values to be changed.
func (e *Event) changeManual() *Manual {
	if e.Manual == nil {
		e.Manual = &Manual{}
	}
	return e.Manual
}

func (e *Event) manualType() bool { return e.Manual != nil && e.Manual.Type }

// VisitName is the label the user gave this stay, or "".
func (e *Event) VisitName() string {
	if e.Manual == nil {
		return ""
	}
	return e.Manual.VisitName
}

func (e *Event) route() Route {
	if e.Manual == nil {
		return nil
	}
	return e.Manual.Route
}

func (e *Event) setRoute(r Route) {
	e.changeManual().Route = r
	first, last := r[0], r[len(r)-1]
	e.Lat, e.Lon, e.EndLat, e.EndLon = *first.Latitude, *first.Longitude, *last.Latitude, *last.Longitude
	e.Distance = r.Distance()
}

// setPlace gives a stay another place. References of the old place do not stay behind.
func (e *Event) setPlace(p PlaceRef) {
	if p == (PlaceRef{}) {
		return
	}
	e.Place = Place{value(p.LocationName, e.Place.Name), value(p.FavoriteID, 0), value(p.GeocodingID, 0)}
	e.Lat, e.Lon = value(p.Latitude, e.Lat), value(p.Longitude, e.Lon)
}

func distance(a, b *Event) float64 { return geo.Distance(a.Lat, a.Lon, b.Lat, b.Lon) }

// Place is what a stay is called and why: a favorite, a geocoded address, or neither.
type Place struct {
	Name        string
	FavoriteID  int64
	GeocodingID int64
}

// same tells whether two stays were at the same place.
func (p Place) same(q Place) bool {
	switch {
	case p.FavoriteID != 0 && q.FavoriteID != 0:
		return p.FavoriteID == q.FavoriteID
	case p.GeocodingID != 0 && q.GeocodingID != 0:
		return p.GeocodingID == q.GeocodingID
	}
	return p.Name != "" && p.Name == q.Name
}

//openapi:schema TripType
type TripType string

const (
	Walk            TripType = "WALK"
	Bicycle         TripType = "BICYCLE"
	Running         TripType = "RUNNING"
	Car             TripType = "CAR"
	Motorcycle      TripType = "MOTORCYCLE"
	PublicTransport TripType = "PUBLIC_TRANSPORT"
	Train           TripType = "TRAIN"
	Flight          TripType = "FLIGHT"
	Boat            TripType = "BOAT"
	Unknown         TripType = "UNKNOWN"
)

// Explanation is why an event is as it is, for the user to read. See TimelineReasons in the Java backend.
type Explanation struct {
	Start Reason
	Notes []Reason
	End   Reason
}

// Reason is a code and the values it was based on, as JSON. A full rebuild keeps several for each of several 100,000
// events, so the values are text rather than a map.
type Reason struct {
	Code   string
	Params string
}

type param struct {
	name  string
	value float64
}

func reason(code string, params ...param) Reason {
	if len(params) == 0 {
		return Reason{Code: code}
	}
	text := make([]byte, 0, 32*len(params))
	for i, p := range params {
		text = append(text, ",{"[btoi(i == 0)], '"')
		text = append(text, p.name...)
		text = append(text, `":`...)
		text = strconv.AppendFloat(text, p.value, 'f', -1, 64)
	}
	return Reason{code, string(append(text, '}'))}
}

// textReason has text as parameters, given as names and values.
func textReason(code string, namesAndValues ...any) Reason {
	text := []byte{'{'}
	for i := 0; i < len(namesAndValues); i += 2 {
		if i > 0 {
			text = append(text, ',')
		}
		name, _ := json.Marshal(namesAndValues[i])
		value, _ := json.Marshal(namesAndValues[i+1])
		text = append(append(append(text, name...), ':'), value...)
	}
	return Reason{code, string(append(text, '}'))}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func seconds(m Micros) float64 { return float64(m.Seconds()) }

func rounded(v float64) float64 { return math.Floor(v + 0.5) }

// stored returns the explanation as it is saved with the event, or nil when there is none.
func (e *Explanation) stored() []byte {
	if e.Start.Code == "" && e.End.Code == "" && len(e.Notes) == 0 {
		return nil
	}
	text := []byte{'{'}
	add := func(name string) {
		if len(text) > 1 {
			text = append(text, ',')
		}
		text = append(append(append(text, '"'), name...), `":`...)
	}
	if e.Start.Code != "" {
		add("start")
		text = e.Start.append(text)
	}
	if len(e.Notes) > 0 {
		add("notes")
		for i, note := range e.Notes {
			text = note.append(append(text, ",["[btoi(i == 0)]))
		}
		text = append(text, ']')
	}
	if e.End.Code != "" {
		add("end")
		text = e.End.append(text)
	}
	return append(text, '}')
}

func (r *Reason) append(text []byte) []byte {
	text = append(append(append(text, `{"code":"`...), r.Code...), '"')
	if r.Params != "" {
		text = append(append(text, `,"params":`...), r.Params...)
	}
	return append(text, '}')
}

// joined explains events that became one: the start of the first, all notes, and the end of the last.
func joined(events []*Event) Explanation {
	e := Explanation{Start: events[0].Explanation.Start, End: events[len(events)-1].Explanation.End}
	for _, event := range events {
		e.Notes = append(e.Notes, event.Explanation.Notes...)
	}
	return e
}

// storedReason is how a reason is read back from the database.
type storedReason struct {
	Code   string         `json:"code"`
	Params jsontext.Value `json:"params"`
}

func (r *storedReason) reason() Reason {
	if r == nil {
		return Reason{}
	}
	return Reason{r.Code, string(r.Params)}
}
