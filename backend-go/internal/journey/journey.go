// Package journey finds in the stays of a user where home is and when they were away.
package journey

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
)

const (
	awayMeters        = 50_000
	destinationMeters = 25_000 // stays within belong to the time at the destination
	maxGap            = 3 * 24 * time.Hour
	maxLead           = 24 * time.Hour // between the last stay at home and the first one away
	nightHour         = 3
)

// Stay is one with a valid location. Lists of stays are sorted by time.
type Stay struct {
	Start, End          time.Time
	Latitude, Longitude float64
	Name                string
	FavoriteID          *int64
	GeocodingID         *int64
	City                *string
}

// Key tells places apart. Stays without a favorite or an address are at the same place within about a kilometer.
func (s *Stay) Key() string {
	switch {
	case s.FavoriteID != nil:
		return fmt.Sprint("favorite:", *s.FavoriteID)
	case s.GeocodingID != nil:
		return fmt.Sprint("geocoding:", *s.GeocodingID)
	}
	hundredths := func(degrees float64) int { return int(math.Floor(degrees*100 + 0.5)) }
	return fmt.Sprint("point:", hundredths(s.Latitude), ",", hundredths(s.Longitude))
}

type Place struct {
	Key, Name           string
	Latitude, Longitude float64
}

func (p *Place) isFar(s *Stay) bool { return s.Key() != p.Key && p.distance(s) > awayMeters }

func (p *Place) distance(s *Stay) float64 {
	return geo.Distance(s.Latitude, s.Longitude, p.Latitude, p.Longitude)
}

// Destination is the place away from home with the most nights.
type Destination struct {
	Key, Name           string
	City                *string
	Latitude, Longitude float64
	Nights              int
	Arrival, Departure  time.Time
}

// Journey is a time away from home. An open one has not come back, or nothing is known about the way back.
type Journey struct {
	Start, End  time.Time
	Open        bool
	Home        Place
	Nights      int
	Destination Destination
	Farthest    float64 // meters from home
}

func (j *Journey) Contains(t time.Time) bool { return !t.Before(j.Start) && t.Before(j.End) }

func (j *Journey) Overlaps(start, end time.Time) bool {
	return j.Start.Before(end) && start.Before(j.End)
}

// Find returns the journeys in the order of time. Nothing is known about the time after observed.
func Find(stays []Stay, zone *time.Location, observed time.Time) (journeys []Journey) {
	homes := newHomes(stays, zone)
	for first := 0; first < len(stays); {
		home := homes.at(stays[first].Start)
		if home == nil || !home.isFar(&stays[first]) {
			first++
			continue
		}
		end, moved := endOfRun(stays, first, home, homes)
		if moved {
			first = end
			continue
		}
		open := end == len(stays) || gapBefore(stays, end)
		away := stays[first:end]
		if open {
			away = clip(away, stays[first].Start, observed)
		}
		if nights := sumNights(away, zone); nights > 0 || !open { // an open day away may only be where the data ends
			for i := first; i < end; i++ {
				homes.markAway(i)
			}
			j := Journey{Start: stays[first].Start, Open: open, Home: *home, Nights: nights}
			if d := destination(away, zone); d != nil {
				j.Destination = *d
			}
			if first > 0 {
				j.Start = later(earlier(stays[first-1].End, j.Start), j.Start.Add(-maxLead))
			}
			if open {
				j.End = away[len(away)-1].End
			} else {
				j.End = stays[end].Start
			}
			for i := range away {
				j.Farthest = max(j.Farthest, home.distance(&away[i]))
			}
			journeys = append(journeys, j)
		}
		first = end
	}
	return journeys
}

// endOfRun returns the first stay that is not far from home any more. When home is near one of the stays by then, the user has moved.
func endOfRun(stays []Stay, first int, home *Place, homes *homes) (end int, moved bool) {
	for end = first + 1; end < len(stays) && home.isFar(&stays[end]) && !gapBefore(stays, end); end++ {
		if then := homes.at(stays[end].Start); then != nil && !then.isFar(&stays[end]) {
			return end, true
		}
	}
	return end, false
}

func gapBefore(stays []Stay, i int) bool { return stays[i].Start.Sub(stays[i-1].End) > maxGap }

// Summary is what is known about a period somebody calls a trip.
type Summary struct {
	Home        *Place
	Nights      int          // away
	Destination *Destination // or nil without a stay away
}

func Summarize(stays []Stay, start, end time.Time, zone *time.Location) Summary {
	s := Summary{Home: newHomes(stays, zone).at(start)}
	away := slices.DeleteFunc(clip(stays, start, end), func(stay Stay) bool { return s.Home != nil && !s.Home.isFar(&stay) })
	s.Nights, s.Destination = sumNights(away, zone), destination(away, zone)
	return s
}

// clip returns the parts of stays within a period.
func clip(stays []Stay, from, to time.Time) (parts []Stay) {
	for _, s := range stays {
		if s.Start.Before(to) && s.End.After(from) {
			s.Start, s.End = later(s.Start, from), earlier(s.End, to)
			parts = append(parts, s)
		}
	}
	return parts
}

// nights counts how often it is three at night during a stay.
func nights(start, end time.Time, zone *time.Location) (count int) {
	if !start.Before(end) {
		return 0
	}
	year, month, day := start.In(zone).Date()
	for ; ; day++ {
		night := time.Date(year, month, day, nightHour, 0, 0, 0, zone)
		if !night.Before(end) {
			return count
		}
		if !night.Before(start) {
			count++
		}
	}
}

func sumNights(stays []Stay, zone *time.Location) (sum int) {
	for _, s := range stays {
		sum += nights(s.Start, s.End, zone)
	}
	return sum
}

// destination returns nil without stays.
func destination(away []Stay, zone *time.Location) *Destination {
	type visits struct {
		stays   []Stay
		nights  int
		seconds time.Duration
	}
	var places []*visits
	byKey := map[string]*visits{}
	for _, s := range away {
		v := byKey[s.Key()]
		if v == nil {
			v = &visits{}
			byKey[s.Key()] = v
			places = append(places, v)
		}
		v.stays, v.nights, v.seconds = append(v.stays, s), v.nights+nights(s.Start, s.End, zone), v.seconds+s.End.Sub(s.Start)
	}
	if len(places) == 0 {
		return nil
	}
	most := slices.MaxFunc(places, func(a, b *visits) int { return cmp.Or(a.nights-b.nights, cmp.Compare(a.seconds, b.seconds)) })
	first := most.stays[0]
	d := Destination{Key: first.Key(), Latitude: first.Latitude, Longitude: first.Longitude, Nights: most.nights}
	for _, s := range most.stays { // the latest known names
		if s.Name != "" {
			d.Name = s.Name
		}
		if s.City != nil && *s.City != "" {
			d.City = s.City
		}
	}
	for _, s := range away {
		if geo.Distance(s.Latitude, s.Longitude, first.Latitude, first.Longitude) <= destinationMeters {
			if d.Arrival.IsZero() {
				d.Arrival = s.Start
			}
			d.Departure = s.End
		}
	}
	return &d
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
