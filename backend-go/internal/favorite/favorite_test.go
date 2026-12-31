package favorite_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

// fixture is a backend with two users.
type fixture struct {
	*testkit.Backend
	t            *testing.T
	owner, other *testkit.User
}

func start(t *testing.T) fixture {
	t.Parallel()
	b := testkit.Start(t)
	return fixture{b, t, b.User("owner"), b.User("other")}
}

func point(name string) M { return M{"name": name, "lat": 50.45, "lon": 30.52} }

func area(name string) M {
	return M{"name": name, "northEastLat": 50.50, "northEastLon": 30.60, "southWestLat": 50.40, "southWestLon": 30.40}
}

func with(object M, name string, value any) M { object[name] = value; return object }

func polygon(ring ...[2]float64) M { return M{"type": "Polygon", "coordinates": [][][2]float64{ring}} }

func lShape() M {
	return polygon([2]float64{30, 50}, [2]float64{30.03, 50}, [2]float64{30.03, 50.01}, [2]float64{30.01, 50.01},
		[2]float64{30.01, 50.03}, [2]float64{30, 50.03}, [2]float64{30, 50})
}

// favorite is an entry in the list of favorites.
type favorite struct {
	ID              int64
	Name            string
	City, Country   *string
	ValidFrom       *time.Time
	ValidUntil      *time.Time
	HistoryID       uuid.UUID
	HistoryRevision int64
	Status          string
	PredecessorID   *int64
	SuccessorID     *int64
	Latitude        float64
	Longitude       float64
	Geometry        M
}

type favorites struct{ Points, Areas []favorite }

func list(u *testkit.User) favorites {
	return testkit.JSON[favorites](u.Get("/favorites").Want(200))
}

func names(u *testkit.User) (names []string) {
	all := list(u)
	for _, f := range slices.Concat(all.Points, all.Areas) {
		names = append(names, f.Name)
	}
	return names
}

func (f fixture) byID(id int64) favorite {
	f.t.Helper()
	all := list(f.owner)
	both := slices.Concat(all.Points, all.Areas)
	i := slices.IndexFunc(both, func(f favorite) bool { return f.ID == id })
	if i < 0 {
		f.t.Fatalf("favorite %d is not in the list", id)
	}
	return both[i]
}

func (f fixture) revision(id int64) int64 { f.t.Helper(); return f.byID(id).HistoryRevision }

func (f fixture) revisions(id int64) M {
	f.t.Helper()
	v := f.byID(id)
	return M{v.HistoryID.String(): v.HistoryRevision}
}

func (f fixture) wantNames(want ...string) {
	f.t.Helper()
	if got := names(f.owner); !slices.Equal(got, want) {
		f.t.Errorf("got favorites %q, want %q", got, want)
	}
}

// result is what every change returns.
type result struct {
	JobID       *uuid.UUID
	RebuildFrom *time.Time
	Queued      bool
	FavoriteID  int64
	Histories   []struct {
		Revision int64
		Versions []struct{ Name string }
		Gaps     []struct{ From, Until time.Time }
	}
}

func changed(r *testkit.Response) result { return testkit.JSON[result](r.Want(200)) }

// rebuilds checks that a change has started a rebuild from a moment on.
func (f fixture) rebuilds(r result, from time.Time) {
	f.t.Helper()
	if r.JobID == nil || r.RebuildFrom == nil || !r.RebuildFrom.Equal(from) {
		f.t.Errorf("got job %v from %v, want one from %v", r.JobID, r.RebuildFrom, from)
	}
}

func (f fixture) rebuildsNothing(r result) {
	f.t.Helper()
	if r.JobID != nil || r.RebuildFrom != nil {
		f.t.Errorf("the timeline is rebuilt from %v without need", r.RebuildFrom)
	}
}

func (f fixture) addPoint(u *testkit.User, name string) int64 {
	f.t.Helper()
	return testkit.JSON[result](u.Post("/favorites/points", point(name)).Want(201)).FavoriteID
}

func (f fixture) addArea(u *testkit.User, name string) int64 {
	f.t.Helper()
	return testkit.JSON[result](u.Post("/favorites/areas", area(name)).Want(201)).FavoriteID
}

func path(id int64, action string) string { return fmt.Sprintf("/favorites/%d%s", id, action) }

var epoch = time.Unix(0, 0)

func TestListShowsOnlyOwnFavorites(t *testing.T) {
	f := start(t)
	f.addPoint(f.other, "private")
	f.addPoint(f.owner, "point")
	f.addArea(f.owner, "area")
	f.wantNames("point", "area")
	if p := list(f.owner).Points[0]; *p.City != "Kyiv" || *p.Country != "Ukraine" || p.Status != "ACTIVE" || p.Latitude != 50.45 || p.Longitude != 30.52 {
		t.Errorf("got %+v", p)
	}
}

func TestPolygonIsKeptAndOnlyAnotherShapeRebuilds(t *testing.T) {
	f := start(t)
	id := testkit.JSON[result](f.owner.Post("/favorites/areas", M{"name": "Polygon", "geometry": lShape()}).Want(201)).FavoriteID
	sameShape := func(want M) {
		t.Helper()
		if got := f.byID(id).Geometry; !reflect.DeepEqual(got["coordinates"], normalized(want)) {
			t.Errorf("got %v", got)
		}
	}
	sameShape(lShape())

	f.rebuildsNothing(changed(f.owner.Put(path(id, ""), M{"name": "Renamed"})))
	sameShape(lShape())
	f.rebuildsNothing(changed(f.owner.Put(path(id, ""), M{"name": "Renamed", "geometry": lShape()})))

	ring := lShape()["coordinates"].([][][2]float64)[0]
	slices.Reverse(ring)
	f.rebuildsNothing(changed(f.owner.Put(path(id, ""), M{"name": "Renamed", "geometry": polygon(ring...)})))

	other := polygon([2]float64{30, 50}, [2]float64{30.03, 50}, [2]float64{30.03, 50.02}, [2]float64{30.02, 50.02},
		[2]float64{30.02, 50.03}, [2]float64{30, 50.03}, [2]float64{30, 50})
	f.rebuilds(changed(f.owner.Put(path(id, ""), M{"name": "Renamed", "geometry": other})), epoch)
	f.other.Put(path(id, ""), M{"name": "Stolen", "geometry": other}).WantProblem(403, "FAVORITE_ACCESS_DENIED")
	f.rebuilds(changed(f.owner.Delete(path(id, ""))), epoch)
	f.wantNames()
}

// normalized is the shape as it is decoded from JSON.
func normalized(polygon M) any {
	var ring []any
	for _, p := range polygon["coordinates"].([][][2]float64)[0] {
		ring = append(ring, []any{p[0], p[1]})
	}
	return []any{ring}
}

func TestMoreVerticesOnTheSameEdgesDoNotRebuild(t *testing.T) {
	f := start(t)
	id := f.addArea(f.owner, "Rectangle")
	refined := polygon([2]float64{30.40, 50.40}, [2]float64{30.50, 50.40}, [2]float64{30.60, 50.40}, [2]float64{30.60, 50.50},
		[2]float64{30.40, 50.50}, [2]float64{30.40, 50.40})
	f.rebuildsNothing(changed(f.owner.Put(path(id, ""), M{"name": "Rectangle", "geometry": refined})))
	if got := f.byID(id).Geometry["coordinates"]; !reflect.DeepEqual(got, normalized(refined)) {
		t.Errorf("got %v", got)
	}
}

func TestMovingAPointRebuilds(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	f.rebuildsNothing(changed(f.owner.Put(path(id, ""), M{"name": "Point", "latitude": 50.45, "longitude": 30.52})))
	f.rebuilds(changed(f.owner.Put(path(id, ""), M{"name": "Point", "latitude": 50.46, "longitude": 30.52})), epoch)
	f.owner.Put(path(id, ""), M{"name": "Point", "latitude": 50.46}).WantProblem(400, "INVALID_FAVORITE")
	if got := f.byID(id).Latitude; got != 50.46 {
		t.Errorf("got latitude %v", got)
	}
}

func TestSplitChangesAFavoriteFromADate(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Dark Horse Coffee")
	from := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)

	f.other.Post(path(id, "/split"), M{"effectiveFrom": from, "name": "Stolen", "expectedRevision": 0}).WantProblem(403, "FAVORITE_ACCESS_DENIED")
	f.owner.Post(path(id, "/split"), M{"name": "No date", "expectedRevision": 0}).WantProblem(400, "VALIDATION_FAILED")

	r := changed(f.owner.Post(path(id, "/split"), M{"effectiveFrom": from, "name": "Vanilla Hair & Beauty", "expectedRevision": f.revision(id)}))
	f.rebuilds(r, from)
	if v := r.Histories[0].Versions; len(v) != 2 || v[0].Name != "Dark Horse Coffee" || v[1].Name != "Vanilla Hair & Beauty" {
		t.Errorf("got versions %v", v)
	}
	before, after := f.byID(id), f.byID(r.FavoriteID)
	if before.ValidFrom != nil || !before.ValidUntil.Equal(from) || *before.SuccessorID != after.ID || before.HistoryID != after.HistoryID {
		t.Errorf("the old version is %+v", before)
	}
	if !after.ValidFrom.Equal(from) || after.ValidUntil != nil || *after.PredecessorID != before.ID || after.Latitude != before.Latitude {
		t.Errorf("the new version is %+v", after)
	}

	history := "/favorites/histories/" + before.HistoryID.String()
	if v := testkit.JSON[struct{ Versions []M }](f.owner.Get(history).Want(200)).Versions; len(v) != 2 {
		t.Errorf("got history %v", v)
	}
	f.other.Get(history).WantProblem(404, "FAVORITE_NOT_FOUND")

	later := from.AddDate(0, 1, 0)
	f.owner.Post(path(id, "/split"), M{"effectiveFrom": later, "name": "Again", "expectedRevision": f.revision(id)}).
		WantProblem(400, "FAVORITE_PERIOD_INVALID")
	f.owner.Post(path(r.FavoriteID, "/split"), M{"effectiveFrom": later, "name": "Stale", "expectedRevision": 0}).
		WantProblem(409, "FAVORITE_HISTORY_CHANGED")
	f.owner.Post(path(1<<62, "/split"), M{"effectiveFrom": from, "name": "Missing", "expectedRevision": 0}).
		WantProblem(404, "FAVORITE_NOT_FOUND")
}

func TestPeriodsAreEditedAndOrdinaryEditsKeepThem(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Corner Shop")
	day := func(month time.Month) time.Time { return time.Date(2026, month, 1, 0, 0, 0, 0, time.UTC) }
	next := changed(f.owner.Post(path(id, "/split"), M{"effectiveFrom": day(3), "name": "Bakery", "expectedRevision": f.revision(id)})).FavoriteID

	f.owner.Put(path(id, "/period"), M{"validFrom": day(1), "expectedRevision": f.revision(id)}).WantProblem(400, "VALIDATION_FAILED")
	overlap := f.owner.Put(path(id, "/period"), M{"validFrom": nil, "validUntil": day(4), "expectedRevision": f.revision(id)}).
		WantProblem(409, "FAVORITE_PERIOD_CONFLICT")["parameters"].(M)
	if overlap["reason"] != "OVERLAP" || overlap["name"] != "Corner Shop" || overlap["otherName"] != "Bakery" || overlap["validUntil"] != "2026-04-01T00:00:00Z" {
		t.Errorf("got parameters %v", overlap)
	}

	// The date between two versions moves together for both.
	r := changed(f.owner.Post("/favorites/bulk-apply", M{"historyRevisions": f.revisions(id), "operations": []M{
		{"type": "PERIOD", "favoriteId": id, "validFrom": nil, "validUntil": day(2)},
		{"type": "PERIOD", "favoriteId": next, "validFrom": day(2), "validUntil": nil}}}))
	f.rebuilds(r, day(2))

	changed(f.owner.Put(path(id, ""), M{"name": "Old Corner Shop"}))
	if until := f.byID(id).ValidUntil; !until.Equal(day(2)) {
		t.Errorf("renaming has changed the period: %v", until)
	}

	changed(f.owner.Post(path(next, "/undo-change"), M{"expectedRevision": f.revision(id)}))
	f.wantNames("Old Corner Shop")
	if until := f.byID(id).ValidUntil; until != nil {
		t.Errorf("the version before does not apply again: %v", until)
	}

	changed(f.owner.Put(path(id, "/period"), M{"validFrom": nil, "validUntil": day(5), "expectedRevision": f.revision(id)}))
	r = changed(f.owner.Post(path(id, "/resume"), M{"at": day(7), "expectedRevision": f.revision(id)}))
	if gaps := r.Histories[0].Gaps; len(gaps) != 1 || !gaps[0].From.Equal(day(5)) || !gaps[0].Until.Equal(day(7)) {
		t.Errorf("got gaps %v", gaps)
	}

	f.owner.Delete(path(id, "?expectedRevision=0")).WantProblem(409, "FAVORITE_HISTORY_CHANGED")
	changed(f.owner.Delete(path(id, fmt.Sprint("?expectedRevision=", f.revision(id)))))
}

func TestOldRoutesAndOperationsDoNotExist(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Existing")
	body := M{"at": "2026-01-01T00:00:00Z", "expectedRevision": f.revision(id)}
	f.owner.Post(path(id, "/successor"), body).Want(404)
	f.owner.Post(path(id, "/end"), body).Want(404)
	f.owner.Put(path(id, "/boundary"), body).Want(404)
	f.owner.Post("/favorites/bulk-apply", M{"operations": []M{{"type": "SUCCESSOR", "favoriteId": id}}}).Want(400)
}

func TestUpdateDeleteAndCities(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Before")
	changed(f.owner.Put(path(id, ""), M{"name": "After", "city": "Lviv", "country": "Україна"}))
	if v := f.byID(id); v.Name != "After" || *v.City != "Lviv" || *v.Country != "Україна" {
		t.Errorf("got %+v", v)
	}
	f.addPoint(f.owner, "Another")
	got := testkit.JSON[map[string][]string](f.owner.Get("/favorites/distinct-values").Want(200))
	if !slices.Equal(got["cities"], []string{"Kyiv", "Lviv"}) || !slices.Equal(got["countries"], []string{"Ukraine", "Україна"}) {
		t.Errorf("got %v", got)
	}
	f.rebuilds(changed(f.owner.Delete(path(id, ""))), epoch)
	f.wantNames("Another")
}

func TestValidationNamesTheField(t *testing.T) {
	f := start(t)
	p := f.owner.Post("/favorites/points", M{"lat": 50.45, "lon": 30.52}).WantProblem(400, "VALIDATION_FAILED")
	violations := p["violations"].([]any)
	if v := violations[0].(M); len(violations) != 1 || v["field"] != "name" || v["code"] != "NOT_BLANK" || v["in"] != "body" {
		t.Errorf("got %v", violations)
	}
	for problem, body := range map[string]M{
		"name":     point(strings.Repeat("x", 101)),
		"lat":      {"name": "Point", "lat": 90.1, "lon": 0},
		"lon":      {"name": "Point", "lat": 0, "lon": -181},
		"lat, lon": {"name": "Point", "lat": -91, "lon": 200},
	} {
		var fields []string
		for _, v := range f.owner.Post("/favorites/points", body).WantProblem(400, "VALIDATION_FAILED")["violations"].([]any) {
			fields = append(fields, v.(M)["field"].(string))
		}
		if strings.Join(fields, ", ") != problem {
			t.Errorf("got violations of %v, want %s", fields, problem)
		}
	}
	f.owner.Post("/favorites/points", with(with(point("Point"), "validFrom", "2026-02-01T00:00:00Z"), "validUntil", "2026-01-01T00:00:00Z")).
		WantProblem(400, "INVALID_FAVORITE")
	f.wantNames()
}

func TestAreasMustBeSimplePolygons(t *testing.T) {
	f := start(t)
	corner := [2]float64{30, 50}
	for name, geometry := range map[string]M{
		"crossing edges": polygon(corner, [2]float64{31, 51}, [2]float64{30, 51}, [2]float64{31, 50}, corner),
		"open":           polygon(corner, [2]float64{31, 51}, [2]float64{30, 51}, [2]float64{31, 50}),
		"too few":        polygon(corner, [2]float64{31, 51}, corner),
		"no surface":     polygon(corner, [2]float64{31, 51}, [2]float64{32, 52}, corner),
		"twice the same": polygon(corner, corner, [2]float64{31, 51}, [2]float64{30, 51}, corner),
		"out of range":   polygon(corner, [2]float64{31, 91}, [2]float64{30, 51}, corner),
		"around":         polygon([2]float64{-179, 50}, [2]float64{179, 50}, [2]float64{179, 51}, [2]float64{-179, 50}),
		"not a polygon":  {"type": "Point", "coordinates": []any{}},
	} {
		if r := f.owner.Post("/favorites/areas", M{"name": name, "geometry": geometry}); r.Status != 400 {
			t.Errorf("%s: got status %d", name, r.Status)
		}
	}
	f.owner.Post("/favorites/areas", with(area("Both"), "geometry", lShape())).Want(400)
	f.owner.Post("/favorites/areas", with(area("Upside down"), "northEastLat", 50.3)).Want(400)
	f.wantNames()
}

func TestAPointHasNoShape(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	f.owner.Put(path(id, ""), area("Still a point")).WantProblem(400, "INVALID_FAVORITE")
	id = f.addArea(f.owner, "Area")
	f.owner.Put(path(id, ""), M{"name": "Still an area", "latitude": 50, "longitude": 30}).WantProblem(400, "INVALID_FAVORITE")
	f.wantNames("Point", "Area")
}

func TestOthersCannotChangeAFavorite(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.other, "Private")
	f.owner.Put(path(id, ""), M{"name": "Mine"}).WantProblem(403, "FAVORITE_ACCESS_DENIED")
	f.owner.Delete(path(id, "")).WantProblem(403, "FAVORITE_ACCESS_DENIED")
	f.owner.Delete(path(999999, "")).WantProblem(404, "FAVORITE_NOT_FOUND")
	f.owner.Delete("/favorites/abc").WantProblem(404, "NOT_FOUND")
}

func TestAPITokensNeedTheRightScope(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	reader, writer := f.owner.WithAPIToken("read"), f.owner.WithAPIToken("write")
	reader.Get("/favorites").Want(200)
	p := reader.Delete(path(id, "")).WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")
	if p["requiredScope"] != "write" {
		t.Errorf("got %v", p)
	}
	writer.Get("/favorites").WantProblem(403, "API_TOKEN_SCOPE_REQUIRED")
	writer.Put(path(id, ""), M{"name": "Renamed"}).Want(200)
	f.owner.WithAPIToken("all").Delete(path(id, "")).Want(200)
	f.Anonymous().Get("/favorites").WantProblem(401, "AUTHENTICATION_REQUIRED")
}

func TestAFavoriteIsSavedWhenItsCityIsUnknown(t *testing.T) {
	f := start(t)
	f.Geocoder.Break()
	if v := f.byID(f.addPoint(f.owner, "Point")); v.City != nil || v.Country != nil {
		t.Errorf("got %+v", v)
	}
}

func TestCitiesFollowTheRulesOfTheUser(t *testing.T) {
	f := start(t)
	f.Exec(`INSERT INTO user_location_normalization_rules (user_id, rule_type, source_city, source_city_norm, target_city)
		VALUES ($1, 'CITY', 'KYIV', 'kyiv', 'Київ')`, f.owner.ID)
	if v := f.byID(f.addPoint(f.owner, "Point")); *v.City != "Київ" || *v.Country != "Ukraine" {
		t.Errorf("got %s, %s", *v.City, *v.Country)
	}
}

func TestTimesAreInUTC(t *testing.T) {
	f := start(t)
	body := with(point("Point"), "validFrom", "2026-02-01T00:00:00+02:00")
	if r := f.owner.Post("/favorites/points", body).Want(201); !strings.Contains(string(r.Body), `"validFrom":"2026-01-31T22:00:00Z"`) {
		t.Errorf("got %s", r.Body)
	}
}
