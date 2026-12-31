package favorite_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

const apply = "/favorites/bulk-apply"

func rename(id int64, name string) M { return M{"favoriteId": id, "changes": M{"name": name}} }

func TestBatchOfAllKindsRebuildsOnce(t *testing.T) {
	f := start(t)
	pointID, areaID := f.addPoint(f.owner, "Original"), f.addArea(f.owner, "Delete area")
	f.rebuilds(changed(f.owner.Post(apply, M{"points": []M{point("Added")},
		"areas": []M{{"name": "Polygon", "geometry": lShape()}, area("Rectangle")}, "updates": []M{rename(pointID, "Edited")}, "deleteIds": []int64{areaID}})), epoch)
	f.wantNames("Edited", "Added", "Polygon", "Rectangle")
}

func TestBatchIsUndoneWhenOneChangeFails(t *testing.T) {
	f := start(t)
	pointID, areaID := f.addPoint(f.owner, "Original"), f.addArea(f.owner, "Original area")
	f.owner.WaitForRebuild()
	invalid := area("Invalid")
	invalid["northEastLat"] = 49
	f.owner.Post(apply, M{"points": []M{point("Added")}, "updates": []M{rename(pointID, "Edited"), {"favoriteId": areaID, "changes": invalid}}}).Want(400)
	crossing := polygon([2]float64{30, 50}, [2]float64{31, 51}, [2]float64{30, 51}, [2]float64{31, 50}, [2]float64{30, 50})
	f.owner.Post(apply, M{"areas": []M{{"name": "Good", "geometry": lShape()}, {"name": "Bad", "geometry": crossing}}}).Want(400)
	// This one fails only after the others have been saved.
	f.owner.Post(apply, M{"points": []M{point("Added")}, "updates": []M{rename(pointID, "Edited"), {"favoriteId": areaID, "changes": M{"name": "x", "latitude": 1, "longitude": 1}}}}).
		WantProblem(400, "INVALID_FAVORITE")
	f.wantNames("Original", "Original area")
	if from := f.owner.PendingRebuild(); from != nil {
		t.Errorf("a rebuild from %v is requested", from)
	}
}

func TestBatchRefusesWhatItCannotDo(t *testing.T) {
	f := start(t)
	foreign, own := f.addPoint(f.other, "Private"), f.addPoint(f.owner, "Keep")
	f.owner.Post(apply, M{"deleteIds": []int64{foreign}}).WantProblem(403, "FAVORITE_ACCESS_DENIED")
	f.owner.Post(apply, M{"deleteIds": []int64{1 << 62}}).WantProblem(400, "INVALID_FAVORITE")
	f.owner.Post(apply, M{"deleteIds": []int64{own, own}}).WantProblem(400, "INVALID_FAVORITE")
	f.owner.Post(apply, M{"deleteIds": []int64{own}, "updates": []M{rename(own, "Edit")}}).WantProblem(400, "INVALID_FAVORITE")
	f.owner.Post(apply, M{}).WantProblem(400, "INVALID_FAVORITE")
	f.wantNames("Keep")
}

func TestBatchEditsAnArea(t *testing.T) {
	f := start(t)
	id := f.addArea(f.owner, "Area")
	f.owner.Post(apply, M{"updates": []M{{"favoriteId": id, "changes": M{"name": "Invalid", "northEastLat": 52}}}}).Want(400)
	resized := area("Resized")
	resized["northEastLat"], resized["city"] = 52, "Lviv"
	f.rebuilds(changed(f.owner.Post(apply, M{"updates": []M{{"favoriteId": id, "changes": resized}}})), epoch)
	if v := f.byID(id); v.Name != "Resized" || *v.City != "Lviv" {
		t.Errorf("got %+v", v)
	}
}

func TestBatchOfNewNamesDoesNotRebuild(t *testing.T) {
	f := start(t)
	pointID, areaID := f.addPoint(f.owner, "Point"), f.addArea(f.owner, "Area")
	// The same corners again are no change of the shape.
	f.rebuildsNothing(changed(f.owner.Post(apply, M{"updates": []M{rename(pointID, "Renamed point"), {"favoriteId": areaID, "changes": area("Renamed area")}}})))
	f.wantNames("Renamed point", "Renamed area")
}

func TestBatchOfDeletions(t *testing.T) {
	f := start(t)
	ids := []int64{f.addPoint(f.owner, "Point"), f.addArea(f.owner, "Area")}
	f.rebuilds(changed(f.owner.Post(apply, M{"deleteIds": ids})), epoch)
	f.wantNames()
}

func TestBatchChecksRevisionsWhenTheyAreGiven(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	loaded := f.revisions(id)
	changed(f.owner.Put(path(id, ""), M{"name": "Changed elsewhere"}))
	f.owner.Post(apply, M{"updates": []M{rename(id, "Stale")}, "historyRevisions": loaded}).WantProblem(409, "FAVORITE_HISTORY_CHANGED")
	f.rebuildsNothing(changed(f.owner.Post(apply, M{"updates": []M{rename(id, "Older client")}})))
	f.wantNames("Older client")
	f.rebuilds(changed(f.owner.Post(apply, M{"deleteIds": []int64{id}})), epoch)
}

func TestOperationsNeedRevisions(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	operations := []M{{"type": "SPLIT", "favoriteId": id, "at": "2026-11-01T00:00:00Z", "name": "New period"}}
	f.owner.Post(apply, M{"operations": operations}).WantProblem(400, "INVALID_FAVORITE")
	v := f.byID(id)
	f.owner.Post(apply, M{"operations": operations, "historyRevisions": M{v.HistoryID.String(): v.HistoryRevision + 1}}).
		WantProblem(409, "FAVORITE_HISTORY_CHANGED")
	f.wantNames("Point")
	changed(f.owner.Post(apply, M{"operations": operations, "historyRevisions": f.revisions(id)}))
	f.wantNames("Point", "New period")
}

type bulkResult struct {
	TotalRequested     int
	SuccessCount       int
	FailedCount        int
	CreatedFavoriteIDs []int64
	JobID              *uuid.UUID
	Failures           map[string]string
}

func TestBulkAddAndSetCities(t *testing.T) {
	f := start(t)
	never := point("Never")
	never["validFrom"], never["validUntil"] = "2026-02-01T00:00:00Z", "2026-01-01T00:00:00Z"
	added := testkit.JSON[bulkResult](f.owner.Post("/favorites/bulk", M{"points": []M{never, point("Point")}, "areas": []M{area("Area")}}).Want(201))
	if added.TotalRequested != 3 || added.SuccessCount != 2 || added.FailedCount != 1 || added.Failures["0"] == "" || len(added.CreatedFavoriteIDs) != 2 || added.JobID == nil {
		t.Errorf("got %+v", added)
	}
	foreign := f.addPoint(f.other, "Private")
	set := M{"favoriteIds": append(slices.Clone(added.CreatedFavoriteIDs), foreign), "updateCity": true, "city": " Lviv ", "updateCountry": false}
	updated := testkit.JSON[bulkResult](f.owner.Patch("/favorites/bulk-update", set).Want(200))
	if updated.TotalRequested != 3 || updated.SuccessCount != 2 || updated.FailedCount != 1 || len(updated.Failures) != 1 {
		t.Errorf("got %+v", updated)
	}
	for _, id := range added.CreatedFavoriteIDs {
		if v := f.byID(id); *v.City != "Lviv" || *v.Country != "Ukraine" {
			t.Errorf("got %s, %s", *v.City, *v.Country)
		}
	}
	f.owner.Post("/favorites/bulk", M{"points": []M{}, "areas": []M{}}).WantProblem(400, "NO_FAVORITES_PROVIDED")
	f.owner.Post("/favorites/bulk", M{"points": []M{never}, "areas": []M{}}).WantProblem(400, "FAVORITES_BULK_CREATE_FAILED")
	f.owner.Patch("/favorites/bulk-update", M{"favoriteIds": []int64{foreign}, "updateCity": true, "city": "Lviv"}).WantProblem(400, "FAVORITES_BULK_UPDATE_FAILED")
	f.owner.Patch("/favorites/bulk-update", M{"favoriteIds": []int64{}, "updateCity": true}).WantProblem(400, "VALIDATION_FAILED")
}

type job struct {
	JobID        uuid.UUID
	UserID       uuid.UUID
	ProviderName string
	Status       string
	SuccessCount int
	FailedCount  int
	Terminal     bool
}

const jobs = "/favorites/reconcile/jobs/"

func (f fixture) reconcile(u *testkit.User, ids ...int64) *testkit.Response {
	return u.Post("/favorites/reconcile/bulk", M{"providerName": "Nominatim", "favoriteIds": ids, "reconcileAll": false})
}

func (f fixture) finished(u *testkit.User, r *testkit.Response) (j job) {
	f.t.Helper()
	id := testkit.JSON[job](r.Want(200)).JobID
	f.Eventually("the job ends", func() bool {
		j = testkit.JSON[job](u.Get(jobs + id.String()).Want(200))
		return j.Terminal
	})
	return j
}

func TestReconcileLooksUpCitiesAgain(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	changed(f.owner.Put(path(id, ""), M{"name": "Point", "city": "Kiev"}))
	foreign := f.addPoint(f.other, "Private")
	j := f.finished(f.owner, f.reconcile(f.owner, id, foreign))
	if j.UserID != f.owner.ID || j.ProviderName != "Nominatim" || j.Status != "COMPLETED" || j.SuccessCount != 1 || j.FailedCount != 1 {
		t.Errorf("got %+v", j)
	}
	if v := f.byID(id); *v.City != "Kyiv" || *v.Country != "Ukraine" {
		t.Errorf("got %s, %s", *v.City, *v.Country)
	}
	f.other.Get(jobs+j.JobID.String()).WantProblem(403, "RECONCILIATION_JOB_ACCESS_DENIED")
	f.owner.Get(jobs+uuid.New().String()).WantProblem(404, "RECONCILIATION_JOB_NOT_FOUND")
	f.owner.Get(jobs+"not-a-uuid").WantProblem(400, "INVALID_RECONCILIATION_JOB_ID")
}

func TestReconcileAllThatFit(t *testing.T) {
	f := start(t)
	f.addPoint(f.owner, "Cafe Lviv")
	f.addPoint(f.owner, "Home")
	f.addArea(f.owner, "Lviv park")
	for _, c := range []struct {
		filter M
		want   int
	}{{M{}, 3}, {M{"filterByType": "POINT"}, 2}, {M{"filterBySearchText": "lviv"}, 2}, {M{"filterByType": "AREA", "filterBySearchText": "KYIV"}, 1}} {
		body := M{"providerName": "nominatim", "favoriteIds": []int64{}, "reconcileAll": true}
		for name, value := range c.filter {
			body[name] = value
		}
		if j := f.finished(f.owner, f.owner.Post("/favorites/reconcile/bulk", body)); j.SuccessCount != c.want {
			t.Errorf("%v: got %+v", c.filter, j)
		}
	}
}

func TestOnlyOneReconciliationAtATime(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	release := f.Geocoder.Hold()
	defer release()
	first := f.reconcile(f.owner, id).Want(200)
	f.reconcile(f.owner, id).WantProblem(409, "RECONCILIATION_ALREADY_ACTIVE")
	release()
	f.finished(f.owner, first)
}

func TestReconcileKeepsTheCityWithoutAnAnswer(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	f.Geocoder.Break()
	if j := f.finished(f.owner, f.reconcile(f.owner, id)); j.Status != "COMPLETED" || j.SuccessCount != 0 || j.FailedCount != 1 {
		t.Errorf("got %+v", j)
	}
	if v := f.byID(id); *v.City != "Kyiv" || *v.Country != "Ukraine" {
		t.Errorf("got %s, %s", *v.City, *v.Country)
	}
}

func TestReconcileAsksTheChosenProvider(t *testing.T) {
	f := start(t)
	id := f.addPoint(f.owner, "Point")
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"lat":"50.45","lon":"30.52","display_name":"Elsewhere","address":{"city":"Elsewhere","country":"Nowhere"}}`))
	}))
	t.Cleanup(other.Close)
	f.Admin("root").Post("/admin/geocoding/providers", M{"name": "mine", "displayName": "Mine", "type": "nominatim", "url": other.URL}).Want(201)
	calls := f.Geocoder.Calls()
	j := f.finished(f.owner, f.owner.Post("/favorites/reconcile/bulk", M{"providerName": "mine", "favoriteIds": []int64{id}}))
	if v := f.byID(id); j.SuccessCount != 1 || *v.City != "Elsewhere" || *v.Country != "Nowhere" || f.Geocoder.Calls() != calls {
		t.Errorf("got %+v, %s, %s", j, *v.City, *v.Country)
	}
	f.owner.Post("/favorites/reconcile/bulk", M{"providerName": "unknown", "favoriteIds": []int64{id}}).WantProblem(400, "INVALID_FAVORITE")
}
