package generation_test

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/testkit"
)

func TestTimelineJobLookupValidatesIDAndOwnership(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	owner, other := b.User("owner"), b.User("other")
	job := testkit.JSON[struct{ JobID string }](owner.Post("/timeline/jobs", nil).Want(200))
	for _, suffix := range []string{"", "/diagnostics"} {
		owner.Get("/timeline/jobs/not-a-uuid"+suffix).WantProblem(400, "INVALID_TIMELINE_JOB_ID")
		owner.Get("/timeline/jobs/00000000-0000-0000-0000-000000000000"+suffix).WantProblem(404, "TIMELINE_JOB_NOT_FOUND")
		owner.Get("/timeline/jobs/" + job.JobID + suffix).Want(200)
		other.Get("/timeline/jobs/"+job.JobID+suffix).WantProblem(403, "TIMELINE_JOB_ACCESS_DENIED")
	}
}

type memory struct{ HeapUsedBytes, ProcessBytes, ContainerBytes int64 }

type job struct {
	JobID, Type, Status string
	ProgressPercentage  int
	ErrorMessage        *string
	CurrentStep         struct{ Key, Fallback string }
	Steps               []struct {
		Phase                string
		Title                struct{ Key, Fallback string }
		StartedAt            time.Time
		EndedAt              *time.Time
		DurationMs           int64
		Failed               bool
		Counters             map[string]any
		MemoryEnd, MemoryMax *memory
	}
	PlannedSteps []string
	Summary      map[string]any
	Details      map[string]any
	Resources    struct {
		CPUCount     int
		HeapMaxBytes int64
	}
}

func (j *job) phases() (phases []string) {
	for _, s := range j.Steps {
		phases = append(phases, s.Phase)
	}
	return phases
}

// runJob starts a rebuild of everything and returns the job when it has ended.
func runJob(b *testkit.Backend, u *testkit.User) (id string, done job) {
	id = testkit.JSON[struct{ JobID string }](u.Post("/timeline/jobs", nil).Want(200)).JobID
	b.Eventually("the job ends", func() bool {
		done = testkit.JSON[job](u.Get("/timeline/jobs/" + id).Want(200))
		return done.Status == "COMPLETED" || done.Status == "FAILED"
	})
	return id, done
}

func TestJobRecordsStepsAndServesDiagnosticsWithoutPersonalData(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t, testkit.Env{"GOMEMLIMIT": "400MiB", "GEOPULSE_TIMELINE_PROCESSING_THREADS": "3"})
	owner := b.User("owner")
	home, office := testkit.Place{Lat: 49.83711, Lon: 24.02122}, testkit.Place{Lat: 49.87733, Lon: 24.09344}
	day := time.Date(2024, 8, 15, 0, 0, 0, 0, time.UTC)
	at := func(hour int) time.Time { return day.Add(time.Duration(hour) * time.Hour) }
	owner.Record(new(testkit.Track).Stay(home, at(0), at(8)).Drive(home, office, at(8).Add(time.Minute), at(9).Add(-time.Minute)).Stay(office, at(9), at(17)))
	owner.Post("/favorites/points", testkit.M{"name": "Secret home", "lat": home.Lat, "lon": home.Lon}).Want(201)
	owner.WaitForRebuild()

	id, done := runJob(b, owner)
	if done.Status != "COMPLETED" || done.Type != "FULL_REBUILD" || done.ProgressPercentage != 100 || done.CurrentStep.Fallback != "Timeline generation completed" {
		t.Errorf("job = %+v", done)
	}
	want := []string{"preparing", "processingPoints", "geocoding", "postProcessingTrips", "merging", "corrections", "persisting", "finalizing"}
	if got := done.phases(); !slices.Equal(got, want) {
		t.Errorf("steps = %v, want %v", got, want)
	}
	for i, s := range done.Steps {
		if s.EndedAt == nil || s.DurationMs < 0 || s.Failed || s.Title.Key != "timelineJobs.steps."+s.Phase || s.Title.Fallback == "" {
			t.Errorf("step = %+v", s)
		}
		if s.MemoryEnd == nil || s.MemoryEnd.HeapUsedBytes <= 0 || s.MemoryMax.HeapUsedBytes < s.MemoryEnd.HeapUsedBytes {
			t.Errorf("memory of %s = %+v, %+v", s.Phase, s.MemoryEnd, s.MemoryMax)
		}
		if i > 0 && !s.StartedAt.Equal(*done.Steps[i-1].EndedAt) {
			t.Errorf("%s does not begin when the step before ends", s.Phase)
		}
	}
	points := float64(testkit.Value[int](b, `SELECT count(*) FROM gps_points`))
	if c := done.Steps[1].Counters; c["processedPoints"] != points || c["totalPoints"] != points || c["pointsRemaining"] != 0.0 {
		t.Errorf("counters of the points = %v, want %v", c, points)
	}
	if c := done.Steps[2].Counters; c["totalLocations"] != 2.0 || c["favoritesResolved"] != 1.0 || c["cachedResolved"] != 1.0 || c["externalPending"] != 0.0 {
		t.Errorf("counters of the places = %v", c)
	}
	if !slices.Equal(done.PlannedSteps, want) {
		t.Errorf("planned = %v", done.PlannedSteps)
	}
	for name, value := range map[string]any{"rebuiltFrom": "all", "gpsPoints": points, "stays": 2.0, "trips": 1.0, "dataGaps": 1.0,
		"correctionsApplied": 0.0, "correctionsNotApplied": 0.0} {
		if done.Summary[name] != value {
			t.Errorf("summary %s = %v, want %v", name, done.Summary[name], value)
		}
	}
	if done.Resources.CPUCount < 1 || done.Resources.HeapMaxBytes == 0 {
		t.Errorf("resources = %+v", done.Resources)
	}

	body := owner.Get("/timeline/jobs/" + id + "/diagnostics").Want(200)
	type diagnostics struct {
		Job         struct{ ID, Type, Status string }
		Steps       []struct{ Phase string }
		Resources   struct{ CPUCount int }
		Application struct {
			Version, Build string
			CPUCount       int
			MemoryOptions  map[string]string
		}
		Settings struct {
			TimelineProcessingThreads int
			Geocoding                 struct{ PrimaryProvider, FallbackProvider string }
			Timeline                  map[string]any
		}
		Database struct {
			PoolMaxSize                                                             int
			PostgresVersion, PostgisVersion, SharedBuffers, WorkMem, MaxConnections string
		}
	}
	d := testkit.JSON[diagnostics](body)
	if d.Job.ID != id || d.Job.Type != "FULL_REBUILD" || len(d.Steps) != len(want) || d.Resources.CPUCount < 1 || d.Application.Version != "test" ||
		d.Application.Build == "" || d.Application.MemoryOptions["GOMEMLIMIT"] != "400MiB" || d.Settings.TimelineProcessingThreads != 3 ||
		d.Settings.Geocoding.PrimaryProvider != "nominatim" || d.Settings.Timeline["staypointRadiusMeters"] == nil || d.Database.PoolMaxSize < 7 ||
		d.Database.PostgresVersion == "" || d.Database.PostgisVersion == "" || d.Database.SharedBuffers == "" || d.Database.WorkMem == "" || d.Database.MaxConnections == "" {
		t.Errorf("diagnostics = %+v", d)
	}
	for _, private := range []string{owner.Email, owner.ID.String(), "49.83711", "24.02122", "49.87733", "Secret home", "2024-08-15T", b.Geocoder.URL()} {
		if strings.Contains(string(body.Body), private) {
			t.Errorf("the diagnostics contain %q", private)
		}
	}
	if !jsontext.Value(body.Body).IsValid() {
		t.Error("the diagnostics are not JSON")
	}
}

func TestFailedJobEndsItsStepAsFailed(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	owner := b.User("owner")
	home := testkit.Place{Lat: 49.83711, Lon: 24.02122}
	day := time.Date(2024, 8, 15, 0, 0, 0, 0, time.UTC)
	owner.Record(new(testkit.Track).Stay(home, day, day.Add(8*time.Hour)))
	b.Exec(`ALTER TABLE timeline_stays ADD CONSTRAINT refuse_all CHECK (false) NOT VALID`)

	_, done := runJob(b, owner)
	last := done.Steps[len(done.Steps)-1]
	if done.Status != "FAILED" || done.ErrorMessage == nil || last.Phase != "persisting" || !last.Failed || last.EndedAt == nil || last.MemoryEnd == nil {
		t.Errorf("job = %+v", done)
	}
	if done.Steps[0].Failed || strings.Contains(*done.ErrorMessage, "refuse_all") {
		t.Errorf("job = %+v, %s", done, *done.ErrorMessage)
	}
}

func TestCorrectionJobRebuildsOnlyItsPeriod(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	owner := b.User("owner")
	home, office := testkit.Place{Lat: 49.83711, Lon: 24.02122}, testkit.Place{Lat: 49.87733, Lon: 24.09344}
	track := new(testkit.Track)
	for day := range 6 {
		at := func(hour int) time.Time { return time.Date(2024, 8, 10+day, hour, 0, 0, 0, time.UTC) }
		drive := func(from, to testkit.Place, hour int) {
			track.Drive(from, to, at(hour).Add(time.Minute), at(hour+1).Add(-time.Minute))
		}
		track.Stay(home, at(0), at(8))
		drive(home, office, 8)
		track.Stay(office, at(9), at(17))
		drive(office, home, 17)
		track.Stay(home, at(18), at(23))
	}
	owner.Record(track)
	owner.Rebuild()
	stay := owner.Stays()[4]
	owner.Post("/timeline/corrections", testkit.M{"op": "SET_LABEL", "anchorStart": stay.Start, "anchorEnd": stay.Start.Add(stay.Duration),
		"payload": testkit.M{"visitName": "Lunch"}}).Want(200)
	owner.WaitForRebuild()
	history := testkit.JSON[[]job](owner.Get("/timeline/jobs/history").Want(200))
	if len(history) != 1 || history[0].Type != "CORRECTION" || !slices.Equal(history[0].PlannedSteps, []string{"correctionWindow"}) ||
		!slices.Contains(history[0].phases(), "correctionWindow") || slices.Contains(history[0].phases(), "preparing") {
		t.Errorf("jobs = %+v", history)
	}
}

// Stays at one place never have exactly the same coordinate. The provider must be asked once for each place, because public
// providers allow one request a second.
func TestNearbyStaysNeedOneLookup(t *testing.T) {
	t.Parallel()
	b := testkit.Start(t)
	owner := b.User("owner")
	track := new(testkit.Track)
	for day := range 6 {
		at := func(hour int) time.Time { return time.Date(2024, 8, 10+day, hour, 0, 0, 0, time.UTC) }
		shift := float64(day) * 0.00002 // about 2 m
		home, office := testkit.Place{Lat: 49.83711 + shift, Lon: 24.02122}, testkit.Place{Lat: 49.87733 + shift, Lon: 24.09344}
		track.Stay(home, at(0), at(8)).Drive(home, office, at(8).Add(time.Minute), at(9).Add(-time.Minute)).Stay(office, at(9), at(17))
	}
	owner.Record(track)
	_, done := runJob(b, owner)
	if stays := len(owner.Stays()); stays != 12 {
		t.Fatalf("%d stays, want 12", stays)
	}
	if calls := b.Geocoder.Calls(); calls != 2 {
		t.Errorf("the provider was asked %d times, want 2", calls)
	}
	if c := done.Steps[2].Counters; c["externalCompleted"] != 2.0 || c["individualResolved"] != 10.0 || c["cachedResolved"] != 10.0 || c["totalResolved"] != 12.0 {
		t.Errorf("counters = %v", c)
	}
}
