// Package reconcile keeps track of jobs that look up addresses again. A user has one at a time. The jobs are only in
// memory: after a restart the user starts another one.
package reconcile

import (
	"context"
	"maps"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
)

const keep = 24 * time.Hour

//openapi:schema JobStatus
type Status string

const (
	queued    Status = "QUEUED"
	running   Status = "RUNNING"
	completed Status = "COMPLETED"
	failed    Status = "FAILED"
)

// Job is the progress of a job, with the fields the frontend shows.
type Job struct {
	JobID              uuid.UUID      `json:"jobId"`
	UserID             uuid.UUID      `json:"userId"`
	Status             Status         `json:"status"`
	ProviderName       string         `json:"providerName"`
	ProgressPercentage int            `json:"progressPercentage"`
	TotalItems         int            `json:"totalItems"`
	ProcessedItems     int            `json:"processedItems"`
	SuccessCount       int            `json:"successCount"`
	FailedCount        int            `json:"failedCount"`
	StartTime          time.Time      `json:"startTime"`
	EndTime            *time.Time     `json:"endTime"`
	ErrorMessage       *string        `json:"errorMessage"`
	Metadata           map[string]any `json:"metadata"`
	Terminal           bool           `json:"terminal"`
	Active             bool           `json:"active"`
	DurationMs         int64          `json:"durationMs"`
}

type Jobs struct {
	background *background.Group

	mu   sync.Mutex
	jobs map[uuid.UUID]*Job
}

func NewJobs(background *background.Group) *Jobs {
	return &Jobs{background: background, jobs: map[uuid.UUID]*Job{}}
}

// Start runs a job over some items in the background. If the user has a job already, it returns that one and false.
func (j *Jobs) Start(userID uuid.UUID, provider string, items []int64, reconcile func(context.Context, int64) error) (uuid.UUID, bool) {
	return j.StartBatch(userID, provider, len(items), nil, func(ctx context.Context, report func(error, map[string]any)) error {
		for _, item := range items {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			report(reconcile(ctx, item), nil)
		}
		return nil
	})
}

// StartBatch tracks a job whose caller controls the order of work and reports each completed item.
func (j *Jobs) StartBatch(userID uuid.UUID, provider string, total int, metadata map[string]any, work func(context.Context, func(error, map[string]any)) error) (uuid.UUID, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for id, job := range j.jobs {
		switch {
		case job.EndTime == nil && job.UserID == userID:
			return id, false
		case job.EndTime != nil && time.Since(*job.EndTime) > keep:
			delete(j.jobs, id)
		}
	}
	job := &Job{JobID: uuid.New(), UserID: userID, Status: queued, ProviderName: provider, TotalItems: total,
		StartTime: time.Now().UTC(), Metadata: map[string]any{}}
	maps.Copy(job.Metadata, metadata)
	j.jobs[job.JobID] = job
	j.background.Go(func(ctx context.Context) {
		err := work(ctx, func(err error, metadata map[string]any) {
			j.change(func() {
				job.Status = running
				job.ProcessedItems++
				if err == nil {
					job.SuccessCount++
				} else {
					job.FailedCount++
				}
				job.ProgressPercentage = job.ProcessedItems * 100 / max(1, job.TotalItems)
				maps.Copy(job.Metadata, metadata)
			})
		})
		j.change(func() {
			job.EndTime = new(time.Now().UTC())
			if err != nil {
				job.Status, job.ErrorMessage = "FAILED", new(err.Error())
				return
			}
			job.Status, job.ProgressPercentage = completed, 100
		})
	})
	return job.JobID, true
}

// Find returns the job as it is now, or nil.
func (j *Jobs) Find(id uuid.UUID) *Job {
	j.mu.Lock()
	defer j.mu.Unlock()
	job, ok := j.jobs[id]
	if !ok {
		return nil
	}
	found, end := *job, time.Now()
	found.Metadata = maps.Clone(job.Metadata)
	if found.EndTime != nil {
		end = *found.EndTime
	}
	found.Terminal, found.Active, found.DurationMs = found.EndTime != nil, found.EndTime == nil, end.Sub(found.StartTime).Milliseconds()
	return &found
}

func (j *Jobs) change(set func()) {
	j.mu.Lock()
	defer j.mu.Unlock()
	set()
}
