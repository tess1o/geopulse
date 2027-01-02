package mapmatch

import (
	"encoding/json/v2"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema MapMatchingResolutionResponse
type Resolutions struct {
	Enabled  bool         `json:"enabled"`
	Provider string       `json:"provider"`
	Trips    []Resolution `json:"trips"`
}

//openapi:schema MapMatchingTripResolutionDTO
type Resolution struct {
	TripID      *int64           `json:"tripId"`
	Status      resolutionStatus `json:"status"`
	TargetID    *int64           `json:"targetId"`
	Error       *problem.Message `json:"error"`
	Source      *source          `json:"source" openapi:"as=string"`
	RetryAt     *time.Time       `json:"retryAt"`
	CompletedAt *time.Time       `json:"completedAt"`
	PollAfter   *int             `json:"pollAfterMs"`
	Ways        [][]position     `json:"segments"`
}

//openapi:schema MapMatchingResolutionStatus
type resolutionStatus string

const (
	queued        resolutionStatus = "QUEUED"
	workingResult resolutionStatus = "PROCESSING"
	completed     resolutionStatus = "COMPLETED"
	failedResult  resolutionStatus = "FAILED"
	skippedResult resolutionStatus = "SKIPPED"
	noResult      resolutionStatus = "UNAVAILABLE"
)

func message(key, text string) *problem.Message {
	return &problem.Message{Key: key, Parameters: map[string]any{}, Fallback: text}
}

const (
	pollWhileRunning = 2500 // ms
	pollAtLeast      = 5000
	pollAtMost       = 60_000
)

func (r *result) resolution(now time.Time) Resolution {
	answer := Resolution{TripID: r.TripID, TargetID: &r.ID, Status: resolutionStatus(r.Status), Source: &r.Source, CompletedAt: r.CompletedAt, PollAfter: new(0)}
	if r.LastError != nil {
		answer.Error = message("mapMatching.error.failed", *r.LastError)
	}
	switch r.Status {
	case pending:
		answer.Status, answer.RetryAt = queued, &r.NextAttemptAt
		*answer.PollAfter = min(pollAtMost, max(pollAtLeast, int(r.NextAttemptAt.Sub(now).Milliseconds())))
	case processing:
		*answer.PollAfter = pollWhileRunning
	case matched:
		answer.Status, answer.Ways = completed, [][]position{}
		if r.Ways != nil {
			if err := json.Unmarshal([]byte(*r.Ways), &answer.Ways); err != nil {
				answer.Ways = [][]position{}
			}
		}
	}
	return answer
}

//openapi:schema MapMatchingAdminStatusDTO
type State struct {
	Enabled     bool        `json:"enabled"`
	Configured  bool        `json:"configured"`
	Worker      workerState `json:"worker"`
	Backfill    progress    `json:"backfill"`
	Queue       queueState  `json:"queue"`
	Diagnostics diagnostics `json:"diagnostics"`
}

//openapi:schema Worker
type workerState struct {
	Running      bool       `json:"running"`
	Phase        string     `json:"phase"`
	Trigger      *string    `json:"trigger"`
	StartedAt    *time.Time `json:"startedAt"`
	LastActivity *time.Time `json:"lastActivityAt"`
	LastError    *string    `json:"lastError"`
}

//openapi:schema Backfill
type progress struct {
	Enabled        bool    `json:"enabled"`
	TotalTrips     int64   `json:"totalTrips"`
	ScannedTrips   int64   `json:"scannedTrips"`
	RemainingTrips int64   `json:"remainingTrips"`
	Percent        float64 `json:"percent"`
	TotalUsers     int64   `json:"totalUsers"`
	CompletedUsers int64   `json:"completedUsers"`
	RemainingUsers int64   `json:"remainingUsers"`
}

func (p *progress) calculate() {
	p.RemainingTrips, p.RemainingUsers = max(0, p.TotalTrips-p.ScannedTrips), max(0, p.TotalUsers-p.CompletedUsers)
	switch {
	case p.TotalTrips > 0:
		p.Percent = min(100, max(0, float64(p.ScannedTrips)*100/float64(p.TotalTrips)))
	case p.TotalUsers > 0 && p.RemainingUsers == 0:
		p.Percent = 100
	}
}

//openapi:schema Queue
type queueState struct {
	Queued     int64      `json:"queued"`
	Processing int64      `json:"processing"`
	Oldest     *time.Time `json:"oldestQueuedAt"`
}

//openapi:schema Diagnostics
type diagnostics struct {
	LastCompleted  *time.Time       `json:"lastWorkerCycleCompletedAt"`
	OldestCursor   *time.Time       `json:"oldestReconciliationCursorAt"`
	NextEligible   *time.Time       `json:"nextReconciliationEligibleAt"`
	Ranges         int64            `json:"pendingReconciliations"`
	RangesBySource map[string]int64 `json:"pendingReconciliationsBySource"`
	ByStatus       map[string]int64 `json:"targetsByStatus"`
	BySource       map[string]int64 `json:"targetsBySource"`
}

//openapi:schema MapMatchingRebuildResponse
type rebuilt struct {
	Mode     rebuildMode `json:"mode"`
	Users    int64       `json:"queuedUsers"`
	Affected int64       `json:"affectedTargets"`
	Purged   int64       `json:"purgedDetachedTargets"`
}

//openapi:schema MapMatchingProviderTestResponse
type tested struct {
	Success  bool    `json:"success"`
	Status   int     `json:"statusCode"`
	Provider string  `json:"provider"`
	URL      string  `json:"url,omitzero"`
	Detail   *string `json:"detail,omitzero"`
}
