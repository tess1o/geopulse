package timeline_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

func TestLocationLookupIncludesAreaVisitsAndKeepsOthersPrivate(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	owner, other := b.User("owner"), b.User("other")
	area := testkit.Value[int64](b, `INSERT INTO favorite_locations (user_id, name, type, geometry, valid_from, valid_until)
		VALUES ($1, 'Park', 'AREA', st_makeenvelope(30, 50, 30.02, 50.02, 4326), '2026-01-01', '2026-09-01') RETURNING id`, owner.ID)
	b.Exec(`INSERT INTO geonames_city (geonameid, name, latitude, longitude, country_code, timezone)
		VALUES (1, 'Kyiv', 50.01, 30.01, 'UA', 'Europe/Kyiv')`)
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		SELECT $1, '2026-02-01'::timestamptz + n * interval '1 day', 60, 'Inside park', st_setsrid(st_makepoint(30.018, 50.018), 4326), now(), now()
		FROM generate_series(1, 7) n`, owner.ID)
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		VALUES ($1, '2026-02-01', 60, 'Private', st_setsrid(st_makepoint(30.001, 50.001), 4326), now(), now())`, other.ID)
	type lookup struct {
		FavoriteMatches []struct{ ID int64 }
		VisitMatches    []struct {
			FavoriteID int64
			VisitCount int
			Visits     []struct{ LocationName string }
		}
		NearestStays     []struct{ LocationName string }
		LocationTimezone *struct{ Timezone string }
	}
	out := testkit.JSON[lookup](owner.Get("/timeline/location-lookup?latitude=50.001&longitude=30.001&includeLocationTimezones=true").Want(200))
	if len(out.FavoriteMatches) != 1 || out.FavoriteMatches[0].ID != area ||
		len(out.VisitMatches) != 1 || out.VisitMatches[0].FavoriteID != area || out.VisitMatches[0].VisitCount != 7 || len(out.VisitMatches[0].Visits) != 5 ||
		out.LocationTimezone == nil || out.LocationTimezone.Timezone != "Europe/Kyiv" {
		t.Fatalf("area lookup: %+v", out)
	}
	far := testkit.JSON[lookup](owner.Get("/timeline/location-lookup?latitude=50&longitude=20").Want(200))
	if len(far.FavoriteMatches) != 0 || len(far.VisitMatches) != 0 || len(far.NearestStays) != 5 || far.NearestStays[0].LocationName != "Inside park" {
		t.Fatalf("fallback lookup: %+v", far)
	}
	owner.Get("/timeline/location-lookup?latitude=91&longitude=0").WantProblem(400, "INVALID_LOCATION_LOOKUP")
}

func TestCurrentStatusTracksLatestActivityAndToday(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	u := b.User("current")
	b.Exec(`UPDATE users SET timezone = 'Europe/Kyiv' WHERE id = $1`, u.ID)
	read := func() testkit.M { return testkit.JSON[testkit.M](u.Get("/users/me/status").Want(200)) }
	if status := read(); status["state"] != "NO_DATA" || status["timezone"] != "Europe/Kyiv" {
		t.Fatalf("no data: %v", status)
	}
	at := time.Now().UTC().Truncate(time.Second)
	kyiv, err := zone.Load("Europe/Kyiv")
	if err != nil {
		t.Fatal(err)
	}
	date := at.In(kyiv).Format(time.DateOnly)
	b.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, created_at, source_type, accuracy, battery)
		VALUES ($1, st_setsrid(st_makepoint(30, 50), 4326), $2, now(), 'OWNTRACKS', 5, 80)`, u.ID, at)
	if status := read(); status["state"] != "UNKNOWN" || status["lastPoint"] == nil {
		t.Fatalf("before timeline: %v", status)
	}
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		VALUES ($1, $2, 120, 'Home', st_setsrid(st_makepoint(30, 50), 4326), now(), now())`, u.ID, at.Add(-4*time.Minute))
	if status := read(); status["state"] != "STAY" || status["stay"] == nil || status["trip"] != nil {
		t.Fatalf("stay: %v", status)
	}
	b.Exec(`INSERT INTO timeline_trips (user_id, timestamp, trip_duration, distance_meters, start_point, end_point, movement_type, created_at, last_updated)
		VALUES ($1, $2, 90, 1000, st_setsrid(st_makepoint(30, 50), 4326), st_setsrid(st_makepoint(30.02, 50.02), 4326), 'CAR', now(), now())`, u.ID, at.Add(-time.Minute))
	if status := read(); status["state"] != "TRIP" || status["trip"] == nil || status["stay"] != nil {
		t.Fatalf("trip: %v", status)
	} else if today := status["today"].(map[string]any); today["date"] != date ||
		at.Add(-time.Minute).In(kyiv).Format(time.DateOnly) == date && today["distanceMeters"] != float64(1000) {
		t.Fatalf("local summary: %v", today)
	}
	b.Exec(`INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at)
		VALUES ($1, $2, $2::timestamptz + interval '1 minute', 60, now())`, u.ID, at)
	if status := read(); status["state"] != "DATA_GAP" || status["dataGap"] == nil || status["trip"] != nil {
		t.Fatalf("gap: %v", status)
	}
}

func TestSharedTimelineRequiresFriendshipAndPermission(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	anna, ben := b.User("anna"), b.User("ben")
	path := "/timeline/multi-user?from=2026-01-01T00:00:00Z&to=2026-02-01T00:00:00Z"
	anna.Get(path+"&userIds="+ben.ID.String()).WantProblem(403, "ACCESS_DENIED")
	b.Exec(`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`, anna.ID, ben.ID)
	anna.Get(path+"&userIds="+ben.ID.String()).WantProblem(403, "ACCESS_DENIED")
	b.Exec(`INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location, created_at, updated_at)
		VALUES ($1, $2, true, false, now(), now())`, ben.ID, anna.ID)
	b.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, created_at, source_type)
		VALUES ($1, st_setsrid(st_makepoint(30, 50), 4326), '2026-01-02', now(), 'MANUAL')`, ben.ID)
	b.Exec(`INSERT INTO timeline_data_gaps (user_id, start_time, end_time, duration_seconds, created_at)
		VALUES ($1, '2026-01-02', '2026-01-03', 86400, now())`, ben.ID)
	b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
		VALUES ($1, '2025-12-31', 60, 'Outside shared range', st_setsrid(st_makepoint(30, 50), 4326), now(), now())`, ben.ID)
	type response struct {
		Timelines []struct {
			UserID       string
			PathSegments [][]struct{ SourceType string }
			Timeline     struct {
				DataGaps []struct{ LikelyPlaceName *string }
			}
		}
	}
	got := testkit.JSON[response](anna.Get(path).Want(200))
	if len(got.Timelines) != 2 {
		t.Fatalf("shared timelines: %+v", got)
	}
	shared := got.Timelines[0]
	if shared.UserID != ben.ID.String() || got.Timelines[1].UserID != anna.ID.String() ||
		len(shared.PathSegments) != 1 || len(shared.PathSegments[0]) != 1 || shared.PathSegments[0][0].SourceType != "MANUAL" {
		t.Fatalf("shared timeline path: %+v", got)
	}
	if len(shared.Timeline.DataGaps) != 1 || shared.Timeline.DataGaps[0].LikelyPlaceName != nil {
		t.Fatalf("shared timeline exposed gap place: %+v", shared.Timeline)
	}
}

func TestStayExplanationShowsWhyPointsWereUsed(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{
		"GEOPULSE_TIMELINE_STAYPOINT_ACCURACY_THRESHOLD":    "60",
		"GEOPULSE_TIMELINE_STAYPOINT_USE_VELOCITY_ACCURACY": "true",
	})
	anna, other := b.User("anna"), b.User("other")
	id := testkit.Value[int64](b, `
		INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, explanation, created_at, last_updated)
		VALUES ($1, '2026-02-01', 1200, 'Home', st_setsrid(st_makepoint(30, 50), 4326),
			'{"start":{"code":"ARRIVAL","params":{"points":2}},"notes":[{"code":"CONFIRMED","params":{"radiusMeters":99,"minMinutes":5}}],
			"end":{"code":"MOVED_AWAY","params":{"radiusMeters":99}}}', now(), now()) RETURNING id`, anna.ID)
	b.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, accuracy, velocity, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(30, lat), 4326), '2026-02-01'::timestamptz + minute * interval '1 minute',
			accuracy, 0, 'MANUAL', now() FROM (VALUES (0, 50, 5), (3, 50.01, 200), (4, 50, 5),
			(6, 50, 5), (20, 50, 5), (21, 50.01, 5)) AS p(minute, lat, accuracy)`, anna.ID)
	path := fmt.Sprintf("/timeline/stays/%d/explanation", id)
	other.Get(path).WantProblem(404, "STAY_NOT_FOUND")
	type point struct {
		Part          string
		Used          bool
		OutsideRadius bool
		Reasons       []string
	}
	response := testkit.JSON[struct {
		Kind             string
		Points           []point
		TotalEventPoints int
		SettingsChanged  []struct{ Setting string }
		Filtered         struct{ InEvent int }
	}](anna.Get(path).Want(200))
	if response.Kind != "STAY" || len(response.Points) != 6 || response.TotalEventPoints != 5 || response.Filtered.InEvent != 1 ||
		len(response.SettingsChanged) < 1 || response.SettingsChanged[0].Setting != "staypointRadiusMeters" {
		t.Fatalf("explanation: %+v", response)
	}
	if response.Points[1].Used || !slices.Equal(response.Points[0].Reasons, []string{"ARRIVAL"}) ||
		!slices.Equal(response.Points[3].Reasons, []string{"CONFIRMED"}) || !response.Points[5].OutsideRadius ||
		response.Points[5].Part != "AFTER" || !slices.Equal(response.Points[5].Reasons, []string{"MOVED_AWAY"}) {
		t.Fatalf("classified points: %+v", response.Points)
	}
}

// nearestTo looks up a place far from every stay and returns the names of the stays it offers instead.
func nearestTo(u *testkit.User, lat, lon float64) (names []string, distances []float64) {
	type lookup struct {
		NearestStays []struct {
			LocationName   string
			DistanceMeters float64
		}
	}
	out := testkit.JSON[lookup](u.Get(fmt.Sprintf("/timeline/location-lookup?latitude=%v&longitude=%v", lat, lon)).Want(200))
	for _, stay := range out.NearestStays {
		names, distances = append(names, stay.LocationName), append(distances, stay.DistanceMeters)
	}
	return names, distances
}

func TestNearestStaysAreMeasuredOnTheGlobe(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	stay := func(u *testkit.User, name string, lat, lon float64) {
		b.Exec(`INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location_name, location, created_at, last_updated)
			VALUES ($1, '2026-01-01T12:00:00Z', 600, $2, st_setsrid(st_makepoint($3, $4), 4326), now(), now())`, u.ID, name, lon, lat)
	}
	check := func(what string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", what, got, want)
		}
	}
	between := func(what string, distance, least, most float64) {
		t.Helper()
		if distance < least || distance > most {
			t.Errorf("%s: %v m", what, distance)
		}
	}
	north, dateLine, ellipsoid, nobody, single := b.User("north"), b.User("dateline"), b.User("ellipsoid"), b.User("nobody"), b.User("single")

	// In degrees, five stays are closer than the one in the east.
	for i := 1; i <= 5; i++ {
		stay(north, fmt.Sprint("North ", i), 70.3+float64(i)*0.001, 20)
	}
	stay(north, "East", 70, 20.5)
	stay(nobody, "Of somebody else", 70.01, 20)
	names, distances := nearestTo(north, 70, 20)
	check("far north", names, []string{"East", "North 1", "North 2", "North 3", "North 4"})
	between("far north", distances[0], 19_000, 20_000)

	stay(dateLine, "West", 0, 179)
	stay(dateLine, "Across the date line", 0, -179.9)
	names, _ = nearestTo(dateLine, 0, 179.9)
	check("date line", names, []string{"Across the date line", "West"})

	// On a ball the one in the east would be closer.
	stay(ellipsoid, "North", 1, 0)
	stay(ellipsoid, "East", 0, 0.998)
	names, distances = nearestTo(ellipsoid, 0, 0)
	check("ellipsoid", names, []string{"North", "East"})
	between("ellipsoid", distances[0], 110_500, 110_600)

	names, _ = nearestTo(single, 70, 20)
	check("no stays", names, nil)
	stay(single, "Only stay", 60, 20)
	names, _ = nearestTo(single, 70, 20)
	check("one stay", names, []string{"Only stay"})
}
