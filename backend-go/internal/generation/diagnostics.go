package generation

import (
	"context"
	"log/slog"
	"runtime"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// Diagnostics explains why a job was slow or failed, in a text that users can copy into a public bug report. So it must
// not contain who the user is, coordinates, names of places, times of events, or addresses and keys of other servers.
type Diagnostics struct {
	db       pg.DB
	configs  *timelineconfig.Store
	settings *settings.Store
	geocoder Geocoder
	cfg      *config.Config
	version  string
}

func NewDiagnostics(db pg.DB, configs *timelineconfig.Store, settings *settings.Store, geocoder Geocoder, cfg *config.Config, version string) *Diagnostics {
	return &Diagnostics{db, configs, settings, geocoder, cfg, version}
}

//
//openapi:schema -
//openapi:opaque map
type report struct {
	Job         reportedJob     `json:"job"`
	Summary     map[string]any  `json:"summary"`
	Steps       []Step          `json:"steps"`
	Resources   resources       `json:"resources"`
	Application application     `json:"application"`
	Settings    reportedOptions `json:"settings"`
	Database    database        `json:"database"`
}

//
//openapi:schema -
type reportedJob struct {
	ID           uuid.UUID  `json:"id"`
	Type         string     `json:"type"`
	Status       string     `json:"status"`
	StartTime    time.Time  `json:"startTime"`
	EndTime      *time.Time `json:"endTime"`
	DurationMs   int64      `json:"durationMs"`
	ErrorMessage *string    `json:"errorMessage"`
}

//
//openapi:schema -
type application struct {
	Version       string            `json:"version"`
	Build         string            `json:"build"` // the Java backend has jvm or native here
	CPUs          int               `json:"cpuCount"`
	MemoryOptions map[string]string `json:"memoryOptions"`
}

//
//openapi:schema -
type reportedOptions struct {
	Threads   int                    `json:"timelineProcessingThreads"`
	Geocoding geocodingOptions       `json:"geocoding"`
	Timeline  *timelineconfig.Config `json:"timeline,omitempty"`
}

//
//openapi:schema -
type geocodingOptions struct {
	Primary  string `json:"primaryProvider"`
	Fallback string `json:"fallbackProvider"`
	DelayMs  int64  `json:"delayBetweenExternalCallsMs"`
}

//
//openapi:schema -
type database struct {
	PoolMax int32 `json:"poolMaxSize"`
	*databaseSettings
}

//
//openapi:schema -
type databaseSettings struct {
	Postgres       string `json:"postgresVersion"`
	PostGIS        string `json:"postgisVersion"`
	SharedBuffers  string `json:"sharedBuffers"`
	WorkMem        string `json:"workMem"`
	MaxConnections string `json:"maxConnections"`
}

// of describes a job. What cannot be read is left out, because the rest is useful as well.
func (d *Diagnostics) of(ctx context.Context, job *Job) (*report, error) {
	r := &report{
		Job:         reportedJob{job.JobID, string(job.Type), string(job.Status), job.StartTime, job.EndTime, job.DurationMs, job.ErrorMessage},
		Summary:     job.Summary,
		Steps:       job.Steps,
		Resources:   job.Resources,
		Application: application{d.version, "go " + runtime.Version(), runtime.GOMAXPROCS(0), d.cfg.MemoryOptions},
		Settings:    reportedOptions{Threads: d.cfg.TimelineWorkers},
		Database:    database{PoolMax: d.cfg.Database.MaxConns},
	}
	values, err := d.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	r.Settings.Geocoding.Primary = values.String("geocoding.primary-provider")
	r.Settings.Geocoding.Fallback = values.String("geocoding.fallback-provider")
	r.Settings.Geocoding.DelayMs = d.geocoder.Pause(ctx).Milliseconds()
	if options, err := d.configs.ForUser(ctx, job.UserID); err != nil {
		slog.Warn("no timeline options for the diagnostics", "error", err)
	} else {
		r.Settings.Timeline = &options
	}
	if r.Database.databaseSettings, err = readDatabaseSettings(ctx, d.db); err != nil {
		slog.Warn("no database settings for the diagnostics", "error", err)
	}
	return r, nil
}
