package water_test

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

type status struct {
	JobID                                                           *uuid.UUID
	Status, DatasetStatus, UserEnvironmentStatus, Phase, ErrorCode  string
	ProgressPercentage, FeatureCount                                int
	ProcessedGPSPoints, TotalGPSPoints, DownloadedBytes, TotalBytes *int64
	Error                                                           *struct{ Key, Fallback string }
	DatasetVersion, DocsURL                                         *string
}

const path = "/trip-planning/boat-setup"

// archive makes a file with a lake, as it is downloaded.
func archive(t *testing.T, b *testkit.Backend) []byte {
	t.Helper()
	connection, err := b.DB.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Release()
	var file bytes.Buffer
	zipped := gzip.NewWriter(&file)
	if _, err := connection.Conn().PgConn().CopyTo(t.Context(), zipped, `COPY (SELECT 'test'::varchar(100), '1'::text, 'Lake'::text, 'lake'::varchar(50),
		st_asewkb(st_makeenvelope(10, 49, 11, 50, 4326))) TO STDOUT WITH (FORMAT binary)`); err != nil {
		t.Fatal(err)
	}
	if err := zipped.Close(); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

type downloads struct {
	content []byte
	status  int
	hold    chan struct{}
}

func (d *downloads) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if d.hold != nil {
		w.Header().Set("Content-Length", "1000000")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		select {
		case <-d.hold:
		case <-r.Context().Done():
		}
		return
	}
	if d.status != 0 {
		w.WriteHeader(d.status)
		return
	}
	w.Write(d.content)
}

// ferry is a trip across the lake, and then a drive. Points are on the parallel 49.5, where a degree is 72 km.
func ferry() (messages []testkit.Message) {
	at, lon := start, 10.2
	add := func(step, speed float64, every time.Duration) {
		lon += step
		at = at.Add(every)
		messages = append(messages, testkit.Message{Lat: 49.5, Lon: lon, Time: at, Accuracy: 5, Speed: speed})
	}
	for range 60 { // an hour on the boat at 25 km/h, up to the shore at 11
		add(0.8/60, 26, 2*time.Minute)
	}
	for range 30 { // then half an hour by car
		add(0.01, 43, time.Minute)
	}
	for range 10 {
		add(0, 0, 5*time.Minute)
	}
	return messages
}

func types(b *testkit.Backend, u *testkit.User) string {
	return testkit.Value[string](b, `SELECT coalesce(string_agg(movement_type, ' ' ORDER BY timestamp), '') FROM timeline_trips WHERE user_id = $1`, u.ID)
}

func getStatus(u *testkit.User) status { return testkit.JSON[status](u.Get(path).Want(200)) }

func waitForSetup(b *testkit.Backend, u *testkit.User, job uuid.UUID) (s status) {
	b.Eventually("the setup ends", func() bool {
		s = testkit.JSON[status](u.Get(path + "/jobs/" + job.String()).Want(200))
		return s.Status == "READY" || s.Status == "FAILED"
	})
	return s
}

func TestSwitchingBoatsOnImportsTheMapAndFindsBoatTrips(t *testing.T) {
	t.Parallel()
	files := &downloads{}
	server := httptest.NewServer(files)
	defer server.Close()
	b := testkit.Start(t, testkit.Env{"GEOPULSE_WATER_DATASET_URL": server.URL})
	files.content = archive(t, b)
	sum := sha256.Sum256(files.content)
	b.Set("system.water-dataset.sha256", strings.ToUpper(hex.EncodeToString(sum[:])))
	anna := b.User("anna")
	anna.Deliver(ferry())
	anna.Rebuild()
	if got := types(b, anna); strings.Contains(got, "BOAT") {
		t.Fatalf("trips without the map: %s", got)
	}
	if s := getStatus(anna); s.Status != "PENDING" || s.DatasetStatus != "NOT_IMPORTED" || s.UserEnvironmentStatus != "PENDING" || s.Phase != "WATER_DATASET_IS_NOT_IMPORTED" ||
		s.JobID != nil || s.DocsURL == nil {
		t.Errorf("status = %+v", s)
	}

	answer := testkit.JSON[struct {
		JobID, BoatSetupJobID *uuid.UUID
		BoatSetupStatus       *status
	}](anna.Put("/preferences/timeline", M{"boatEnabled": true}).Want(200))
	if answer.JobID != nil || answer.BoatSetupJobID == nil || answer.BoatSetupStatus == nil || answer.BoatSetupStatus.Status == "FAILED" {
		t.Fatalf("answer = %+v", answer)
	}
	s := waitForSetup(b, anna, *answer.BoatSetupJobID)
	if s.Status != "READY" || s.DatasetStatus != "READY" || s.UserEnvironmentStatus != "READY" || s.Phase != "BOAT_SETUP_COMPLETED" || s.ProgressPercentage != 100 ||
		s.FeatureCount < 1 || s.Error != nil || s.ProcessedGPSPoints == nil || *s.ProcessedGPSPoints != 100 || *s.DownloadedBytes != int64(len(files.content)) {
		t.Errorf("job = %+v", s)
	}
	if got := types(b, anna); got != "BOAT" { // the trips are the same, only the type is another
		t.Errorf("trips = %s", got)
	}
	if s := getStatus(anna); s.Status != "READY" || s.Phase != "BOAT_SETUP_IS_READY" || s.ProgressPercentage != 100 {
		t.Errorf("status = %+v", s)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM geo_dataset_metadata WHERE source_url = $1 AND source_version = 'water_surfaces_v1' AND license IS NOT NULL`, server.URL); n != 1 {
		t.Error("the map is not described")
	}

	// A rebuild divides the trip at the shore, if the user wants to see the parts of a journey
	b.Exec(`UPDATE users SET timeline_preferences = timeline_preferences || '{"tripDetectionAlgorithm": "multiple"}'`)
	anna.Rebuild()
	if got := types(b, anna); got != "BOAT CAR" {
		t.Errorf("trips after a rebuild = %s", got)
	}
	if why := testkit.Value[string](b, `SELECT explanation->'start'->>'code' || ' ' || (explanation->'start'->'params')::text FROM timeline_trips WHERE movement_type = 'CAR'`); why != `WATER_TRANSITION {"toWater": false}` {
		t.Errorf("the drive begins because of %s", why)
	}
	if n := testkit.Value[int](b, `SELECT count(*) FROM timeline_trips WHERE movement_type = 'BOAT' AND water_evidence_available AND water_distance_meters > 40000
		AND water_distance_ratio > 0.9 AND longest_water_segment_meters > 40000 AND water_sample_count > 50`); n != 1 {
		t.Error("the evidence is not stored with the trip")
	}

	// The second user needs no import, and nobody a second job
	ben := b.User("ben")
	ben.Deliver(ferry())
	job := testkit.JSON[struct{ JobID *uuid.UUID }](ben.Post(path, nil).Want(200)).JobID
	if s := waitForSetup(b, ben, *job); s.Status != "READY" {
		t.Errorf("job = %+v", s)
	}
	again := testkit.JSON[struct {
		JobID  *uuid.UUID
		Status status
	}](ben.Post(path, nil).Want(200))
	if again.JobID != nil || again.Status.Status != "READY" {
		t.Errorf("again = %+v", again)
	}
	anna.Get(path+"/jobs/"+job.String()).WantProblem(404, "BOAT_SETUP_JOB_NOT_FOUND")
}

func TestFailedImports(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(&downloads{content: []byte("this is no archive")})
	t.Cleanup(server.Close)
	missing := httptest.NewServer(&downloads{status: 404})
	t.Cleanup(missing.Close)
	stalled := httptest.NewServer(&downloads{hold: make(chan struct{})})
	t.Cleanup(stalled.Close)
	for name, c := range map[string]struct {
		env  testkit.Env
		want string
	}{
		"no archive":   {testkit.Env{"GEOPULSE_WATER_DATASET_URL": server.URL}, "gzip"},
		"other file":   {testkit.Env{"GEOPULSE_WATER_DATASET_URL": server.URL, "GEOPULSE_WATER_DATASET_SHA256": strings.Repeat("a", 64)}, "checksum mismatch"},
		"not found":    {testkit.Env{"GEOPULSE_WATER_DATASET_URL": missing.URL}, "HTTP 404"},
		"no file":      {testkit.Env{"GEOPULSE_WATER_DATASET_LOCAL_PATH": "/does/not/exist"}, "does not exist"},
		"stands still": {testkit.Env{"GEOPULSE_WATER_DATASET_URL": stalled.URL, "GEOPULSE_WATER_DATASET_DOWNLOAD_STALL_TIMEOUT_SECONDS": "1"}, "stalled"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := testkit.Start(t, c.env)
			u := b.User("anna")
			job := testkit.JSON[struct{ JobID *uuid.UUID }](u.Post(path, nil).Want(200)).JobID
			s := waitForSetup(b, u, *job)
			if s.Status != "FAILED" || s.ErrorCode != "SETUP_FAILED" || s.Phase != "BOAT_SETUP_FAILED" || s.Error == nil || s.Error.Key != "boatSetup.errors.setup_failed" ||
				!strings.Contains(s.Error.Fallback, c.want) {
				t.Errorf("job = %+v, %+v; want %q", s, s.Error, c.want)
			}
			if s := getStatus(u); s.JobID == nil || *s.JobID != *job || s.Status != "FAILED" || s.DatasetStatus != "FAILED" {
				t.Errorf("status = %+v", s)
			}
			// It can be tried again
			if again := testkit.JSON[struct{ JobID *uuid.UUID }](u.Post(path, nil).Want(200)).JobID; again == nil || *again == *job {
				t.Errorf("the second job is %v", again)
			}
		})
	}
}

func TestMapFromAFileForARebuild(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "water.gz")
	b := testkit.Start(t, testkit.Env{"GEOPULSE_WATER_DATASET_LOCAL_PATH": file, "GEOPULSE_TIMELINE_BOAT_ENABLED": "true"})
	u := b.User("anna")
	u.Deliver(ferry())
	b.Set("system.water-dataset.auto-import", "false")
	if _, err := b.Timelines.RebuildAll(t.Context(), u.ID); err == nil || !strings.Contains(err.Error(), "GEOPULSE_WATER_DATASET_LOCAL_PATH") {
		t.Errorf("error = %v", err)
	}
	b.Set("system.water-dataset.auto-import", "true")
	if err := os.WriteFile(file, archive(t, b), 0o600); err != nil {
		t.Fatal(err)
	}
	u.Rebuild()
	if got := types(b, u); got != "BOAT" {
		t.Errorf("trips = %s", got)
	}
}

// Evidence that is there already needs no job, such as after an upgrade.
func TestCompleteEvidenceNeedsNoSetup(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.point(start, 1)
	f.classify(start)
	f.Exec(`DELETE FROM boat_water_evidence_state`)
	if s := testkit.JSON[struct {
		JobID  *uuid.UUID
		Status status
	}](f.user.Post(path, nil).Want(200)); s.JobID != nil || s.Status.Status != "READY" {
		t.Errorf("setup = %+v", s)
	}
	if n := testkit.Value[int](f.Backend, `SELECT count(*) FROM boat_environment_jobs`); n != 0 {
		t.Errorf("%d jobs", n)
	}
}

func TestFailureAfterTheEvidenceIsReported(t *testing.T) {
	t.Parallel()
	f := begin(t)
	f.boats(f.user, false)
	f.user.Deliver(ferry())
	f.user.Rebuild()
	f.Exec(`CREATE FUNCTION refuse() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE 'boom'; END $$`)
	f.Exec(`CREATE TRIGGER refuse BEFORE UPDATE ON timeline_trips FOR EACH ROW EXECUTE FUNCTION refuse()`)
	f.boats(f.user, true)
	job := testkit.JSON[struct{ JobID *uuid.UUID }](f.user.Post(path, nil).Want(200)).JobID
	s := waitForSetup(f.Backend, f.user, *job)
	if s.ErrorCode != "TRIP_RECLASSIFICATION_FAILED" || s.DatasetStatus != "READY" || s.UserEnvironmentStatus != "READY" || !strings.Contains(s.Error.Fallback, "failed to reclassify existing trips") ||
		!strings.Contains(s.Error.Fallback, "boom") {
		t.Errorf("job = %+v, %+v", s, s.Error)
	}
	if s := getStatus(f.user); s.ErrorCode != "TRIP_RECLASSIFICATION_FAILED" { // although everything is ready
		t.Errorf("status = %+v", s)
	}
}

func TestJobThatNeverBeganHasFailed(t *testing.T) {
	t.Parallel()
	f := begin(t)
	id := uuid.New()
	f.Exec(`INSERT INTO boat_environment_jobs (job_id, user_id, status, dataset_status, user_environment_status, phase, progress_percentage, updated_at)
		VALUES ($1, $2, 'QUEUED', 'READY', 'PENDING', 'Boat setup queued', 0, now() - interval '4 minutes')`, id, f.user.ID)
	if s := getStatus(f.user); s.Status != "QUEUED" || s.JobID == nil || s.Phase != "UNKNOWN" {
		t.Errorf("status = %+v", s)
	}
	f.Exec(`UPDATE boat_environment_jobs SET updated_at = now() - interval '6 minutes'`)
	if s := getStatus(f.user); s.Status != "FAILED" || s.ErrorCode != "SETUP_WORKER_STALE" || s.Phase != "BOAT_SETUP_WORKER_DID_NOT_START" || s.DatasetStatus != "READY" || s.UserEnvironmentStatus != "FAILED" {
		t.Errorf("status = %+v", s)
	}
}

// The day of issue #631, with a boat trip out and one back, on which the GPS was quiet for 20 minutes with one wrong point on the shore.
func TestBoatTripsOfARealDay(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	b.Exec(`INSERT INTO geo_dataset_metadata (dataset_name, source_url, feature_count) VALUES ('water_surface_polygons:test', 'test', 1)`)
	version, err := b.Water.Version(t.Context(), b.DB)
	if err != nil {
		t.Fatal(err)
	}
	r := b.Recording("631")
	u := r.NewUser(b, "anna")
	u.Deliver(r.Messages)
	// What is on water was found by the server of the user
	for _, m := range r.Messages {
		if m.OnWater != nil {
			b.Exec(`UPDATE gps_point_environment e SET on_water = $2 FROM gps_points p WHERE p.id = e.gps_point_id AND p.timestamp = $1 AND e.environment_dataset_version = $3`, m.Time, *m.OnWater, version)
		}
	}
	u.Rebuild()
	for _, during := range []string{"2026-05-03T08:30:00Z", "2026-05-03T13:00:00Z"} {
		var kind string
		err := b.DB.QueryRow(t.Context(), `SELECT movement_type FROM timeline_trips WHERE timestamp <= $1::timestamptz AND timestamp + trip_duration * interval '1 second' > $1::timestamptz`, during).Scan(&kind)
		if err != nil && err != pgx.ErrNoRows {
			t.Fatal(err)
		}
		if kind != "BOAT" {
			t.Errorf("at %s: %q, want BOAT\n%s", during, kind, u.Timeline())
		}
	}
}
