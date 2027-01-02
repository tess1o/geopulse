package gpssource

import (
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

func (t *Type) UnmarshalText(text []byte) error { return web.OneOf(t, text, types...) }

func (c *Connection) UnmarshalText(text []byte) error { return web.OneOf(c, text, HTTP, MQTT) }

// parseType reads the type in an address, where the case does not matter.
func parseType(text string) (Type, error) {
	t := Type(strings.ToUpper(strings.TrimSpace(text)))
	if !slices.Contains(types, t) {
		return t, problem.BadRequest("INVALID_TELEMETRY_MAPPING", "Unsupported source type: "+text).With(map[string]any{"sourceType": text})
	}
	return t, nil
}

type credentialsRequest struct {
	Username                *string `json:"username" example:"jane-phone"`
	Password                string  `json:"password" example:"tracker-password"`
	Token                   *string `json:"token" example:"f3b1c9e2a7d84c56"`
	DeviceID                *string `json:"deviceId" example:"phone"`
	PayloadEncryptionSecret string  `json:"payloadEncryptionSecret" example:"owntracks-secret"`
}

func (q *credentialsRequest) credentials() Credentials {
	return Credentials{q.Username, q.Password, q.Token, q.DeviceID, q.PayloadEncryptionSecret}
}

//openapi:schema CreateGpsSourceConfigDto
type addRequest struct {
	Type *Type `json:"type" example:"OWNTRACKS"`
	credentialsRequest
	ConnectionType *Connection `json:"connectionType" example:"HTTP"`
	filterRequest
	// Home Assistant only: connect the source to this existing personal API token (it needs the `gps:ingest` scope) instead of a source token.
	APITokenID *uuid.UUID `json:"apiTokenId"`
	// Home Assistant only: create a new personal API token for sending locations (scopes `read` and `gps:ingest`) and connect the source to it. The response
	// contains the token secret once, in `apiTokenSecret`. Needs a signed-in session or a full-access token.
	NewAPIToken *newAPIToken `json:"newApiToken"`
}

func (q *addRequest) Validate(c *problem.Check) {
	c.Given("type", q.Type != nil, "must not be null")
}

func (q *addRequest) source() NewSource {
	n := NewSource{Type: *q.Type, Connection: HTTP, Credentials: q.credentials(), Filter: Filter(q.filterRequest), APITokenID: q.APITokenID}
	if q.ConnectionType != nil {
		n.Connection = *q.ConnectionType
	}
	if q.NewAPIToken != nil {
		n.NewToken = &NewToken{q.NewAPIToken.Name, q.NewAPIToken.ExpiresAt}
	}
	return n
}

//openapi:schema UpdateGpsSourceConfigDto
type updateRequest struct {
	credentialsRequest
	ClearPayloadEncryptionSecret bool        `json:"clearPayloadEncryptionSecret" example:"false"`
	ConnectionType               *Connection `json:"connectionType" example:"HTTP"`
	filterRequest
}

func (q *updateRequest) update() Update {
	return Update{q.credentials(), q.ClearPayloadEncryptionSecret, q.ConnectionType, Filter(q.filterRequest)}
}

//openapi:schema NewApiToken
type newAPIToken struct {
	Name      string     `json:"name" example:"Home Assistant"`
	ExpiresAt *time.Time `json:"expiresAt" example:"2027-12-31T23:59:59Z"`
}

type filterRequest struct {
	FilterInaccurateData               bool `json:"filterInaccurateData" example:"true"`
	MaxAllowedAccuracy                 *int `json:"maxAllowedAccuracy" example:"100"`
	MaxAllowedSpeed                    *int `json:"maxAllowedSpeed" example:"250"`
	EnableDuplicateDetection           bool `json:"enableDuplicateDetection" example:"true"`
	DuplicateDetectionThresholdMinutes *int `json:"duplicateDetectionThresholdMinutes" example:"2"`
}
