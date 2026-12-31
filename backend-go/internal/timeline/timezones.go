package timeline

import (
	"context"
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geonames"
)

func (t *Timeline) addLocationTimezones(ctx context.Context, zones *geonames.Zones) error {
	count := len(t.Stays) + 2*len(t.Trips)
	if !zones.Enabled() || count == 0 {
		return nil
	}
	lats, lons := make([]float64, 0, count), make([]float64, 0, count)
	for _, stay := range t.Stays {
		lats, lons = append(lats, stay.Latitude), append(lons, stay.Longitude)
	}
	for _, trip := range t.Trips {
		lats, lons = append(lats, trip.Latitude, trip.EndLatitude), append(lons, trip.Longitude, trip.EndLongitude)
	}
	resolved, err := zones.At(ctx, lats, lons)
	if err != nil {
		return err
	}
	for i := range t.Stays {
		t.Stays[i].LocationTimezone = resolved[i]
	}
	for i := range t.Trips {
		offset := len(t.Stays) + 2*i
		t.Trips[i].StartLocationTimezone, t.Trips[i].EndLocationTimezone = resolved[offset], resolved[offset+1]
	}
	t.gapTimezones()
	return nil
}

// Gaps have no coordinates. Use the latest event ending before the gap and the earliest event starting after it.
func (t *Timeline) gapTimezones() {
	if len(t.DataGaps) == 0 {
		return
	}
	starts, ends := map[time.Time]*geonames.Zone{}, map[time.Time]*geonames.Zone{}
	for _, stay := range t.Stays {
		if stay.LocationTimezone != nil {
			starts[stay.Timestamp] = stay.LocationTimezone
			ends[stay.Timestamp.Add(time.Duration(stay.StayDuration)*time.Second)] = stay.LocationTimezone
		}
	}
	for _, trip := range t.Trips {
		if trip.StartLocationTimezone != nil {
			starts[trip.Timestamp] = trip.StartLocationTimezone
		}
		if trip.EndLocationTimezone != nil {
			ends[trip.Timestamp.Add(time.Duration(trip.TripDuration)*time.Second)] = trip.EndLocationTimezone
		}
	}
	startTimes, endTimes := slices.SortedFunc(maps.Keys(starts), time.Time.Compare), slices.SortedFunc(maps.Keys(ends), time.Time.Compare)
	for i := range t.DataGaps {
		gap := &t.DataGaps[i]
		before := sort.Search(len(endTimes), func(j int) bool { return endTimes[j].After(gap.StartTime) })
		if before > 0 {
			gap.StartLocationTimezone = ends[endTimes[before-1]]
		}
		after := sort.Search(len(startTimes), func(j int) bool { return !startTimes[j].Before(gap.EndTime) })
		if after < len(startTimes) {
			gap.EndLocationTimezone = starts[startTimes[after]]
		}
	}
}
