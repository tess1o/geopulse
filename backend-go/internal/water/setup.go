package water

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

const (
	pending      = "PENDING"
	running      = "RUNNING"
	ready        = "READY"
	failedStatus = "FAILED"
)

// progress is what changes in the database while a job or an import runs. Empty fields leave what is there.
type progress struct {
	status, dataset, evidence string
	phase                     string
	percent                   int
	downloaded, total         *int64
	processed, points         *int64
	imported                  *int // percent of the file

	// Only of an import
	version  *string
	features int
}

// Status tells how far boat trips are prepared for a user.
type Status struct {
	JobID              *uuid.UUID `json:"jobId,omitempty"`
	Status             string     `json:"status"`
	DatasetStatus      string     `json:"datasetStatus"`
	EnvironmentStatus  string     `json:"userEnvironmentStatus"`
	Phase              string     `json:"phase"`
	ProgressPercentage int        `json:"progressPercentage"`
	DownloadedBytes    *int64     `json:"downloadedBytes,omitempty"`
	TotalBytes         *int64     `json:"totalBytes,omitempty"`
	ProcessedGPSPoints *int64     `json:"processedGpsPoints,omitempty"`
	TotalGPSPoints     *int64     `json:"totalGpsPoints,omitempty"`
	ErrorCode          string     `json:"errorCode,omitempty"`
	Error              *message   `json:"error,omitempty"`
	DocsURL            *string    `json:"docsUrl,omitempty"`
	DatasetVersion     *string    `json:"datasetVersion,omitempty"`
	FeatureCount       int        `json:"featureCount"`
	UpdatedAt          *time.Time `json:"updatedAt,omitempty"`
}

type message struct {
	Key      string `json:"key"`
	Fallback string `json:"fallback"`
}

// The frontend knows these names. The database has them in words, with others in between that it does not know.
var (
	statuses        = []string{pending, "QUEUED", running, ready, failedStatus}
	datasetStatuses = []string{"NOT_IMPORTED", "DOWNLOADING", "IMPORTING", ready, failedStatus}
	phaseNames      = []string{"STARTING_BOAT_SETUP", "BOAT_SETUP_COMPLETED", "RECLASSIFYING_EXISTING_TRIPS", "WATER_DATASET_READY", "PREPARING_WATER_DATASET_ARTIFACT",
		"IMPORTING_WATER_POLYGONS", "USING_LOCAL_WATER_DATASET_FILE", "DOWNLOADING_WATER_DATASET", "GPS_WATER_EVIDENCE_READY", "CLASSIFYING_GPS_WATER_EVIDENCE",
		"WAITING_FOR_WATER_DATASET_IMPORT", "WAITING_FOR_GPS_WATER_EVIDENCE", "BOAT_SETUP_WORKER_DID_NOT_START", "WATER_DATASET_SETUP_FAILED", "BOAT_SETUP_FAILED"}
	errorCodes = []string{"IMPORT_FAILED", "SETUP_FAILED", "TRIP_RECLASSIFICATION_FAILED", "SETUP_WORKER_STALE"}
	notInNames = regexp.MustCompile(`[^A-Z0-9]+`)
)

func nameOf(words string, known []string) string {
	name := notInNames.ReplaceAllString(strings.ToUpper(strings.TrimSpace(words)), "_")
	if !slices.Contains(known, name) {
		return "UNKNOWN"
	}
	return name
}

func (s *Status) setError(code, text *string) {
	if code != nil && *code != "" {
		s.ErrorCode = nameOf(*code, errorCodes)
	}
	if text != nil && strings.TrimSpace(*text) != "" {
		name := "unknown"
		if s.ErrorCode != "" {
			name = strings.ToLower(s.ErrorCode)
		}
		s.Error = &message{"boatSetup.errors." + name, *text}
	}
}

func (s *Service) datasetOrNone(ctx context.Context, version string) (*dataset, error) {
	d, err := s.dataset(ctx)
	if err != nil || d != nil {
		return d, err
	}
	if version != "" {
		return &dataset{Status: ready}, nil
	}
	return &dataset{Status: "NOT_IMPORTED"}, nil
}

func (s *Service) describe(ctx context.Context, j *job) (*Status, error) {
	version, err := s.version(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.datasetOrNone(ctx, version)
	if err != nil {
		return nil, err
	}
	status := &Status{JobID: &j.ID, Status: nameOf(j.Status, statuses), DatasetStatus: nameOf(j.DatasetStatus, datasetStatuses), EnvironmentStatus: nameOf(j.EvidenceStatus, statuses),
		Phase: nameOf(text(j.Phase), phaseNames), ProgressPercentage: j.Percent, DownloadedBytes: j.Downloaded, TotalBytes: j.Total,
		ProcessedGPSPoints: j.ProcessedPoints, TotalGPSPoints: j.TotalPoints, DocsURL: j.DocsURL, DatasetVersion: d.Version, FeatureCount: d.Features, UpdatedAt: &j.UpdatedAt}
	if j.Status == "COMPLETED" {
		status.Status = ready
	}
	status.setError(j.ErrorCode, j.Error)
	return status, nil
}

// Status returns the running job of a user, or else what is there. The last job counts when it has failed.
func (s *Service) Status(ctx context.Context, userID uuid.UUID) (*Status, error) {
	if err := s.endStale(ctx, userID); err != nil {
		return nil, err
	}
	if j, err := s.latestJob(ctx, userID, true); err != nil {
		return nil, err
	} else if j != nil {
		return s.describe(ctx, j)
	}
	version, err := s.version(ctx)
	if err != nil {
		return nil, err
	}
	d, err := s.datasetOrNone(ctx, version)
	if err != nil {
		return nil, err
	}
	now := &Status{Status: pending, DatasetStatus: nameOf(d.Status, datasetStatuses), EnvironmentStatus: pending, Phase: "WATER_DATASET_IS_NOT_IMPORTED",
		DocsURL: new(docsURL), FeatureCount: d.Features, UpdatedAt: d.UpdatedAt}
	now.setError(d.ErrorCode, d.Error)
	if version == "" && (d.Status == "DOWNLOADING" || d.Status == "IMPORTING") {
		// The job of somebody else imports it, or a rebuild that needs it. After a restart the state may be left from before.
		if working, err := s.importRuns(ctx); err != nil {
			return nil, err
		} else if working {
			now.Status, now.Phase, now.ProgressPercentage, now.DownloadedBytes, now.TotalBytes = running, nameOf(text(d.Phase), phaseNames), d.Percent, d.Downloaded, d.Total
			return now, nil
		}
	}
	if version != "" {
		now.DatasetVersion, now.Phase = &version, "GPS_WATER_EVIDENCE_NEEDS_ENRICHMENT"
		complete, err := s.ready(ctx, userID, version)
		if err != nil {
			return nil, err
		}
		if complete {
			now.Status, now.EnvironmentStatus, now.Phase, now.ProgressPercentage = ready, ready, "BOAT_SETUP_IS_READY", 100
		}
	}
	last, err := s.latestJob(ctx, userID, false)
	if err != nil {
		return nil, err
	}
	if last != nil && last.Status == failedStatus && (now.Status != ready || text(last.ErrorCode) == "TRIP_RECLASSIFICATION_FAILED") {
		return s.describe(ctx, last)
	}
	return now, nil
}

func (s *Service) endStale(ctx context.Context, userID uuid.UUID) error {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return err
	}
	minutes := v.Int("system.water-dataset.setup-start-timeout-minutes")
	if minutes <= 0 {
		minutes = 5
	}
	return s.failStale(ctx, userID, time.Duration(minutes)*time.Minute)
}

// Job returns a job of the user.
func (s *Service) Job(ctx context.Context, userID, id uuid.UUID) (*Status, error) {
	if err := s.endStale(ctx, userID); err != nil {
		return nil, err
	}
	j, err := s.job(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if j == nil {
		return nil, problem.NotFound("BOAT_SETUP_JOB_NOT_FOUND", "Boat setup job not found")
	}
	return s.describe(ctx, j)
}

// Start is for a user who has just switched boat trips on.
func (s *Service) Start(ctx context.Context, userID uuid.UUID) (any, *uuid.UUID, error) {
	status, err := s.start(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	return status, status.JobID, nil
}

// start begins a job that prepares boat trips for a user, unless everything is ready or a job is running. The status has the ID of the job,
// if there is one.
func (s *Service) start(ctx context.Context, userID uuid.UUID) (*Status, error) {
	status, err := s.Status(ctx, userID)
	if err != nil {
		return nil, err
	}
	if status.Status != ready {
		// All points may have evidence without anybody knowing it, such as after an upgrade.
		if version, err := s.version(ctx); err != nil {
			return nil, err
		} else if version != "" {
			r, err := s.repairNext(ctx, userID, version, 0)
			if err != nil {
				return nil, err
			}
			if r.Ready {
				if status, err = s.Status(ctx, userID); err != nil {
					return nil, err
				}
			}
		}
	}
	if status.Status == ready || status.JobID != nil && (status.Status == "QUEUED" || status.Status == running) {
		return status, nil
	}
	id := uuid.New()
	if err := s.addJob(ctx, userID, id, status.DatasetStatus); err != nil {
		return nil, err
	}
	if status, err = s.Job(ctx, userID, id); err != nil {
		return nil, err
	}
	s.background.Go(func(ctx context.Context) { s.run(ctx, userID, id) })
	return status, nil
}

func (s *Service) run(ctx context.Context, userID, id uuid.UUID) {
	code, err := s.prepare(ctx, userID, id)
	if err == nil {
		return
	}
	slog.Error("boat trips not prepared", "user", userID, "job", id, "error", err)
	// Also when the server stops: nobody would continue the job.
	ending, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if e := s.failJob(ending, id, code, err.Error()); e != nil {
		slog.Error("failure of a boat setup not recorded", "job", id, "error", e)
	}
}

// prepare returns the code to show with an error.
func (s *Service) prepare(ctx context.Context, userID, id uuid.UUID) (code string, err error) {
	code = "SETUP_FAILED"
	if err := s.updateJob(ctx, id, progress{status: running, phase: "Starting Boat setup", percent: 1}); err != nil {
		return code, err
	}
	src, err := s.source(ctx)
	if err != nil {
		return code, err
	}
	if err := s.ensure(ctx, src, func(ctx context.Context, p progress) error { return s.updateJob(ctx, id, p) }); err != nil {
		return code, err
	}
	version, err := s.version(ctx)
	if err != nil {
		return code, err
	}
	if _, err := s.repair(ctx, userID, version, &id); err != nil {
		return code, err
	}
	if err := s.updateJob(ctx, id, progress{status: running, evidence: ready, phase: "Reclassifying existing trips", percent: 99}); err != nil {
		return code, err
	}
	if err := pg.InTx(ctx, s.db, func(tx pg.DB) error { return s.trips.Classify(ctx, tx, userID) }); err != nil {
		return "TRIP_RECLASSIFICATION_FAILED", fmt.Errorf("Boat setup prepared water evidence but failed to reclassify existing trips: %w", err)
	}
	return code, s.updateJob(ctx, id, progress{status: "COMPLETED", dataset: ready, evidence: ready, phase: "Boat setup completed", percent: 100})
}
