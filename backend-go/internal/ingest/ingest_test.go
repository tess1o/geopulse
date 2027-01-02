package ingest_test

import (
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/nacl/secretbox"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

type fixture struct {
	*testkit.Backend
	t     *testing.T
	owner *testkit.User
}

func start(t *testing.T, env ...testkit.Env) fixture {
	t.Helper()
	t.Parallel()
	b := testkit.Start(t, env...)
	return fixture{b, t, b.User("owner")}
}

const ingest = "/gps/ingest"

func TestIngestionAndRebuildStageMetrics(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_PROMETHEUS_ENABLED": "true"})
	f.owner.Post("/gps/points", M{"points": []M{appPoint("2026-05-15T10:00:00Z", nil)}}).Want(200)
	f.owner.Rebuild()
	text := string(f.Anonymous().Get("/api/prometheus/metrics").Want(200).Body)
	for _, want := range []string{"geopulse_gps_ingest_stage_duration_seconds_count{", `stage="filter",result="success"} 1`,
		`stage="persist",result="success"} 1`, "geopulse_timeline_regeneration_stage_duration_seconds_count{",
		`stage="state_machine",result="success"} 1`, "geopulse_weather_queue_depth{", "geopulse_map_matching_queue_depth{"} {
		if !strings.Contains(text, want) {
			t.Errorf("metric sample missing: %s", want)
		}
	}
}

// source adds a tracker of the owner. It signs in as "phone" with the password "secret", or with the token "token-TYPE".
func (f fixture) source(kind string, options M) *testkit.User {
	f.t.Helper()
	body := M{"type": kind, "username": "phone", "password": "secret"}
	tracker := f.Anonymous().With("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("phone:secret")))
	if !slices.Contains([]string{"OWNTRACKS", "GPSLOGGER", "COLOTA"}, kind) {
		body = M{"type": kind, "token": "token-" + kind}
		tracker = f.Bearer("token-" + kind)
	}
	for k, v := range options {
		body[k] = v
	}
	f.owner.Post("/gps/sources", body).Want(201)
	return tracker
}

type point struct {
	Device, Source                     string
	Lat, Lon                           float64
	Time                               time.Time
	Accuracy, Battery, Speed, Altitude *float64
	Telemetry                          *string
}

func (f fixture) points() []point {
	f.t.Helper()
	points, err := pg.List[point](f.t.Context(), f.DB, `SELECT coalesce(device_id, '') AS device, source_type AS source, st_y(coordinates) AS lat, st_x(coordinates) AS lon, timestamp AS time,
		accuracy, battery, velocity AS speed, altitude, telemetry::text FROM gps_points WHERE user_id = @user ORDER BY id`, pg.Args{"user": f.owner.ID})
	if err != nil {
		f.t.Fatal(err)
	}
	return points
}

func number(v *float64) any {
	if v == nil {
		return nil
	}
	return fmt.Sprintf("%.2f", *v)
}

func (f fixture) wantPoint(i int, device, source string, lat, lon float64, at string, accuracy, battery, speed, altitude any) {
	f.t.Helper()
	points := f.points()
	if len(points) <= i {
		f.t.Fatalf("there are %d points, want number %d", len(points), i)
	}
	p := points[i]
	got := fmt.Sprint(p.Device, p.Source, p.Lat, p.Lon, p.Time.Format(time.RFC3339), number(p.Accuracy), number(p.Battery), number(p.Speed), number(p.Altitude))
	if want := fmt.Sprint(device, source, lat, lon, at, accuracy, battery, speed, altitude); got != want {
		f.t.Errorf("point %d:\n got %s\nwant %s", i, got, want)
	}
}

func location(lat, lon float64, tst int64) M {
	return M{"_type": "location", "lat": lat, "lon": lon, "tst": tst, "acc": 5, "alt": 100, "vel": 10, "batt": 80}
}

func feature(lat, lon float64, at string) M {
	return M{"type": "Feature", "geometry": M{"type": "Point", "coordinates": []float64{lon, lat}},
		"properties": M{"timestamp": at, "device_id": "phone", "horizontal_accuracy": 5, "battery_level": 0.84, "speed": 10, "altitude": 104.6}}
}

func fromHA(lat, lon float64, at any) M {
	return M{"device_id": "phone", "timestamp": at, "location": M{"latitude": lat, "longitude": lon, "accuracy": 5, "altitude": 104.6, "speed": 10}, "battery": M{"level": 85}}
}

func fromTraccar(lat, lon float64, at any) M {
	return M{"device": M{"uniqueId": "phone"}, "position": M{"latitude": lat, "longitude": lon, "fixTime": at, "accuracy": 5, "altitude": 104.6, "speed": 10, "attributes": M{"batteryLevel": 86}}}
}

func TestEveryTracker(t *testing.T) {
	f := start(t)
	const at, tst = "2026-05-28T20:26:40Z", 1780000000
	for i, c := range []struct {
		kind, path, old string
		message         any
		answer          string
		want            []any // device, accuracy, battery, speed, altitude
	}{
		{"OWNTRACKS", "/owntracks", "/api/owntracks", location(50, 30, tst), "[]", []any{"Unknown Device", "5.00", "80.00", "10.00", "100.00"}},
		{"GPSLOGGER", "/gpslogger", "/api/gpslogger", location(50, 30, tst), "[]", []any{"Unknown Device", "5.00", "80.00", "36.00", "100.00"}},
		{"COLOTA", "/colota", "/api/colota", location(50, 30, tst), "[]", []any{"Colota", "5.00", "80.00", "36.00", "100.00"}},
		{"OVERLAND", "/overland", "/api/overland", M{"locations": []M{feature(50, 30, at)}}, `{"result":"ok"}`, []any{"phone", "5.00", "84.00", "36.00", "104.60"}},
		{"DAWARICH", "/dawarich/points", "/api/dawarich/api/v1/points", M{"locations": []M{feature(50, 30, at)}}, "", []any{"phone", "5.00", "-1.00", "36.00", "105.00"}},
		{"HOME_ASSISTANT", "/home-assistant", "/api/homeassistant", fromHA(50, 30, at), "", []any{"phone", "5.00", "85.00", "36.00", "105.00"}},
		{"TRACCAR", "/traccar", "/api/traccar", fromTraccar(50, 30, at), "", []any{"phone", "5.00", "86.00", "18.52", "104.60"}},
	} {
		for _, path := range []string{ingest + c.path, c.old} {
			f.Anonymous().Post(path, c.message).WantProblem(401, "AUTHENTICATION_REQUIRED")
		}
		tracker := f.source(c.kind, nil)
		f.Exec(`DELETE FROM gps_points`) // the same place and time counts once for all trackers
		for _, path := range []string{ingest + c.path, c.old, ingest + c.path} {
			if r := tracker.Post(path, c.message).Want(200); strings.TrimSpace(string(r.Body)) != c.answer {
				t.Errorf("%s answers %s", c.kind, r.Body)
			}
		}
		if n := len(f.points()); n != 1 {
			t.Fatalf("%d: %d points of %s", i, n, c.kind)
		}
		f.wantPoint(0, c.want[0].(string), c.kind, 50, 30, at, c.want[1], c.want[2], c.want[3], c.want[4])
	}
	if from := f.owner.PendingRebuild(); from == nil || from.Unix() != tst {
		t.Errorf("a rebuild is requested from %v", from)
	}
}

func TestMissingValuesStayMissing(t *testing.T) {
	f := start(t)
	at := "2026-05-27T21:00:00Z"
	ha := f.source("HOME_ASSISTANT", nil)
	ha.Post(ingest+"/home-assistant", M{"device_id": "a", "timestamp": at, "location": M{"latitude": 50.6, "longitude": 30.6}}).Want(200)
	ha.Post(ingest+"/home-assistant", M{"device_id": "a", "timestamp": at, "location": M{"latitude": 50.7, "longitude": nil}}).Want(200)
	f.wantPoint(0, "a", "HOME_ASSISTANT", 50.6, 30.6, at, nil, nil, nil, nil)
	bare := feature(50.7, 30.7, at)
	bare["properties"] = M{"timestamp": at}
	f.source("DAWARICH", nil).Post(ingest+"/dawarich/points", M{"locations": []M{bare}}).Want(200)
	f.wantPoint(1, "", "DAWARICH", 50.7, 30.7, at, nil, "-1.00", nil, nil)
	f.source("OVERLAND", nil).Post(ingest+"/overland", M{"locations": []any{bare, M{"type": nil, "geometry": nil, "properties": nil}, nil}}).Want(200)
	if len(f.points()) != 2 { // the same place and time as the point of Dawarich
		t.Errorf("got %+v", f.points())
	}
}

func TestOtherMessagesOfOwnTracks(t *testing.T) {
	f := start(t)
	phone := f.source("OWNTRACKS", nil)
	for _, message := range []any{M{"_type": "lwt"}, M{"_type": "waypoints", "waypoints": []M{{"lat": 1}}, "tag": []int{1}}, M{}, M{"_type": "encrypted", "data": "eA=="}} {
		if r := phone.Post(ingest+"/owntracks", message).Want(200); strings.TrimSpace(string(r.Body)) != "[]" {
			t.Errorf("%v: got %s", message, r.Body)
		}
	}
	phone.With("Content-Type", "application/json").Send(http.MethodPost, ingest+"/owntracks", nil).Want(200)
	f.source("GPSLOGGER", nil).Post(ingest+"/gpslogger", M{"_type": "lwt"}).Want(200)
	for _, broken := range []M{{"_type": "location"}, {"_type": "location", "lat": 95, "lon": 1, "tst": 1780000000}, {"_type": "location", "lat": 1, "lon": 1, "tst": "x"}} {
		phone.Post(ingest+"/owntracks", broken).WantProblem(400, "BAD_REQUEST")
	}
	if n := len(f.points()); n != 0 {
		t.Errorf("%d points", n)
	}
}

func TestDeviceAndOtherValuesOfOwnTracks(t *testing.T) {
	f := start(t)
	phone := f.source("OWNTRACKS", nil)
	m := location(50, 30, 1780000001)
	m["topic"], m["ext"] = "owntracks/anna/pixel", M{"ignition": true}
	phone.Post(ingest+"/owntracks", m).Want(200)
	m["tst"], m["ext"] = 1780000002, M{}
	phone.With("X-Limit-D", "tablet").Post(ingest+"/owntracks", m).Want(200)
	p := f.points()
	if p[0].Device != "pixel" || p[0].Telemetry == nil || *p[0].Telemetry != `{"ignition": true}` || p[1].Device != "tablet" || p[1].Telemetry != nil {
		t.Errorf("got %+v", p)
	}
}

func TestPingsCanCountAsNow(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_OWNTRACKS_PING_TIMESTAMP_OVERRIDE": "true"})
	phone := f.source("OWNTRACKS", nil)
	m := location(50, 30, 1780000001)
	phone.Post(ingest+"/owntracks", m).Want(200)
	m["t"] = "p"
	phone.Post(ingest+"/owntracks", m).Want(200)
	if p := f.points(); len(p) != 2 || p[0].Time.Unix() != 1780000001 || time.Since(p[1].Time).Abs() > time.Minute {
		t.Errorf("got %+v", p)
	}
}

func encrypt(t *testing.T, message M, secret string) M {
	t.Helper()
	text, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	var key [32]byte
	copy(key[:], secret)
	nonce := [24]byte{1, 2, 3}
	return M{"_type": "encrypted", "data": base64.StdEncoding.EncodeToString(secretbox.Seal(nonce[:], text, &nonce, &key))}
}

func TestEncryptedMessages(t *testing.T) {
	f := start(t)
	phone := f.source("OWNTRACKS", M{"payloadEncryptionSecret": "right"})
	m := location(50.4501, 30.5234, 1786380000)
	m["topic"] = "owntracks/anna/pixel"
	phone.Post(ingest+"/owntracks", encrypt(t, m, "wrong")).Want(200)
	if len(f.points()) != 0 {
		t.Error("the key does not fit")
	}
	phone.Post(ingest+"/owntracks", encrypt(t, m, "right")).Want(200)
	f.wantPoint(0, "pixel", "OWNTRACKS", 50.4501, 30.5234, "2026-08-10T16:40:00Z", "5.00", "80.00", "10.00", "100.00")
	phone.Post(ingest+"/owntracks", location(51.5007, -0.1246, 1786380060)).Want(200) // text is fine as well
	phone.Post(ingest+"/owntracks", encrypt(t, M{"_type": "lwt"}, "right")).Want(200)
	if n := len(f.points()); n != 2 {
		t.Errorf("%d points", n)
	}
}

func TestTagsBecomeLabels(t *testing.T) {
	f := start(t)
	phone := f.source("OWNTRACKS", nil)
	labels := func() string {
		return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(concat_ws(' ', name, extract(epoch FROM start_time)::int, extract(epoch FROM end_time)::int, is_active), ', ' ORDER BY id), '')
			FROM timeline_labels WHERE source = 'owntracks'`)
	}
	for i, c := range []struct {
		tag  any
		want string
	}{{nil, ""}, {" trip ", "trip 11 t"}, {"trip", "trip 11 t"}, {"work", "trip 11 13 f, work 13 t"}, {"", "trip 11 13 f, work 13 14 f"}, {nil, "trip 11 13 f, work 13 14 f"}} {
		m := location(50, 30, int64(10+i))
		m["tag"] = c.tag
		phone.Post(ingest+"/owntracks", m).Want(200)
		if got := labels(); got != c.want {
			t.Errorf("after %v: got %s, want %s", c.tag, got, c.want)
		}
	}
}

func TestPlacesOfOwnTracksBecomeFavorites(t *testing.T) {
	f := start(t)
	phone := f.source("OWNTRACKS", nil)
	names := func() string {
		return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(name, ', ' ORDER BY id), '') FROM favorite_locations`)
	}
	for i, c := range []struct {
		poi  string
		lat  float64
		want string
	}{{" ", 50, ""}, {"Home", 50, "Home"}, {"Home", 50, "Home"}, {" House ", 50.0001, "House"}, {"Far", 51, "House, Far"}} {
		m := location(c.lat, 30, int64(1780000000+i))
		m["poi"] = c.poi
		phone.Post(ingest+"/owntracks", m).Want(200)
		if got := names(); got != c.want {
			t.Errorf("after %q: got %s, want %s", c.poi, got, c.want)
		}
	}
	if n := len(f.points()); n != 5 {
		t.Errorf("%d points", n)
	}
}

type status struct {
	LastReceivedAt, LastSavedAt, LastSavedPointTimestamp, LastRejectedAt, LastAuthFailureAt *time.Time
	LastRejectionCode, LastAuthFailureCode                                                  string
	LastRejectionParams                                                                     M
}

// status returns what the only source of the owner shows, or nil.
func (f fixture) status() *status {
	f.t.Helper()
	return testkit.JSON[[]struct{ IngestStatus *status }](f.owner.Get("/gps/sources").Want(200))[0].IngestStatus
}

func TestFilters(t *testing.T) {
	limits := M{"filterInaccurateData": true, "maxAllowedAccuracy": 100, "maxAllowedSpeed": 250}
	set := func(m M, accuracy, speed any) M {
		m["acc"], m["vel"] = accuracy, speed
		return m
	}
	inside := func(m M, part string, accuracy, speed any) M {
		names := map[string][2]string{"position": {"accuracy", "speed"}, "location": {"accuracy", "speed"}, "properties": {"horizontal_accuracy", "speed"}}[part]
		m[part].(M)[names[0]], m[part].(M)[names[1]] = accuracy, speed
		return m
	}
	const at = "2026-05-28T20:26:40Z"
	loc := func() M { return location(50, 30, 1780000000) }
	overland := func(accuracy, speed any) M {
		return M{"locations": []M{inside(feature(50, 30, at), "properties", accuracy, speed)}}
	}
	for name, c := range map[string]struct {
		kind, path string
		options    M
		message    M
		want       string // the reason, or "" when it is stored
	}{
		"km/h of OwnTracks":              {"OWNTRACKS", "/owntracks", limits, set(loc(), 100, 250), ""},
		"too fast":                       {"OWNTRACKS", "/owntracks", limits, set(loc(), 50, 300.04), `SPEED_EXCEEDED map[speed:300 threshold:250]`},
		"too inaccurate":                 {"OWNTRACKS", "/owntracks", limits, set(loc(), 150.26, 300), `ACCURACY_EXCEEDED map[accuracy:150.3 threshold:100]`},
		"unknown values":                 {"OWNTRACKS", "/owntracks", limits, set(loc(), nil, nil), ""},
		"zero":                           {"OWNTRACKS", "/owntracks", limits, set(loc(), 0, 0), ""},
		"no limits":                      {"OWNTRACKS", "/owntracks", M{"filterInaccurateData": true}, set(loc(), 5000, 5000), ""},
		"switched off":                   {"OWNTRACKS", "/owntracks", M{"maxAllowedAccuracy": 1, "maxAllowedSpeed": 1}, set(loc(), 5000, 5000), ""},
		"only accuracy":                  {"OWNTRACKS", "/owntracks", M{"filterInaccurateData": true, "maxAllowedAccuracy": 100}, set(loc(), 5, 5000), ""},
		"below zero without a filter":    {"OWNTRACKS", "/owntracks", nil, set(loc(), -1, 0), `NEGATIVE_ACCURACY map[accuracy:-1]`},
		"m/s of GPSLogger":               {"GPSLOGGER", "/gpslogger", limits, set(loc(), 5, 30), ""},
		"too fast in m/s of GPSLogger":   {"GPSLOGGER", "/gpslogger", limits, set(loc(), 5, 80), `SPEED_EXCEEDED map[speed:288 threshold:250]`},
		"m/s of Overland":                {"OVERLAND", "/overland", limits, overland(50, 30), ""},
		"too fast in m/s of Overland":    {"OVERLAND", "/overland", limits, overland(50, 80), `SPEED_EXCEEDED map[speed:288 threshold:250]`},
		"Overland without accuracy":      {"OVERLAND", "/overland", limits, overland(nil, 1), `MISSING_ACCURACY map[threshold:100]`},
		"Home Assistant too inaccurate":  {"HOME_ASSISTANT", "/home-assistant", limits, inside(fromHA(50, 30, at), "location", 150, 1), `ACCURACY_EXCEEDED map[accuracy:150 threshold:100]`},
		"knots of Traccar":               {"TRACCAR", "/traccar", limits, inside(fromTraccar(50, 30, at), "position", 50, 30), ""},
		"too fast in knots":              {"TRACCAR", "/traccar", limits, inside(fromTraccar(50, 30, at), "position", 50, 160), `SPEED_EXCEEDED map[speed:296.3 threshold:250]`},
		"Traccar without a position":     {"TRACCAR", "/traccar", nil, M{"device": M{"uniqueId": "phone"}}, `INVALID_PAYLOAD map[]`},
		"Home Assistant without a place": {"HOME_ASSISTANT", "/home-assistant", nil, M{"timestamp": at}, `INVALID_PAYLOAD map[]`},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.source(c.kind, c.options).Post(ingest+c.path, c.message).Want(200)
			s, stored := f.status(), len(f.points())
			got := ""
			if s.LastRejectedAt != nil {
				got = fmt.Sprint(s.LastRejectionCode, " ", s.LastRejectionParams)
			}
			if got != c.want || (stored == 1) != (c.want == "") || (s.LastSavedAt != nil) != (c.want == "") || s.LastReceivedAt == nil {
				t.Errorf("got %q and %d points, want %q; %+v", got, stored, c.want, s)
			}
		})
	}
}

func TestAccuracyBelowZeroCanBeAllowed(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_GPS_FILTER_NEGATIVE_ACCURACY_ENABLED": "false"})
	m := location(50, 30, 1780000000)
	m["acc"] = -1
	f.source("OWNTRACKS", nil).Post(ingest+"/owntracks", m).Want(200)
	if len(f.points()) != 1 {
		t.Error("the point was refused")
	}
}

func TestDuplicates(t *testing.T) {
	const noon = 1780000000
	type sent struct {
		minutes float64
		lat     float64
	}
	for name, c := range map[string]struct {
		options M
		sent    []sent
		want    int
	}{
		"within the minutes":      {M{"duplicateDetectionThresholdMinutes": 2}, []sent{{0, 50}, {1, 50}}, 1},
		"at the limit":            {M{"duplicateDetectionThresholdMinutes": 2}, []sent{{0, 50}, {2, 50}}, 1},
		"later":                   {M{"duplicateDetectionThresholdMinutes": 2}, []sent{{0, 50}, {2.1, 50}}, 2},
		"earlier":                 {M{"duplicateDetectionThresholdMinutes": 2}, []sent{{0, 50}, {-60, 50}}, 2},
		"at about the same place": {M{"duplicateDetectionThresholdMinutes": 2}, []sent{{0, 50}, {1, 50.00005}}, 1},
		"at another place":        {M{"duplicateDetectionThresholdMinutes": 2}, []sent{{0, 50}, {1, 50.001}}, 2},
		"one of several":          {M{"duplicateDetectionThresholdMinutes": 2}, []sent{{0, 50}, {5, 51}, {6, 50}, {7, 51}}, 3},
		"the usual minutes":       {nil, []sent{{0, 50}, {2, 50}, {5, 50}}, 2},
		"zero is off":             {M{"duplicateDetectionThresholdMinutes": 0}, []sent{{0, 50}, {1, 50}, {1, 50}}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			options := M{"enableDuplicateDetection": true}
			for k, v := range c.options {
				options[k] = v
			}
			phone := f.source("OWNTRACKS", options)
			for _, s := range c.sent {
				phone.Post(ingest+"/owntracks", location(s.lat, 30, int64(noon+s.minutes*60))).Want(200)
			}
			if n := len(f.points()); n != c.want {
				t.Errorf("%d points, want %d", n, c.want)
			}
		})
	}
}

func TestDuplicatesOfAnotherTrackerDoNotCount(t *testing.T) {
	f := start(t)
	near := M{"enableDuplicateDetection": true}
	f.source("OWNTRACKS", near).Post(ingest+"/owntracks", location(50, 30, 1780000000)).Want(200)
	f.source("COLOTA", near).Post(ingest+"/colota", location(50, 30, 1780000060)).Want(200)
	if len(f.points()) != 2 {
		t.Errorf("got %+v", f.points())
	}
}

func TestStatusOfASource(t *testing.T) {
	f := start(t)
	phone := f.source("OWNTRACKS", M{"filterInaccurateData": true, "maxAllowedAccuracy": 50})
	if s := f.status(); s != nil {
		t.Errorf("at first: %+v", s)
	}
	f.Anonymous().With("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("phone:wrong"))).Post(ingest+"/owntracks", location(50, 30, 1780000000)).Want(401)
	if s := f.status(); s.LastAuthFailureCode != "INVALID_CREDENTIALS" || s.LastAuthFailureAt == nil || s.LastReceivedAt != nil {
		t.Errorf("after a wrong password: %+v", s)
	}
	phone.Post(ingest+"/owntracks", location(50, 30, 1780000000)).Want(200)
	bad := location(50, 30, 1780000300)
	bad["acc"] = 120
	phone.Post(ingest+"/owntracks", bad).Want(200)
	s := f.status()
	if s.LastSavedPointTimestamp.Unix() != 1780000000 || s.LastRejectionCode != "ACCURACY_EXCEEDED" || s.LastAuthFailureCode != "INVALID_CREDENTIALS" {
		t.Errorf("got %+v", s)
	}
	id := testkit.JSON[[]struct{ ID string }](f.owner.Get("/gps/sources"))[0].ID
	f.owner.Delete("/gps/sources/" + id).Want(204)
	if n := testkit.Value[int](f.Backend, `SELECT count(*)::int FROM gps_source_ingest_status`); n != 0 {
		t.Error("the status is still there")
	}
}

func TestAChangedPasswordCountsAtOnce(t *testing.T) {
	f := start(t)
	phone := f.source("OWNTRACKS", nil)
	for _, status := range []int{200, 200} { // the second time from memory
		phone.Post(ingest+"/owntracks", location(50, 30, 1780000000)).Want(status)
	}
	id := testkit.JSON[[]struct{ ID string }](f.owner.Get("/gps/sources"))[0].ID
	f.owner.Put("/gps/sources/"+id, M{"username": "phone", "password": "new"}).Want(204)
	phone.Post(ingest+"/owntracks", location(50, 30, 1780000060)).WantProblem(401, "AUTHENTICATION_REQUIRED")
	f.Anonymous().With("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("phone:new"))).Post(ingest+"/owntracks", location(50, 30, 1780000060)).Want(200)
}

func TestQueueOfHomeAssistant(t *testing.T) {
	f := start(t)
	ha := f.source("HOME_ASSISTANT", nil)
	first, second := fromHA(50.80, 30.80, "2026-05-27T22:00:00Z"), fromHA(50.81, 30.81, "2026-05-27T22:01:00Z")
	r := ha.Post(ingest+"/home-assistant/batch", []M{second, first, first, fromHA(50.82, 30.82, nil)}).Want(200)
	if sum := testkit.JSON[M](r); sum["accepted"] != 4.0 || sum["saved"] != 2.0 || sum["duplicate"] != 1.0 || sum["filtered"] != 1.0 {
		t.Errorf("got %v", sum)
	}
	if p := f.points(); len(p) != 2 || !p[0].Time.Before(p[1].Time) {
		t.Errorf("got %+v", p)
	}
	ha.Post(ingest+"/home-assistant/batch", slices.Repeat([]M{first}, 1001)).WantProblem(413, "PAYLOAD_TOO_LARGE")
	f.Bearer("wrong").Post(ingest+"/home-assistant/batch", []M{first}).WantProblem(401, "AUTHENTICATION_REQUIRED")
}

func TestHomeAssistantWithAnAPIToken(t *testing.T) {
	f := start(t)
	const path = ingest + "/home-assistant"
	made := testkit.JSON[struct{ ID, APITokenID, APITokenSecret string }](f.owner.Post("/gps/sources", M{"type": "HOME_ASSISTANT", "newApiToken": M{}}).Want(201))
	f.Bearer(made.APITokenSecret).Post(path, fromHA(50.45, 30.52, "2026-05-29T08:00:00Z")).Want(200)
	f.Anonymous().With("X-API-Key", made.APITokenSecret).Post(path+"/batch", []M{fromHA(50.46, 30.52, "2026-05-29T08:01:00Z")}).Want(200)
	if n := len(f.points()); n != 2 || f.status().LastSavedAt == nil {
		t.Errorf("%d points", n)
	}
	f.owner.WithAPIToken("read").Post(path, fromHA(50, 30, "2026-05-29T09:00:00Z")).WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")
	f.owner.WithAPIToken("gps:ingest").Post(path, fromHA(50, 30, "2026-05-29T09:00:00Z")).WantProblem(403, "GPS_SOURCE_NOT_CONNECTED")
	f.owner.Patch("/gps/sources/"+made.ID+"/status", M{"status": false}).Want(204)
	f.Bearer(made.APITokenSecret).Post(path, fromHA(50, 30, "2026-05-29T10:00:00Z")).WantProblem(403, "GPS_SOURCE_DISABLED")
	f.owner.Delete("/api-tokens/" + made.APITokenID).Want(204)
	f.Bearer(made.APITokenSecret).Post(path, fromHA(50, 30, "2026-05-29T11:00:00Z")).Want(401)
	if n := len(f.points()); n != 2 {
		t.Errorf("%d points after requests that were refused", n)
	}
}

func TestTraccarFindsTheSourceOfTheDevice(t *testing.T) {
	f := start(t)
	other := f.User("other")
	f.source("TRACCAR", M{"deviceId": "Phone-A"})
	add := func(u *testkit.User, device any) {
		u.Post("/gps/sources", M{"type": "TRACCAR", "token": "token-TRACCAR", "deviceId": device}).Want(201)
	}
	count := func(u *testkit.User) int {
		return testkit.Value[int](f.Backend, `SELECT count(*)::int FROM gps_points WHERE user_id = $1`, u.ID)
	}
	minute := 0
	send := func(device any) {
		t.Helper()
		minute++
		m := fromTraccar(50, 30, time.Unix(int64(1780000000+60*minute), 0).UTC())
		m["device"] = M{"uniqueId": device}
		f.Bearer("token-TRACCAR").Post(ingest+"/traccar", m).Want(200)
	}
	want := func(a, b int) {
		t.Helper()
		if x, y := count(f.owner), count(other); x != a || y != b {
			t.Errorf("%d and %d points, want %d and %d", x, y, a, b)
		}
	}
	send("phone-b") // nobody wants it
	want(0, 0)
	add(other, nil)
	send("  PHONE-A ")
	want(1, 0)
	send("phone-c")
	want(1, 1)
	send(nil)
	want(1, 2)
	add(other, "phone-a") // now it is for both
	send("phone-a")
	want(2, 3)
	f.Anonymous().With("Authorization", "Token token-TRACCAR").Post(ingest+"/traccar", fromTraccar(50, 30, 1)).WantProblem(401, "AUTHENTICATION_REQUIRED")
}

func TestDawarich(t *testing.T) {
	f := start(t)
	app := f.source("DAWARICH", nil)
	for user, want := range map[*testkit.User]string{f.Anonymous(): "Hey, I'm alive!", app: "Hey, I'm alive and authenticated!"} {
		r := user.Get(ingest + "/dawarich/health").Want(200)
		if r.Header.Get("X-Dawarich-Response") != want || r.Header.Get("X-Dawarich-Version") != "0.30.8" || testkit.JSON[M](r)["status"] != "ok" {
			t.Errorf("got %v %s", r.Header, r.Body)
		}
	}
	f.Anonymous().Get(ingest+"/dawarich/stats").WantProblem(401, "AUTHENTICATION_REQUIRED")
	if s := testkit.JSON[M](f.Anonymous().Get(ingest + "/dawarich/stats?api_key=token-DAWARICH").Want(200)); s["totalDistanceKm"] != 1000.0 {
		t.Errorf("got %v", s)
	}
}

func appPoint(at any, change M) M {
	p := M{"timestamp": at, "coordinates": M{"lat": 59.3293, "lng": 18.0686}, "accuracy": 5, "battery": 89, "velocity": 10, "altitude": 20}
	for k, v := range change {
		p[k] = v
	}
	return p
}

func TestPointsOfTheApp(t *testing.T) {
	f := start(t)
	const at = "2026-05-15T10:00:00Z"
	r := f.owner.With("X-Device-Id", "pixel").Post("/gps/points", M{"points": []M{appPoint(at, nil), appPoint(nil, nil), appPoint(at, M{"accuracy": 4, "battery": 87})}}).Want(200)
	if a := testkit.JSON[M](r); a["status"] != "success" || a["data"] != "OK" {
		t.Errorf("got %v", a)
	}
	f.wantPoint(0, "pixel", "MOBILE_APP", 59.3293, 18.0686, at, "5.00", "89.00", "36.00", "20.00")
	f.owner.Post("/gps/points", M{"points": []M{appPoint("2026-05-15T10:02:00Z", nil), appPoint(nil, nil), appPoint("2026-05-15T10:01:00Z", nil)}}).Want(200)
	if p := f.points(); len(p) != 3 || p[1].Device != "MOBILE APP" || !p[1].Time.Before(p[2].Time) { // the oldest is saved first
		t.Errorf("got %+v", p)
	}
	f.Anonymous().Post("/gps/points", M{"points": []M{}}).Want(401)
}

func TestPointsOfTheAppTellWhetherTheyAreOnWater(t *testing.T) {
	f := start(t)
	f.Exec(`INSERT INTO geo_dataset_metadata (dataset_name, source_url, feature_count) VALUES ('water_surface_polygons:test', 'test', 1)`)
	f.Exec(`INSERT INTO water_surface_polygons (source, water_type, geom) VALUES ('test', 'lake', st_multi(st_makeenvelope(18, 59, 19, 60, 4326)))`)
	send := func(minute string) {
		f.owner.Post("/gps/points", M{"points": []M{appPoint("2026-05-15T10:0"+minute+":00Z", nil), appPoint("2026-05-15T10:0"+minute+":30Z", M{"coordinates": M{"lat": 10, "lng": 10}})}}).Want(200)
	}
	surfaces := func() string {
		return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(on_water::text, ' ' ORDER BY gps_point_id), '') FROM gps_point_environment`)
	}
	send("1")
	if got := surfaces(); got != "" {
		t.Errorf("without boats: %q", got)
	}
	f.Exec(`UPDATE users SET timeline_preferences = '{"boatEnabled": true}' WHERE id = $1`, f.owner.ID)
	send("2")
	if got := surfaces(); got != "true false" {
		t.Errorf("got %q", got)
	}
}

func TestPointsOfTheAppAreFilteredLikeNewSources(t *testing.T) {
	f := start(t, testkit.Env{"GEOPULSE_GPS_FILTER_INACCURATE_DATA_ENABLED": "true", "GEOPULSE_GPS_MAX_ALLOWED_ACCURACY": "42", "GEOPULSE_GPS_MAX_ALLOWED_SPEED": "180",
		"GEOPULSE_GPS_DUPLICATE_DETECTION_ENABLED": "true", "GEOPULSE_GPS_DUPLICATE_DETECTION_THRESHOLD_MINUTES": "7"})
	f.owner.Post("/gps/points", M{"points": []M{appPoint("2026-05-15T10:00:00Z", nil), appPoint("2026-05-15T10:07:00Z", nil), appPoint("2026-05-15T10:08:00Z", nil),
		appPoint("2026-05-15T11:00:00Z", M{"accuracy": 43}), appPoint("2026-05-15T12:00:00Z", M{"velocity": 51})}}).Want(200)
	if p := f.points(); len(p) != 2 || p[1].Time.Minute() != 8 {
		t.Errorf("got %+v", p)
	}
}
