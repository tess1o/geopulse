package ingest

import (
	"encoding/json/jsontext"
	"math"
	"time"
)

// Point is what all trackers have in common.
type Point struct {
	Device    string // may be empty
	Time      time.Time
	Lat, Lon  float64
	Accuracy  *float64
	Battery   *float64
	Speed     *float64 // km/h
	Altitude  *float64
	Telemetry jsontext.Value // other values, or nil
	Invalid   bool           // the message had no usable position; only counted

	id int64 // in the database, once it is stored
}

// place sets where a point is. Without a position on earth the point is invalid.
func (p *Point) place(lat, lon *float64) {
	if lat == nil || lon == nil || !(*lat >= -90 && *lat <= 90) || !(*lon >= -180 && *lon <= 180) {
		p.Invalid = true
		return
	}
	p.Lat, p.Lon = *lat, *lon
}

const (
	metersPerSecond = 3.6 // in km/h
	knots           = 1.852
)

// times multiplies a value that may be missing.
func times(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	return new(*v * factor)
}

func rounded(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return new(math.Floor(*v + 0.5))
}

// rejection is why a point was not stored. Users see it in the settings of the source, which translate the codes.
type rejection struct {
	Code   string
	Params map[string]any
}

var (
	duplicate = &rejection{Code: "DUPLICATE"}
	unusable  = &rejection{Code: "INVALID_PAYLOAD"}
)

// reject applies the limits the user has set.
func (s *Source) reject(p *Point, negative bool) *rejection {
	tenth := func(v float64) float64 { return math.Floor(v*10+0.5) / 10 }
	over := func(v *float64, most *int) bool { return v != nil && most != nil && *v > float64(*most) }
	switch {
	case negative && p.Accuracy != nil && *p.Accuracy < 0:
		return &rejection{"NEGATIVE_ACCURACY", map[string]any{"accuracy": tenth(*p.Accuracy)}}
	case !s.FilterInaccurateData:
		return nil
	case p.Accuracy == nil && s.MaxAllowedAccuracy != nil && s.Type == "OVERLAND": // it leaves it out when it does not know
		return &rejection{"MISSING_ACCURACY", map[string]any{"threshold": *s.MaxAllowedAccuracy}}
	case over(p.Accuracy, s.MaxAllowedAccuracy):
		return &rejection{"ACCURACY_EXCEEDED", map[string]any{"accuracy": tenth(*p.Accuracy), "threshold": *s.MaxAllowedAccuracy}}
	case over(p.Speed, s.MaxAllowedSpeed):
		return &rejection{"SPEED_EXCEEDED", map[string]any{"speed": tenth(*p.Speed), "threshold": *s.MaxAllowedSpeed}}
	}
	return nil
}

// Summary counts what became of the points of a request.
//
//openapi:schema GpsIngestSummaryResponse
type Summary struct {
	Accepted  int `json:"accepted"`
	Saved     int `json:"saved"`
	Duplicate int `json:"duplicate"`
	Filtered  int `json:"filtered"`

	first, newest time.Time  // of the points that were saved
	rejected      *rejection // the last one
}

func (s *Summary) count(p *Point, r *rejection) {
	s.Accepted++
	switch {
	case r == nil:
		s.Saved++
		if s.first.IsZero() || p.Time.Before(s.first) {
			s.first = p.Time
		}
		if p.Time.After(s.newest) {
			s.newest = p.Time
		}
		return
	case r == duplicate:
		s.Duplicate++
	default:
		s.Filtered++
	}
	s.rejected = r
}
