package correction_test

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// correctionsFile is an archive with corrections and favorites.
func correctionsFile(t *testing.T, edits ...M) []byte {
	t.Helper()
	text, err := json.Marshal(M{"dataType": "timelineedits", "edits": edits})
	if err != nil {
		t.Fatal(err)
	}
	return rewrite(t, emptyArchive, func(files map[string][]byte) {
		files["metadata.json"] = []byte(`{"version":"1.2"}`)
		files["timeline-edits.json"] = text
		files["favorites.json"] = []byte(`{"points":[{"id":700,"name":"From the archive","latitude":50,"longitude":30}],"areas":[]}`)
	})
}

var emptyArchive = append([]byte("PK\x05\x06"), make([]byte, 18)...)

func archived(kind string, payload, more M) M {
	c := M{"id": 1, "seq": 1, "kind": kind, "status": "ACTIVE", "anchorStart": clock("08:46"), "anchorEnd": clock("12:01"), "affectedFrom": clock("08:46"), "affectedTo": clock("12:01"), "payload": payload}
	for name, value := range more {
		c[name] = value
	}
	return c
}

func (f *fixture) edits() string {
	return testkit.Value[string](f.Backend, `SELECT coalesce(string_agg(concat_ws(' ', seq, kind, status, payload, (SELECT o.seq FROM timeline_edits o WHERE o.id = e.superseded_by)), E'\n' ORDER BY seq), '') FROM timeline_edits e WHERE user_id = $1`, f.u.ID)
}

// The corrections of an account are never mixed with others, and nothing else of such an archive is imported.
func TestAnAccountWithCorrectionsTakesNoOthers(t *testing.T) {
	t.Parallel()
	f := commute(t)
	f.save(edit("SET_LABEL", "08:46", "12:01", M{"visitName": "Keep me"}))
	f.u.WaitForRebuild()
	before, timeline := f.edits(), f.contents()
	job := f.importInto(correctionsFile(t, archived("SET_VISIT_NAME", M{"visitName": "Imported"}, nil)))
	if job["status"] != "failed" || !strings.Contains(fmt.Sprint(job["error"]), "no timeline edits") {
		t.Errorf("got %v", job)
	}
	if f.edits() != before || f.contents() != timeline {
		t.Errorf("got %s\n%s", f.edits(), f.contents())
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM favorite_locations WHERE name = 'From the archive'`); n != 0 {
		t.Error("the favorite was imported")
	}
}

func TestWrongCorrectionsInArchives(t *testing.T) {
	t.Parallel()
	f := commute(t)
	for name, c := range map[string]M{
		"type of movement": archived("SET_MOVEMENT_TYPE", M{"movementType": "DRIVING"}, nil), "time": archived("SET_TIMES", M{"start": "invalid", "end": clock("12:00")}, nil),
		"long label": archived("SET_VISIT_NAME", M{"visitName": strings.Repeat("x", 501)}, nil), "coordinates": archived("FORCE_STAY", M{"latitude": 91, "longitude": 30}, nil),
		"version": archived("SET_VISIT_NAME", M{"visitName": "x"}, M{"payloadVersion": 2}), "route with one point": archived("SET_ROUTE", M{"waypoints": []M{{"latitude": 50, "longitude": 30}}}, nil),
	} {
		if job := f.importInto(correctionsFile(t, c)); job["status"] != "failed" || f.edits() != "" {
			t.Errorf("%s: got %v and %s", name, job, f.edits())
		}
	}
}

func TestAllKindsAndStatesOfArchivedCorrections(t *testing.T) {
	t.Parallel()
	f := commute(t)
	var all []M
	place := M{"latitude": 50.0, "longitude": 30.0, "locationName": "Archived"}
	for _, kind := range []struct {
		name    string
		payload M
	}{
		{"SET_VISIT_NAME", M{"visitName": "Archived"}}, {"SET_MOVEMENT_TYPE", M{"movementType": "WALK"}}, {"FORCE_STAY", place}, {"SET_PLACE", place},
		{"FORCE_TRIP", M{"startLatitude": 50.0, "startLongitude": 30.0, "endLatitude": 50.1, "endLongitude": 30.1, "movementType": "WALK"}}, {"SET_TIMES", M{"start": clock("08:46"), "end": clock("09:16")}},
		{"SPLIT_STAY", M{"splitAt": clock("09:16"), "rightLatitude": 50.0, "rightLongitude": 30.0, "rightLocationName": "Archived"}}, {"MERGE", M{"direction": "NEXT"}}, {"REMOVE_EVENT", M{"resolution": "GAP"}},
		{"SET_ROUTE", M{"waypoints": []M{{"latitude": 50.0, "longitude": 30.0}, {"latitude": 50.1, "longitude": 30.1}}}},
	} {
		for _, status := range []string{"ACTIVE", "REVERTED", "SUPERSEDED"} {
			n := len(all) + 1
			more := M{"id": n + 500, "seq": n, "status": status}
			if status == "SUPERSEDED" {
				more["supersededById"] = 501
			}
			all = append(all, archived(kind.name, kind.payload, more))
		}
	}
	other, job := f.imported("ben", correctionsFile(t, all...))
	if job["status"] != "completed" {
		t.Fatalf("got %v", job)
	}
	lines := strings.Split(other.edits(), "\n")
	if len(lines) != len(all) {
		t.Fatalf("%d corrections, want %d", len(lines), len(all))
	}
	for i, line := range lines {
		want := fmt.Sprintf("%d %s %s {", i+1, all[i]["kind"], all[i]["status"])
		if !strings.HasPrefix(line, want) || strings.HasSuffix(line, "} 1") != (all[i]["status"] == "SUPERSEDED") {
			t.Errorf("got %s, want %s", line, want)
		}
	}
}

// IDs in archives are those of another account: they become the new ones, or none at all.
func TestReferencesInArchivedCorrections(t *testing.T) {
	t.Parallel()
	b := commute(t)
	for prefix, kind := range map[string]string{"": "SET_PLACE", "right": "SPLIT_STAY", "start": "FORCE_TRIP", "end": "FORCE_TRIP"} {
		key := func(name string) string {
			if prefix == "" {
				return strings.ToLower(name[:1]) + name[1:]
			}
			return prefix + name
		}
		payload := map[string]M{"SET_PLACE": {"latitude": 50.0, "longitude": 30.0}, "SPLIT_STAY": {"splitAt": clock("09:16"), "rightLatitude": 50.0, "rightLongitude": 30.0},
			"FORCE_TRIP": {"startLatitude": 50.0, "startLongitude": 30.0, "endLatitude": 50.1, "endLongitude": 30.1, "movementType": "WALK"}}[kind]
		payload[key("FavoriteId")], payload[key("GeocodingId")], payload[key("LocationName")] = 700, 999999, "Archived"
		other, job := b.imported("u"+prefix, correctionsFile(t, archived(kind, payload, nil)))
		if job["status"] != "completed" {
			t.Fatalf("%s: got %v", kind, job)
		}
		if got := testkit.Value[string](b.Backend, `SELECT concat_ws(' ', (payload->>$2)::bigint = f.id, f.id <> 700, payload ? $3, payload->>$4) FROM timeline_edits e, favorite_locations f WHERE e.user_id = $1 AND f.user_id = $1`,
			other.u.ID, key("FavoriteId"), key("GeocodingId"), key("LocationName")); !strings.HasPrefix(got, "t t f ") {
			t.Errorf("%s: got %s", kind, got)
		}
	}
}
