package imports

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"
)

// Google has had three formats: an array of visits, activities and paths; an object with "semanticSegments" and "rawSignals"; and "locations", which are single points.

const visitInterval = 5 * time.Minute // between the points a visit gets

// coordinate is text like geo:50.1,30.2 or 50.1°, 30.2°, or an object that has it as latLng.
type coordinate struct {
	lat, lon float64
	known    bool
}

func (c *coordinate) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	text, err := textOf(d, "latLng")
	parts := strings.Split(strings.NewReplacer("geo:", "", "°", "").Replace(text), ",")
	if err != nil || len(parts) != 2 {
		return err
	}
	lat, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	lon, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	*c = coordinate{lat, lon, err1 == nil && err2 == nil}
	return nil
}

// textOf reads a text, a number, or the text in a field of an object.
func textOf(d *jsontext.Decoder, name string) (string, error) {
	switch d.PeekKind() {
	case '"', '0':
		token, err := d.ReadToken()
		return token.String(), err
	case '{':
		var o map[string]any
		if err := json.UnmarshalDecode(d, &o); err != nil {
			return "", err
		}
		text, _ := o[name].(string)
		return text, nil
	}
	return "", d.SkipValue()
}

type moment struct{ time.Time }

func (m *moment) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	text, err := textOf(d, "")
	m.Time = parseTime(text)
	return err
}

// amount is a number or a text with one. What is neither does not count.
type amount struct{ v *float64 }

func (a *amount) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	text, err := textOf(d, "")
	a.v = number(text)
	return err
}

type segment struct {
	Start    moment `json:"startTime"`
	End      moment `json:"endTime"`
	Activity *struct {
		Start    coordinate `json:"start"`
		End      coordinate `json:"end"`
		Distance amount     `json:"distanceMeters"`
	} `json:"activity"`
	Visit *struct {
		Best struct {
			Place coordinate `json:"placeLocation"`
		} `json:"topCandidate"`
	} `json:"visit"`
	Path []struct {
		Point   coordinate `json:"point"`
		Time    moment     `json:"time"`
		Minutes amount     `json:"durationMinutesOffsetFromStartTime"`
	} `json:"timelinePath"`
}

func at(t time.Time, c coordinate) *point {
	return &point{time: t, lat: c.lat, lon: c.lon, device: "google-timeline-import", source: "GOOGLE_TIMELINE"}
}

func (s *segment) points(each each) error {
	add := func(t time.Time, c coordinate, velocity *float64) error {
		if !c.known || t.IsZero() {
			return nil
		}
		p := at(t, c)
		p.velocity = velocity
		return each(p)
	}
	start, end := s.Start.Time, s.End.Time
	if a := s.Activity; a != nil {
		var velocity *float64
		if seconds := end.Sub(start).Truncate(time.Second).Seconds(); a.Distance.v != nil && *a.Distance.v > 0 && !start.IsZero() && seconds > 0 {
			velocity = new(*a.Distance.v / seconds * 3.6)
		}
		if err := errors.Join(add(start, a.Start, velocity), add(end, a.End, velocity)); err != nil {
			return err
		}
	}
	if v := s.Visit; v != nil && !start.IsZero() && !end.IsZero() {
		minutes := int64(end.Sub(start) / time.Minute)
		last := start
		for t := start; t.Equal(start) || minutes >= int64(visitInterval/time.Minute) && !t.After(end); t = t.Add(visitInterval) {
			if err := add(t, v.Best.Place, new(0.0)); err != nil {
				return err
			}
			last = t
		}
		if minutes > 0 && last.Before(end) {
			if err := add(end, v.Best.Place, new(0.0)); err != nil {
				return err
			}
		}
	}
	for _, p := range s.Path {
		t := p.Time.Time
		if t.IsZero() && !start.IsZero() {
			t = start
			if p.Minutes.v != nil {
				t = t.Add(time.Duration(*p.Minutes.v) * time.Minute)
			}
		}
		if err := add(t, p.Point, nil); err != nil {
			return err
		}
	}
	return nil
}

type signal struct {
	Position *struct {
		Place    coordinate `json:"latLng"`
		Place2   coordinate `json:"LatLng"`
		Time     moment     `json:"timestamp"`
		Speed    amount     `json:"speedMetersPerSecond"`
		Accuracy amount     `json:"accuracyMeters"`
		Altitude amount     `json:"altitudeMeters"`
	} `json:"position"`
}

type record struct {
	Lat      *float64 `json:"latitudeE7"`
	Lon      *float64 `json:"longitudeE7"`
	Time     moment   `json:"timestamp"`
	Millis   amount   `json:"timestampMs"` // in old files
	Accuracy amount   `json:"accuracy"`
	Altitude amount   `json:"altitude"`
}

func readGoogle(in io.Reader, each each) error {
	d := newDecoder(in)
	segments := func(s *segment) error { return s.points(each) }
	switch d.PeekKind() {
	case '[':
		return list(d, "The file", segments)
	case '{':
	default:
		return errors.New("Unknown Google Timeline format - expected array or object")
	}
	return field(d, func(name string) (bool, error) {
		switch name {
		case "semanticSegments":
			return true, list(d, name, segments)
		case "rawSignals":
			return true, list(d, name, func(s *signal) error {
				if s.Position == nil {
					return nil
				}
				q, place := s.Position, s.Position.Place
				if !place.known {
					place = q.Place2
				}
				if !place.known {
					return nil
				}
				p := at(q.Time.Time, place)
				p.accuracy, p.altitude = q.Accuracy.v, q.Altitude.v
				if q.Speed.v != nil {
					p.velocity = new(*q.Speed.v * 3.6)
				}
				return each(p)
			})
		case "locations":
			return true, list(d, "Records format: 'locations'", func(r *record) error {
				if r.Lat == nil || r.Lon == nil {
					return nil
				}
				t := r.Time.Time
				if t.IsZero() && r.Millis.v != nil {
					t = time.UnixMilli(int64(*r.Millis.v)).UTC()
				}
				p := at(t, coordinate{*r.Lat / 1e7, *r.Lon / 1e7, true})
				p.accuracy, p.altitude = r.Accuracy.v, r.Altitude.v
				return each(p)
			})
		}
		return false, nil
	})
}
