package timeline_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// journey writes a timeline into the database, without points.
type journey struct {
	*testkit.Backend
	u *testkit.User
}

func (j *journey) stay(start time.Time, hours float64, name string, p testkit.Place) int64 {
	return testkit.Value[int64](j.Backend, `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		VALUES ($1, $2, $3, $4, st_setsrid(st_makepoint($5, $6), 4326), now(), now()) RETURNING id`, j.u.ID, start, int(hours*3600), name, p.Lon, p.Lat)
}

func (j *journey) trip(start time.Time, hours float64, from, to testkit.Place) {
	j.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
		VALUES ($1, $2, $3, 9000000, 'FLIGHT', st_setsrid(st_makepoint($4, $5), 4326), st_setsrid(st_makepoint($6, $7), 4326), now(), now())`, j.u.ID, start, int(hours*3600), from.Lon, from.Lat, to.Lon, to.Lat)
}

func (j *journey) gap(start, end time.Time) {
	j.Exec(`INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at) VALUES ($1, $2, $3, 1, now())`, j.u.ID, start, end)
}

type day struct {
	Stays []struct {
		Timestamp                time.Time
		LocationName             string
		VisitName, City, Country *string
		StayDuration, ID         int64
		LocationTimezone         *place
	}
	Trips []struct {
		Timestamp                                  time.Time
		StartLocationTimezone, EndLocationTimezone *place
	}
	DataGaps []struct {
		StartTime                                  time.Time
		Ongoing                                    bool
		LikelyPlaceName                            *string
		StartLocationTimezone, EndLocationTimezone *place
	}
}

type place struct{ Timezone string }

func (p *place) String() string {
	if p == nil {
		return "-"
	}
	return p.Timezone
}

func (j *journey) between(u *testkit.User, from, to time.Time, more string) day {
	return testkit.JSON[day](u.Get(fmt.Sprintf("/timeline?from=%s&to=%s%s", from.UTC().Format(time.RFC3339Nano), to.UTC().Format(time.RFC3339Nano), more)).Want(200))
}

// The page shows local days. It asks for 26 hours more on both sides, because a day in Honolulu ends that much later than one in Tokyo begins.
func TestTimezonesOfTravellers(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	cities := map[string]testkit.Place{"Europe/Paris": {Lat: 48.86, Lon: 2.34}, "America/Los_Angeles": {Lat: 34.05, Lon: -118.25}, "America/New_York": {Lat: 40.7589, Lon: -73.9851},
		"Asia/Tokyo": {Lat: 35.69, Lon: 139.70}, "Pacific/Honolulu": {Lat: 21.28, Lon: -157.83}}
	for zone, p := range cities {
		b.Exec(`INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES ((SELECT count(*) + 1 FROM geonames_city), $1, $2, $3, 'XX', $1)`, zone, p.Lat+0.01, p.Lon+0.01)
	}
	at := func(text string) time.Time {
		v, err := time.Parse(time.RFC3339, text)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	const padding = 26 * time.Hour
	for name, c := range map[string]struct {
		from, to       string // zones
		leave, arrive  string
		first, last    string // of the day that is shown
		staysInThatDay int
	}{
		"to the west":          {"Europe/Paris", "America/Los_Angeles", "2025-09-21T11:00:00Z", "2025-09-21T22:30:00Z", "2025-09-20T22:00:00Z", "2025-09-21T21:59:59.999Z", 1},
		"to the east":          {"America/Los_Angeles", "Europe/Paris", "2025-09-22T00:00:00Z", "2025-09-22T10:30:00Z", "2025-09-22T07:00:00Z", "2025-09-23T06:59:59.999Z", 1},
		"across the date line": {"Asia/Tokyo", "Pacific/Honolulu", "2025-09-21T01:00:00Z", "2025-09-21T08:00:00Z", "2025-09-20T15:00:00Z", "2025-09-21T14:59:59.999Z", 2},
	} {
		j := &journey{b, b.User(strings.ReplaceAll(name, " ", "-"))}
		j.stay(at(c.leave).Add(-time.Hour), 1, "Before", cities[c.from])
		j.trip(at(c.leave), at(c.arrive).Sub(at(c.leave)).Hours(), cities[c.from], cities[c.to])
		j.stay(at(c.arrive), 10, "After", cities[c.to])
		if n := len(j.between(j.u, at(c.first), at(c.last), "").Stays); n != c.staysInThatDay {
			t.Errorf("%s: %d stays in that day", name, n)
		}
		d := j.between(j.u, at(c.first).Add(-padding), at(c.last).Add(padding), "&includeLocationTimezones=true")
		if len(d.Stays) != 2 || d.Stays[0].LocationTimezone.String() != c.from || d.Stays[1].LocationTimezone.String() != c.to ||
			len(d.Trips) != 1 || d.Trips[0].StartLocationTimezone.String() != c.from || d.Trips[0].EndLocationTimezone.String() != c.to {
			t.Errorf("%s: %+v", name, d)
		}
	}

	// A gap has the zones of what is around it, if that was asked for too
	j := &journey{b, b.User("gap")}
	begin, end := at("2025-09-21T22:00:00Z"), at("2025-09-22T08:00:00Z")
	j.stay(begin.Add(-8*time.Hour), 8, "Before", cities["America/New_York"])
	j.gap(begin, end)
	j.stay(end, 4, "After", cities["Europe/Paris"])
	for add, want := range map[time.Duration]string{0: "- -", padding: "America/New_York Europe/Paris"} {
		d := j.between(j.u, begin.Add(2*time.Hour).Add(-add), end.Add(-time.Hour).Add(add), "&includeLocationTimezones=true")
		if got := fmt.Sprint(d.DataGaps[0].StartLocationTimezone.String(), " ", d.DataGaps[0].EndLocationTimezone.String()); got != want {
			t.Errorf("with %v more: %s", add, got)
		}
	}
}

func TestWhatBelongsToAPeriod(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	j := &journey{b, b.User("anna")}
	start := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 0, 1)
	p := testkit.Place{Lat: 50.45, Lon: 30.52}
	times := map[string]time.Time{"before, but goes on": start.Add(-10 * time.Minute), "over before": start.Add(-20 * time.Minute), "first moment": start, "last moment": end, "after": end.Add(time.Second)}
	for name, at := range times {
		j.stay(at, 1.0/3, name, p)
		j.trip(at, 1.0/3, p, p)
		j.gap(at, at.Add(20*time.Minute))
	}
	d := j.between(j.u, start, end, "")
	var names []string
	for _, s := range d.Stays {
		names = append(names, s.LocationName)
	}
	if want := []string{"before, but goes on", "first moment", "last moment"}; !slices.Equal(names, want) || len(d.Trips) != 3 || len(d.DataGaps) != 4 { // a gap also when it ends at the first moment
		t.Errorf("stays %q, %d trips, %d gaps", names, len(d.Trips), len(d.DataGaps))
	}
	if d := j.between(b.User("ben"), start, end, ""); len(d.Stays)+len(d.Trips)+len(d.DataGaps) != 0 {
		t.Errorf("another user sees %+v", d)
	}

	// The city comes from the favorite if there is one, even if that has none
	favorite := testkit.Value[int64](b, `INSERT INTO favorite_locations (user_id, name, type, geometry) VALUES ($1, 'Home', 'POINT', st_setsrid(st_makepoint(30.52, 50.45), 4326)) RETURNING id`, j.u.ID)
	address := testkit.Value[int64](b, `INSERT INTO reverse_geocoding_location (id, user_id, display_name, provider_name, city, country, request_coordinates, created_at)
		VALUES (nextval('reverse_geocoding_location_seq'), $1, 'Address', 'test', 'Kyiv', 'Ukraine', st_setsrid(st_makepoint(30.52, 50.45), 4326), now()) RETURNING id`, j.u.ID)
	noon := start.Add(12 * time.Hour)
	b.Exec(`UPDATE timeline_stays SET geocoding_id = $2 WHERE id = $1`, j.stay(noon, 1, "Address", p), address)
	b.Exec(`UPDATE timeline_stays SET geocoding_id = $2, favorite_id = $3 WHERE id = $1`, j.stay(noon.Add(time.Hour), 1, "Both", p), address, favorite)
	d = j.between(j.u, noon.Add(time.Minute), noon.Add(90*time.Minute), "")
	if len(d.Stays) != 2 || d.Stays[0].City == nil || *d.Stays[0].City != "Kyiv" || d.Stays[1].City != nil || d.Stays[1].Country != nil {
		t.Errorf("stays = %+v", d.Stays)
	}
}

// While a phone at home sends nothing, the timeline has a gap. For some hours it tells where the user probably is.
func TestLikelyPlaceDuringAGap(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	p := testkit.Place{Lat: 50.45, Lon: 30.52}
	for name, c := range map[string]struct {
		hours int
		trip  bool
		want  string
	}{"after a stay": {5, false, "Home"}, "after a trip": {5, true, ""}, "after half a day": {13, false, ""}} {
		j := &journey{b, b.User(strings.ReplaceAll(name, " ", "-"))}
		last := time.Now().UTC().Truncate(time.Second).Add(time.Duration(-c.hours) * time.Hour)
		left := last
		if c.trip {
			left = last.Add(-10 * time.Minute)
			j.trip(left, 1.0/6, p, p)
		}
		j.stay(left.Add(-time.Hour), 1, "Home", p)
		j.gap(last, time.Now())
		b.Exec(`INSERT INTO gps_points (user_id, timestamp, coordinates, source_type, created_at) VALUES ($1, $2, st_setsrid(st_makepoint(30.52, 50.45), 4326), 'MOBILE_APP', now())`, j.u.ID, last)
		d := j.between(j.u, last.Add(time.Hour), time.Now(), "")
		got := ""
		if len(d.DataGaps) == 1 && d.DataGaps[0].LikelyPlaceName != nil {
			got = *d.DataGaps[0].LikelyPlaceName
		}
		if len(d.Stays) != 0 || len(d.DataGaps) != 1 || !d.DataGaps[0].Ongoing || got != c.want {
			t.Errorf("%s: %+v", name, d)
		}
	}
}
