// Package campaign rebuilds the timelines of many users, after an upgrade that detects something better or when an
// administrator asks for it. The users are told, and their timelines are left to the campaign until it has done them.
package campaign

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

const (
	busyDelay = 5 * time.Minute
	// staleAfter covers the moment between claiming a user and starting the job.
	staleAfter = 10 * time.Minute
)

type Service struct {
	store store
	db    *pg.Pool
	jobs  *generation.Runner
	cfg   config.Campaigns
}

func NewService(db *pg.Pool, jobs *generation.Runner, cfg config.Campaigns) *Service {
	return &Service{store{db}, db, jobs, cfg}
}

// Campaign is what administrators see of one.
//
//openapi:schema TimelineRegenerationCampaignSummaryDTO
type Campaign struct {
	ID             uuid.UUID      `json:"id"`
	CampaignKey    string         `json:"campaignKey"`
	AffectedFrom   time.Time      `json:"affectedFrom"`
	Reason         string         `json:"reason"`
	Source         campaignSource `json:"source"` // RELEASE or ADMIN
	Status         campaignStatus `json:"status"` // ACTIVE, COMPLETED or CANCELLED
	TotalUsers     int            `json:"totalUsers"`
	PendingUsers   int            `json:"pendingUsers"`
	RunningUsers   int            `json:"runningUsers"`
	CompletedUsers int            `json:"completedUsers"`
	FailedUsers    int            `json:"failedUsers"`
	SkippedUsers   int            `json:"skippedUsers"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
	CompletedAt    *time.Time     `json:"completedAt"`
}

// User is the state of a user in a campaign.
//
//openapi:schema TimelineRegenerationCampaignUserDTO
type User struct {
	ID            int64      `json:"id"`
	UserID        uuid.UUID  `json:"userId"`
	Email         string     `json:"email"`
	FullName      string     `json:"fullName"`
	Status        userStatus `json:"status"`
	JobID         *uuid.UUID `json:"jobId"`
	Attempts      int        `json:"attempts"`
	LastError     *string    `json:"lastError"`
	NextAttemptAt *time.Time `json:"nextAttemptAt"`
	ClaimedAt     *time.Time `json:"claimedAt"`
	StartedAt     *time.Time `json:"startedAt"`
	CompletedAt   *time.Time `json:"completedAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

//openapi:schema TimelineRegenerationCampaignDetailDTO
type details struct {
	Campaign   *Campaign `json:"campaign"`
	InProgress []User    `json:"inProgressUsers"`
	Failed     []User    `json:"failedUsers"`
}

func invalid(text string) error {
	return problem.BadRequest("TIMELINE_REGENERATION_CAMPAIGN_INVALID", text)
}

func errNotFound() error {
	return problem.NotFound("TIMELINE_REGENERATION_CAMPAIGN_NOT_FOUND", "Timeline regeneration campaign not found")
}

// who is the administrator, for the audit log.
type who struct {
	ID uuid.UUID
	IP string
}

func (s *Service) create(ctx context.Context, q *request, by who) (created *Campaign, err error) {
	key, reason := strings.TrimSpace(q.CampaignKey), strings.TrimSpace(q.Reason)
	switch {
	case key == "":
		return nil, invalid("campaignKey is required")
	case len([]rune(key)) > 120:
		return nil, invalid("campaignKey cannot exceed 120 characters")
	case q.AffectedFrom == nil:
		return nil, invalid("affectedFrom is required")
	case reason == "":
		return nil, invalid("reason is required")
	}
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		id, err := st.create(ctx, key, *q.AffectedFrom, reason, by.ID)
		if err != nil {
			return err
		}
		if id == nil {
			return invalid("Timeline regeneration campaign key already exists")
		}
		if err := update(ctx, st, &Campaign{ID: *id, CampaignKey: key, AffectedFrom: *q.AffectedFrom}); err != nil {
			return err
		}
		if created, err = st.get(ctx, *id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Admin: &by.ID, Action: "TIMELINE_REGENERATION_CAMPAIGN_CREATED", Target: "TIMELINE_REGENERATION_CAMPAIGN",
			TargetID: id.String(), IP: by.IP, Details: map[string]any{"campaignKey": key, "affectedFrom": q.AffectedFrom, "reason": reason}})
	})
	return created, err
}

func (s *Service) details(ctx context.Context, id uuid.UUID) (d details, err error) {
	if d.Campaign, err = s.store.get(ctx, id); err != nil {
		return d, err
	}
	if d.Campaign == nil {
		return d, errNotFound()
	}
	if d.InProgress, err = s.store.users(ctx, id, false); err != nil {
		return d, err
	}
	d.Failed, err = s.store.users(ctx, id, true)
	return d, err
}

func (s *Service) retry(ctx context.Context, id uuid.UUID, by who) (c *Campaign, err error) {
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		st := store{tx}
		c, err := st.get(ctx, id)
		switch {
		case err != nil:
			return err
		case c == nil:
			return errNotFound()
		case c.Status == "CANCELLED":
			return invalid("Cancelled campaigns cannot be retried")
		}
		if _, err := st.retryFailed(ctx, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Admin: &by.ID, Action: "TIMELINE_REGENERATION_CAMPAIGN_RETRIED", Target: "TIMELINE_REGENERATION_CAMPAIGN",
			TargetID: id.String(), IP: by.IP, Details: map[string]any{"campaignKey": c.CampaignKey}})
	})
	if err != nil {
		return nil, err
	}
	return s.store.get(ctx, id)
}

// Run is the regular job: it continues all campaigns with a few users. More would keep a small server busy for long.
func (s *Service) Run(ctx context.Context) error {
	if err := s.Update(ctx); err != nil {
		return err
	}
	var all sync.WaitGroup
	for range s.cfg.AtOnce {
		all.Go(func() {
			if _, err := s.RebuildNext(ctx); err != nil && ctx.Err() == nil {
				slog.Error("regeneration campaign not continued", "error", err)
			}
		})
	}
	all.Wait()
	return nil
}

// Update finds out who has to be rebuilt: new users, and those whose rebuild has ended with the server.
func (s *Service) Update(ctx context.Context) error {
	candidates, err := s.store.runningSince(ctx, time.Now().Add(-staleAfter))
	if err != nil {
		return err
	}
	var interrupted []int64
	for _, c := range candidates { // a long rebuild may still be running
		if c.JobID == nil || !s.jobs.Runs(*c.JobID) {
			interrupted = append(interrupted, c.ID)
		}
	}
	if len(interrupted) > 0 {
		slog.Warn("users of regeneration campaigns were interrupted", "users", len(interrupted))
		if err := s.store.interrupted(ctx, interrupted, s.cfg.MaxAttempts); err != nil {
			return err
		}
	}
	if err := s.store.giveUp(ctx, s.cfg.MaxAttempts); err != nil {
		return err
	}
	active, err := s.store.active(ctx)
	if err != nil {
		return err
	}
	for i := range active {
		if err := pg.InTx(ctx, s.db, func(tx pg.DB) error { return update(ctx, store{tx}, &active[i]) }); err != nil {
			return err
		}
	}
	return nil
}

func update(ctx context.Context, st store, c *Campaign) error {
	users, err := st.enqueue(ctx, c)
	if err != nil {
		return err
	}
	messages, err := st.announce(ctx, c.ID)
	if err != nil {
		return err
	}
	if users+messages > 0 {
		slog.Info("regeneration campaign updated", "campaign", c.CampaignKey, "users", users, "notifications", messages)
	}
	return st.refresh(ctx, c.ID)
}

// RebuildNext rebuilds the timeline of one user who is due. It returns false when there is none.
func (s *Service) RebuildNext(ctx context.Context) (bool, error) {
	c, err := s.store.next(ctx, s.cfg.MaxAttempts)
	if err != nil || c == nil {
		return false, err
	}
	slog.Info("regeneration campaign", "campaign", c.CampaignKey, "user", c.UserID, "from", c.AffectedFrom)
	err = s.jobs.RunCampaign(ctx, c.UserID, c.AffectedFrom,
		map[string]any{"campaignId": c.CampaignID.String(), "campaignKey": c.CampaignKey, "affectedFrom": c.AffectedFrom.Format(time.RFC3339)},
		func(job uuid.UUID) error { return s.store.setJob(ctx, c.ID, job) })
	switch {
	case ctx.Err() != nil:
		return true, ctx.Err() // the next start finds that it was interrupted
	case err == nil:
		err = s.store.complete(ctx, c.ID)
	case errors.Is(err, generation.ErrBusy):
		return true, s.store.wait(ctx, c.ID, "Another timeline generation job is already active for this user", time.Now().Add(busyDelay))
	case c.Attempts < s.cfg.MaxAttempts:
		err = s.store.fail(ctx, c.ID, err.Error(), new(time.Now().Add(retryDelay(c.Attempts))))
	default:
		err = s.store.fail(ctx, c.ID, err.Error(), nil)
	}
	if err != nil {
		return true, err
	}
	return true, s.store.refresh(ctx, c.CampaignID)
}

// retryDelay is 1, 2, 4, 8, 16 and then always 32 minutes.
func retryDelay(attempts int) time.Duration { return time.Minute << min(5, max(0, attempts-1)) }

//openapi:schema TimelineRegenerationCampaignSource
type campaignSource string

const (
	releaseSource campaignSource = "RELEASE"
	adminSource   campaignSource = "ADMIN"
)

//openapi:schema TimelineRegenerationCampaignStatus
type campaignStatus string

const (
	campaignActive    campaignStatus = "ACTIVE"
	campaignCompleted campaignStatus = "COMPLETED"
	campaignCancelled campaignStatus = "CANCELLED"
)

//openapi:schema TimelineRegenerationCampaignUserStatus
type userStatus string

const (
	userPending   userStatus = "PENDING"
	userRunning   userStatus = "RUNNING"
	userCompleted userStatus = "COMPLETED"
	userFailed    userStatus = "FAILED"
	userSkipped   userStatus = "SKIPPED"
)
