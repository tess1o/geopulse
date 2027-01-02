package generation

import (
	"context"
	"fmt"
	"maps"
	"runtime"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/memory"
)

// Job is a rebuild somebody can follow. It has the fields the frontend shows.
//
//openapi:schema TimelineJobProgress
type Job struct {
	JobID              uuid.UUID      `json:"jobId"`
	UserID             uuid.UUID      `json:"userId"`
	Status             jobStatus      `json:"status"` // QUEUED, RUNNING, COMPLETED or FAILED
	CurrentStep        message        `json:"currentStep"`
	CurrentStepIndex   int            `json:"currentStepIndex"`
	TotalSteps         int            `json:"totalSteps"`
	ProgressPercentage int            `json:"progressPercentage"`
	StartTime          time.Time      `json:"startTime"`
	EndTime            *time.Time     `json:"endTime"`
	ErrorMessage       *string        `json:"errorMessage"`
	Details            map[string]any `json:"details"`
	Type               jobType        `json:"type"`
	Steps              []Step         `json:"steps"`
	PlannedSteps       []string       `json:"plannedSteps"`
	Resources          resources      `json:"resources"`
	Summary            map[string]any `json:"summary"` // what the job worked on and made
	DurationMs         int64          `json:"durationMs"`
	Terminal           bool           `json:"terminal"`
	Active             bool           `json:"active"`
}

// message is a text in the languages of the frontend, which has it by its key.
//
//openapi:schema MessageDescriptor
type message struct {
	// Stable frontend translation key
	Key string `json:"key"`
	// Primitive values used to format the message
	Parameters map[string]any `json:"parameters,omitempty"`
	// English fallback text
	Fallback string `json:"fallback"`
}

// Step is a part of a job, such as reading the points: how long it took, what it counted and how much memory the backend
// used meanwhile.
//
//openapi:schema TimelineJobStep
type Step struct {
	Phase      string         `json:"phase"`
	Title      message        `json:"title"`
	StartedAt  time.Time      `json:"startedAt"`
	EndedAt    *time.Time     `json:"endedAt"`
	Failed     bool           `json:"failed"`
	Counters   map[string]any `json:"counters"`
	MemoryEnd  *jobMemory     `json:"memoryEnd"`
	MemoryMax  jobMemory      `json:"memoryMax"`
	DurationMs int64          `json:"durationMs"`
}

// resources are the limits of the backend, and its highest use of memory since its start, before and after the job. When
// it is higher afterwards, the job has caused that.
//
//openapi:schema TimelineJobResources
type resources struct {
	CPUs                 int   `json:"cpuCount"`
	HeapMax              int64 `json:"heapMaxBytes"`
	ContainerLimit       int64 `json:"containerLimitBytes"`
	ProcessPeakAtStart   int64 `json:"processPeakAtStartBytes"`
	ProcessPeakAtEnd     int64 `json:"processPeakAtEndBytes"`
	ContainerPeakAtStart int64 `json:"containerPeakAtStartBytes"`
	ContainerPeakAtEnd   int64 `json:"containerPeakAtEndBytes"`
}

// What started a job.
const (
	fullRebuild    = "FULL_REBUILD"
	partialRebuild = "PARTIAL_REBUILD"
	correction     = "CORRECTION"
	campaign       = "CAMPAIGN"
	imported       = "IMPORT"
)

// plannedSteps are the steps a job usually has. Merging is only one if it is switched on.
func plannedSteps(kind string) []string {
	if kind == correction {
		return []string{"correctionWindow"} // or everything a rebuild does, if that is not enough
	}
	steps := []string{"preparing", "processingPoints", "geocoding", "postProcessingTrips", "merging", "corrections", "persisting", "finalizing"}
	if kind == campaign {
		steps = append(steps, "badges")
	}
	return steps
}

// phases tells for each message the step it belongs to.
var phases = map[string]string{
	"regenerationQueued": "queued", "cleaningUp": "preparing", "preparingGpsProcessing": "preparing", "readyToProcess": "preparing",
	"preparingBoatSetup": "preparing", "boatEvidenceReady": "preparing",
	"downloadingWaterMap": "preparing", "importingWaterMap": "preparing", "waitingForWaterMap": "preparing", "waterMapReady": "preparing", "checkingPointsForWater": "preparing",
	"processingStateMachine": "processingPoints", "correctionWindow": "correctionWindow",
	"startingLocationResolution": "geocoding", "resolvedFromFavorites": "geocoding", "resolvedFromCache": "geocoding",
	"geocodingLocationProgress": "geocoding", "geocodingComplete": "geocoding", "allResolvedFromFavorites": "geocoding",
	"postProcessingTrips": "postProcessingTrips", "mergingTimeline": "merging", "applyingCorrections": "corrections",
	"persistingTimeline": "persisting", "finalizing": "finalizing", "recalculatingBadges": "badges",
}

var titles = map[string]string{
	"queued": "Waiting to start", "preparing": "Preparing", "processingPoints": "Processing GPS points", "correctionWindow": "Rebuilding the corrected period",
	"geocoding": "Naming stays", "postProcessingTrips": "Post-processing trips", "merging": "Merging stays",
	"corrections": "Applying corrections", "persisting": "Saving the timeline", "finalizing": "Finalizing", "badges": "Recalculating badges",
}

// follower keeps what a running job reports. All methods do nothing on a nil *follower, which is a rebuild nobody follows.
type follower struct {
	mu  sync.Mutex
	job Job
}

func newFollower(userID uuid.UUID, kind string) *follower {
	limits := memory.ReadLimits()
	return &follower{job: Job{JobID: uuid.New(), UserID: userID, Status: "QUEUED", Type: jobType(kind), StartTime: time.Now().UTC(), TotalSteps: 9,
		CurrentStep: progressMessage("initializing", "Initializing timeline generation", nil), PlannedSteps: plannedSteps(kind),
		Details: map[string]any{}, Summary: map[string]any{}, Steps: []Step{},
		Resources: resources{runtime.GOMAXPROCS(0), limits.Heap, limits.Container, limits.ProcessPeak, limits.ProcessPeak, limits.ContainerPeak, limits.ContainerPeak}}}
}

func progressMessage(key, text string, parameters map[string]any) message {
	return message{"timelineJobs.progressMessages." + key, parameters, text}
}

// report says what the job does now. Messages of one step belong to the same phase; the counters are added to it. The
// percentage never goes back.
func (f *follower) report(key, text string, index, percent int, counters map[string]any) {
	if f == nil {
		return
	}
	f.reportWith(key, text, index, percent, counters, counters)
}

// reportWith is like report for a message whose text needs more than the counters.
func (f *follower) reportWith(key, text string, index, percent int, counters, parameters map[string]any) {
	if f == nil {
		return
	}
	usage := memory.Now()
	f.mu.Lock()
	defer f.mu.Unlock()
	phase := phases[key]
	if n := len(f.job.Steps); n == 0 || f.job.Steps[n-1].Phase != phase {
		now := time.Now().UTC()
		f.endStep(now, usage, false)
		f.job.Steps = append(f.job.Steps, Step{Phase: phase, Title: message{Key: "timelineJobs.steps." + phase, Fallback: titles[phase]},
			StartedAt: now, Counters: map[string]any{}, MemoryMax: jobMemory(usage)})
	}
	maps.Copy(f.job.Steps[len(f.job.Steps)-1].Counters, counters)
	maps.Copy(f.job.Details, counters)
	f.job.Status, f.job.CurrentStep, f.job.CurrentStepIndex = "RUNNING", progressMessage(key, text, parameters), index
	f.job.ProgressPercentage = max(f.job.ProgressPercentage, percent)
}

func (f *follower) endStep(at time.Time, usage memory.Usage, failed bool) {
	if len(f.job.Steps) == 0 {
		return
	}
	s := &f.job.Steps[len(f.job.Steps)-1]
	s.EndedAt, s.MemoryEnd, s.MemoryMax, s.Failed = &at, (*jobMemory)(&usage), jobMemory(memory.Usage(s.MemoryMax).Max(usage)), failed
}

// summarize adds what the job worked on or made. Dates are allowed, but no times: they would tell when somebody was where.
func (f *follower) summarize(values map[string]any) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	maps.Copy(f.job.Summary, values)
}

// end is called once. An empty failure means success.
func (f *follower) end(failure string) {
	usage, limits := memory.Now(), memory.ReadLimits()
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	f.endStep(now, usage, failure != "")
	f.job.Resources.ProcessPeakAtEnd, f.job.Resources.ContainerPeakAtEnd = limits.ProcessPeak, limits.ContainerPeak
	f.job.EndTime = &now
	if failure != "" {
		f.job.Status, f.job.ErrorMessage = "FAILED", &failure
		return
	}
	f.job.Status, f.job.CurrentStepIndex, f.job.ProgressPercentage = "COMPLETED", f.job.TotalSteps, 100
	f.job.CurrentStep = progressMessage("completed", "Timeline generation completed", nil)
}

// sample adds a measurement of the memory to the current step.
func (f *follower) sample(usage memory.Usage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := len(f.job.Steps); n > 0 {
		f.job.Steps[n-1].MemoryMax = jobMemory(memory.Usage(f.job.Steps[n-1].MemoryMax).Max(usage))
	}
}

// watchMemory measures once a second until ctx ends, because a step may need its memory only for a moment.
func (f *follower) watchMemory(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			f.sample(memory.Now())
		}
	}
}

func (f *follower) running() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.job.EndTime == nil
}

// snapshot returns a copy that does not change any more.
func (f *follower) snapshot() Job {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	since := func(start time.Time, end *time.Time) int64 {
		if end == nil {
			end = &now
		}
		return end.Sub(start).Milliseconds()
	}
	j := f.job
	j.Details, j.Summary, j.Steps = maps.Clone(j.Details), maps.Clone(j.Summary), slices.Clone(j.Steps)
	for i := range j.Steps {
		s := &j.Steps[i]
		s.Counters, s.DurationMs = maps.Clone(s.Counters), since(s.StartedAt, s.EndedAt)
	}
	j.DurationMs, j.Active, j.Terminal = since(j.StartTime, j.EndTime), j.EndTime == nil, j.EndTime != nil
	return j
}

// pointCount reports how many of the points are processed.
type pointCount struct {
	job         *follower
	done, total int
}

// countPoints prepares the progress of reading the points of a period. Counting them takes time, so it is only done for a job.
func (t *Session) countPoints(ctx context.Context, from, until Micros) (*pointCount, error) {
	c := &pointCount{job: t.job}
	if t.job == nil {
		return c, nil
	}
	var err error
	if c.total, err = countPoints(ctx, t.Tx, t.UserID, from, until); err != nil {
		return c, err
	}
	t.job.summarize(map[string]any{"gpsPoints": c.total})
	if until == endOfTime { // else it is a part of rebuilding the corrected period
		t.job.report("readyToProcess", fmt.Sprintf("Ready to process %d GPS points", c.total), 3, 35, map[string]any{"totalGpsPoints": c.total})
	}
	c.report()
	return c, nil
}

func (c *pointCount) processed() {
	if c.done++; c.done%pointsAtOnce == 0 {
		c.report()
	}
}

func (c *pointCount) report() {
	if c.job == nil {
		return
	}
	percent, counters := 40, map[string]any{"processedPoints": c.done}
	if c.total > 0 {
		percent += min(15, 15*c.done/c.total)
		counters["totalPoints"], counters["pointsRemaining"] = c.total, c.total-c.done
	}
	c.job.report("processingStateMachine", "Processing GPS points through state machine", 4, percent, counters)
}

//openapi:schema TimelineJobMemory
type jobMemory memory.Usage

//openapi:schema JobStatus1
type jobStatus string

const (
	jobQueued    jobStatus = "QUEUED"
	jobRunning   jobStatus = "RUNNING"
	jobCompleted jobStatus = "COMPLETED"
	jobFailed    jobStatus = "FAILED"
)

//openapi:schema TimelineJobType
type jobType string

const (
	jobFullRebuild    jobType = "FULL_REBUILD"
	jobPartialRebuild jobType = "PARTIAL_REBUILD"
	jobCorrection     jobType = "CORRECTION"
	jobImport         jobType = "IMPORT"
	jobCampaign       jobType = "CAMPAIGN"
	jobOther          jobType = "OTHER"
)
