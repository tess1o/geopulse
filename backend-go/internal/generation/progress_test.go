package generation

import (
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/memory"
)

func phasesOf(j Job) (phases []string) {
	for _, s := range j.Steps {
		phases = append(phases, s.Phase)
	}
	return phases
}

func TestMessagesOfOneStepAreOneStep(t *testing.T) {
	f := newFollower(uuid.New(), fullRebuild)
	if j := f.snapshot(); j.Status != "QUEUED" || !j.Active || len(j.Steps) != 0 || j.Resources.CPUs < 1 {
		t.Errorf("queued = %+v", j)
	}
	f.report("cleaningUp", "", 2, 10, nil)
	f.report("preparingGpsProcessing", "", 3, 25, nil)
	f.report("processingStateMachine", "", 4, 40, map[string]any{"processedPoints": 5000})
	f.report("processingStateMachine", "", 4, 55, map[string]any{"processedPoints": 10000})
	f.report("startingLocationResolution", "", 4, 55, map[string]any{"totalLocations": 30})
	// The percentage must not go back, whatever a later message says
	f.reportWith("geocodingLocationProgress", "Geocoding location 1/10", 4, 40, map[string]any{"externalCompleted": 3}, map[string]any{"current": 1})
	f.summarize(map[string]any{"gpsPoints": 42})

	j := f.snapshot()
	if got := phasesOf(j); !slices.Equal(got, []string{"preparing", "processingPoints", "geocoding"}) {
		t.Errorf("steps = %v", got)
	}
	if j.ProgressPercentage != 55 || j.CurrentStep.Fallback != "Geocoding location 1/10" || j.CurrentStep.Parameters["current"] != 1 || j.Status != "RUNNING" {
		t.Errorf("job = %+v", j)
	}
	points, places := j.Steps[1], j.Steps[2]
	if points.Counters["processedPoints"] != 10000 || !points.EndedAt.Equal(places.StartedAt) || points.MemoryEnd == nil {
		t.Errorf("points = %+v", points)
	}
	if len(places.Counters) != 2 || places.EndedAt != nil || places.MemoryEnd != nil || places.MemoryMax.Heap <= 0 {
		t.Errorf("places = %+v", places)
	}
	if len(j.Details) != 3 || len(j.Summary) != 1 {
		t.Errorf("details %v, summary %v", j.Details, j.Summary)
	}

	// The copy is not changed by what comes later
	f.report("geocodingComplete", "", 4, 70, map[string]any{"externalCompleted": 4})
	if places.Counters["externalCompleted"] != 3 {
		t.Error("a snapshot changes")
	}
	f.end("")
	if j := f.snapshot(); len(j.Steps) != 3 || j.Steps[2].EndedAt == nil || j.Status != "COMPLETED" || !j.Terminal || j.ProgressPercentage != 100 {
		t.Errorf("completed = %+v", j)
	}
}

func TestStepReachedAgainIsNewStep(t *testing.T) {
	f := newFollower(uuid.New(), fullRebuild)
	for _, key := range []string{"startingLocationResolution", "mergingTimeline", "applyingCorrections", "startingLocationResolution", "persistingTimeline"} {
		f.report(key, "", 4, 50, nil)
	}
	if got := phasesOf(f.snapshot()); !slices.Equal(got, []string{"geocoding", "merging", "corrections", "geocoding", "persisting"}) {
		t.Errorf("steps = %v", got)
	}
}

func TestStepKeepsItsHighestMemory(t *testing.T) {
	f := newFollower(uuid.New(), fullRebuild)
	f.sample(memory.Usage{Heap: 1}) // no step yet
	f.report("processingStateMachine", "", 4, 40, nil)
	f.sample(memory.Usage{Heap: math.MaxInt64 / 2, Process: 1, Container: 1})
	f.sample(memory.Usage{Heap: 1, Process: 1, Container: 1})
	f.end("")
	s := f.snapshot().Steps[0]
	if s.MemoryMax.Heap != math.MaxInt64/2 || s.MemoryEnd.Heap >= s.MemoryMax.Heap || s.MemoryMax.Process < 1 {
		t.Errorf("memory = %+v, at the end %+v", s.MemoryMax, s.MemoryEnd)
	}
}

func TestPlannedStepsAreKnown(t *testing.T) {
	for _, kind := range []string{fullRebuild, partialRebuild, correction, campaign} {
		for _, phase := range plannedSteps(kind) {
			if titles[phase] == "" {
				t.Errorf("%s has no title", phase)
			}
		}
	}
	for key, phase := range phases {
		if titles[phase] == "" {
			t.Errorf("the step %s of %s has no title", phase, key)
		}
	}
}

func TestRebuildNobodyFollows(t *testing.T) {
	var f *follower
	f.report("cleaningUp", "", 2, 10, nil)
	f.reportWith("cleaningUp", "", 2, 10, nil, nil)
	f.summarize(map[string]any{"stays": 1})
}
