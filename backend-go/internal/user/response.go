package user

import (
	"time"
	"uuid"
)

//openapi:schema UserDeletionResponse
//openapi:about Progress of a user deletion. The user stays locked out until the status is COMPLETED.
type deletionResponse struct {
	UserID    uuid.UUID `json:"userId"`
	UserEmail string    `json:"userEmail"`
	// QUEUED, RUNNING, FAILED (an admin can retry) or COMPLETED.
	Status deletionStatus `json:"status"`
	// What the deletion is doing: WAITING (for timeline processing of the user to finish), TIMELINE, LOCATION_DATA, GPS_POINTS or FINALIZING.
	Phase deletionStage `json:"phase"`
	// GPS points deleted so far.
	DeletedGpsPoints int64 `json:"deletedGpsPoints"`
	// Failed attempts since the last progress.
	Attempts    int        `json:"attempts"`
	LastError   *string    `json:"lastError"`
	RequestedAt time.Time  `json:"requestedAt"`
	CompletedAt *time.Time `json:"completedAt"`
}

func newDeletionResponse(d *Deletion) *deletionResponse {
	if d == nil {
		return nil
	}
	return &deletionResponse{d.UserID, d.UserEmail, deletionStatus(d.Status), deletionStage(d.Stage()), d.DeletedGpsPoints, d.Attempts, d.LastError, d.RequestedAt, d.CompletedAt}
}

//openapi:schema UserListResponse
type accountResponse struct {
	ID                  uuid.UUID         `json:"id"`
	Email               string            `json:"email"`
	FullName            *string           `json:"fullName"`
	Role                string            `json:"role"`
	Active              bool              `json:"active"`
	CreatedAt           *time.Time        `json:"createdAt"`
	UpdatedAt           *time.Time        `json:"updatedAt"`
	GpsPointsCount      *int64            `json:"gpsPointsCount"`
	LinkedOidcProviders []string          `json:"linkedOidcProviders"`
	Deletion            *deletionResponse `json:"deletion"`
}

func newAccountResponse(a *Account) accountResponse {
	return accountResponse{a.ID, a.Email, a.FullName, a.Role, a.IsActive, a.CreatedAt, a.UpdatedAt, a.GpsPointsCount, a.LinkedProviders, newDeletionResponse(a.Deletion)}
}

//openapi:schema UserDetailsResponse
type accountDetails struct {
	ID                  uuid.UUID         `json:"id"`
	Email               string            `json:"email"`
	FullName            *string           `json:"fullName"`
	Role                string            `json:"role"`
	Active              bool              `json:"active"`
	EmailVerified       bool              `json:"emailVerified"`
	Avatar              *string           `json:"avatar"`
	Timezone            *string           `json:"timezone"`
	CreatedAt           *time.Time        `json:"createdAt"`
	UpdatedAt           *time.Time        `json:"updatedAt"`
	GpsPointsCount      *int64            `json:"gpsPointsCount"`
	LastGpsPointAt      *time.Time        `json:"lastGpsPointAt"`
	LinkedOidcProviders []string          `json:"linkedOidcProviders"`
	Deletion            *deletionResponse `json:"deletion"`
	HasPassword         bool              `json:"hasPassword"`
}

//openapi:schema UserDeletionStatus
type deletionStatus string

const (
	deletionStatusQueued    deletionStatus = "QUEUED"
	deletionStatusRunning   deletionStatus = "RUNNING"
	deletionStatusFailed    deletionStatus = "FAILED"
	deletionStatusCompleted deletionStatus = "COMPLETED"
)

//openapi:schema Stage
type deletionStage string

const (
	deletionStageWaiting      deletionStage = "WAITING"
	deletionStageTimeline     deletionStage = "TIMELINE"
	deletionStageLocationData deletionStage = "LOCATION_DATA"
	deletionStageGpsPoints    deletionStage = "GPS_POINTS"
	deletionStageFinalizing   deletionStage = "FINALIZING"
)
