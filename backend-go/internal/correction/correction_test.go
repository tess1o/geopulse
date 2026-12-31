package correction_test

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type M = testkit.M

var (
	home   = testkit.Place{Lat: 49.842, Lon: 24.031}
	bakery = testkit.Place{Lat: 49.8385, Lon: 24.053}
	office = testkit.Place{Lat: 49.835, Lon: 24.075}
)

func at(text string) time.Time {
	t, err := time.Parse(time.RFC3339, text)
	if err != nil {
		panic(err)
	}
	return t
}

type saved struct {
	GroupID string
	Edits   []struct {
		ID     int64
		Status string
	}
}

// correct saves a correction and waits until the timeline shows it.
func correct(u *testkit.User, op, start, end string, payload M) saved {
	s := testkit.JSON[saved](u.Post("/timeline/corrections", M{"op": op, "anchorStart": start, "anchorEnd": end, "payload": payload}).Want(200))
	u.WaitForRebuild()
	return s
}

// favorite adds a place and returns its ID.
func favorite(u *testkit.User, name string, at testkit.Place) int64 {
	return testkit.JSON[struct{ FavoriteID int64 }](u.Post("/favorites/points", M{"name": name, "lat": at.Lat, "lon": at.Lon}).Want(201)).FavoriteID
}

// The recording and the requests of the browser test E2E-04 (issue #665). It reads the IDs of the favorites from the database
// with a driver that returns them as text, and sends them like that.
func TestEditsOfAStayOfSeveralDaysAfterOthersWereUndone(t *testing.T) {
	for name, id := range map[string]func(int64) any{
		"IDs are numbers": func(id int64) any { return id },
		"IDs are text":    func(id int64) any { return strconv.FormatInt(id, 10) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := testkit.Start(t)
			anna := b.User("anna")
			b.Exec(`UPDATE users SET timezone = 'Europe/Berlin', timeline_preferences = '{"staypointRadiusMeters": 50, "staypointMinDurationMinutes": 7,
				"tripDetectionAlgorithm": "single", "isMergeEnabled": true, "mergeMaxDistanceMeters": 150, "mergeMaxTimeGapMinutes": 10,
				"pathSimplificationEnabled": false, "useVelocityAccuracy": true, "staypointVelocityThreshold": 9, "staypointMaxAccuracyThreshold": 60,
				"gapStayInferenceEnabled": false, "gapTripInferenceEnabled": false, "dataGapThresholdSeconds": 1800, "dataGapMinDurationSeconds": 1800}'
				WHERE id = $1`, anna.ID)
			favorite(anna, "Home", home)
			bakeryID, officeID := id(favorite(anna, "Bakery", bakery)), id(favorite(anna, "Office", office))
			track := new(testkit.Track).
				StayEvery(time.Minute, home, at("2026-10-07T16:00:23Z"), at("2026-10-07T17:11:23Z")).
				StayEvery(time.Minute, office, at("2026-10-08T01:00:07Z"), at("2026-10-08T17:00:07Z")).
				Drive(office, home, at("2026-10-08T17:00:58Z"), at("2026-10-08T17:21:58Z")).
				StayEvery(time.Minute, home, at("2026-10-08T17:22:56Z"), at("2026-10-10T09:00:30Z")).
				Drive(home, office, at("2026-10-10T09:00:31Z"), at("2026-10-10T09:20:31Z")).
				StayEvery(time.Minute, office, at("2026-10-10T09:21:30Z"), at("2026-10-10T12:00:30Z"))
			anna.Record(track)
			anna.Rebuild()

			correct(anna, "PLACE_STAY", "2026-10-07T17:11:23Z", "2026-10-08T01:00:07Z", M{"favoriteId": officeID})
			for _, edit := range []struct {
				op, start, end string
				payload        M
			}{
				{"PLACE_STAY", "2026-10-09T13:11:43Z", "2026-10-10T09:00:30Z", M{"favoriteId": bakeryID}},
				{"PLACE_STAY", "2026-10-09T11:11:43Z", "2026-10-10T09:00:30Z", M{"favoriteId": bakeryID}},
				{"RESIZE", "2026-10-08T17:22:56Z", "2026-10-10T09:00:30Z", M{"start": "2026-10-08T17:22:56Z", "end": "2026-10-09T10:00:00Z"}},
				{"RESIZE", "2026-10-08T17:22:56Z", "2026-10-10T09:00:30Z", M{"start": "2026-10-08T17:22:56Z", "end": "2026-10-09T12:00:00Z"}},
				{"SET_TRIP_TYPE", "2026-10-10T09:00:31Z", "2026-10-10T09:21:30Z", M{"movementType": "CAR", "sourceType": "TRIP"}},
			} {
				before := anna.Timeline()
				s := correct(anna, edit.op, edit.start, edit.end, edit.payload)
				anna.Post(fmt.Sprintf("/timeline/corrections/%s/undo", s.GroupID), nil).Want(200)
				anna.WaitForRebuild()
				if after := anna.Timeline(); after != before {
					t.Errorf("undoing %s does not restore the timeline:\n%s\n\nbefore:\n%s", edit.op, after, before)
				}
			}
			if name := anna.StayAt(at("2026-10-07T17:11:23Z")).Name; name != "Office" {
				t.Errorf("the stay is at %q", name)
			}
		})
	}
}
