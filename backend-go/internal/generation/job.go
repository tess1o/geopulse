package generation

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Jobs are only kept in memory. Finished ones are forgotten after some time, or when there are too many.
const (
	keepJobs = 24 * time.Hour
	maxJobs  = 1000
)

// Runner brings timelines up to date regularly and on request.
type Runner struct {
	service *Service
	db      pg.DB
	slots   chan struct{} // limits the rebuilds that run at once

	background *background.Group

	mu      sync.Mutex
	jobs    []*follower                                       // the newest last
	rebuilt func(ctx context.Context, userID uuid.UUID) error // or nil
	again   map[uuid.UUID]time.Time                           // from when a timeline changed while its job was running
}

func NewRunner(background *background.Group, service *Service, db pg.DB, slots int) *Runner {
	return &Runner{service: service, db: db, slots: make(chan struct{}, slots), background: background, again: map[uuid.UUID]time.Time{}}
}

// UpdateAll brings the timelines of all users up to date.
func (r *Runner) UpdateAll(ctx context.Context) (err error) {
	m := r.service.metrics
	defer func(start time.Time) {
		m.Since("geopulse_timeline_realtime_scheduler_duration_seconds", start, "component", "timeline", "trigger", "realtime", "result", metrics.Result(err))
	}(m.Start())
	users, err := usersToUpdate(ctx, r.db)
	if err != nil {
		return err
	}
	var all sync.WaitGroup
	for _, user := range users {
		if r.active(user) != nil {
			m.Add("geopulse_timeline_realtime_users_total", 1, "component", "timeline", "trigger", "realtime", "result", "skipped")
			continue
		}
		r.slots <- struct{}{}
		all.Go(func() {
			defer func() { <-r.slots }()
			_, err := r.service.Update(ctx, user)
			m.Add("geopulse_timeline_realtime_users_total", 1, "component", "timeline", "trigger", "realtime", "result", metrics.Result(err))
			switch {
			case errors.Is(err, ErrBusy) || ctx.Err() != nil:
			case err != nil:
				slog.Error("timeline not updated", "user", user, "error", err)
			}
		})
	}
	all.Wait()
	return nil
}

// Start rebuilds the whole timeline of a user in the background. It returns false when a job is running already.
func (r *Runner) Start(userID uuid.UUID) (uuid.UUID, bool) {
	return r.start(userID, fullRebuild, func(ctx context.Context, job *follower) (*Result, error) {
		return r.service.rebuildFrom(ctx, userID, time.Unix(0, 0), job)
	})
}

// OnRebuilt sets what follows the rebuild of a campaign, as the last step of the job.
func (r *Runner) OnRebuilt(work func(ctx context.Context, userID uuid.UUID) error) { r.rebuilt = work }

// finish cannot fail, because the timeline is saved already.
func (r *Runner) finish(ctx context.Context, userID uuid.UUID, job *follower) {
	if r.rebuilt == nil {
		return
	}
	job.report("recalculatingBadges", "Recalculating achievement badges", 9, 99, nil)
	if err := r.rebuilt(ctx, userID); err != nil {
		slog.Error("badges not calculated after a rebuild", "user", userID, "error", err)
	}
}

// StartUpdate does what is requested for a user now, not with the next regular run.
func (r *Runner) StartUpdate(userID uuid.UUID) (uuid.UUID, bool) {
	return r.start(userID, correction, func(ctx context.Context, job *follower) (*Result, error) {
		return r.service.update(ctx, userID, job)
	})
}

// Rebuild rebuilds the timeline from a moment on, after a change that has requested it (see Request). It returns the job
// to follow. If one is running already, it returns that one and queued; the rebuild follows when it has ended.
func (r *Runner) Rebuild(userID uuid.UUID, from time.Time) (job uuid.UUID, queued bool) {
	kind := partialRebuild
	if from.Unix() <= 0 {
		kind = fullRebuild
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if active := r.running(userID); active != nil {
		if earlier, ok := r.again[userID]; !ok || from.Before(earlier) {
			r.again[userID] = from
		}
		return active.job.JobID, true
	}
	return r.add(userID, kind, r.rebuildFrom(userID, from)), false
}

// RunCampaign rebuilds the timeline from a moment on for a regeneration campaign, and waits for the end. Started gets the job,
// which shows the details. It fails with ErrBusy when something else works on the timeline.
func (r *Runner) RunCampaign(ctx context.Context, userID uuid.UUID, from time.Time, details map[string]any, started func(uuid.UUID) error) error {
	job := newFollower(userID, campaign)
	r.mu.Lock()
	if r.running(userID) != nil {
		r.mu.Unlock()
		return ErrBusy
	}
	r.forget()
	r.jobs = append(r.jobs, job)
	r.mu.Unlock()
	defer r.rebuildAgain(ctx, userID)
	if err := started(job.job.JobID); err != nil {
		job.end("The job could not be started")
		return err
	}
	job.report("regenerationQueued", "Forced timeline regeneration queued", 1, 1, details)
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return job.do(ctx, func(ctx context.Context, job *follower) (*Result, error) {
		result, err := r.service.rebuildFrom(ctx, userID, from, job)
		if err == nil {
			r.finish(ctx, userID, job)
		}
		return result, err
	})
}

// Import rebuilds the timeline from a moment on after points were imported, and waits for the end. When something else works on the timeline, it waits for that
// as well. Started gets the job.
func (r *Runner) Import(ctx context.Context, userID uuid.UUID, from time.Time, started func(uuid.UUID)) error {
	job := newFollower(userID, imported)
	started(job.job.JobID)
	for {
		r.mu.Lock()
		if r.running(userID) == nil {
			r.forget()
			r.jobs = append(r.jobs, job)
			r.mu.Unlock()
			break
		}
		r.mu.Unlock()
		select {
		case <-time.After(waitForOthers):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer r.rebuildAgain(ctx, userID)
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	return job.do(ctx, func(ctx context.Context, job *follower) (result *Result, err error) {
		for deadline := time.Now().Add(maxWaitForOthers); ; {
			if result, err = r.service.rebuildFrom(ctx, userID, from, job); !errors.Is(err, ErrBusy) || time.Now().After(deadline) {
				break
			}
			select { // the regular update is no job
			case <-time.After(waitForOthers):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if err == nil {
			r.finish(ctx, userID, job)
		}
		return result, err
	})
}

const (
	waitForOthers    = 500 * time.Millisecond
	maxWaitForOthers = 20 * time.Minute
)

// Counts is how many jobs are known, by what they do.
//
//openapi:schema TimelineJobStatistics
type Counts struct {
	Total     int64 `json:"totalJobs"`
	Queued    int64 `json:"queuedJobs"`
	Running   int64 `json:"runningJobs"`
	Completed int64 `json:"completedJobs"`
	Failed    int64 `json:"failedJobs"`
	Users     int64 `json:"activeUserJobs"` // with a job that has not ended
}

func (r *Runner) Counts() Counts {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := Counts{Total: int64(len(r.jobs))}
	for _, f := range r.jobs {
		j := f.snapshot()
		if j.Active {
			c.Users++
		}
		switch j.Status {
		case "QUEUED":
			c.Queued++
		case "RUNNING":
			c.Running++
		case "COMPLETED":
			c.Completed++
		case "FAILED":
			c.Failed++
		}
	}
	return c
}

// Runs tells whether a job has not ended yet.
func (r *Runner) Runs(jobID uuid.UUID) bool {
	job := r.find(jobID)
	return job != nil && job.Active
}

type work func(context.Context, *follower) (*Result, error)

func (r *Runner) rebuildFrom(userID uuid.UUID, from time.Time) work {
	return func(ctx context.Context, job *follower) (*Result, error) {
		return r.service.rebuildFrom(ctx, userID, from, job)
	}
}

func (r *Runner) start(userID uuid.UUID, kind string, work work) (uuid.UUID, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running(userID) != nil {
		return uuid.Nil(), false
	}
	return r.add(userID, kind, work), true
}

// running returns the job of a user that has not ended. The caller holds the lock, as for add.
func (r *Runner) running(userID uuid.UUID) *follower {
	for _, j := range r.jobs {
		if j.job.UserID == userID && j.running() {
			return j
		}
	}
	return nil
}

func (r *Runner) add(userID uuid.UUID, kind string, work work) uuid.UUID {
	r.forget()
	job := newFollower(userID, kind)
	r.jobs = append(r.jobs, job)
	r.background.Go(func(ctx context.Context) {
		r.run(ctx, job, work)
		r.rebuildAgain(ctx, userID)
	})
	return job.job.JobID
}

// rebuildAgain starts what was asked for while the job that has just ended was running.
func (r *Runner) rebuildAgain(ctx context.Context, userID uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	from, ok := r.again[userID]
	delete(r.again, userID)
	if ok && ctx.Err() == nil && r.running(userID) == nil {
		r.add(userID, partialRebuild, r.rebuildFrom(userID, from))
	}
}

func (r *Runner) forget() {
	tooMany := len(r.jobs) + 1 - maxJobs
	r.jobs = slices.DeleteFunc(r.jobs, func(f *follower) bool {
		j := f.snapshot()
		if j.EndTime == nil || tooMany <= 0 && time.Since(*j.EndTime) < keepJobs {
			return false
		}
		tooMany--
		return true
	})
}

func (r *Runner) run(ctx context.Context, job *follower, work work) {
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	case <-ctx.Done():
		return
	}
	_ = job.do(ctx, work)
}

// do runs the work of a job and ends it, unless the server stops: then the request for the rebuild is kept in the database.
func (f *follower) do(ctx context.Context, work work) error {
	watched, stop := context.WithCancel(ctx)
	defer stop()
	go f.watchMemory(watched)
	_, err := work(ctx, f)
	switch {
	case err == nil:
		f.end("")
	case ctx.Err() == nil:
		slog.Error("timeline not rebuilt", "user", f.job.UserID, "error", err)
		f.end("Timeline generation failed: " + publicMessage(err))
	}
	return err
}

func publicMessage(err error) string {
	if errors.Is(err, ErrBusy) {
		return err.Error()
	}
	return "internal error"
}

func (r *Runner) active(userID uuid.UUID) *Job {
	for _, j := range r.list(userID) {
		if j.Active {
			return &j
		}
	}
	return nil
}

// list returns the user's jobs, the newest first.
func (r *Runner) list(userID uuid.UUID) []Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	var jobs []Job
	for _, j := range slices.Backward(r.jobs) {
		if j.job.UserID == userID {
			jobs = append(jobs, j.snapshot())
		}
	}
	return jobs
}

func (r *Runner) find(id uuid.UUID) *Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.job.JobID == id {
			return new(j.snapshot())
		}
	}
	return nil
}
