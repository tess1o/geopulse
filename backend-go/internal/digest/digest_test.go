package digest_test

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

// fixture has one user with places, stays, trips and points.
type fixture struct {
	*testkit.Backend
	*testkit.User
	t *testing.T
}

func start(t *testing.T, zone string) *fixture {
	t.Parallel()
	b := testkit.Start(t)
	f := &fixture{b, b.User("owner"), t}
	b.Exec(`UPDATE users SET timezone = $2 WHERE id = $1`, f.ID, zone)
	return f
}

type spot struct {
	name, city string
	lat, lon   float64
	favorite   bool
}

var (
	home   = spot{"Home", "Kyiv", 50.4501, 30.5234, true}
	office = spot{"Office", "Kyiv", 50.4400, 30.5100, true}
	near   = spot{"", "", 50.4550, 30.5300, false} // where trips end when nothing is said
	hotel  = spot{"Hotel Lviv", "Lviv", 49.8397, 24.0297, false}
	centre = spot{"", "", 49.8419, 24.0315, false}
	lisbon = spot{"", "", 38.7223, -9.1393, false}
)

func (f *fixture) stay(at spot, start string, length time.Duration) {
	f.t.Helper()
	table, column, name, insert := "reverse_geocoding_location", "geocoding_id", "display_name", `INSERT INTO reverse_geocoding_location (id, display_name, city, request_coordinates, provider_name, created_at, last_accessed_at, user_id)
		SELECT nextval('reverse_geocoding_location_seq'), $2::text, $3, st_setsrid(st_makepoint($4, $5), 4326), 'test', now(), now(), $1::uuid WHERE NOT EXISTS (SELECT 1 FROM reverse_geocoding_location WHERE user_id = $1::uuid AND display_name = $2::text)`
	if at.favorite {
		table, column, name, insert = "favorite_locations", "favorite_id", "name", `INSERT INTO favorite_locations (user_id, name, city, type, geometry)
			SELECT $1::uuid, $2::text, $3, 'POINT', st_setsrid(st_makepoint($4, $5), 4326) WHERE NOT EXISTS (SELECT 1 FROM favorite_locations WHERE user_id = $1::uuid AND name = $2::text)`
	}
	f.Exec(insert, f.ID, at.name, at.city, at.lon, at.lat)
	f.Exec(fmt.Sprintf(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, %s, location_name, location, created_at, last_updated)
		SELECT $1::uuid, $2::text::timestamptz, $3, id, $4::text, st_setsrid(st_makepoint($5, $6), 4326), now(), now() FROM %s WHERE user_id = $1::uuid AND %s = $4::text`, column, table, name),
		f.ID, start, int64(length.Seconds()), at.name, at.lon, at.lat)
}

func (f *fixture) trip(from, to spot, start string, meters int, length time.Duration, movement string) int64 {
	f.t.Helper()
	return testkit.Value[int64](f.Backend, `INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
		VALUES ($1, $2::text::timestamptz, $3, $4, $5, st_setsrid(st_makepoint($6, $7), 4326), st_setsrid(st_makepoint($8, $9), 4326), now(), now()) RETURNING id`,
		f.ID, start, int64(length.Seconds()), meters, movement, from.lon, from.lat, to.lon, to.lat)
}

func (f *fixture) point(at string, after time.Duration, lat, lon float64) {
	f.t.Helper()
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, source_type, created_at)
		VALUES ($1, st_setsrid(st_makepoint($2, $3), 4326), $4::text::timestamptz + $5::float8 * interval '1 second', 5, 'OWNTRACKS', now())`, f.ID, lon, lat, at, after.Seconds())
}

func (f *fixture) plan(name, start, end, status string) {
	f.t.Helper()
	f.Exec(`INSERT INTO trips (user_id, name, start_time, end_time, status, created_at, updated_at) VALUES ($1, $2, $3::text::timestamptz, $4::text::timestamptz, $5, now(), now())`, f.ID, name, start, end, status)
}

func (f *fixture) get(path string) M {
	f.t.Helper()
	return testkit.JSON[M](f.User.Get(path).Want(200))
}

func (f *fixture) want(what string, got, want any) {
	f.t.Helper()
	if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
		f.t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

func fields(object any, names ...string) string {
	var values []string
	for _, name := range names {
		values = append(values, fmt.Sprint(object.(M)[name]))
	}
	return strings.Join(values, " ")
}

// chapters shows a replay in lines: kind, name, origin > destination, legs and nights.
func (f *fixture) chapters(path string) (lines []string, all []M) {
	f.t.Helper()
	for _, c := range f.get(path)["trips"].([]any) {
		m := c.(M)
		lines = append(lines, fmt.Sprintf("%v %v %v>%v %v/%v", m["kind"], m["name"], m["originName"], m["destinationName"], m["legCount"], m["nightsAway"]))
		all = append(all, m)
	}
	return lines, all
}

// path shows the latitudes, with a | before each leg but the first.
func path(chapter M) string {
	var points []string
	for _, p := range chapter["path"].([]any) {
		text := fmt.Sprint(math.Round(p.(M)["latitude"].(float64)*1e4) / 1e4)
		if p.(M)["breakBefore"].(bool) {
			text = "|" + text
		}
		points = append(points, text)
	}
	return strings.Join(points, " ")
}

func ids(chapters []M) (ids []int64) {
	for _, c := range chapters {
		ids = append(ids, int64(c["id"].(float64)))
	}
	return ids
}

// In January one stay and a drive, in February four stays and three trips, in March one stay. Two stays begin just after midnight in Kyiv, when it is still the month before in UTC.
func winter(t *testing.T) *fixture {
	f := start(t, "Europe/Kyiv")
	cafe := spot{"Cafe", "Lviv", 49.8397, 24.0297, false}
	f.stay(home, "2026-01-15T12:00:00Z", 10*time.Minute)
	f.trip(home, near, "2026-01-15T10:00:00Z", 8500, 1000*time.Second, "CAR")
	f.stay(home, "2026-01-31T22:30:00Z", time.Hour)
	f.stay(office, "2026-02-10T08:00:00Z", 2*time.Hour)
	f.stay(home, "2026-02-10T18:00:00Z", time.Hour)
	f.stay(cafe, "2026-02-20T10:00:00Z", 30*time.Minute)
	f.trip(home, near, "2026-02-10T07:00:00Z", 10000, 30*time.Minute, "CAR")
	f.trip(home, near, "2026-02-10T17:00:00Z", 2000, 20*time.Minute, "WALK")
	f.trip(home, near, "2026-02-20T09:00:00Z", 5000, 15*time.Minute, "WALK")
	f.stay(home, "2026-02-28T22:30:00Z", 15*time.Minute)
	return f
}

func TestMonth(t *testing.T) {
	f := winter(t)
	d := f.get("/digests/monthly?year=2026&month=2")
	f.want("period", d["period"], M{"year": 2026, "month": 2})
	f.want("metrics", fields(d["metrics"], "totalDistance", "tripCount", "stayCount", "activeDays", "citiesVisited", "carDistance", "walkDistance", "bicycleDistance", "timeMoving", "dailyAverageDistance"), "17000 3 4 3 2 10000 7000 0 3900 8500")
	f.want("comparison", fields(d["comparison"], "totalDistance", "percentChange", "direction"), "8500 100 increase")
	var places []string
	for _, p := range d["topPlaces"].([]any) {
		places = append(places, fields(p, "name", "visits", "duration"))
	}
	f.want("places", strings.Join(places, ", "), "Home 2 7200, Office 1 7200, Cafe 1 1800")
	f.want("highlights", d["highlights"], M{"busiestDay": M{"date": "2026-02-09T22:00:00Z", "distance": 12000, "trips": 2}, "longestTrip": M{"date": "2026-02-10T07:00:00Z", "destination": "Trip", "distance": 10000},
		"mostVisited": M{"name": "Home", "visits": 2}, "peakHours": []any{"9-10 AM", "11 AM-12 PM"}})
	f.want("chart", d["activityChart"].(M)["chartsByTripType"].(M)["WALK"], M{"labels": []any{"02/09", "02/16"}, "data": []any{2, 5}, "sortKeys": []any{"2026-02-09", "2026-02-16"}})
	f.want("milestones", d["milestones"], "[]")

	f.want("January", fields(f.get("/digests/monthly?year=2026&month=1")["metrics"], "totalDistance", "tripCount", "stayCount", "activeDays"), "8500 1 1 1")
	empty := f.get("/digests/monthly?year=2025&month=6")
	f.want("nothing recorded", fields(empty["metrics"], "totalDistance", "tripCount", "stayCount", "activeDays"), "0 0 0 0")
	f.want("nothing recorded", empty["highlights"], M{"busiestDay": nil, "longestTrip": nil, "mostVisited": nil, "peakHours": []any{}})
}

func TestYear(t *testing.T) {
	f := winter(t)
	d := f.get("/digests/yearly?year=2026")
	f.want("period", d["period"], M{"year": 2026, "month": nil})
	f.want("metrics", fields(d["metrics"], "totalDistance", "tripCount", "stayCount", "activeDays", "citiesVisited", "timeMoving"), "25500 4 6 5 2 4900")
	f.want("comparison", fields(d["comparison"], "totalDistance", "percentChange", "direction"), "0 100 increase")
	walks := d["activityChart"].(M)["chartsByTripType"].(M)["WALK"].(M)
	f.want("labels", walks["labels"], "[Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec]")
	f.want("data", walks["data"], "[0 7 0 0 0 0 0 0 0 0 0 0]")
	f.want("keys", walks["sortKeys"].([]any)[11], "2026-12-01")
}

// What began in the month before and goes on counts as a stay and a trip, but not for the day or the distance.
func TestAcrossMonths(t *testing.T) {
	f := start(t, "UTC")
	f.stay(home, "2026-01-31T20:00:00Z", 2*time.Hour)
	f.trip(home, near, "2026-01-31T23:00:00Z", 70_000, 2*time.Hour, "CAR")
	f.stay(office, "2026-02-01T01:00:00Z", time.Hour)
	d := f.get("/digests/monthly?year=2026&month=2")
	f.want("metrics", fields(d["metrics"], "totalDistance", "tripCount", "stayCount", "activeDays"), "0 1 1 1")
	f.want("longest", d["highlights"].(M)["longestTrip"], nil)
	f.want("milestone", fields(d["milestones"].([]any)[0], "id", "tier", "category"), "day_trip bronze epicJourney")
}

func TestHeatmaps(t *testing.T) {
	f := start(t, "UTC")
	f.stay(home, "2024-01-01T09:00:00Z", time.Hour)
	f.stay(home, "2024-01-02T09:00:00Z", 2*time.Hour)
	f.stay(office, "2024-01-03T09:00:00Z", time.Hour)
	f.trip(home, near, "2024-01-04T23:59:58Z", 100, 10*time.Second, "WALK")
	for _, ms := range []int{-900, 100, 1900, 3900, 4000} {
		f.point("2024-01-05T00:00:00Z", time.Duration(ms)*time.Millisecond, 40, -74)
	}
	get := func(path string) (lines []string) {
		for _, s := range testkit.JSON[[]M](f.User.Get(path).Want(200)) {
			lines = append(lines, fmt.Sprintf("%v %.4f %.4f %v/%v", s["name"], s["lat"], s["lng"], s["durationSeconds"], s["visits"]))
		}
		return lines
	}
	stays, trips := []string{"Home 50.4501 30.5234 10800/2", "Office 50.4400 30.5100 3600/1"}, []string{"<nil> 39.9999 -73.9998 4/4"}
	const range_ = "/digest-heatmaps/range?from=2024-01-05T00:00:00Z&to=2024-01-05T00:00:03.9Z"
	f.want("stays", get("/digest-heatmaps/monthly?year=2024&month=1&layer=stays"), stays)
	f.want("all", get("/digest-heatmaps/yearly?year=2024"), append(stays, trips...))
	f.want("all", get("/digest-heatmaps/monthly?year=2024&month=1&layer=+Combined"), append(stays, trips...))
	f.want("trips of a range, whole seconds of the sum", get(range_), []string{"<nil> 39.9999 -73.9998 3/2"})
	f.want("another month", get("/digest-heatmaps/monthly?year=2024&month=2"), "[]")
	u := f.Backend.User("other")
	f.want("somebody else", testkit.JSON[[]M](u.Get("/digest-heatmaps/yearly?year=2024").Want(200)), "[]")
	for query, code := range map[string]string{"range": "INVALID_HEATMAP_RANGE", "range?from=2024-01-01T00:00:00Z": "INVALID_HEATMAP_RANGE", "range?from=x&to=y": "INVALID_HEATMAP_RANGE",
		"range?from=2024-01-02T00:00:00Z&to=2024-01-01T00:00:00Z": "INVALID_HEATMAP_RANGE", "yearly?year=2024&layer=x": "INVALID_HEATMAP_LAYER", "yearly": "INVALID_DIGEST_YEAR", "monthly?year=2024": "INVALID_DIGEST_MONTH"} {
		f.User.Get("/digest-heatmaps/"+query).WantProblem(400, code)
	}
}

// Points newer than the statistics of the planner made this query compare each of them with every trip.
func TestHeatmapWithNewPoints(t *testing.T) {
	f := start(t, "UTC")
	f.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, last_updated, created_at)
		SELECT $1, '2023-01-01T00:00:00Z'::timestamptz + n * interval '1 hour', 600, 1000, st_setsrid(st_makepoint(-74, 40), 4326), st_setsrid(st_makepoint(-74, 40), 4326), now(), now() FROM generate_series(1, 5000) n`, f.ID)
	f.trip(home, near, "2024-02-01T00:00:00Z", 6000, 1000*6*time.Second, "WALK")
	f.Exec(`ANALYZE timeline_trips, gps_points`)
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(-74, 40), 4326), '2024-02-01T00:00:00Z'::timestamptz + n * interval '1 second', 'OWNTRACKS', now() FROM generate_series(1, 5000) n`, f.ID)
	begun := time.Now()
	spots := testkit.JSON[[]M](f.User.Get("/digest-heatmaps/monthly?year=2024&month=2").Want(200))
	if took := time.Since(begun); took > 2*time.Second {
		t.Errorf("took %s", took)
	}
	f.want("spots", fields(spots[0], "visits", "durationSeconds"), "4999 4999")
}

func TestInvalidPeriods(t *testing.T) {
	f := start(t, "UTC")
	for _, path := range []string{"/digests/monthly", "/digests/monthly-replay", "/digest-heatmaps/monthly"} {
		f.User.Get(path+"?year=2026&month=13").WantProblem(400, "INVALID_DIGEST_MONTH")
		f.User.Get(path+"?year=1999&month=3").WantProblem(400, "INVALID_DIGEST_YEAR")
		f.Anonymous().Get(path + "?year=2026&month=3").Want(401)
	}
	for _, path := range []string{"/digests/yearly", "/digests/yearly-replay", "/digest-heatmaps/yearly"} {
		f.User.Get(path+"?year=1999").WantProblem(400, "INVALID_DIGEST_YEAR")
		f.User.Get(path+"?year=2101").WantProblem(400, "INVALID_DIGEST_YEAR")
		f.User.Get(path + "?year=x").Want(404)
		f.Anonymous().Get(path + "?year=2026").Want(401)
	}
	f.want("nothing recorded", f.get("/digests/yearly-replay?year=2030"), M{"year": 2030, "month": nil, "trips": []any{}})
}

func TestPDF(t *testing.T) {
	f := winter(t)
	for query, name := range map[string]string{"viewMode=monthly&year=2026&month=2": "2026-02", "viewMode=yearly&year=2026&includePhotos=true": "2026", "viewMode=yearly&year=2020": "2020"} {
		r := f.User.Get("/digests/pdf?" + query).Want(200)
		f.want("name", r.Header.Get("Content-Disposition"), `attachment; filename="geopulse-rewind-`+name+`.pdf"`)
		if r.Header.Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(r.Body, []byte("%PDF-")) {
			t.Errorf("%s: got %s, %.20q", query, r.Header.Get("Content-Type"), r.Body)
		}
	}
	f.User.Get("/digests/pdf?year=2026").WantProblem(400, "INVALID_DIGEST_VIEW_MODE")
	f.User.Get("/digests/pdf?viewMode=yearly").WantProblem(400, "INVALID_DIGEST_YEAR")
	f.User.Get("/digests/pdf?viewMode=monthly&year=2026").WantProblem(400, "INVALID_DIGEST_MONTH")
}
