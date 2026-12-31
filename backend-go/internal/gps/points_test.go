package gps_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

const points = "/gps/points"

type fixture struct {
	*testkit.Backend
	t            *testing.T
	owner, other *testkit.User
}

func start(t *testing.T, env ...testkit.Env) fixture {
	t.Helper()
	t.Parallel()
	b := testkit.Start(t, env...)
	return fixture{b, t, b.User("owner"), b.User("other")}
}

func at(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return t
}

// add records a point. Accuracy and speed may be nil.
func (f fixture) add(u *testkit.User, source string, at time.Time, lat, lon float64, accuracy, speed any) int64 {
	f.t.Helper()
	return testkit.Value[int64](f.Backend, `INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, velocity, source_type, created_at)
		VALUES ($1, 'phone', st_setsrid(st_makepoint($2, $3), 4326), $4, $5, $6, $7, now()) RETURNING id`, u.ID, lon, lat, at, accuracy, speed, source)
}

type point struct {
	ID                  int64
	Timestamp           time.Time
	Coordinates         struct{ Lat, Lng float64 }
	Latitude, Longitude float64
	Accuracy, Velocity  *float64
	SourceType          string
}

type page struct {
	Items                                 []point
	Page, Size, TotalElements, TotalPages int
}

func ids(items []point) (ids []int64) {
	for _, p := range items {
		ids = append(ids, p.ID)
	}
	return ids
}

// day records points of several sources: the number in the name is the hour.
func (f fixture) day() (seven, eight, nine, ten int64) {
	f.t.Helper()
	hour := func(h int) time.Time { return time.Date(2026, 5, 15, h, 0, 0, 0, time.UTC) }
	ten = f.add(f.owner, "GPX", hour(10), 50.3, 30, 700, 5)
	seven = f.add(f.owner, "OWNTRACKS", hour(7), 50, 30, 5, 10)
	nine = f.add(f.owner, "OWNTRACKS", hour(9), 50.2, 30, nil, nil)
	eight = f.add(f.owner, "GPX", hour(8), 50.1, 30, 20, 50)
	f.add(f.other, "GPX", hour(8), 50.1, 30, 20, 50)
	return seven, eight, nine, ten
}

func TestTable(t *testing.T) {
	f := start(t)
	seven, eight, nine, ten := f.day()
	for query, want := range map[string][]int64{
		"": {ten, nine, eight, seven}, "?sortDirection=asc": {seven, eight, nine, ten}, "?sortDirection=ASC&size=3&page=2": {ten}, "?sortBy=accuracy": {nine, ten, eight, seven},
		"?sortBy=velocity&sortDirection=asc": {ten, seven, eight, nine}, "?sortBy=password&size=1": {ten}, "?page=9": nil,
		"?accuracyMin=20": {ten, eight}, "?accuracyMax=20": {eight, seven}, "?speedMin=10&speedMax=10": {seven}, "?sourceTypes=GPX": {ten, eight}, "?sourceTypes=GPX,%20OWNTRACKS": {ten, nine, eight, seven},
		"?sourceTypes=PIGEON": {ten, nine, eight, seven}, "?from=2026-05-15T08:00:00Z&to=2026-05-15T09:00:00Z": {nine, eight}, "?from=2026-05-15&to=2026-05-15": {ten, nine, eight, seven}, "?to=2026-05-14": nil,
		"?from=yesterday": {ten, nine, eight, seven},
	} {
		if got := ids(testkit.JSON[page](f.owner.Get(points + query).Want(200)).Items); !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", query, got, want)
		}
	}
	if p := testkit.JSON[page](f.owner.Get(points + "?size=3&page=2")); p.Page != 2 || p.Size != 3 || p.TotalElements != 4 || p.TotalPages != 2 {
		t.Errorf("got %+v", p)
	}
	for query, code := range map[string]string{"?page=0": "INVALID_PAGE", "?size=0": "INVALID_LIMIT", "?size=1001": "INVALID_LIMIT", "?sortDirection=up": "INVALID_GPS_QUERY"} {
		f.owner.Get(points+query).WantProblem(400, code)
	}
	f.Anonymous().Get(points).Want(401)
}

func TestSummary(t *testing.T) {
	f := start(t)
	type summary struct {
		TotalPoints, PointsToday      int
		FirstPointDate, LastPointDate *time.Time
		FilteredPoints                *int
	}
	get := func(query string) summary {
		return testkit.JSON[summary](f.owner.Get(points + "/summary" + query).Want(200))
	}
	if s := get(""); s.TotalPoints != 0 || s.FirstPointDate != nil || s.FilteredPoints != nil {
		t.Errorf("without points: %+v", s)
	}
	f.day()
	if s := get(""); s.TotalPoints != 4 || s.PointsToday != 0 || s.FirstPointDate.Hour() != 7 || s.LastPointDate.Hour() != 10 {
		t.Errorf("got %+v", s)
	}
	if s := get("?sourceTypes=GPX&from=2026-05-15T09:00:00Z"); s.TotalPoints != 4 || *s.FilteredPoints != 1 {
		t.Errorf("got %+v", s)
	}
	if s := get("?from=2026-05-15T09:00:00Z"); s.FilteredPoints != nil {
		t.Error("a period alone is no filter")
	}
	// Today is a day in the time zone of the user: here it began at another moment than in UTC.
	f.Exec(`UPDATE users SET timezone = 'Pacific/Kiritimati' WHERE id = $1`, f.owner.ID)
	zone, err := time.LoadLocation("Pacific/Kiritimati")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(zone)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	f.add(f.owner, "GPX", midnight, 1, 1, 1, 1)
	f.add(f.owner, "GPX", midnight.Add(-time.Second), 1, 1, 1, 1)
	f.add(f.owner, "GPX", midnight.AddDate(0, 0, 1), 1, 1, 1, 1) // tomorrow
	if s := get(""); s.PointsToday != 1 {
		t.Errorf("%d points today", s.PointsToday)
	}
}

type dots struct {
	Points                           []point
	TotalCount, ReturnedCount, Limit int
	Limited                          bool
}

func TestDotsOnTheMap(t *testing.T) {
	f := start(t)
	seven, eight, nine, ten := f.day()
	get := func(query string) dots { return testkit.JSON[dots](f.owner.Get(points + "/map" + query).Want(200)) }
	if d := get("?limit=2"); !slices.Equal(ids(d.Points), []int64{seven, eight}) || d.TotalCount != 3 || d.ReturnedCount != 2 || d.Limit != 2 || !d.Limited {
		t.Errorf("got %+v", d) // the point with an accuracy of 700 m does not count
	}
	if d := get(""); !slices.Equal(ids(d.Points), []int64{seven, eight, nine}) || d.Limited || d.Points[0].Latitude != 50 || d.Points[0].SourceType != "OWNTRACKS" {
		t.Errorf("got %+v", d)
	}
	f.owner.Put("/preferences/timeline", M{"useVelocityAccuracy": false}).Want(200)
	f.owner.WaitForRebuild()
	if d := get("?from=2026-05-15T10:00:00Z"); !slices.Equal(ids(d.Points), []int64{ten}) {
		t.Errorf("without the limit for accuracy: %+v", d)
	}
	f.owner.Get(points+"/map?limit=25001").WantProblem(400, "INVALID_LIMIT")
	f.owner.Get(points+"/map?from=x").WantProblem(400, "INVALID_GPS_QUERY")
	f.owner.Get(points+"/path?from=x").WantProblem(400, "INVALID_GPS_QUERY")
}

func TestPath(t *testing.T) {
	f := start(t)
	f.day()
	type path struct {
		Points     []point
		PointCount int
		Segments   [][]point
	}
	f.owner.Put("/preferences/timeline", M{"dataGapThresholdSeconds": 3600}).Want(200)
	f.owner.WaitForRebuild()
	f.add(f.owner, "GPX", at("2026-05-15T11:00:00Z"), 51, 30, 5, 5)
	p := testkit.JSON[path](f.owner.Get(points + "/path?simplify=false&from=2026-05-15T07:30:00Z").Want(200))
	if p.PointCount != 3 || len(p.Points) != 3 || len(p.Segments) != 2 || len(p.Segments[0]) != 2 || p.Points[1].Accuracy != nil {
		t.Errorf("got %+v", p) // without the point of 10:00, which is too inaccurate, but with the one whose accuracy is not known
	}
	f.owner.Put("/preferences/timeline", M{"useVelocityAccuracy": false}).Want(200)
	f.owner.WaitForRebuild()
	p = testkit.JSON[path](f.owner.Get(points + "/path?simplify=false&from=2026-05-15T07:30:00Z").Want(200))
	if p.PointCount != 4 || *p.Points[2].Accuracy != 700 {
		t.Errorf("without the limit for accuracy: %+v", p)
	}
}

func TestLatestAndStatus(t *testing.T) {
	f := start(t)
	type status struct {
		HasGpsData                                                                     bool
		TotalGpsPoints                                                                 int
		LatestGpsPointTimestamp, LatestGpsPointReceivedAt                              *time.Time
		LatestGpsPointEpochSeconds, LatestGpsPointAgeSeconds, LatestGpsPointAgeMinutes *int64
		LatestSourceType, LatestDeviceID                                               string
	}
	get := func() status { return testkit.JSON[status](f.owner.Get(points + "/status").Want(200)) }
	if s := get(); s.HasGpsData || s.TotalGpsPoints != 0 || s.LatestGpsPointTimestamp != nil || s.LatestGpsPointAgeSeconds != nil {
		t.Errorf("without points: %+v", s)
	}
	if r := f.owner.Get(points + "/latest").Want(200); len(r.Body) != 0 {
		t.Errorf("got %s", r.Body)
	}
	newest := time.Now().Add(-61 * time.Minute).Truncate(time.Second)
	id := f.add(f.owner, "OWNTRACKS", newest, 50.45, 30.52, 5, 1)
	f.add(f.owner, "GPX", newest.Add(-time.Hour), 50, 30, 5, 1)
	f.add(f.other, "GPX", time.Now(), 48, 2, 5, 1)
	s := get()
	if !s.HasGpsData || s.TotalGpsPoints != 2 || !s.LatestGpsPointTimestamp.Equal(newest) || *s.LatestGpsPointEpochSeconds != newest.Unix() || *s.LatestGpsPointAgeMinutes != 61 ||
		*s.LatestGpsPointAgeSeconds < 3660 || *s.LatestGpsPointAgeSeconds > 3670 || s.LatestSourceType != "OWNTRACKS" || s.LatestDeviceID != "phone" || time.Since(*s.LatestGpsPointReceivedAt) > time.Minute {
		t.Errorf("got %+v", s)
	}
	if text := string(f.owner.Get(points + "/status").Body); strings.Contains(text, "50.45") {
		t.Errorf("the status shows where: %s", text)
	}
	if p := testkit.JSON[point](f.owner.Get(points + "/latest").Want(200)); p.ID != id || p.Coordinates.Lat != 50.45 {
		t.Errorf("got %+v", p)
	}
	f.Anonymous().Get(points + "/status").Want(401)
}

func TestTelemetryIsShownAsTheUserWants(t *testing.T) {
	f := start(t)
	id := f.add(f.owner, "OWNTRACKS", at("2026-05-15T07:00:00Z"), 50, 30, 5, 1)
	f.Exec(`UPDATE gps_points SET telemetry = '{"ignition": 1, "speedo": 5}' WHERE id = $1`, id)
	type shown struct {
		TelemetryGpsData, TelemetryCurrentPopup []struct{ Label, Value string }
	}
	get := func() shown { return testkit.JSON[struct{ Items []shown }](f.owner.Get(points).Want(200)).Items[0] }
	if s := get(); len(s.TelemetryGpsData) != 1 || s.TelemetryGpsData[0].Label != "Ignition" || s.TelemetryGpsData[0].Value != "Yes" {
		t.Errorf("got %+v", s)
	}
	f.owner.Put("/gps/sources/telemetry/OWNTRACKS", []M{{"key": "speedo", "label": "Speed", "type": "number", "showInGpsData": false}}).Want(200)
	if s := get(); len(s.TelemetryGpsData) != 0 || len(s.TelemetryCurrentPopup) != 1 || s.TelemetryCurrentPopup[0].Value != "5" {
		t.Errorf("got %+v", s)
	}
	p := testkit.JSON[struct{ Points []shown }](f.owner.Get(points + "/path").Want(200)).Points
	if len(p) != 1 || len(p[0].TelemetryCurrentPopup) != 1 || p[0].TelemetryCurrentPopup[0].Label != "Speed" {
		t.Errorf("on the path: %+v", p)
	}
}

func TestPlaceOfAPoint(t *testing.T) {
	f := start(t)
	home := f.add(f.owner, "GPX", at("2026-05-15T07:00:00Z"), 50, 30, 5, 1)
	away := f.add(f.owner, "GPX", at("2026-05-15T08:00:00Z"), 51, 30, 5, 1)
	area := f.add(f.owner, "GPX", at("2026-05-15T09:00:00Z"), 52, 30, 5, 1)
	stranger := f.add(f.other, "GPX", at("2026-05-15T08:00:00Z"), 51, 30, 5, 1)
	f.owner.Post("/favorites/points", M{"name": "Home", "lat": 50.0001, "lon": 30}).Want(201)
	f.owner.Post("/favorites/areas", M{"name": "Park", "shape": "RECTANGLE", "northEastLat": 52.01, "northEastLon": 30.01, "southWestLat": 51.99, "southWestLon": 29.99}).Want(201)
	type place struct {
		LocationName, SourceType        string
		FavoriteID, GeocodingID         *int64
		AnchorLatitude, AnchorLongitude *float64
	}
	get := func(id int64) place {
		return testkit.JSON[place](f.owner.Get(fmt.Sprintf("%s/%d/location", points, id)).Want(200))
	}
	if p := get(home); p.LocationName != "Home" || p.SourceType != "favorite" || p.FavoriteID == nil || p.GeocodingID != nil || *p.AnchorLatitude != 50.0001 {
		t.Errorf("got %+v", p)
	}
	if p := get(area); p.LocationName != "Park" || p.FavoriteID == nil || p.AnchorLatitude != nil {
		t.Errorf("got %+v", p)
	}
	if p := get(away); p.SourceType != "geocoding" || p.GeocodingID == nil || p.FavoriteID != nil || p.LocationName == "" {
		t.Errorf("got %+v", p)
	}
	f.owner.Get(fmt.Sprintf("%s/%d/location", points, stranger)).WantProblem(403, "GPS_POINT_ACCESS_DENIED")
	f.owner.Get(points+"/999999999/location").WantProblem(404, "GPS_POINT_NOT_FOUND")
}

func TestExport(t *testing.T) {
	f := start(t)
	first := f.add(f.owner, "GPX", at("2026-05-15T07:00:00.5Z"), 50, 30.123456, 5, 10)
	f.add(f.owner, "OWNTRACKS", at("2026-05-15T07:00:00.5Z"), 51, 30, nil, nil) // at the same moment
	f.Exec(`UPDATE gps_points SET telemetry = '{"a": "x,y", "b": 1}', battery = 80, altitude = 0.0001 WHERE id = $1`, first)
	f.add(f.other, "GPX", at("2026-05-15T07:00:00Z"), 52, 30, 5, 10)
	r := f.owner.Get(points + "/exports").Want(200)
	want := "timestamp,latitude,longitude,accuracy,battery,velocity(km/h),altitude,sourceType,telemetry\n" +
		`2026-05-15T07:00:00.500Z,50.0,30.123456,5.0,80.0,10.0,1.0E-4,GPX,"{""a"":""x,y"",""b"":1}"` + "\n" +
		"2026-05-15T07:00:00.500Z,51.0,30.0,,,0.0,,OWNTRACKS,\n"
	if string(r.Body) != want {
		t.Errorf("got\n%s\nwant\n%s", r.Body, want)
	}
	if r.Header.Get("Content-Type") != "text/csv; charset=utf-8" || r.Header.Get("Content-Disposition") != `attachment; filename="gps-points-export-all.csv"` {
		t.Errorf("got %v", r.Header)
	}
	f.owner.Patch("/users/me", M{"uiPreferences": M{"distanceUnit": "MILES"}}).Want(200)
	if text := string(f.owner.Get(fmt.Sprintf("%s/exports?ids=%d&sourceTypes=OWNTRACKS", points, first)).Want(200).Body); !strings.Contains(text, "velocity(mph)") || !strings.Contains(text, ",6.21371,") ||
		strings.Contains(text, "OWNTRACKS") {
		t.Errorf("got %s", text) // IDs win over other filters
	}
	f.owner.Get(points+"/exports?ids=1,x").WantProblem(400, "INVALID_GPS_QUERY")
}

func TestExportOfManyPointsIsComplete(t *testing.T) {
	f := start(t)
	f.Exec(`INSERT INTO gps_points (user_id, coordinates, timestamp, source_type, created_at)
		SELECT $1, st_setsrid(st_makepoint(n * 0.0001, 50), 4326), '2026-01-01'::timestamptz + n / 7 * interval '1 second', 'GPX', now() FROM generate_series(1, 25000) n`, f.owner.ID)
	lines := strings.Split(strings.TrimSpace(string(f.owner.Get(points+"/exports").Want(200).Body)), "\n")
	distinct := map[string]bool{}
	for _, line := range lines {
		distinct[line] = true
	}
	if len(lines) != 25001 || len(distinct) != 25001 {
		t.Errorf("%d lines, %d of them different", len(lines), len(distinct))
	}
}

type changed struct {
	Point                                                   point
	UpdatedCount, DeletedCount                              int
	TimelineJobID                                           *string
	TimelineRegenerationScheduled, CoverageRebuildScheduled bool
}

var home, work = testkit.Place{Lat: 49.8420, Lon: 24.0310}, testkit.Place{Lat: 49.8350, Lon: 24.0750}

// record gives the owner a morning at home and one at work, with a timeline.
func (f fixture) record() {
	f.t.Helper()
	f.owner.Record(new(testkit.Track).Stay(home, at("2026-05-15T06:00:00Z"), at("2026-05-15T08:00:00Z")).
		Drive(home, work, at("2026-05-15T08:01:00Z"), at("2026-05-15T08:20:00Z")).Stay(work, at("2026-05-15T08:21:00Z"), at("2026-05-15T10:00:00Z")))
	f.owner.Rebuild()
}

func (f fixture) idAt(moment string) int64 {
	f.t.Helper()
	return testkit.Value[int64](f.Backend, `SELECT id FROM gps_points WHERE user_id = $1 AND timestamp = $2`, f.owner.ID, at(moment))
}

func TestCorrectingAPoint(t *testing.T) {
	f := start(t)
	f.record()
	id := f.idAt("2026-05-15T08:10:00Z")
	path := fmt.Sprintf("%s/%d", points, id)
	c := testkit.JSON[changed](f.owner.Put(path, M{"coordinates": M{"lat": 49.9, "lng": 24.5}, "velocity": 12, "accuracy": 3}).Want(200))
	if c.Point.ID != id || c.Point.Coordinates.Lat != 49.9 || *c.Point.Velocity != 12 || *c.Point.Accuracy != 3 || !c.TimelineRegenerationScheduled || c.TimelineJobID == nil {
		t.Errorf("got %+v", c)
	}
	f.owner.WaitForRebuild()
	f.owner.WantAsRebuilt()
	if c := testkit.JSON[changed](f.owner.Put(path, M{"coordinates": M{"lat": 49.9, "lng": 24.5}}).Want(200)); c.Point.Velocity != nil {
		t.Error("a value that is left out is removed")
	}

	stranger := f.add(f.other, "GPX", at("2026-05-15T08:10:00Z"), 50, 30, 5, 1)
	f.owner.Put(fmt.Sprintf("%s/%d", points, stranger), M{"coordinates": M{"lat": 1, "lng": 1}}).WantProblem(403, "GPS_POINT_ACCESS_DENIED")
	f.owner.Put(points+"/999999999", M{"coordinates": M{"lat": 1, "lng": 1}}).WantProblem(404, "GPS_POINT_NOT_FOUND")
	for _, body := range []M{{}, {"coordinates": M{"lat": 91, "lng": 0}}, {"coordinates": M{"lat": 1}}, {"coordinates": M{"lat": 1, "lng": 1}, "velocity": -1}} {
		if v := f.owner.Put(path, body).WantProblem(400, "VALIDATION_FAILED")["violations"].([]any); len(v) != 1 {
			t.Errorf("%v: got %v", body, v)
		}
	}
	twin := f.add(f.owner, "GPX", at("2026-05-15T08:10:00Z"), 10, 10, 5, 1)
	f.owner.Put(fmt.Sprintf("%s/%d", points, twin), M{"coordinates": M{"lat": 49.9, "lng": 24.5}}).WantProblem(409, "GPS_POINT_DUPLICATE")
}

func TestCorrectingSeveralPoints(t *testing.T) {
	f := start(t)
	f.record()
	a, b := f.idAt("2026-05-15T08:10:00Z"), f.idAt("2026-05-15T08:11:00Z")
	stranger := f.add(f.other, "GPX", at("2026-05-15T08:10:00Z"), 50, 30, 5, 1)
	edit := func(id any, lat float64) M { return M{"id": id, "coordinates": M{"lat": lat, "lng": 24.5}} }
	put := func(edits ...M) *testkit.Response { return f.owner.Put(points+"/bulk", M{"edits": edits}) }
	if c := testkit.JSON[changed](put(edit(b, 49.8), edit(a, 49.9)).Want(200)); c.UpdatedCount != 2 || !c.TimelineRegenerationScheduled {
		t.Errorf("got %+v", c)
	}
	f.owner.WaitForRebuild()
	f.owner.WantAsRebuilt()
	before := f.owner.Timeline()
	put(edit(a, 1), edit(a, 2)).WantProblem(400, "INVALID_GPS_POINT_EDIT")
	put(edit(a, 1), edit(stranger, 2)).WantProblem(403, "GPS_POINT_ACCESS_DENIED")
	put(edit(a, 1), edit(999999999, 2)).WantProblem(404, "GPS_POINT_NOT_FOUND")
	put().WantProblem(400, "VALIDATION_FAILED")
	put(slices.Repeat([]M{edit(a, 1)}, 1001)...).WantProblem(400, "VALIDATION_FAILED")
	if v := put(edit(a, 1), edit(nil, 91)).WantProblem(400, "VALIDATION_FAILED")["violations"].([]any); len(v) != 2 || !strings.HasPrefix(v[0].(M)["field"].(string), "edits[1].") {
		t.Errorf("got %v", v)
	}
	f.owner.Rebuild()
	if f.owner.Timeline() != before {
		t.Error("a request that failed has changed points")
	}
}

func TestDeletingPoints(t *testing.T) {
	f := start(t)
	f.record()
	stranger := f.add(f.other, "GPX", at("2026-05-15T08:10:00Z"), 50, 30, 5, 1)
	a, b, c := f.idAt("2026-05-15T08:10:00Z"), f.idAt("2026-05-15T08:11:00Z"), f.idAt("2026-05-15T08:12:00Z")
	path := fmt.Sprintf("%s/%d", points, a)
	if d := testkit.JSON[changed](f.owner.Delete(path).Want(200)); d.DeletedCount != 1 || !d.TimelineRegenerationScheduled || d.TimelineJobID == nil {
		t.Errorf("got %+v", d)
	}
	f.owner.Delete(path).WantProblem(404, "GPS_POINT_NOT_FOUND")
	f.owner.Delete(fmt.Sprintf("%s/%d", points, stranger)).WantProblem(403, "GPS_POINT_ACCESS_DENIED")
	several := func(ids ...int64) *testkit.Response { return f.owner.Post(points+"/bulk", M{"gpsPointIds": ids}) }
	several(b, stranger).WantProblem(403, "GPS_POINT_ACCESS_DENIED")
	several().WantProblem(400, "VALIDATION_FAILED")
	if d := testkit.JSON[changed](several(b, c, 999999999).Want(200)); d.DeletedCount != 2 {
		t.Errorf("got %+v", d)
	}
	if d := testkit.JSON[changed](several(b).Want(200)); d.DeletedCount != 0 || d.TimelineRegenerationScheduled || d.TimelineJobID != nil {
		t.Errorf("got %+v", d)
	}
	f.owner.WaitForRebuild()
	f.owner.WantAsRebuilt()
}

func TestDeletingThePointsOfASource(t *testing.T) {
	f := start(t)
	f.record()
	f.owner.Rebuild()
	before := f.owner.Timeline()
	for minute := range 60 {
		f.add(f.owner, "GPX", at("2026-05-15T06:00:30Z").Add(time.Duration(minute)*time.Minute), 48, 2, 5, 1)
	}
	stranger := f.add(f.other, "GPX", at("2026-05-15T06:00:30Z"), 48, 2, 5, 1)
	if d := testkit.JSON[changed](f.owner.Delete(points + "/sources/gpx").Want(200)); d.DeletedCount != 60 || !d.TimelineRegenerationScheduled {
		t.Errorf("got %+v", d)
	}
	f.owner.WaitForRebuild()
	if after := f.owner.Timeline(); after != before {
		t.Errorf("got\n%s\nwant\n%s", after, before)
	}
	if d := testkit.JSON[changed](f.owner.Delete(points + "/sources/GPX").Want(200)); d.DeletedCount != 0 || d.TimelineRegenerationScheduled {
		t.Errorf("got %+v", d)
	}
	f.owner.Delete(points+"/sources/PIGEON").WantProblem(400, "INVALID_GPS_SOURCE")
	f.other.Get(fmt.Sprintf("%s/%d/location", points, stranger)).Want(200)
}

func TestDeletingEverything(t *testing.T) {
	f := start(t)
	f.record()
	f.add(f.other, "GPX", at("2026-05-15T08:10:00Z"), 50, 30, 5, 1)
	f.owner.Delete(points).Want(204)
	if f.owner.Timeline() != "" || f.owner.PendingRebuild() != nil {
		t.Errorf("left: %s", f.owner.Timeline())
	}
	if n := testkit.JSON[page](f.owner.Get(points)).TotalElements; n != 0 {
		t.Errorf("%d points left", n)
	}
	if n := testkit.JSON[page](f.other.Get(points)).TotalElements; n != 1 {
		t.Error("the points of somebody else are gone")
	}
}

// An edit changes the points before it asks for a rebuild. Whoever deletes everything must take the same way, or the two wait for each other.
func TestDeletingEverythingWaitsForAnEdit(t *testing.T) {
	f := start(t)
	seven, _, _, _ := f.day()
	if err := generation.Request(t.Context(), f.DB, f.owner.ID, at("2026-05-15T07:00:00Z")); err != nil {
		t.Fatal(err)
	}
	done := make(chan *testkit.Response, 1)
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		if _, err := tx.Exec(t.Context(), `UPDATE gps_points SET accuracy = 6 WHERE id = $1`, seven); err != nil {
			return err
		}
		go func() { done <- f.owner.Delete(points) }()
		f.WaitUntilBlocked(tx)
		return generation.Request(t.Context(), tx, f.owner.ID, at("2026-05-15T07:00:00Z"))
	})
	if r := <-done; err != nil || r.Status >= 300 {
		t.Fatalf("the edit: %v, deleting: %d %s", err, r.Status, r.Body)
	}
	if n := testkit.Value[int](f.Backend, `SELECT (SELECT count(*) FROM gps_points WHERE user_id = $1)::int + (SELECT count(*) FROM timeline_rebuild_requests WHERE user_id = $1)::int`, f.owner.ID); n != 0 {
		t.Errorf("%d points and requests are left", n)
	}
}
