package statistics_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

func get(u *testkit.User, path string) M { return testkit.JSON[M](u.Get(path).Want(200)) }

// at follows names and positions into an answer: at(answer, "places", 0, "name").
func at(v any, path ...any) any {
	for _, step := range path {
		if i, ok := step.(int); ok {
			v = v.([]any)[i]
		} else {
			v = v.(M)[step.(string)]
		}
	}
	return v
}

func want(t *testing.T, what string, got, want any) {
	t.Helper()
	if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
		t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

// chart is one chart in a line: "2024-01-01 MON 10, ...".
func chart(answer M, movement string) string {
	c := at(answer, "distanceChartsByTripType", movement).(M)
	var bars []string
	for i, day := range c["sortKeys"].([]any) {
		bars = append(bars, fmt.Sprint(day, " ", at(c, "labels", i), " ", at(c, "data", i)))
	}
	return strings.Join(bars, ", ")
}

func stay(b *testkit.Backend, u *testkit.User, start, name string, lat, lon float64, seconds int) {
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		VALUES ($1, $2::text::timestamptz, $3, $4, st_setsrid(st_makepoint($5, $6), 4326), now(), now())`, u.ID, start, seconds, name, lon, lat)
}

func trip(b *testkit.Backend, u *testkit.User, start string, meters, seconds int, movement any) {
	b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
		VALUES ($1, $2::text::timestamptz, $3, $4, $5, st_setsrid(st_makepoint(-74, 40), 4326), st_setsrid(st_makepoint(-74, 40), 4326), now(), now())`, u.ID, start, seconds, meters, movement)
}

// threeDays are three days with five stays and four trips, and somebody else who must not count.
func threeDays(t *testing.T) (*testkit.Backend, *testkit.User) {
	t.Parallel()
	b := testkit.Start(t)
	u, other := b.User("owner"), b.User("other")
	stay(b, u, "2024-01-01T09:00:00Z", "Home", 40.7128, -74.0060, 3600)
	stay(b, u, "2024-01-01T12:00:00Z", "Work", 40.7580, -73.9855, 7200)
	stay(b, u, "2024-01-02T09:00:00Z", "Home", 40.7128, -74.0060, 3600)
	stay(b, u, "2024-01-02T12:00:00Z", "Gym", 40.7505, -73.9934, 1800)
	stay(b, u, "2024-01-03T09:00:00Z", "Home", 40.7128, -74.0060, 3600)
	trip(b, u, "2024-01-01T10:30:00Z", 10000, 1800, "CAR")
	trip(b, u, "2024-01-02T10:30:00Z", 15000, 2700, "CAR")
	trip(b, u, "2024-01-02T14:00:00Z", 5000, 900, "WALK")
	trip(b, u, "2024-01-03T10:30:00Z", 8000, 1500, "CAR")
	stay(b, other, "2024-01-01T09:00:00Z", "Elsewhere", 1, 1, 999999)
	trip(b, other, "2024-01-01T10:30:00Z", 999999, 1, "TRAIN")
	return b, u
}

const week = "/statistics?from=2024-01-01T00:00:00Z&to=2024-01-07T23:59:59Z"

func TestPeriod(t *testing.T) {
	_, u := threeDays(t)
	s := get(u, week)
	want(t, "distance, time, places", fmt.Sprint(s["totalDistanceMeters"], s["timeMoving"], s["uniqueLocationsCount"]), "38000 6900 3")
	if got := s["dailyAverageDistanceMeters"].(float64); math.Abs(got-38000.0/3) > 1e-6 {
		t.Errorf("daily average %v", got)
	}
	if got := s["averageSpeed"].(float64); math.Abs(got-38000.0/6900*3.6) > 1e-9 {
		t.Errorf("average speed %v", got)
	}
	want(t, "places", s["places"], []any{
		M{"name": "Home", "visits": 3, "duration": 10800, "coordinates": []any{40.7128, -74.006}},
		M{"name": "Work", "visits": 1, "duration": 7200, "coordinates": []any{40.758, -73.9855}},
		M{"name": "Gym", "visits": 1, "duration": 1800, "coordinates": []any{40.7505, -73.9934}}})
	want(t, "routes", s["routes"], M{"uniqueRoutesCount": 4, "longestTripDurationSeconds": 2700, "avgTripDurationSeconds": 1725, "longestTripDistanceMeters": 15000,
		"mostCommonRoute": M{"name": "Gym -> Home", "count": 1}})
	want(t, "cars", chart(s, "CAR"), "2024-01-01 MON 10, 2024-01-02 TUE 15, 2024-01-03 WED 8")
	want(t, "walks", chart(s, "WALK"), "2024-01-02 TUE 5")

	// Both ends belong to the period.
	s = get(u, "/statistics?from=2024-01-02T10:30:00Z&to=2024-01-02T14:00:00Z")
	want(t, "both ends", s["totalDistanceMeters"], 20000)
	s = get(u, "/statistics?from=2024-01-02T10:30:01Z&to=2024-01-02T13:59:59Z")
	want(t, "inside", fmt.Sprint(s["totalDistanceMeters"], s["averageSpeed"], s["mostActiveDay"]), "0 0 <nil>")
}

// Java multiplies the distance and duration of the day by its number of stays, which can also choose the wrong day.
func TestMostActiveDay(t *testing.T) {
	b, u := threeDays(t)
	for hour := range 5 {
		stay(b, u, fmt.Sprintf("2024-01-03T1%d:00:00Z", hour), "Work", 40.7580, -73.9855, 60)
	}
	want(t, "day", get(u, week)["mostActiveDay"], M{"date": "01/02", "day": "Tuesday", "distanceTraveled": 20, "travelTime": 3600, "locationsVisited": 2})
	// The places are those of the whole day.
	want(t, "part of a day", get(u, "/statistics?from=2024-01-02T14:00:00Z&to=2024-01-02T15:00:00Z")["mostActiveDay"],
		M{"date": "01/02", "day": "Tuesday", "distanceTraveled": 5, "travelTime": 900, "locationsVisited": 2})
}

func TestMostCommonRoute(t *testing.T) {
	b, u := threeDays(t)
	stay(b, u, "2024-01-03T12:00:00Z", "Work", 40.7580, -73.9855, 60)
	want(t, "route", at(get(u, week), "routes", "mostCommonRoute"), M{"name": "Home -> Work", "count": 2})
	b.Exec(`DELETE FROM timeline_trips WHERE user_id = $1`, u.ID)
	want(t, "without trips", at(get(u, week), "routes"), M{"uniqueRoutesCount": 4, "longestTripDurationSeconds": 0, "avgTripDurationSeconds": 0, "longestTripDistanceMeters": 0,
		"mostCommonRoute": M{"name": "Home -> Work", "count": 2}})
	want(t, "one stay", at(get(u, "/statistics?from=2024-01-01T00:00:00Z&to=2024-01-01T10:00:00Z"), "routes", "mostCommonRoute"), M{"name": "", "count": 0})
}

func TestOnlyFivePlaces(t *testing.T) {
	b, u := threeDays(t)
	for i := range 4 {
		stay(b, u, fmt.Sprintf("2024-01-04T1%d:00:00Z", i), fmt.Sprint("Shop ", i), 1, 2, 100+i)
	}
	var names []string
	for _, p := range get(u, week)["places"].([]any) {
		names = append(names, p.(M)["name"].(string))
	}
	want(t, "places", names, "[Home Work Gym Shop 3 Shop 2]")
}

func TestNothingRecorded(t *testing.T) {
	t.Parallel()
	u := testkit.Start(t).User("owner")
	for _, path := range []string{"/statistics", "/statistics/weekly", "/statistics/monthly", "/statistics?from=2000-01-01T00:00:00Z&to=2000-01-02T00:00:00Z"} {
		s := get(u, path)
		charts := s["distanceChartsByTripType"].(M)
		if len(charts) != 9 || charts["UNKNOWN"] != nil {
			t.Errorf("%s: charts %v", path, charts)
		}
		for name := range charts {
			want(t, name, charts[name], M{"labels": []any{}, "data": []any{}, "sortKeys": []any{}})
		}
		delete(s, "distanceChartsByTripType")
		want(t, path, s, M{"totalDistanceMeters": 0, "timeMoving": 0, "dailyAverageDistanceMeters": 0, "uniqueLocationsCount": 0, "averageSpeed": 0, "mostActiveDay": nil, "places": []any{},
			"routes": M{"uniqueRoutesCount": 0, "longestTripDurationSeconds": 0, "avgTripDurationSeconds": 0, "longestTripDistanceMeters": 0, "mostCommonRoute": M{"name": "", "count": 0}}})
	}
}

func TestBars(t *testing.T) {
	b, u := threeDays(t)
	trip(b, u, "2024-01-01T00:00:00Z", 1000, 1, nil)
	trip(b, u, "2024-01-07T23:59:59Z", 2000, 1, "")
	trip(b, u, "2024-01-14T12:00:00Z", 1231, 1, "BICYCLE")
	trip(b, u, "2024-01-15T12:00:00Z", 99, 1, "UNKNOWN")
	s := get(u, week)
	want(t, "trips without a type count for all", chart(s, "BOAT"), "2024-01-01 MON 1, 2024-01-07 SUN 2")
	want(t, "days", chart(s, "CAR"), "2024-01-01 MON 11, 2024-01-02 TUE 15, 2024-01-03 WED 8, 2024-01-07 SUN 2")

	for to, days := range map[string]bool{"2024-01-10T23:59:59Z": true, "2024-01-11T00:00:00Z": false} { // from ten days on in weeks
		s = get(u, "/statistics?from=2024-01-01T00:00:00Z&to="+to)
		if days != strings.Contains(chart(s, "CAR"), "MON") {
			t.Errorf("until %s: %s", to, chart(s, "CAR"))
		}
	}
	s = get(u, "/statistics?from=2024-01-01T00:00:00Z")
	want(t, "weeks", chart(s, "CAR"), "2024-01-01 01/01 36")
	want(t, "weeks", chart(s, "BICYCLE"), "2024-01-01 01/01 3, 2024-01-08 01/08 1.231")
	want(t, "all", s["totalDistanceMeters"], 42330)
}

// Issue #679: a ride at 04:19 in India belongs to that day, not to the day before as in UTC.
func TestLocalDays(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	trip(b, u, "2026-11-06T22:49:00Z", 120_000, 3600, "CAR")
	trip(b, u, "2026-11-07T02:00:00Z", 545_000, 30000, "CAR")
	trip(b, u, "2026-11-08T20:00:00Z", 10_000, 600, "WALK") // Monday 01:30
	stay(b, u, "2026-11-06T19:00:00Z", "Hotel", 1, 1, 60)
	const day = "/statistics?from=2026-11-06T18:30:00Z&to=2026-11-07T18:29:59Z"
	for _, name := range []string{"Asia/Kolkata", "+05:30", "UTC+05:30"} {
		b.Exec(`UPDATE users SET timezone = $2 WHERE id = $1`, u.ID, name)
		s := get(u, day)
		want(t, name, chart(s, "CAR"), "2026-11-07 SAT 665")
		want(t, name, s["dailyAverageDistanceMeters"], 665000)
		want(t, name, s["mostActiveDay"], M{"date": "11/07", "day": "Saturday", "distanceTraveled": 665, "travelTime": 33600, "locationsVisited": 1})
		want(t, name, chart(get(u, "/statistics?from=2026-11-01T18:30:00Z&to=2026-11-15T18:29:59Z"), "WALK"), "2026-11-09 11/09 10")
	}
	b.Exec(`UPDATE users SET timezone = 'Not/AZone' WHERE id = $1`, u.ID)
	want(t, "UTC", chart(get(u, day), "CAR"), "2026-11-06 FRI 120, 2026-11-07 SAT 545")
}

func TestLastDays(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	local, _ := time.LoadLocation("Asia/Kolkata")
	b.Exec(`UPDATE users SET timezone = 'Asia/Kolkata' WHERE id = $1`, u.ID)
	year, month, day := time.Now().In(local).Date()
	for i, days := range []int{7, 30} {
		begin := time.Date(year, month, day-days, 0, 0, 0, 0, local)
		trip(b, u, begin.Add(-time.Second).Format(time.RFC3339), 1000, 1, "CAR")
		trip(b, u, begin.Format(time.RFC3339), 10*(i+1), 1, "CAR")
	}
	tomorrow := time.Date(year, month, day+1, 0, 0, 0, 0, local)
	trip(b, u, tomorrow.Format(time.RFC3339), 100_000, 1, "CAR")
	trip(b, u, tomorrow.Add(-time.Second).Format(time.RFC3339), 100, 1, "CAR")
	weekly, monthly := get(u, "/statistics/weekly"), get(u, "/statistics/monthly")
	want(t, "distances", fmt.Sprint(weekly["totalDistanceMeters"], monthly["totalDistanceMeters"]), "110 1130")
	if label := fmt.Sprint(at(weekly, "distanceChartsByTripType", "CAR", "labels", 0)); len(label) != 3 {
		t.Errorf("a week has a bar for each day, got %q", label)
	}
	if label := fmt.Sprint(at(monthly, "distanceChartsByTripType", "CAR", "labels", 0)); !strings.Contains(label, "/") {
		t.Errorf("a month has a bar for each week, got %q", label)
	}
}

func TestGeneratedTimeline(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	b.Geocoder.Streets()
	u := b.User("owner")
	morning := time.Date(2024, 8, 15, 8, 0, 0, 0, time.UTC)
	home, office := testkit.Place{Lat: 40.7589, Lon: -73.9851}, testkit.Place{Lat: 40.7005, Lon: -73.9034}
	u.Record((&testkit.Track{}).Stay(home, morning, morning.Add(2*time.Hour)).Drive(home, office, morning.Add(121*time.Minute), morning.Add(150*time.Minute)).
		Stay(office, morning.Add(151*time.Minute), morning.Add(6*time.Hour)))
	u.Rebuild()
	s := get(u, "/statistics?from=2024-08-15T00:00:00Z&to=2024-08-16T00:00:00Z")
	if s["totalDistanceMeters"].(float64) <= 0 || s["uniqueLocationsCount"].(float64) < 2 {
		t.Errorf("got %v", s)
	}
}

func TestInvalidPeriods(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("owner")
	for _, query := range []string{"from=2024-08-16T00:00:00Z&to=2024-08-15T00:00:00Z", "from=not-an-instant", "to=15/08/2024"} {
		u.Get("/statistics?"+query).WantProblem(400, "INVALID_STATISTICS_RANGE")
	}
	for _, path := range []string{"/statistics", "/statistics/weekly", "/statistics/monthly"} {
		b.Anonymous().Get(path).Want(401)
		u.WithAPIToken("write").Get(path).Want(403)
		u.WithAPIToken("read").Get(path).Want(200)
	}
}
