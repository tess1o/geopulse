package note

import (
	"math"
	"slices"
	"time"
)

// Marker stands on the map for the notes at one place.
//
//openapi:schema NoteMapMarkerDto
type Marker struct {
	Latitude        float64        `json:"latitude"`
	Longitude       float64        `json:"longitude"`
	Count           int            `json:"count"`
	LatestEventTime time.Time      `json:"latestEventTime"`
	LocationSource  locationSource `json:"locationSource"`
	SingleNote      *Note          `json:"singleNote"`
}

const (
	defaultPrecision = 4
	minPrecision     = 3
	maxPrecision     = 6
)

// markers groups notes whose coordinates are the same after rounding to a number of decimal places. The marker with the
// latest note comes first.
func markers(notes []Note, precision int) (grouped []Marker, located int) {
	factor := math.Pow10(min(max(precision, minPrecision), maxPrecision))
	round := func(degrees float64) float64 { return math.Floor(degrees*factor+0.5) / factor }
	index := map[point]int{}
	grouped = []Marker{}
	for i := range notes {
		n := &notes[i]
		if n.Latitude == nil || n.Longitude == nil {
			continue
		}
		located++
		at := point{round(*n.Latitude), round(*n.Longitude)}
		known, ok := index[at]
		if !ok {
			index[at] = len(grouped)
			grouped = append(grouped, Marker{at.Lat, at.Lon, 1, n.EventTime, n.LocationSource, n})
			continue
		}
		m := &grouped[known]
		m.Count, m.SingleNote = m.Count+1, nil
		if n.EventTime.After(m.LatestEventTime) {
			m.LatestEventTime = n.EventTime
		}
		if m.LocationSource != n.LocationSource {
			m.LocationSource = noLocation
		}
	}
	slices.SortStableFunc(grouped, func(a, b Marker) int { return b.LatestEventTime.Compare(a.LatestEventTime) })
	return grouped, located
}
