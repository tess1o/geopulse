package geonames_test

import (
	"fmt"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestLocationTimezoneStatusAndPoints(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	user := b.User("traveler")
	b.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, user.ID)
	getStatus := func() testkit.M {
		return testkit.JSON[testkit.M](user.Get("/location-timezones/status").Want(200))
	}
	if status := getStatus(); status["enabled"] != true || status["available"] != false {
		t.Fatalf("before loading cities: %v", status)
	}
	b.Exec(`INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone) VALUES
		(1, 'Kyiv', 50.45, 30.52, 'UA', 'Europe/Kiev'), (2, 'Paris', 48.85, 2.35, 'FR', 'Europe/Paris'),
		(3, 'Bad timezone', 12, 12, 'NG', 'invalid-zone')`)
	if status := getStatus(); status["profileCountryCode"] != "UA" || status["available"] != true {
		t.Fatalf("with cities: %v", status)
	}
	for i, place := range []struct {
		name, zone, status string
		lat, lon           float64
	}{{"Kyiv", "Europe/Kiev", "RESOLVED", 50.45, 30.52}, {"Paris", "Europe/Paris", "RESOLVED", 48.85, 2.35},
		{"", "", "BEYOND_MAX_DISTANCE", 0, 0}, {"Bad timezone", "", "INVALID_TIMEZONE", 12, 12}} {
		id := testkit.Value[int64](b, `INSERT INTO gps_points (user_id, coordinates, timestamp, created_at)
			VALUES ($1, st_setsrid(st_makepoint($3, $2), 4326), '2026-02-01'::timestamptz + $4 * interval '1 min', now()) RETURNING id`,
			user.ID, place.lat, place.lon, i)
		point := testkit.JSON[testkit.M](user.Get(fmt.Sprintf("/gps/points/%d/location?includeLocationTimezones=true", id)).Want(200))
		tz, ok := point["locationTimezone"].(map[string]any)
		if !ok || tz["status"] != place.status || place.zone != "" && tz["timezone"] != place.zone || place.name != "" && tz["nearestCity"] != place.name {
			t.Fatalf("zone at %+v: %v", place, point)
		}
	}
	items := func(suffix string) []struct{ LocationTimezone *struct{ Status string } } {
		return testkit.JSON[struct {
			Items []struct{ LocationTimezone *struct{ Status string } }
		}](user.Get("/gps/points" + suffix).Want(200)).Items
	}
	if rows := items(""); len(rows) != 4 || rows[0].LocationTimezone != nil {
		t.Fatalf("zones must be requested: %+v", rows)
	}
	if rows := items("?includeLocationTimezones=true"); len(rows) != 4 || rows[0].LocationTimezone == nil || rows[0].LocationTimezone.Status != "INVALID_TIMEZONE" {
		t.Fatalf("page with zones: %+v", rows)
	}
}
