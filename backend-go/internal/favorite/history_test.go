package favorite_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// A day with two visits to a café, from 8:00 and from 13:21, and the rest at home.
var (
	cafe = testkit.Place{Lat: 49.8350, Lon: 24.0750}
	home = testkit.Place{Lat: 49.8420, Lon: 24.0310}
	noon = at("12:00")
)

func at(hour string) time.Time {
	t, err := time.Parse(time.RFC3339, "2026-09-08T"+hour+":00Z")
	if err != nil {
		panic(err)
	}
	return t
}

func day() *testkit.Track {
	return new(testkit.Track).
		Stay(cafe, at("08:00"), at("09:00")).Drive(cafe, home, at("09:01"), at("09:20")).
		Stay(home, at("09:21"), at("13:00")).Drive(home, cafe, at("13:01"), at("13:20")).
		Stay(cafe, at("13:21"), at("14:30")).Drive(cafe, home, at("14:31"), at("14:50")).
		Stay(home, at("14:51"), at("16:00"))
}

// startAtCafe is a backend where the owner has recorded that day and has the café as a favorite.
func startAtCafe(t *testing.T) (f fixture, cafeID int64) {
	f = start(t)
	f.owner.Record(day())
	cafeID = testkit.JSON[result](f.owner.Post("/favorites/points", M{"name": "Dark Horse Coffee", "lat": cafe.Lat, "lon": cafe.Lon}).Want(201)).FavoriteID
	f.owner.WaitForRebuild()
	return f, cafeID
}

// do changes the history of a favorite and returns the favorite that was created or changed.
func (f fixture) do(id int64, action string, body M) int64 {
	f.t.Helper()
	body["expectedRevision"] = f.revision(id)
	return changed(f.owner.Post(path(id, action), body)).FavoriteID
}

func (f fixture) split(id int64, from time.Time, name string) int64 {
	f.t.Helper()
	return f.do(id, "/split", M{"effectiveFrom": from, "name": name})
}

func (f fixture) setPeriod(id int64, from, until *time.Time) {
	f.t.Helper()
	changed(f.owner.Put(path(id, "/period"), M{"validFrom": from, "validUntil": until, "expectedRevision": f.revision(id)}))
}

func (f fixture) wantPeriod(id int64, from, until *time.Time) {
	f.t.Helper()
	same := func(a, b *time.Time) bool { return a == b || a != nil && b != nil && a.Equal(*b) }
	if v := f.byID(id); !same(v.ValidFrom, from) || !same(v.ValidUntil, until) {
		f.t.Errorf("%s applies from %v until %v, want %v until %v", v.Name, v.ValidFrom, v.ValidUntil, from, until)
	}
}

func (f fixture) wantStay(start time.Time, name string) {
	f.t.Helper()
	if got := f.owner.StayAt(start).Name; got != name {
		f.t.Errorf("the stay at %v is called %q, want %q", start, got, name)
	}
}

func (f fixture) setPlace(stay testkit.Stay, place M) (group string) {
	f.t.Helper()
	body := M{"op": "SET_PLACE", "anchorStart": stay.Start, "anchorEnd": stay.Start.Add(stay.Duration), "payload": place}
	return testkit.JSON[struct{ GroupID string }](f.owner.Post("/timeline/corrections", body).Want(200)).GroupID
}

func TestSplitNamesOnlyTheVisitsFromThenOn(t *testing.T) {
	f, id := startAtCafe(t)
	next := f.split(id, noon, "Vanilla Hair & Beauty")
	f.owner.WaitForRebuild()
	for range 2 { // the second time after a rebuild of everything
		f.wantStay(at("08:00"), "Dark Horse Coffee")
		f.wantStay(at("13:21"), "Vanilla Hair & Beauty")
		if before, after := f.owner.StayAt(at("08:00")).FavoriteID, f.owner.StayAt(at("13:21")).FavoriteID; *before != id || *after != next {
			t.Errorf("the stays are at %d and %d, want %d and %d", *before, *after, id, next)
		}
		f.owner.WantAsRebuilt()
	}
	f.owner.Post(path(next, "/split"), M{"effectiveFrom": noon, "name": "Same moment", "expectedRevision": f.revision(next)}).
		WantProblem(400, "FAVORITE_PERIOD_INVALID")
}

func (f fixture) stayNames() (names []string) {
	for _, s := range f.owner.Stays() {
		names = append(names, s.Name)
	}
	return names
}

func TestVisitDuringTheChangeKeepsTheNameItBeganWith(t *testing.T) {
	f := start(t)
	f.owner.Record(new(testkit.Track).Stay(cafe, at("11:00"), at("13:00")).Drive(cafe, home, at("13:01"), at("13:20")).Stay(home, at("13:21"), at("14:00")))
	id := testkit.JSON[result](f.owner.Post("/favorites/points", M{"name": "Dark Horse Coffee", "lat": cafe.Lat, "lon": cafe.Lon}).Want(201)).FavoriteID
	f.split(id, noon, "Vanilla Hair & Beauty")
	f.owner.WaitForRebuild()
	if got := f.stayNames(); !slices.Equal(got, []string{"Dark Horse Coffee", "Kyiv, Ukraine"}) {
		t.Errorf("got stays %q", got)
	}
	f.owner.WantAsRebuilt()
}

// The office and the laboratory are 200 meters apart, so they are one visit only because both are on the campus.
func TestWalkingInsideAnAreaThatChangesIsOneVisit(t *testing.T) {
	f := start(t)
	office, laboratory := cafe, testkit.Place{Lat: cafe.Lat, Lon: 24.0778}
	f.owner.Record(new(testkit.Track).Stay(office, at("11:00"), at("11:55")).Stay(laboratory, at("12:00"), at("13:00")).
		Drive(laboratory, home, at("13:01"), at("13:20")).Stay(home, at("13:21"), at("14:00")))
	const lat, lon = 400 / 111_320.0, 400 / 71_800.0 // 400 meters
	campus := testkit.JSON[result](f.owner.Post("/favorites/areas", M{"name": "Campus", "northEastLat": office.Lat + lat, "northEastLon": office.Lon + lon,
		"southWestLat": office.Lat - lat, "southWestLon": office.Lon - lon}).Want(201)).FavoriteID
	f.owner.WaitForRebuild()
	want := []string{"Campus", "Kyiv, Ukraine"}
	if got := f.stayNames(); !slices.Equal(got, want) {
		t.Fatalf("got stays %q", got)
	}
	f.split(campus, at("11:58"), "New campus")
	f.owner.WaitForRebuild()
	if got := f.stayNames(); !slices.Equal(got, want) {
		t.Errorf("got stays %q", got)
	}
	f.owner.WantAsRebuilt()
}

// The third stay is in the corner that the area leaves out, though inside its bounds.
func TestStaysBelongToTheShapeOfAnAreaNotToItsBounds(t *testing.T) {
	f := start(t)
	id := testkit.JSON[result](f.owner.Post("/favorites/areas", M{"name": "L", "geometry": lShape()}).Want(201)).FavoriteID
	f.owner.WaitForRebuild()
	f.owner.Record(new(testkit.Track).
		StayEvery(time.Minute, testkit.Place{Lat: 50.005, Lon: 30.025}, at("08:00"), at("08:09")).
		StayEvery(time.Minute, testkit.Place{Lat: 50.025, Lon: 30.005}, at("08:10"), at("08:19")).
		StayEvery(time.Minute, testkit.Place{Lat: 50.02, Lon: 30.02}, at("08:20"), at("08:39")))
	f.owner.Update()
	stays := f.owner.Stays()
	if len(stays) != 2 || stays[0].FavoriteID == nil || *stays[0].FavoriteID != id || stays[0].Duration < 19*time.Minute || stays[1].FavoriteID != nil {
		t.Errorf("got stays %+v", stays)
	}
	f.owner.WantAsRebuilt()
}

func TestNameOfOneVisitSurvivesRenamingThePlace(t *testing.T) {
	f, id := startAtCafe(t)
	group := f.setPlace(f.owner.StayAt(at("08:00")), M{"favoriteId": id, "locationName": "Birthday at Dark Horse", "locationNameCustom": true})
	f.owner.WaitForRebuild()
	f.wantStay(at("08:00"), "Birthday at Dark Horse")
	if got := f.owner.StayAt(at("08:00")).FavoriteID; got == nil || *got != id {
		t.Errorf("the stay is at favorite %v", got)
	}

	f.rebuildsNothing(changed(f.owner.Put(path(id, ""), M{"name": "Dark Horse Café"})))
	f.wantStay(at("08:00"), "Birthday at Dark Horse")
	f.wantStay(at("13:21"), "Dark Horse Café")
	f.owner.WantAsRebuilt()

	f.owner.Post("/timeline/corrections/"+group+"/undo", nil).Want(200)
	f.owner.WaitForRebuild()
	f.wantStay(at("08:00"), "Dark Horse Café")
}

func TestRenamingOneVersionLeavesVisitsOfOthersAlone(t *testing.T) {
	f, id := startAtCafe(t)
	next := f.split(id, noon, "Vanilla Hair & Beauty")
	f.owner.WaitForRebuild()
	// xmin changes whenever a row is written, even with the same values.
	written := func() string {
		return testkit.Value[string](f.Backend, `SELECT xmin::text FROM timeline_stays WHERE id = $1`, f.owner.StayAt(at("08:00")).ID)
	}
	before := written()
	changed(f.owner.Put(path(next, ""), M{"name": "Vanilla Beauty"}))
	f.wantStay(at("13:21"), "Vanilla Beauty")
	f.wantStay(at("08:00"), "Dark Horse Coffee")
	if written() != before {
		t.Error("the stay at the other version was written")
	}
}

func TestDeletingAVersionRebuildsFromTheFirstCorrectionThatChoseIt(t *testing.T) {
	f, id := startAtCafe(t)
	next := f.split(id, noon, "Vanilla Hair & Beauty")
	f.owner.WaitForRebuild()
	// The morning visit gets the salon, which applies only from noon on.
	f.setPlace(f.owner.StayAt(at("08:00")), M{"favoriteId": next})
	f.owner.WaitForRebuild()
	if got := f.owner.StayAt(at("08:00")).FavoriteID; got == nil || *got != next {
		t.Fatalf("the stay is at favorite %v", got)
	}
	r := changed(f.owner.Delete(path(next, "")))
	if r.RebuildFrom == nil || r.RebuildFrom.After(at("08:00")) {
		t.Errorf("rebuilt from %v", r.RebuildFrom)
	}
	f.owner.WaitForRebuild()
	f.owner.StayAt(at("08:00"))
	f.owner.StayAt(at("13:21"))
	f.owner.WantAsRebuilt()
}

func TestBatchOfOperationsCountsAsOneChange(t *testing.T) {
	f, id := startAtCafe(t)
	revision := f.revision(id)
	split := func(from, name string) M { return M{"type": "SPLIT", "favoriteId": id, "at": at(from), "name": name} }

	// The second date is outside of the period that the first one leaves.
	p := f.owner.Post(apply, M{"historyRevisions": f.revisions(id), "operations": []M{split("12:00", "Vanilla"), split("13:00", "Too late")}}).
		WantProblem(400, "FAVORITE_PERIOD_INVALID")
	if p["parameters"].(M)["operationIndex"] != 1.0 {
		t.Errorf("got parameters %v", p["parameters"])
	}
	f.wantNames("Dark Horse Coffee")
	f.wantPeriod(id, nil, nil)
	if got := f.revision(id); got != revision {
		t.Errorf("got revision %d, want %d", got, revision)
	}

	r := changed(f.owner.Post(apply, M{"historyRevisions": f.revisions(id), "operations": []M{split("12:00", "Vanilla"), split("10:00", "Roastery")}}))
	f.rebuilds(r, at("10:00"))
	f.wantNames("Dark Horse Coffee", "Roastery", "Vanilla")
	f.wantPeriod(id, nil, new(at("10:00")))
	if got := f.revision(id); got != revision+1 {
		t.Errorf("got revision %d, want %d", got, revision+1)
	}
}

func TestDatabaseRefusesOverlappingPeriods(t *testing.T) {
	f, id := startAtCafe(t)
	f.split(id, noon, "Next")
	_, err := f.DB.Exec(t.Context(), `UPDATE favorite_locations SET valid_until = NULL WHERE id = $1`, id)
	if err == nil || !strings.Contains(err.Error(), "excl_favorite_locations_history_periods") {
		t.Errorf("got error %v", err)
	}
	f.wantPeriod(id, nil, &noon)
}

func TestHistoryBeginsAndEndsWithItsVersions(t *testing.T) {
	f := start(t)
	id := testkit.Value[int64](f.Backend, `INSERT INTO favorite_locations (user_id, name, type, geometry)
		VALUES ($1, 'Raw', 'POINT', st_setsrid(st_makepoint(24, 49), 4326)) RETURNING id`, f.owner.ID)
	history := f.byID(id).HistoryID
	r := changed(f.owner.Delete(path(id, "")))
	if len(r.Histories) != 1 || len(r.Histories[0].Versions) != 0 {
		t.Errorf("got %+v", r.Histories)
	}
	if testkit.Value[bool](f.Backend, `SELECT EXISTS (SELECT 1 FROM favorite_history WHERE id = $1)`, history) {
		t.Error("the history is still there")
	}
}

func TestResumeFillsTheGapUpToTheNextVersion(t *testing.T) {
	f, first := startAtCafe(t)
	next := f.split(first, noon, "Next")
	before := f.revision(first)
	f.owner.Post(path(first, "/resume"), M{"at": noon, "expectedRevision": before}).WantProblem(409, "FAVORITE_PERIOD_CONFLICT")
	f.owner.Post(path(first, "/resume"), M{"at": at("11:00"), "expectedRevision": before}).WantProblem(400, "FAVORITE_PERIOD_INVALID")
	f.owner.Post(path(next, "/resume"), M{"at": noon, "expectedRevision": before}).WantProblem(400, "FAVORITE_PERIOD_INVALID")
	if got := f.revision(first); got != before {
		t.Errorf("got revision %d, want %d", got, before)
	}
	f.setPeriod(next, new(at("14:00")), nil)
	resumed := f.do(first, "/resume", M{"at": at("13:00")})
	f.wantPeriod(first, nil, &noon)
	f.wantPeriod(resumed, new(at("13:00")), new(at("14:00")))
	f.wantPeriod(next, new(at("14:00")), nil)
	f.owner.WaitForRebuild()
	f.owner.WantAsRebuilt()
}

func TestResumeAtTheEndMakesANewVersion(t *testing.T) {
	f, first := startAtCafe(t)
	f.setPeriod(first, nil, &noon)
	resumed := f.do(first, "/resume", M{"at": noon})
	f.wantPeriod(first, nil, &noon)
	f.wantPeriod(resumed, &noon, nil)
	if resumed == first || f.byID(resumed).HistoryID != f.byID(first).HistoryID {
		t.Error("the resumed favorite must be a new version of the same place")
	}
}

func TestUndoKeepsLaterPeriods(t *testing.T) {
	f, first := startAtCafe(t)
	middle := f.split(first, at("10:00"), "Middle")
	last := f.split(middle, noon, "Last")
	f.do(middle, "/undo-change", M{})
	f.wantPeriod(first, nil, &noon)
	f.wantPeriod(last, &noon, nil)
	f.do(last, "/undo-change", M{})
	f.wantPeriod(first, nil, nil)
	f.wantNames("Dark Horse Coffee")
	f.owner.Post(path(first, "/undo-change"), M{"expectedRevision": f.revision(first)}).WantProblem(400, "FAVORITE_PERIOD_INVALID")
	f.owner.WaitForRebuild()
	f.owner.WantAsRebuilt()
}

func TestDeletingAVersionDoesNotExtendOthers(t *testing.T) {
	for removed := range 3 {
		t.Run([]string{"first", "middle", "last"}[removed], func(t *testing.T) {
			f := start(t)
			first := f.addPoint(f.owner, "First")
			middle := f.split(first, at("10:00"), "Middle")
			last := f.split(middle, noon, "Last")
			ids := []int64{first, middle, last}
			changed(f.owner.Delete(path(ids[removed], "")))
			periods := [][2]*time.Time{{nil, new(at("10:00"))}, {new(at("10:00")), &noon}, {&noon, nil}}
			for i, id := range ids {
				if i != removed {
					f.wantPeriod(id, periods[i][0], periods[i][1])
				}
			}
			if got := len(list(f.owner).Points); got != 2 {
				t.Errorf("%d versions are left", got)
			}
		})
	}
}

func TestSplitKeepsTheEndAndTakesANewPosition(t *testing.T) {
	f, first := startAtCafe(t)
	f.setPeriod(first, new(at("08:00")), new(at("16:00")))
	next := f.do(first, "/split", M{"effectiveFrom": noon, "name": "Moved", "city": "City", "country": "Country", "latitude": home.Lat, "longitude": home.Lon})
	f.wantPeriod(next, &noon, new(at("16:00")))
	if v := f.byID(next); v.Longitude != home.Lon || *v.City != "City" {
		t.Errorf("got %+v", v)
	}
	if v := f.byID(first); v.Longitude != cafe.Lon || *v.City != "Kyiv" {
		t.Errorf("got %+v", v)
	}
	f.owner.WaitForRebuild()
	f.wantStay(at("09:21"), "Kyiv, Ukraine")
	f.wantStay(at("14:51"), "Moved")
	f.owner.WantAsRebuilt()
}

func period(id int64, from, until *time.Time) M {
	return M{"type": "PERIOD", "favoriteId": id, "validFrom": from, "validUntil": until}
}

func TestBatchMayOverlapUntilItsEnd(t *testing.T) {
	f, first := startAtCafe(t)
	next := f.split(first, noon, "Next")
	before, one := f.revision(first), at("13:00")
	changed(f.owner.Post(apply, M{"historyRevisions": f.revisions(first), "operations": []M{period(first, nil, &one), period(next, &one, nil)}}))
	f.wantPeriod(first, nil, &one)
	f.wantPeriod(next, &one, nil)

	p := f.owner.Post(apply, M{"historyRevisions": f.revisions(first), "operations": []M{period(first, nil, new(at("14:00")))}}).
		WantProblem(409, "FAVORITE_PERIOD_CONFLICT")
	if p["parameters"].(M)["operationIndex"] != 0.0 {
		t.Errorf("got parameters %v", p["parameters"])
	}
	f.wantPeriod(first, nil, &one)
	if got := f.revision(first); got != before+1 {
		t.Errorf("got revision %d, want %d", got, before+1)
	}
}

func TestBatchMovesAPeriodPastItsNeighbours(t *testing.T) {
	for name, hours := range map[string][2]string{"later": {"13:00", "14:00"}, "earlier": {"08:00", "09:00"}} {
		t.Run(name, func(t *testing.T) {
			f, first := startAtCafe(t)
			middle := f.split(first, at("10:00"), "Middle")
			last := f.split(middle, noon, "Last")
			from, until := at(hours[0]), at(hours[1])
			changed(f.owner.Post(apply, M{"historyRevisions": f.revisions(first), "operations": []M{
				period(middle, &from, &until), period(first, nil, &from), period(last, &until, nil)}}))
			f.wantPeriod(first, nil, &from)
			f.wantPeriod(middle, &from, &until)
			f.wantPeriod(last, &until, nil)
			f.owner.WaitForRebuild()
			f.owner.WantAsRebuilt()
		})
	}
}

func TestBatchCannotUpdateWhatItUndoes(t *testing.T) {
	f, first := startAtCafe(t)
	next := f.split(first, noon, "Next")
	f.owner.Post(apply, M{"historyRevisions": f.revisions(first), "updates": []M{rename(next, "Cannot coexist")},
		"operations": []M{{"type": "UNDO_CHANGE", "favoriteId": next}}}).WantProblem(400, "INVALID_FAVORITE")
	f.wantNames("Dark Horse Coffee", "Next")
	f.wantPeriod(first, nil, &noon)
}

func TestSettingCitiesCountsAsAChange(t *testing.T) {
	f, first := startAtCafe(t)
	next := f.split(first, noon, "Next")
	before := f.revision(first)
	f.owner.Patch("/favorites/bulk-update", M{"favoriteIds": []int64{first, next}, "updateCity": true, "city": "City"}).Want(200)
	if got := f.revision(first); got != before+1 {
		t.Errorf("got revision %d, want %d", got, before+1)
	}
	f.owner.Put(path(next, "/period"), M{"validFrom": noon, "validUntil": at("16:00"), "expectedRevision": before}).WantProblem(409, "FAVORITE_HISTORY_CHANGED")
	f.wantPeriod(next, &noon, nil)
}

// While the timeline is rebuilt, a new name would be lost with the stays that are replaced.
func TestRenamingDuringARebuildIsDoneAfterIt(t *testing.T) {
	f, id := startAtCafe(t)
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		_, err := tx.Exec(t.Context(), `SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE`, f.owner.ID)
		changed(f.owner.Put(path(id, ""), M{"name": "Saved while busy", "expectedRevision": f.revision(id)}))
		f.wantStay(at("08:00"), "Dark Horse Coffee")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.owner.PendingRebuild() != nil || f.owner.Update() {
		t.Error("the timeline was rebuilt for a name")
	}
	f.wantStay(at("08:00"), "Saved while busy")
}

// A change that waits for another one must not undo it.
func TestChangeThatWaitsKeepsWhatTheOtherHasSaved(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Dark Horse Coffee")
	history, done := f.byID(id).HistoryID, make(chan *testkit.Response)
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		for _, sql := range []string{
			`SELECT id FROM favorite_history WHERE id = $1 FOR UPDATE`,
			`UPDATE favorite_locations SET valid_until = '2026-09-08 12:00Z' WHERE history_id = $1`,
			`UPDATE favorite_history SET revision = revision + 1 WHERE id = $1`,
		} {
			if _, err := tx.Exec(t.Context(), sql, history); err != nil {
				return err
			}
		}
		go func() {
			done <- f.owner.Post(apply, M{"updates": []M{{"favoriteId": id, "changes": M{"name": "Dark Horse Coffee", "city": "Lviv"}}}})
		}()
		f.WaitUntilBlocked(tx)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	(<-done).Want(200)
	f.wantPeriod(id, nil, &noon)
	if v := f.byID(id); *v.City != "Lviv" {
		t.Errorf("got %+v", v)
	}
}

// A client may only change what it has seen, so the list must not show an old version with a new revision.
func TestListShowsAVersionWithItsOwnRevision(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Old name")
	before, done := f.byID(id), make(chan favorites)
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		if _, err := tx.Exec(t.Context(), `LOCK TABLE favorite_history IN ACCESS EXCLUSIVE MODE`); err != nil {
			return err
		}
		go func() { done <- list(f.owner) }()
		f.WaitUntilBlocked(tx)
		if _, err := tx.Exec(t.Context(), `UPDATE favorite_locations SET name = 'New name' WHERE id = $1`, id); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `UPDATE favorite_history SET revision = revision + 1 WHERE id = $1`, before.HistoryID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got := (<-done).Points[0]
	if (got.Name == "New name") != (got.HistoryRevision == before.HistoryRevision+1) {
		t.Errorf("got %q with revision %d", got.Name, got.HistoryRevision)
	}
}

// A rebuild that comes while another one is running is done after it.
func TestChangeDuringARebuildIsQueued(t *testing.T) {
	f, id := startAtCafe(t)
	var first, second result
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		// The first rebuild waits here, because it cannot delete the stays.
		if _, err := tx.Exec(t.Context(), `LOCK TABLE timeline_stays IN EXCLUSIVE MODE`); err != nil {
			return err
		}
		first = changed(f.owner.Put(path(id, ""), M{"name": "Dark Horse Coffee", "latitude": home.Lat, "longitude": home.Lon}))
		f.WaitUntilBlocked(tx)
		second = changed(f.owner.Put(path(id, ""), M{"name": "Dark Horse Coffee", "latitude": cafe.Lat, "longitude": cafe.Lon}))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Queued || !second.Queued || *second.JobID != *first.JobID {
		t.Errorf("got %+v, then %+v", first, second)
	}
	f.owner.WaitForRebuild()
	f.wantStay(at("08:00"), "Dark Horse Coffee")
	f.wantStay(at("09:21"), "Kyiv, Ukraine")
	f.owner.WantAsRebuilt()
	kinds := testkit.JSON[[]struct{ Type string }](f.owner.Get("/timeline/jobs/history").Want(200))
	if len(kinds) != 3 || !slices.ContainsFunc(kinds, func(j struct{ Type string }) bool { return j.Type == "PARTIAL_REBUILD" }) {
		t.Errorf("got jobs %v", kinds)
	}
}

// A rebuild deletes stays, and later saves new ones that refer to the favorite. Deleting the favorite in between must
// neither fail nor block the rebuild.
func TestDeletingWaitsForARebuild(t *testing.T) {
	f, id := startAtCafe(t)
	done := make(chan *testkit.Response)
	err := pg.InTx(t.Context(), f.DB, func(tx pg.DB) error {
		if _, err := tx.Exec(t.Context(), `SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE`, f.owner.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), `DELETE FROM timeline_stays WHERE user_id = $1`, f.owner.ID); err != nil {
			return err
		}
		go func() { done <- f.owner.Delete(path(id, "")) }()
		f.WaitUntilBlocked(tx)
		_, err := tx.Exec(t.Context(), `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, favorite_id, location_source, created_at, last_updated)
			SELECT user_id, $2, 3600, geometry, name, id, 'FAVORITE', now(), now() FROM favorite_locations WHERE id = $1`, id, at("08:00"))
		return err
	})
	if err != nil {
		t.Errorf("the rebuild fails: %v", err)
	}
	(<-done).Want(200)
	f.wantNames()
	f.owner.WaitForRebuild()
	f.wantStay(at("08:00"), "Kyiv, Ukraine")
	f.owner.WantAsRebuilt()
}
