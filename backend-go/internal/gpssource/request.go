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
	Username                *string `json:"username"`
	Password                string  `json:"password"`
	Token                   *string `json:"token"`
	DeviceID                *string `json:"deviceId"`
	PayloadEncryptionSecret string  `json:"payloadEncryptionSecret"`
}

func (q *credentialsRequest) credentials() Credentials {
	return Credentials{q.Username, q.Password, q.Token, q.DeviceID, q.PayloadEncryptionSecret}
}

type addRequest struct {
	Type           *Type       `json:"type"`
	ConnectionType *Connection `json:"connectionType"`
	credentialsRequest
	Filter
	APITokenID  *uuid.UUID `json:"apiTokenId"`
	NewAPIToken *struct {
		Name      string     `json:"name"`
		ExpiresAt *time.Time `json:"expiresAt"`
	} `json:"newApiToken"`
}

func (q *addRequest) Validate(c *problem.Check) {
	c.Given("type", q.Type != nil, "must not be null")
}

func (q *addRequest) source() NewSource {
	n := NewSource{Type: *q.Type, Connection: HTTP, Credentials: q.credentials(), Filter: q.Filter, APITokenID: q.APITokenID}
	if q.ConnectionType != nil {
		n.Connection = *q.ConnectionType
	}
	if q.NewAPIToken != nil {
		n.NewToken = &NewToken{q.NewAPIToken.Name, q.NewAPIToken.ExpiresAt}
	}
	return n
}

type updateRequest struct {
	ConnectionType *Connection `json:"connectionType"`
	credentialsRequest
	ClearPayloadEncryptionSecret bool `json:"clearPayloadEncryptionSecret"`
	Filter
}

func (q *updateRequest) update() Update {
	return Update{q.credentials(), q.ClearPayloadEncryptionSecret, q.ConnectionType, q.Filter}
}
