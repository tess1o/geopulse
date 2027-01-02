package export

import (
	"context"
	"os"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema ExportFormat
type Format string

const (
	native    Format = "geopulse"
	gpx       Format = "gpx"
	ownTracks Format = "owntracks"
	geoJSON   Format = "geojson"
	csv       Format = "csv"
	debug     Format = "debug"
)

// label is how messages call the format.
func (f Format) label() string {
	switch f {
	case native:
		return "GeoPulse"
	case ownTracks:
		return "OwnTracks"
	case geoJSON:
		return "GeoJSON"
	case gpx:
		return "GPX"
	case csv:
		return "CSV"
	}
	return string(f)
}

// Request says what a file shall have.
type Request struct {
	Format    Format
	Types     []string // of data, for the native format
	From, To  time.Time
	GPX       gpxLayout
	OwnTracks ownTracksLayout
	Debug     *debugOptions
}

//openapi:schema GpxLayout
type gpxLayout string

const (
	oneFile gpxLayout = "single"
	perTrip gpxLayout = "zip-per-trip"
	perDay  gpxLayout = "zip-per-day"
)

//openapi:schema OwnTracksLayout
type ownTracksLayout string

const (
	ocat  ownTracksLayout = "ocat"
	array ownTracksLayout = "array"
)

type status string

const (
	processing status = "processing"
	completed  status = "completed"
	failed     status = "failed"
)

// job makes one file. It is in the memory only, as the file is of no use after a restart.
type job struct {
	Request
	id        uuid.UUID
	userID    uuid.UUID
	createdAt time.Time
	stop      context.CancelFunc

	mu       sync.Mutex
	state    status
	progress int
	message  *problem.Message
	ended    *time.Time
	failure  string
	file     *file
}

// file is on the disk until the job expires.
type file struct {
	path, extension, contentType string
	size                         int64
}

func (j *job) report(percent int, step, text string, parameters map[string]any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if parameters == nil {
		parameters = map[string]any{}
	}
	j.progress, j.message = min(100, max(0, percent)), &problem.Message{Key: "exports.progressMessages." + step, Parameters: parameters, Fallback: text}
}

func (j *job) set(stop context.CancelFunc) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.stop = stop
}

func (j *job) finish(f *file, err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.ended = new(time.Now().UTC())
	if err != nil {
		j.state, j.failure, j.progress = failed, err.Error(), 0
		return
	}
	j.state, j.file, j.progress = completed, f, 100
}

func (j *job) is(s status) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state == s
}

// remove stops the work and deletes the file.
func (j *job) remove() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.stop()
	if j.file != nil {
		_ = os.Remove(j.file.path)
	}
}
