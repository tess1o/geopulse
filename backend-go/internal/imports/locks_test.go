package imports_test

import (
	"testing"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

// A rebuild that runs may save a stay at a favorite at any moment. The import has to wait for it, or it cannot delete the favorite.
func TestClearingFavoritesWaitsForARebuild(t *testing.T) {
	for name, upload := range map[string]func(f fixture) M{
		"archive": func(f fixture) M {
			return f.upload(f.other, archive(t, map[string]string{"favorites.json": `{"points":[],"areas":[]}`}), "a.zip", "geopulse",
				M{"clearDataBeforeImport": true, "dataTypes": []string{"favorites"}})
		},
		"debug": func(f fixture) M {
			body, contentType := form(f.t, archive(f.t, map[string]string{"metadata.json": `{"version":"1.2"}`, "gps_data.json": `[]`}), "debug.zip", nil)
			return f.wait(f.other, "/debug-imports", testkit.JSON[M](f.other.PostBody("/debug-imports", contentType, body)))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.other.Post("/favorites/points", M{"name": "Old", "lat": 48.1, "lon": 25.1}).Want(201)
			f.b.Eventually("nothing is rebuilt", func() bool {
				return testkit.Value[bool](f.b, `SELECT timeline_status = 'IDLE' AND NOT EXISTS (SELECT 1 FROM timeline_rebuild_requests WHERE user_id = $1) FROM users WHERE id = $1`, f.other.ID)
			})
			done := make(chan M, 1)
			err := pg.InTx(t.Context(), f.b.DB, func(tx pg.DB) error {
				if _, err := tx.Exec(t.Context(), `SELECT FROM users WHERE id = $1 FOR NO KEY UPDATE`, f.other.ID); err != nil {
					return err
				}
				if _, err := tx.Exec(t.Context(), `INSERT INTO timeline_stays (user_id, timestamp, stay_duration, location, location_name, favorite_id, created_at, last_updated)
					SELECT $1, '2026-01-01', 300, geometry, name, id, now(), now() FROM favorite_locations WHERE user_id = $1`, f.other.ID); err != nil {
					return err
				}
				go func() { done <- upload(f) }()
				f.b.WaitUntilBlocked(tx)
				return nil
			})
			job := <-done
			if inner, ok := job["job"].(M); ok {
				job = inner
			}
			if err != nil || job["status"] != "completed" {
				t.Fatalf("the rebuild: %v, the import: %v", err, job)
			}
			if n := testkit.Value[int](f.b, `SELECT count(*)::int FROM favorite_locations WHERE user_id = $1 AND name = 'Old'`, f.other.ID); n != 0 {
				t.Errorf("the favorite is still there")
			}
		})
	}
}
