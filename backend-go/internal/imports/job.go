package imports

import (
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type Format string

const (
	ownTracks Format = "owntracks"
	gpx       Format = "gpx"
	gpxZip    Format = "gpx-zip"
	google    Format = "google-timeline"
	geoJSON   Format = "geojson"
	csv       Format = "csv"
	native    Format = "geopulse"
	photos    Format = "immich" // not a file
	debug     Format = "debug"
)

//openapi:schema ImportOptions
type Options struct {
	// Data types to import from a GeoPulse export archive. Ignored by other formats. All data types found in the archive are imported when omitted.
	Types []string `json:"dataTypes" example:"[\"rawgps\", \"favorites\"]"` // of the native format; nil for all
	// Only import data at or after this time (ISO-8601 instant). Send together with endTime. No filtering when both are omitted.
	From *time.Time `json:"startTime" example:"2026-01-01T00:00:00Z"`
	// Only import data at or before this time (ISO-8601 instant). Send together with startTime. No filtering when both are omitted.
	To *time.Time `json:"endTime" example:"2026-01-31T23:59:59Z"`
	// Delete existing data in the imported date range before importing. Favorites are not time-based: when favorites are included, all existing favorites
	// are replaced by the archive's favorites regardless of the date range, and the timeline is regenerated in full.
	Clear bool `json:"clearDataBeforeImport" openapi:"default=false"` // the data of the same period
}

func (o *Options) check() error {
	switch {
	case (o.From == nil) != (o.To == nil):
		return problem.BadRequest("INVALID_DATE_RANGE", "startTime and endTime must be sent together")
	case o.From != nil && o.From.After(*o.To):
		return problem.BadRequest("INVALID_DATE_RANGE", "Start time must be before end time")
	}
	return nil
}

func (o *Options) includes(t time.Time) bool {
	return o.From == nil || !t.Before(*o.From) && !t.After(*o.To)
}

//openapi:schema ImportStatus
type status string

const (
	validating status = "validating"
	processing status = "processing"
	completed  status = "completed"
	failed     status = "failed"
)

//openapi:schema ImportPhase
type phase string

const (
	phaseValidating phase = "validating"
	importing       phase = "importing"
	clearing        phase = "clearing_existing_data"
	generating      phase = "timeline_generation"
	phaseCompleted  phase = "completed"
	phaseFailed     phase = "failed"
)

// job imports one file. It is in the memory only: when the server stops, nothing of the file is saved.
type job struct {
	Options
	id        uuid.UUID
	userID    uuid.UUID
	format    Format
	name      string // of the file, for the user
	path      string // of our copy, or ""
	size      int64
	photos    *immich.PhotoFilter
	debug     *debugOptions
	createdAt time.Time

	mu       sync.Mutex
	state    status
	phase    phase
	progress int
	text     string
	types    []string // in the file
	failure  string
	ended    *time.Time
	rebuild  *uuid.UUID // the job of the timeline
	coverage string     // updating or off, when points have changed
	report   *debugReport
}

func newJob(userID uuid.UUID, format Format, name string, o Options) *job {
	j := &job{Options: o, id: uuid.New(), userID: userID, format: format, name: name, createdAt: time.Now().UTC(), state: validating, text: "Validating file format..."}
	if format != native {
		j.types = []string{rawPoints}
	}
	return j
}

func (j *job) set(change func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	change()
}

func (j *job) say(percent int, text string) { j.set(func() { j.progress, j.text = percent, text }) }

func (j *job) active() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state == validating || j.state == processing
}

func (j *job) finish(err error) {
	j.set(func() {
		j.ended = new(time.Now().UTC())
		if err != nil {
			j.state, j.failure, j.progress = failed, err.Error(), 0
			return
		}
		j.state, j.progress, j.text = completed, 100, "Import completed successfully"
	})
}

const estimate = 2 * time.Minute

//openapi:schema ImportJobResponse
type response struct {
	ID        uuid.UUID        `json:"importJobId"`
	Status    status           `json:"status"`
	Phase     phase            `json:"phase"`
	Name      string           `json:"uploadedFileName"`
	Size      int64            `json:"fileSizeBytes"`
	Types     []string         `json:"detectedDataTypes,omitzero"`
	Estimated time.Time        `json:"estimatedProcessingTime"`
	Message   *problem.Message `json:"progressMessage,omitzero"`
	Error     *problem.Message `json:"error,omitzero"`
	Progress  int              `json:"progress"`
	CreatedAt time.Time        `json:"createdAt"`
	EndedAt   *time.Time       `json:"completedAt,omitzero"`
	Rebuild   *uuid.UUID       `json:"timelineJobId,omitzero"`
	Coverage  coverageUpdate   `json:"coverageUpdate,omitzero"`
}

func (j *job) response() response {
	j.mu.Lock()
	defer j.mu.Unlock()
	r := response{ID: j.id, Status: j.state, Phase: phase(j.state), Name: j.name, Size: j.size, Types: j.types, Estimated: j.createdAt.Add(estimate), Progress: j.progress,
		CreatedAt: j.createdAt, Rebuild: j.rebuild, Coverage: coverageUpdate(j.coverage)}
	if j.state == completed {
		r.EndedAt = j.ended
	}
	if j.state == processing {
		r.Phase = j.phase
	}
	say := func(key, text string) *problem.Message {
		if text == "" {
			return nil
		}
		return &problem.Message{Key: key, Parameters: map[string]any{"progress": j.progress}, Fallback: text}
	}
	r.Message, r.Error = say("imports.phase."+string(r.Phase), j.text), say("imports.failed", j.failure)
	return r
}

//openapi:schema -
type fileFormat string

const (
	formOwnTracks fileFormat = "owntracks"
	formGPX       fileFormat = "gpx"
	formGoogle    fileFormat = "google-timeline"
	formGeoJSON   fileFormat = "geojson"
	formCSV       fileFormat = "csv"
	formGeoPulse  fileFormat = "geopulse"
)

//openapi:schema ImportCoverageUpdate
type coverageUpdate string

const (
	coverageUpdating coverageUpdate = "updating"
	coverageOff      coverageUpdate = "off"
)
