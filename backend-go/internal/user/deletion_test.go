package user_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// where returns the tables that have rows with the ID of a user in any column.
func (f fixture) where(u *testkit.User) (tables []string) {
	f.t.Helper()
	columns := map[string][]string{}
	rows, err := f.DB.Query(f.t.Context(), `SELECT c.table_name, c.column_name FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE' AND c.data_type = 'uuid'`)
	if err != nil {
		f.t.Fatal(err)
	}
	var table, column string
	for rows.Next() {
		if err := rows.Scan(&table, &column); err != nil {
			f.t.Fatal(err)
		}
		columns[table] = append(columns[table], column+` = '`+u.ID.String()+`'`)
	}
	for table, conditions := range columns {
		if testkit.Value[bool](f.Backend, `SELECT EXISTS (SELECT 1 FROM `+table+` WHERE `+strings.Join(conditions, " OR ")+`)`) {
			tables = append(tables, table)
		}
	}
	slices.Sort(tables)
	return tables
}

// Nothing of a user may be left, whatever they have used. This looks into every table, so it also finds new ones that the deletion has forgotten.
func TestNothingOfADeletedUserIsLeft(t *testing.T) {
	f := start(t)
	f.Deletions.Batch, f.Deletions.Busy = 2, 0
	admin, anna, ben := f.Admin("root"), f.Admin("anna"), f.User("ben")
	begin := time.Date(2026, 3, 2, 6, 0, 0, 0, time.UTC)
	home, office := testkit.Place{Lat: 50.45, Lon: 30.52}, testkit.Place{Lat: 50.40, Lon: 30.60}
	anna.Post("/favorites/points", M{"name": "Home", "lat": home.Lat, "lon": home.Lon}).Want(201)
	anna.WaitForRebuild()
	anna.Record(new(testkit.Track).Stay(home, begin, begin.Add(2*time.Hour)).Drive(home, office, begin.Add(121*time.Minute), begin.Add(149*time.Minute)).Stay(office, begin.Add(150*time.Minute), begin.Add(5*time.Hour)))
	anna.Rebuild()
	anna.Post("/notes", M{"title": "A note", "contentMarkdown": "x", "eventTime": begin.Add(time.Hour)}).Want(201)
	anna.Post("/timeline-labels", M{"name": "Label", "startTime": begin, "endTime": begin.Add(time.Hour)}).Want(201)
	anna.Post("/trips", M{"name": "Trip", "startTime": begin, "endTime": begin.Add(24 * time.Hour)}).Want(201)
	anna.Post("/geocoding/normalization-rules", M{"ruleType": "CITY", "sourceCity": "A", "targetCity": "B"}).Want(201)
	anna.Post("/timeline/corrections", M{"op": "SET_LABEL", "anchorStart": begin, "anchorEnd": begin.Add(2 * time.Hour), "payload": M{"visitName": "x"}}).Want(200)
	anna.WaitForRebuild()
	anna.Put("/coverage/settings", M{"enabled": true}).Want(200)
	id := anna.ID
	for _, sql := range []string{
		`INSERT INTO user_friends (user_id, friend_id, created_at) VALUES ($1, $2, now()), ($2, $1, now())`,
		`INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location) VALUES ($1, $2, true, true), ($2, $1, true, true)`,
		`INSERT INTO geofence_rules (id, owner_user_id, name, north_east_lat, north_east_lon, south_west_lat, south_west_lon) VALUES (900, $1, 'Mine', 51, 31, 50, 30), (901, $2, 'Of ben', 51, 31, 50, 30)`,
		`INSERT INTO geofence_events (owner_user_id, rule_id, subject_user_id, subject_display_name, event_type, occurred_at, title, message) VALUES ($1, 900, $1, 'x', 'ENTER', now(), 'x', 'x'), ($2, 901, $1, 'x', 'ENTER', now(), 'x', 'x')`,
		`INSERT INTO reverse_geocoding_location (id, user_id, display_name, provider_name, request_coordinates, created_at) SELECT 900 + n, $1, 'x', 'x', st_setsrid(st_makepoint(n, 1), 4326), now() FROM generate_series(1, 5) n WHERE $2::uuid IS NOT NULL`,
		`INSERT INTO weather_samples (user_id, provider, source, requested_latitude, requested_longitude, latitude_bucket, longitude_bucket, observed_at) SELECT $1, 'x', 'ONGOING', 1, 1, 1, 1, now() + n * interval '1 hour' FROM generate_series(1, 5) n WHERE $2::uuid IS NOT NULL`,
	} {
		f.Exec(sql, id, ben.ID)
	}
	anna.WithAPIToken("read")
	before := f.where(anna)
	t.Logf("anna is in %d tables: %v", len(before), before)
	if len(before) < 20 {
		t.Errorf("only %d tables have something of her", len(before))
	}

	admin.Delete("/admin/users/" + id.String()).Want(202)
	if n := f.count(fmt.Sprintf(`users u JOIN geofence_rules r ON r.owner_user_id = u.id WHERE u.id = '%s'`, ben.ID)); n != 1 {
		t.Errorf("ben has %d rules", n)
	}
	f.Eventually("the deletion begins", func() bool { // what came after the last rebuild may still hold her row
		f.step(true)
		return testkit.Value[string](f.Backend, `SELECT status FROM user_deletions`) == "RUNNING"
	})
	if got := testkit.Value[string](f.Backend, `SELECT concat_ws(' ', timeline_status, is_active, coverage_enabled, (SELECT tracking FROM coverage_state WHERE user_id = u.id), (SELECT processing_token IS NULL FROM coverage_state WHERE user_id = u.id)) FROM users u WHERE id = $1`, id); got != "DELETING f f f t" {
		t.Errorf("while it is deleted: %s", got) // a job that builds the coverage has lost its right to write
	}
	f.points(anna, 3) // of an import that is still running
	if err := f.Deletions.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left := f.where(anna); !slices.Equal(left, []string{"user_deletions"}) { // what is known about the deletion
		t.Errorf("anna is still in %v", left)
	}
	if n := f.count(`geofence_rules`); n != 1 {
		t.Errorf("%d rules are left", n)
	}
	if got := f.where(ben); !slices.Contains(got, "users") {
		t.Errorf("ben is in %v", got)
	}
}

// A step that fails after another backend has gone on does not undo what that has written down.
func TestAFailureThatComesTooLateDoesNotCount(t *testing.T) {
	f := start(t)
	f.Deletions.Batch = 2
	admin, anna := f.Admin("root"), f.User("anna")
	f.points(anna, 3)
	admin.Delete("/admin/users/" + anna.ID.String()).Want(202)
	f.step(true)
	revision := testkit.Value[int64](f.Backend, `SELECT revision FROM user_deletions`)
	tx, err := f.DB.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `UPDATE user_deletions SET deleted_gps_points = 2, revision = revision + 1`); err != nil {
		t.Fatal(err)
	}
	reported := make(chan error, 1)
	go func() {
		reported <- f.Deletions.Fail(t.Context(), anna.ID, revision, errors.New("an earlier step has failed"))
	}()
	f.WaitUntilBlocked(tx)
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-reported; err != nil {
		t.Fatal(err)
	}
	if got := testkit.Value[string](f.Backend, `SELECT concat_ws(' ', status, deleted_gps_points, attempts, last_error) FROM user_deletions`); got != "RUNNING 2 0" {
		t.Errorf("got %s", got)
	}
}

func TestASessionThatBeginsWhileTheUserIsDeletedDoesNotWork(t *testing.T) {
	f := start(t)
	admin, anna := f.Admin("root"), f.User("anna")
	token := anna.WithAPIToken("all")
	admin.Delete("/admin/users/" + anna.ID.String()).Want(202)
	token.Get("/users/me").Want(401)
	f.Exec(`UPDATE user_sessions SET revoked_at = NULL`) // as if somebody had signed in at the same moment
	anna.Get("/users/me").Want(401)
}
