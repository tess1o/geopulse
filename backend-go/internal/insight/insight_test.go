package insight_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

type fixture struct {
	*testkit.Backend
	*testkit.User
	t *testing.T
}

func start(t *testing.T, env ...testkit.Env) *fixture {
	t.Parallel()
	b := testkit.Start(t, env...)
	return &fixture{b, b.User("owner"), t}
}

func (f *fixture) stay(place, city, country, start string) {
	f.t.Helper()
	f.Exec(`INSERT INTO favorite_locations (user_id, name, city, country, type, geometry)
		SELECT $1::uuid, $2::text, nullif($3, ''), nullif($4, ''), 'POINT', st_setsrid(st_makepoint(30, 50), 4326) WHERE NOT EXISTS (SELECT 1 FROM favorite_locations WHERE user_id = $1::uuid AND name = $2::text)`, f.ID, place, city, country)
	f.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, favorite_id, location_name, location, created_at, last_updated)
		SELECT user_id, $3::text::timestamptz, 600, id, name, geometry, now(), now() FROM favorite_locations WHERE user_id = $1::uuid AND name = $2::text`, f.ID, place, start)
}

func (f *fixture) trip(start string, meters, seconds int, movement any) {
	f.t.Helper()
	f.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, movement_type, start_point, end_point, created_at, last_updated)
		VALUES ($1, $2::text::timestamptz, $3, $4, $5, st_setsrid(st_makepoint(30, 50), 4326), st_setsrid(st_makepoint(30, 50), 4326), now(), now())`, f.ID, start, seconds, meters, movement)
}

func (f *fixture) sample(at string, code, temperature, precipitation, snowfall, wind any) {
	f.t.Helper()
	f.Exec(`INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at, weather_code, temperature, precipitation, snowfall, wind_speed)
		VALUES ($1, 'OPEN_METEO', 'CURRENT', 50, 30, 50, 30, $2::text::timestamptz, $3::text::int, $4::text::float8, $5::text::float8, $6::text::float8, $7::text::float8)`, f.ID, at, code, temperature, precipitation, snowfall, wind)
}

func (f *fixture) insights() M {
	f.t.Helper()
	return testkit.JSON[M](f.User.Get("/journey-insights").Want(200))
}

// badges calculates the badges and draws those with these names: "* Busy Bee 2026-01-01 50/50 100%", with a star when earned.
func (f *fixture) badges(names ...string) string {
	f.t.Helper()
	if err := f.App.Insights.RecalculateBadges(f.t.Context(), f.ID); err != nil {
		f.t.Fatal(err)
	}
	drawn := map[string]string{}
	for _, b := range f.insights()["achievements"].(M)["badges"].([]any) {
		b := b.(M)
		text := b["title"].(string)
		if b["earned"].(bool) {
			text = "* " + text
		}
		if date, ok := b["earnedDate"].(string); ok {
			text += " " + strings.TrimSuffix(date, "T00:00:00Z")
		}
		if b["target"] != nil {
			text += fmt.Sprintf(" %v/%v %v%%", b["current"], b["target"], b["progress"])
		}
		drawn[b["title"].(string)] = text
	}
	var lines []string
	for _, name := range names {
		lines = append(lines, drawn[name])
	}
	return strings.Join(lines, ", ")
}

func (f *fixture) want(what string, got, want any) {
	f.t.Helper()
	if g, w := fmt.Sprint(got), fmt.Sprint(want); g != w {
		f.t.Errorf("%s:\n got %s\nwant %s", what, g, w)
	}
}

func TestInsights(t *testing.T) {
	f := start(t)
	f.stay("Home", "Alpha", "Xland", "2026-01-07T10:00:00Z")
	f.stay("Office", "Alpha", "Xland", "2026-01-07T10:20:00Z")
	f.stay("Home", "Alpha", "Xland", "2026-01-05T08:00:00Z")
	f.stay("Hotel", "Beta", "Yland", "2026-02-06T15:00:00Z")
	f.stay("Nowhere", "", "", "2026-02-06T16:00:00Z")
	f.trip("2026-01-07T10:40:00Z", 12345, 900, "CAR")
	f.trip("2026-01-05T09:00:00Z", 2000, 300, "CAR")
	f.trip("2026-02-07T18:00:00Z", 3500, 2400, "WALK")
	f.trip("2026-02-08T19:00:00Z", 999, 300, "BICYCLE")
	f.trip("2026-02-10T19:00:00Z", 1500, 300, nil) // old trips may have no type
	in := f.insights()
	f.want("regions", in["geographic"], M{"countries": []any{M{"name": "Xland"}, M{"name": "Yland"}}, "cities": []any{M{"name": "Alpha", "visits": 3}, M{"name": "Beta", "visits": 1}}})
	d := in["distanceTraveled"].(M)
	f.want("distances", fmt.Sprint(d["byCar"], d["byWalk"], d["byBicycle"], d["byTrain"], d["byUnknown"], d["total"]), "14 3 0 0 1 18")
	p := in["timePatterns"].(M)
	f.want("patterns", fmt.Sprint(p["mostActiveYearMonth"], p["busiestDayOfWeek"], p["mostActiveHour"]), "2026-013 10")
	f.want("day", p["dayInsight"], M{"key": "insights.patterns.dayInsight.midweek", "parameters": M{}, "fallback": "Making the most of midweek!"})
	f.want("hour", p["timeInsight"].(M)["fallback"], "Early bird explorer")
	f.want("badges", len(in["achievements"].(M)["badges"].([]any)), 49)
	f.want("weather", in["weather"], nil)
}

func TestNothingRecorded(t *testing.T) {
	f := start(t)
	in := f.insights()
	f.want("regions", in["geographic"], M{"countries": []any{}, "cities": []any{}})
	p := in["timePatterns"].(M)
	f.want("patterns", fmt.Sprint(p["mostActiveYearMonth"], p["busiestDayOfWeek"], p["mostActiveHour"], p["dayInsight"].(M)["key"]), "<nil> <nil> <nil>insights.patterns.dayInsight.noActivity")
	f.want("distance", in["distanceTraveled"].(M)["total"], 0)
	for _, b := range in["achievements"].(M)["badges"].([]any) {
		if b.(M)["earned"].(bool) || b.(M)["earnedDate"] != nil {
			t.Errorf("earned without any data: %v", b)
		}
	}
	f.want("badges", f.badges("City Starter", "Century Rider", "Daily Habit Starter", "Week Streak"), "City Starter 0/3 0%, Century Rider 0/100 0%, Daily Habit Starter 0/10 0%, Week Streak")
	f.Anonymous().Get("/journey-insights").Want(401)
	f.User.WithAPIToken("write").Get("/journey-insights").Want(403)
}

func TestBadgesOfTrips(t *testing.T) {
	f := start(t)
	f.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, f.ID)
	f.trip("2026-03-05T12:00:00Z", 900, 60, "WALK")
	f.trip("2026-03-06T03:15:00Z", 1_500, 3_600, "WALK")
	f.trip("2026-03-06T18:00:00Z", 41_000, 7_200, "TRAIN")
	f.trip("2026-03-07T20:30:00Z", 10_000, 14_400, "WALK")
	f.want("badges", f.badges("First Steps", "Early Bird", "Midnight Move", "Night Owl", "Long Hauler", "Daily Driver", "Marathon Runner", "First Train", "5 Train Trips", "Daily Habit Starter", "Busy Bee", "Road Warrior"),
		"* First Steps 2026-03-06, * Early Bird 2026-03-06, Midnight Move, * Night Owl 2026-03-07, * Long Hauler 2026-03-07 240/240 100%, Daily Driver 42500/50000 85%, Marathon Runner 41/42 97%, "+
			"* First Train 2026-03-06 1/1 100%, 5 Train Trips 1/5 20%, Daily Habit Starter 3/10 30%, Busy Bee 4/50 8%, Road Warrior 53/1000 5%")

	// Fifty trips in the ten days from April 29 on: 10 in April, 40 in May.
	for i := range 50 {
		f.trip(time.Date(2026, 4, 29+i/5, 10, i%5, 0, 0, time.UTC).Format(time.RFC3339), 100_000+i, 60, "FLIGHT")
	}
	f.want("badges", f.badges("Century Rider", "Long Distance", "First Flight", "5 Flight Trips", "10 Flight Trips", "Daily Habit Starter", "Daily Habit Adept", "Busy Bee", "Road Warrior", "Daily Driver"),
		"* Century Rider 2026-05-08 100/100 100%, Long Distance 100/500 20%, * First Flight 2026-04-29 50/1 100%, * 5 Flight Trips 2026-04-29 50/5 100%, * 10 Flight Trips 2026-04-30 50/10 100%, "+
			"* Daily Habit Starter 2026-04-29 10/10 100%, Daily Habit Adept 10/30 33%, Busy Bee 40/50 80%, * Road Warrior 5054/1000 100%, * Daily Driver 500235/50000 100%")
}

func TestBadgesOfPlaces(t *testing.T) {
	f := start(t)
	for i := range 24 {
		f.stay(fmt.Sprint("Place ", i), fmt.Sprint("City ", i%9), fmt.Sprint("Country ", i%5), "2026-01-01T10:00:00Z")
	}
	for i := range 9 {
		f.stay("Place 0", "", "", fmt.Sprintf("2026-02-0%dT10:00:00Z", i+1))
	}
	names := []string{"City Starter", "Globe Trotter", "Country Collector", "International Explorer", "Local Legend", "Local Explorer"}
	f.want("badges", f.badges(names...), "* City Starter 9/3 100%, Globe Trotter 9/10 90%, * Country Collector 5/5 100%, International Explorer 5/10 50%, * Local Legend 10/10 100%, Local Explorer 24/25 96%")
	f.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated) VALUES ($1, now(), 60, 'x', st_setsrid(st_makepoint(1, 2), 4326), now(), now())`, f.ID)
	f.want("no address is a place too", f.badges("Local Explorer"), "* Local Explorer "+time.Now().UTC().Format(time.DateOnly))
}

func TestBadgesOfPoints(t *testing.T) {
	f := start(t)
	points := func(day string, count int, interval string) {
		f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, source_type, created_at)
			SELECT $1, st_setsrid(st_makepoint(30, 50), 4326), $2::text::timestamptz + n * $4::text::interval, 'OWNTRACKS', now() FROM generate_series(0, $3::int - 1) n`, f.ID, day, count, interval)
	}
	points("2026-01-01T05:30:00Z", 6, "1 day")
	points("2026-01-08T05:30:00Z", 23, "1 day")
	f.want("29 days, with a day missing", f.badges("Week Streak", "First Month Complete!"), "* Week Streak 2026-01-08, First Month Complete!")
	points("2026-03-01T05:30:00Z", 1, "1 day")
	f.want("30 days", f.badges("First Month Complete!"), "* First Month Complete! 2026-01-01")

	// Each point is as many meters north of the one before as the speed needs, except for errors: a jump, a speed no train has, and points too close in time.
	at, north := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), 50.0
	move := func(seconds, meters float64) {
		at, north = at.Add(time.Duration(seconds*float64(time.Second))), north+meters/111_195
		f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, source_type, created_at) VALUES ($1, st_setsrid(st_makepoint(30, $2), 4326), $3, 'OWNTRACKS', now())`, f.ID, north, at)
	}
	move(0, 0)
	move(10, 10*160/3.6+1)
	move(100, 2100)
	move(10, 10*220/3.6)
	move(2, 2*205/3.6)
	move(130, 130*30/3.6)
	f.want("speed", f.badges("Speed Deamon", "Lightning Fast"), "* Speed Deamon 160/150 100%, Lightning Fast 160/200 80%")
}

func TestWeather(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_WEATHER_ENABLED": "true"})
	f.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, f.ID)
	f.want("without samples", f.insights()["weather"], nil)
	f.sample("2026-01-10T12:00:00Z", "71", "-5", "0.4", "1", "10")
	f.sample("2026-01-10T22:30:00Z", "3", "-5", "2", nil, "30") // the next day in Kyiv
	f.sample("2026-04-10T12:00:00Z", "61", "10", "1.5", nil, "5")
	f.sample("2026-07-10T12:00:00Z", "0", "29.6", "0", nil, "30")
	f.sample("2026-07-11T12:00:00Z", "63", nil, nil, "0", nil)
	f.sample("2026-07-12T12:00:00Z", "12345", nil, nil, nil, nil)
	w := f.insights()["weather"].(M)
	f.want("counts", fmt.Sprint(w["samplesCount"], w["rainySamplesCount"], w["snowySamplesCount"], w["averageTemperature"]), "6 3 1 7.4")
	f.want("coldest", w["coldestTemperature"], M{"observedAt": "2026-01-10T12:00:00Z", "latitude": 50, "longitude": 30, "weatherCode": 71, "condition": "Snow", "temperature": -5, "precipitation": 0.4, "snowfall": 1, "windSpeed": 10})
	f.want("others", fmt.Sprint(w["hottestTemperature"].(M)["condition"], w["windiestSample"].(M)["condition"]), "ClearCloudy")
	f.want("wettest", w["wettestDay"], M{"date": "2026-01-11", "precipitation": 2})
	f.want("dominant", w["dominantCondition"], M{"weatherCode": 61, "label": "Rain", "severity": "rain", "samplesCount": 2})
	f.want("coverage", fmt.Sprint(w["weatherCoverageStart"], w["weatherCoverageEnd"]), "2026-01-10T12:00:00Z2026-07-12T12:00:00Z")
	names := []string{"Weather Witness", "Rain Traveler", "Heatwave Explorer", "Frost Walker", "Four Seasons"}
	f.want("badges", f.badges(names...), "* Weather Witness 2026-01-10 1/1 100%, Rain Traveler 3/10 30%, Heatwave Explorer 30/30 100%, * Frost Walker 2026-01-10 1/1 100%, Four Seasons 3/4 75%")
	for day := range 8 {
		f.sample(fmt.Sprintf("2026-09-1%dT12:00:00Z", day), "61", "31", "1", nil, nil)
	}
	f.want("badges", f.badges(names...), "* Weather Witness 2026-01-10 1/1 100%, * Rain Traveler 2026-09-16 10/10 100%, * Heatwave Explorer 2026-09-10 31/30 100%, * Frost Walker 2026-01-10 1/1 100%, * Four Seasons 2026-09-10 4/4 100%")
	f.Set("weather.enabled", "false")
	f.want("switched off", f.insights()["weather"], nil)
}

// The regular job adds what is missing and leaves earned badges alone. The rebuild of a campaign calculates them again.
func TestWhenBadgesAreCalculated(t *testing.T) {
	f := start(t)
	f.trip("2026-03-06T10:00:00Z", 150_000, 60, "FLIGHT")
	f.want("before", testkit.Value[int](f.Backend, `SELECT count(*) FROM user_badges`), 0)
	if err := f.App.Insights.UpdateAllBadges(t.Context()); err != nil {
		t.Fatal(err)
	}
	earned := func() string {
		return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(badge_id, ' ' ORDER BY badge_id), '') FROM user_badges WHERE earned AND user_id = $1`, f.ID)
	}
	f.want("earned", earned(), "daily_driver first_steps flight_trips_1 target_trip_distance_100 target_trip_distance_42195")
	f.Exec(`DELETE FROM timeline_trips`)
	f.Exec(`DELETE FROM user_badges WHERE badge_id = 'busy_bee'`)
	f.trip("2026-03-06T10:00:00Z", 1000, 60, "TRAIN")
	if err := f.App.Insights.UpdateAllBadges(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.want("an earned badge stays", earned(), "daily_driver first_steps flight_trips_1 target_trip_distance_100 target_trip_distance_42195 train_trips_1")
	f.want("added again", testkit.Value[int](f.Backend, `SELECT current_value FROM user_badges WHERE badge_id = 'busy_bee'`), 1)

	if err := f.App.Jobs.RunCampaign(t.Context(), f.ID, time.Unix(0, 0), nil, func(uuid.UUID) error { return nil }); err != nil {
		t.Fatal(err)
	}
	f.want("after a rebuild without points", earned(), "")
}

func TestUsersWhoAreDisabledOrGone(t *testing.T) {
	f := start(t)
	f.Exec(`UPDATE users SET is_active = false WHERE id = $1`, f.ID)
	if err := f.App.Insights.UpdateAllBadges(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.want("disabled", testkit.Value[int](f.Backend, `SELECT count(*) FROM user_badges WHERE user_id = $1`, f.ID), 0)
	if err := f.App.Insights.RecalculateBadges(t.Context(), [16]byte{1}); err != nil {
		t.Errorf("a user who is gone: %v", err)
	}
}

// In Auckland both begin on Thursday, 1 January, at noon; in UTC on Wednesday of the year before.
func TestPatternsAreInTheTimeZoneOfTheUser(t *testing.T) {
	f := start(t)
	f.Exec(`UPDATE users SET timezone = 'Pacific/Auckland' WHERE id = $1`, f.ID)
	f.stay("Home", "Alpha", "Xland", "2025-12-31T23:10:00Z")
	f.trip("2025-12-31T23:40:00Z", 1000, 300, "WALK")
	p := f.insights()["timePatterns"].(M)
	f.want("patterns", fmt.Sprint(p["mostActiveYearMonth"], " ", p["busiestDayOfWeek"], " ", p["mostActiveHour"]), "2026-01 4 12")
}
