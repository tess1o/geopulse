package digest_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	replay2026 = "/digests/yearly-replay?year=2026"
	day        = 24 * time.Hour
)

func TestReplayPaths(t *testing.T) {
	f := start(t, "Europe/Kyiv")
	april := f.trip(home, near, "2026-04-10T10:00:00Z", 9000, time.Hour, "CAR")
	f.point("2026-04-10T09:59:00Z", 0, 10, 10)
	for i, at := range [][2]float64{{50.4501, 30.5234}, {50.4700, 30.6000}, {50.5200, 30.5000}, {50.5500, 30.7000}} {
		f.point("2026-04-10T10:00:00Z", time.Duration(i)*20*time.Minute, at[0], at[1])
	}
	f.trip(home, near, "2026-05-10T10:00:00Z", 2000, 10*time.Minute, "WALK")

	// Trips that go nowhere have no chapter; the next longest one has it.
	for i := range 6 {
		f.trip(home, home, fmt.Sprintf("2026-06-0%dT10:00:00Z", i+1), 90_000-i, 10*time.Minute, "CAR")
	}
	june := f.trip(home, near, "2026-06-20T10:00:00Z", 3000, 10*time.Minute, "WALK")
	f.trip(home, home, "2026-07-10T10:00:00Z", 4000, 10*time.Minute, "CAR")
	f.point("2026-07-10T10:00:00Z", 0, home.lat, home.lon)
	f.point("2026-07-10T10:00:00Z", 5*time.Minute, home.lat, home.lon)

	loop := f.trip(home, home, "2026-08-10T10:00:00Z", 12_000, time.Hour, "BICYCLE")
	for i, at := range [][2]float64{{home.lat, home.lon}, {50.48, 30.6}, {50.5, 30.5}, {home.lat, home.lon}} {
		f.point("2026-08-10T10:00:00Z", time.Duration(i)*20*time.Minute, at[0], at[1])
	}
	drawn := f.trip(home, near, "2026-09-10T10:00:00Z", 12_000, time.Hour, "CAR")
	f.Exec(`UPDATE timeline_trips SET manual_route = '[{"latitude": 50.1, "longitude": 30}, {"latitude": 50.2, "longitude": 30}]' WHERE id = $1`, drawn)

	_, chapters := f.chapters(replay2026)
	if got := ids(chapters); fmt.Sprint(got[0], got[2:]) != fmt.Sprint(april, []int64{june, loop, drawn}) {
		t.Fatalf("got %v", got)
	}
	f.want("recorded", path(chapters[0]), "50.4501 50.47 50.52 50.55")
	f.want("times", chapters[0]["path"].([]any)[1].(M)["timestamp"], "2026-04-10T10:20:00Z")
	f.want("only the ends", path(chapters[1]), "50.4501 50.455")
	f.want("a loop", path(chapters[3]), "50.4501 50.48 50.5 50.4501")
	f.want("drawn by the user", path(chapters[4]), "50.1 50.2")
}

func TestReplayNamesOfPlaces(t *testing.T) {
	f := start(t, "UTC")
	f.stay(home, "2026-02-10T07:00:00Z", 3*time.Hour)
	f.trip(home, near, "2026-02-10T10:00:00Z", 9000, 30*time.Minute, "CAR")
	f.stay(office, "2026-02-10T10:30:00Z", 8*time.Hour)
	f.stay(home, "2026-03-01T07:00:00Z", time.Hour)
	f.trip(home, near, "2026-03-02T10:00:00Z", 9000, 30*time.Minute, "CAR")
	f.stay(office, "2026-03-04T10:00:00Z", time.Hour)
	lines, _ := f.chapters(replay2026)
	f.want("chapters", strings.Join(lines, ", "), "TRIP <nil> Home>Office 1/0, TRIP <nil> <nil>><nil> 1/0")
}

func TestReplayPlannedTrip(t *testing.T) {
	f := start(t, "Europe/Kyiv")
	f.trip(home, lisbon, "2026-03-28T08:00:00Z", 3_000_000, time.Hour, "FLIGHT")
	f.trip(home, near, "2026-03-30T10:00:00Z", 4000, time.Hour, "WALK")
	f.trip(lisbon, home, "2026-04-03T15:00:00Z", 3_000_000, time.Hour, "FLIGHT")
	april := f.trip(home, near, "2026-04-10T08:00:00Z", 12_000, 30*time.Minute, "CAR")
	f.trip(home, near, "2026-05-02T08:00:00Z", 1000, 10*time.Minute, "WALK")
	f.trip(home, near, "2026-06-02T08:00:00Z", 1000, 10*time.Minute, "WALK")
	f.plan("Lisbon", "2026-03-27T22:00:00Z", "2026-04-03T21:00:00Z", "COMPLETED")
	f.plan("Not this time", "2026-05-01T00:00:00Z", "2026-05-05T00:00:00Z", "CANCELLED")
	f.plan("Planned before it began", "2026-06-01T00:00:00Z", "2026-06-05T00:00:00Z", "UPCOMING") // the stored status stays UPCOMING until somebody edits the trip
	lines, chapters := f.chapters(replay2026)
	f.want("chapters", strings.Join(lines, ", "), "JOURNEY Lisbon <nil>><nil> 3/0, TRIP <nil> <nil>><nil> 1/0, TRIP <nil> <nil>><nil> 1/0, JOURNEY Planned before it began <nil>><nil> 1/0")
	f.want("Lisbon", fields(chapters[0], "startTime", "endTime", "tripDuration", "distanceMeters", "movementType", "arrivalPathIndex"), "2026-03-27T22:00:00Z 2026-04-03T21:00:00Z 601200 6.004e+06 FLIGHT <nil>")
	f.want("path", path(chapters[0]), "50.4501 38.7223 |50.4501 50.455 |38.7223 50.4501")
	f.want("a journey has no times", chapters[0]["path"].([]any)[0].(M)["timestamp"], nil)
	f.want("April", ids(chapters)[1], april)
}

func TestReplayJourney(t *testing.T) {
	f := start(t, "Europe/Kyiv")
	f.stay(home, "2026-07-01T00:00:00Z", 31*day+8*time.Hour)
	out := "2026-08-01T08:00:00Z"
	f.trip(home, hotel, out, 540_000, time.Hour, "CAR")
	f.point(out, 0, home.lat, home.lon)
	f.point(out, 30*time.Minute, 50.1, 28.9)
	f.point(out, time.Hour, hotel.lat, hotel.lon)
	f.stay(hotel, "2026-08-01T09:00:00Z", 25*time.Hour)
	f.trip(hotel, centre, "2026-08-02T10:00:00Z", 3000, 30*time.Minute, "WALK")
	f.stay(hotel, "2026-08-02T10:30:00Z", 45*time.Hour+30*time.Minute)
	back := "2026-08-04T08:00:00Z"
	f.trip(hotel, home, back, 540_000, time.Hour, "CAR")
	f.point(back, 0, hotel.lat, hotel.lon)
	f.point(back, 30*time.Minute, 49.6, 27)
	f.point(back, time.Hour, home.lat, home.lon)
	f.stay(home, "2026-08-04T09:00:00Z", 5*day)
	f.trip(home, near, "2026-08-20T08:00:00Z", 60_000, time.Hour, "CAR")

	lines, chapters := f.chapters(replay2026)
	f.want("chapters", strings.Join(lines, ", "), "JOURNEY <nil> Home>Hotel Lviv 3/3")
	f.want("journey", fields(chapters[0], "startTime", "endTime", "arrivalPathIndex", "departurePathIndex"), "2026-08-01T08:00:00Z 2026-08-04T09:00:00Z 2 5")
	f.want("destination", fields(chapters[0]["destination"], "name", "city", "nights", "arrivalTime", "departureTime"), "Hotel Lviv Lviv 3 2026-08-01T09:00:00Z 2026-08-04T08:00:00Z")
	f.want("path", path(chapters[0]), "50.4501 50.1 49.8397 |49.8397 49.8419 |49.8397 49.6 50.4501")

	// The same as a planned trip counts only what is between its dates.
	f.plan("Lviv weekend", "2026-08-02T00:00:00Z", "2026-08-04T00:00:00Z", "COMPLETED")
	lines, chapters = f.chapters("/digests/monthly-replay?year=2026&month=8")
	f.want("chapters", strings.Join(lines, ", "), "JOURNEY Lviv weekend Home>Hotel Lviv 1/2, TRIP <nil> <nil>><nil> 1/0")
	f.want("destination", fields(chapters[0]["destination"], "nights", "arrivalTime", "departureTime"), "2 2026-08-02T00:00:00Z 2026-08-04T00:00:00Z")
}

// A journey belongs to the month in which it began, and its way back is not another chapter.
func TestReplayJourneyAcrossMonths(t *testing.T) {
	f := start(t, "Europe/Kyiv")
	f.stay(home, "2026-01-01T00:00:00Z", 241*day) // began long before the days that are looked at for September
	out := f.trip(home, hotel, "2026-08-30T08:00:00Z", 540_000, time.Hour, "CAR")
	f.stay(hotel, "2026-08-30T09:00:00Z", 3*day)
	f.trip(hotel, home, "2026-09-02T09:00:00Z", 540_000, time.Hour, "CAR")
	f.stay(home, "2026-09-02T10:00:00Z", 20*day)
	walk := f.trip(home, near, "2026-09-10T08:00:00Z", 2000, 30*time.Minute, "WALK")
	lines, chapters := f.chapters(replay2026)
	f.want("year", fmt.Sprint(lines, ids(chapters)), fmt.Sprint("[JOURNEY <nil> Home>Hotel Lviv 2/3 TRIP <nil> Home><nil> 1/0] ", []int64{out, walk}))
	_, chapters = f.chapters("/digests/monthly-replay?year=2026&month=9")
	f.want("September", ids(chapters), []int64{walk})
	_, chapters = f.chapters("/digests/monthly-replay?year=2026&month=8")
	f.want("August", ids(chapters), []int64{out})
}

func TestReplayStillAway(t *testing.T) {
	f := start(t, "Europe/Kyiv")
	f.stay(home, "2026-10-01T00:00:00Z", 20*day)
	f.trip(home, hotel, "2026-10-21T08:00:00Z", 540_000, time.Hour, "CAR")
	f.stay(hotel, "2026-10-21T09:00:00Z", 2*day)
	_, chapters := f.chapters(replay2026)
	f.want("journey", fields(chapters[0], "kind", "nightsAway", "endTime", "arrivalPathIndex", "departurePathIndex"), "JOURNEY 2 2026-10-23T09:00:00Z 1 <nil>")
}

// The end of a journey that goes on is the moment of the request, in UTC as all times.
func TestReplayOfAJourneyThatGoesOn(t *testing.T) {
	f := start(t, "Europe/Kyiv")
	now := time.Now().UTC()
	moment := func(ago time.Duration) string { return now.Add(-ago).Format(time.RFC3339) }
	f.stay(home, moment(40*day), 37*day)
	f.trip(home, hotel, moment(3*day), 540_000, time.Hour, "CAR")
	f.stay(hotel, moment(3*day-time.Hour), 4*day)
	kyiv, err := time.LoadLocation("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	year := now.Add(-3 * day).In(kyiv).Year() // in which it began, which is the last one in the first days of January
	_, chapters := f.chapters(strings.Replace(replay2026, "2026", strconv.Itoa(year), 1))
	if len(chapters) != 1 {
		t.Fatalf("%d chapters in %d, want the journey", len(chapters), year)
	}
	if end := fields(chapters[0], "endTime"); !strings.HasSuffix(end, "Z") {
		t.Errorf("the journey ends at %s", end)
	}
}

func TestReplayDayOut(t *testing.T) {
	f := start(t, "Europe/London")
	margate, cafe := spot{"Dalby Square", "Margate", 51.3890, 1.3930, false}, spot{"Harbour Cafe", "Margate", 51.3905, 1.3810, false}
	london := spot{"Home", "London", 51.5074, -0.1278, true}
	f.stay(london, "2026-06-01T00:00:00Z", 19*day+7*time.Hour)
	there := f.trip(london, margate, "2026-06-20T07:44:10Z", 112_040, 5338*time.Second, "CAR")
	f.stay(margate, "2026-06-20T09:13:08Z", 3690*time.Second)
	f.trip(margate, cafe, "2026-06-20T10:55:08Z", 117, 6*time.Minute, "WALK")
	f.stay(cafe, "2026-06-20T11:01:08Z", 6120*time.Second)
	f.trip(cafe, london, "2026-06-20T14:14:38Z", 113_670, 6120*time.Second, "CAR")
	f.stay(london, "2026-06-20T16:07:08Z", 80_100*time.Second)
	lines, chapters := f.chapters(replay2026)
	f.want("chapters", strings.Join(lines, ", "), "JOURNEY <nil> Home>Harbour Cafe 3/0")
	f.want("indexes", fields(chapters[0], "arrivalPathIndex", "departurePathIndex"), "1 4")
	if there == int64(chapters[0]["id"].(float64)) {
		t.Error("the way back is longer")
	}
}

func TestReplayWeeks(t *testing.T) {
	f := start(t, "Europe/Kyiv")
	f.trip(home, near, "2026-03-02T10:00:00Z", 1000, 10*time.Minute, "WALK")
	want := []int64{f.trip(home, near, "2026-03-06T10:00:00Z", 5000, 10*time.Minute, "CAR"), f.trip(home, near, "2026-03-07T22:30:00Z", 2000, 10*time.Minute, "CAR"),
		f.trip(home, near, "2026-03-31T10:00:00Z", 800, 10*time.Minute, "WALK")}
	f.trip(home, near, "2026-03-31T21:30:00Z", 99_000, 10*time.Minute, "CAR") // it is April in Kyiv
	_, chapters := f.chapters("/digests/monthly-replay?year=2026&month=3")
	f.want("chapters", ids(chapters), want)
}

// Long trips are sampled when they are read, but keep their ends.
func TestReplayLongTrip(t *testing.T) {
	f := start(t, "UTC")
	f.trip(home, near, "2026-09-01T08:00:00Z", 100_000, 5000*time.Second, "CAR")
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(30 + (n % 7) * 0.01, 50 + n / 10000.0), 4326), '2026-09-01T08:00:00Z'::timestamptz + n * interval '1 second', 'OWNTRACKS', now() FROM generate_series(0, 5000) n`, f.ID)
	_, chapters := f.chapters(replay2026)
	points := chapters[0]["path"].([]any)
	if len(points) > 1000 || len(points) < 100 {
		t.Errorf("%d points", len(points))
	}
	f.want("ends", fmt.Sprint(points[0].(M)["latitude"], points[len(points)-1].(M)["latitude"]), "50 50.5")
}
