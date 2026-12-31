package user

import (
	"time"
	"uuid"
)

// deletionResponse is the state of an account that is being deleted.
type deletionResponse struct {
	UserID           uuid.UUID  `json:"userId"`
	UserEmail        string     `json:"userEmail"`
	Status           string     `json:"status"`
	Phase            string     `json:"phase"`
	DeletedGpsPoints int64      `json:"deletedGpsPoints"`
	Attempts         int        `json:"attempts"`
	LastError        *string    `json:"lastError"`
	RequestedAt      time.Time  `json:"requestedAt"`
	CompletedAt      *time.Time `json:"completedAt"`
}

func newDeletionResponse(d *Deletion) *deletionResponse {
	if d == nil {
		return nil
	}
	return &deletionResponse{d.UserID, d.UserEmail, d.Status, d.Stage(), d.DeletedGpsPoints, d.Attempts, d.LastError, d.RequestedAt, d.CompletedAt}
}

// accountResponse is a user in the list for administrators.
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

type accountDetails struct {
	accountResponse
	EmailVerified  bool       `json:"emailVerified"`
	Avatar         *string    `json:"avatar"`
	Timezone       *string    `json:"timezone"`
	LastGpsPointAt *time.Time `json:"lastGpsPointAt"`
	HasPassword    bool       `json:"hasPassword"`
}
