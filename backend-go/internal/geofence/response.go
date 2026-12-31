package geofence

import (
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema GeofenceRuleDto
type Rule struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	OwnerID       uuid.UUID  `json:"ownerUserId"`
	Subjects      []Subject  `json:"subjects"`
	North         float64    `json:"northEastLat"`
	East          float64    `json:"northEastLon"`
	South         float64    `json:"southWestLat"`
	West          float64    `json:"southWestLon"`
	Enter         bool       `json:"monitorEnter"`
	Leave         bool       `json:"monitorLeave"`
	Cooldown      int        `json:"cooldownSeconds"`
	EnterTemplate *int64     `json:"enterTemplateId"`
	LeaveTemplate *int64     `json:"leaveTemplateId"`
	Status        RuleStatus `json:"status"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

//openapi:schema GeofenceRuleStatus
type RuleStatus string

const (
	active RuleStatus = "ACTIVE"
	paused RuleStatus = "PAUSED"
)

func (s *RuleStatus) UnmarshalText(text []byte) error { return web.OneOf(s, text, active, paused) }

// Subject is who is watched.
//
//openapi:schema GeofenceRuleSubjectDto
type Subject struct {
	UserID uuid.UUID `json:"userId"`
	Name   string    `json:"displayName"`
}

//openapi:schema GeofenceEventDto
type Event struct {
	ID          int64      `json:"id"`
	RuleID      int64      `json:"ruleId"`
	RuleName    string     `json:"ruleName"`
	SubjectID   uuid.UUID  `json:"subjectUserId"`
	Subject     string     `json:"subjectDisplayName"`
	Kind        Kind       `json:"eventType"`
	OccurredAt  time.Time  `json:"occurredAt"`
	Title       *string    `json:"title"`
	Text        string     `json:"message"`
	Delivery    Delivery   `json:"deliveryStatus"`
	Attempts    int        `json:"deliveryAttempts"`
	Failure     *string    `json:"lastDeliveryError"`
	DeliveredAt *time.Time `json:"deliveredAt"`
	PointID     *int64     `json:"pointId"`
	Lat         *float64   `json:"pointLat"`
	Lon         *float64   `json:"pointLon"`
	SeenAt      *time.Time `json:"seenAt"`
	Seen        bool       `json:"seen"`
}

// Kind is what somebody did.
//
//openapi:schema GeofenceEventType
type Kind string

const (
	enter Kind = "ENTER"
	leave Kind = "LEAVE"
)

// Delivery is what became of the message for other services.
//
//openapi:schema GeofenceDeliveryStatus
type Delivery string

const (
	pending Delivery = "PENDING"
	sent    Delivery = "SENT"
	failed  Delivery = "FAILED"
	skipped Delivery = "SKIPPED" // the template has no route
)

// Template is how a message looks and where it goes.
//
//openapi:schema NotificationTemplateDto
type Template struct {
	ID          int64        `json:"id"`
	Name        string       `json:"name"`
	Destination *string      `json:"destination"` // may contain passwords; nil for those who may not see it
	Mode        apprise.Mode `json:"externalRoutingMode"`
	ConfigKey   *string      `json:"appriseConfigKey"`
	Tag         *string      `json:"appriseTag"`
	Title       *string      `json:"titleTemplate"`
	Body        *string      `json:"bodyTemplate"`
	ForEnter    bool         `json:"defaultForEnter"`
	ForLeave    bool         `json:"defaultForLeave"`
	Enabled     bool         `json:"enabled"`
	InApp       bool         `json:"sendInApp"`
	CreatedAt   time.Time    `json:"createdAt"`
	UpdatedAt   time.Time    `json:"updatedAt"`
}

//openapi:schema CountResponse
type unreadCount struct {
	Count int64 `json:"count"`
}

//openapi:schema UpdatedCountResponse
type updatedCount struct {
	Count int64 `json:"updatedCount"`
}

//openapi:schema TemplateDeliveryCapabilitiesDto
type capabilities struct {
	Enabled    bool `json:"appriseEnabled"`
	Configured bool `json:"appriseConfigured"`
}
