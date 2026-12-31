package water_test

import (
	"bytes"
	"compress/gzip"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/testkit"
	"github.com/tess1o/geopulse/backend-go/internal/water"
)

// A rebuild that needs the map first tells so. Seen on the first private instance: minutes of "Initializing" and a setup
// page that said the map was not imported.
func TestARebuildTellsThatItWaitsForTheMap(t *testing.T) {
	t.Parallel()
	server := &downloads{hold: make(chan struct{})}
	web := httptest.NewServer(server)
	defer web.Close()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_WATER_DATASET_URL": web.URL, "GEOPULSE_TIMELINE_BOAT_ENABLED": "true"})
	u, other := b.User("anna"), b.User("ben")
	u.Deliver(ferry())
	if s := getStatus(other); s.Status != "PENDING" || s.Phase != "WATER_DATASET_IS_NOT_IMPORTED" {
		t.Errorf("before: %+v", s)
	}

	type step struct{ Key, Fallback string }
	type job struct {
		Status             string
		CurrentStep        step
		ProgressPercentage int
	}
	id := testkit.JSON[struct{ JobID string }](u.Post("/timeline/jobs", M{}).Want(200)).JobID
	now := func() job { return testkit.JSON[job](u.Get("/timeline/jobs/" + id).Want(200)) }
	b.Eventually("the job tells that it downloads the map", func() bool {
		j := now()
		return j.Status == "RUNNING" && strings.HasPrefix(j.CurrentStep.Fallback, "Downloading the map of lakes and seas") && strings.HasSuffix(j.CurrentStep.Key, ".downloadingWaterMap")
	})
	for _, somebody := range []*testkit.User{u, other} {
		if s := getStatus(somebody); s.Status != "RUNNING" || s.DatasetStatus != "DOWNLOADING" || s.Phase != "PREPARING_WATER_DATASET_ARTIFACT" || s.ProgressPercentage == 0 { // the server has sent nothing yet
			t.Errorf("while it is downloaded: %+v", s)
		}
	}
	close(server.hold) // the download breaks off
	b.Eventually("the job ends", func() bool { return now().Status == "FAILED" })
	if s := getStatus(other); s.Status == "RUNNING" {
		t.Errorf("after the failure: %+v", s)
	}
}

// An import that was cut off by a restart leaves its state behind.
func TestAnImportNobodyWorksOnIsNotRunning(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	b.Exec(`INSERT INTO water_dataset_state (dataset_key, status, phase, progress_percentage, started_at, updated_at) VALUES ('water_surfaces_v1', 'IMPORTING', 'Importing water polygons', 60, $1, $1)`, time.Now())
	if s := getStatus(b.User("anna")); s.Status != "PENDING" || s.Phase != "WATER_DATASET_IS_NOT_IMPORTED" {
		t.Errorf("got %+v", s)
	}
}

func TestAPreparedFileGivesTheSameMap(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	const content = `SELECT coalesce(string_agg(concat_ws('|', source, source_id, coalesce(name, ''), water_type, st_astext(geom)), E'\n' ORDER BY source_id), '') FROM water_surface_polygons`
	const indexes = `SELECT string_agg(pg_get_indexdef(indexrelid), E'\n' ORDER BY indexrelid::regclass::text) FROM pg_index WHERE indrelid = 'water_surface_polygons'::regclass`
	before := testkit.Value[string](b, indexes)
	if strings.Count(before, "\n") != 2 {
		t.Fatalf("indexes: %s", before)
	}
	load := func(prepared bool) string {
		t.Helper()
		zipped, err := gzip.NewReader(bytes.NewReader(archive(t, b)))
		if err != nil {
			t.Fatal(err)
		}
		if err := pg.InTx(t.Context(), b.DB, func(tx pg.DB) error {
			n, err := water.ReplaceSurfaces(t.Context(), tx, zipped, prepared)
			if err == nil && n != 1 {
				t.Errorf("%d polygons", n)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if after := testkit.Value[string](b, indexes); after != before {
			t.Errorf("indexes are now %s", after)
		}
		return testkit.Value[string](b, content)
	}
	if repaired, straight := load(false), load(true); repaired != straight || !strings.Contains(repaired, "Lake") {
		t.Errorf("repaired %s\nstraight %s", repaired, straight)
	}
}

func TestARebuildTellsHowManyPointsItHasChecked(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "water.gz")
	b := testkit.Start(t, testkit.Env{"GEOPULSE_WATER_DATASET_LOCAL_PATH": file, "GEOPULSE_TIMELINE_BOAT_ENABLED": "true"})
	if err := os.WriteFile(file, archive(t, b), 0o600); err != nil {
		t.Fatal(err)
	}
	u := b.User("anna")
	u.Deliver(ferry())
	id := testkit.JSON[struct{ JobID string }](u.Post("/timeline/jobs", M{}).Want(200)).JobID
	type status struct {
		Status string
		Steps  []struct {
			Phase    string
			Counters map[string]any
		}
	}
	var job status
	b.Eventually("the job ends", func() bool {
		job = testkit.JSON[status](u.Get("/timeline/jobs/" + id).Want(200))
		return job.Status == "COMPLETED"
	})
	if c := job.Steps[0].Counters; job.Steps[0].Phase != "preparing" || c["waterPointsDone"] != 100.0 || c["waterPointsTotal"] != 100.0 {
		t.Errorf("got %+v", job.Steps[0])
	}
	if got := types(b, u); got != "BOAT" {
		t.Errorf("trips = %s", got)
	}
}
