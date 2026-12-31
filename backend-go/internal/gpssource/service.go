// Package gpssource has the trackers users have set up: their credentials, what is filtered out of their points, when they
// were heard of last, and how the other values they send are shown.
package gpssource

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/password"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

// Type is the program that sends the points.
type Type string

const (
	OwnTracks     Type = "OWNTRACKS"
	GPSLogger     Type = "GPSLOGGER"
	Overland      Type = "OVERLAND"
	Traccar       Type = "TRACCAR"
	Dawarich      Type = "DAWARICH"
	HomeAssistant Type = "HOME_ASSISTANT"
	Colota        Type = "COLOTA"
)

// types are all kinds of points there are. Those that are not above come from files or from the user.
var types = []Type{OwnTracks, GPSLogger, Overland, Traccar, "GOOGLE_TIMELINE", "GPX", Dawarich, HomeAssistant, "GEOJSON", "CSV", Colota, "MANUAL", "MOBILE_APP", "IMMICH"}

// IsType tells whether there is such a kind of points. The case matters.
func IsType(name string) bool { return slices.Contains(types, Type(name)) }

// hasPassword tells whether a tracker signs in with a username and password. The others have a token.
func (t Type) hasPassword() bool { return t == OwnTracks || t == GPSLogger || t == Colota }

// Connection is how points arrive.
type Connection string

const (
	HTTP Connection = "HTTP"
	MQTT Connection = "MQTT"
)

// Tokens are API tokens, which Home Assistant can use instead of a token of its own. All of it runs in the transaction
// that changes the source.
type Tokens interface {
	CreateToken(ctx context.Context, tx pg.DB, userID uuid.UUID, name string, expires *time.Time, scopes []string, ip string) (id uuid.UUID, secret string, err error)
	// RequireToken fails when the user has no such token that works and has the scope.
	RequireToken(ctx context.Context, tx pg.DB, userID, id uuid.UUID, scope string) error
	RevokeToken(ctx context.Context, tx pg.DB, userID, id uuid.UUID, ip string) error
}

type Service struct {
	db       *pg.Pool
	cipher   *secret.Cipher
	tokens   Tokens
	defaults Filter
	mqtt     config.MQTT
}

func NewService(db *pg.Pool, cfg *config.Config, cipher *secret.Cipher, tokens Tokens) *Service {
	f := cfg.GPSFilter
	return &Service{db, cipher, tokens, Filter{f.Inaccurate, &f.MaxAccuracy, &f.MaxSpeed, f.Duplicates, &f.DuplicateMinutes}, cfg.MQTT}
}

// Filter says which points of a source are not stored.
type Filter struct {
	FilterInaccurateData               bool `json:"filterInaccurateData"`
	MaxAllowedAccuracy                 *int `json:"maxAllowedAccuracy"` // meters
	MaxAllowedSpeed                    *int `json:"maxAllowedSpeed"`    // km/h
	EnableDuplicateDetection           bool `json:"enableDuplicateDetection"`
	DuplicateDetectionThresholdMinutes *int `json:"duplicateDetectionThresholdMinutes"`
}

// Source is a tracker as its user sees it.
type Source struct {
	ID                         uuid.UUID  `json:"id"`
	Type                       Type       `json:"type"`
	Username                   *string    `json:"username"`
	Token                      *string    `json:"token"`
	DeviceID                   *string    `json:"deviceId"` // only points of this device; for Traccar
	HasPayloadEncryptionSecret bool       `json:"hasPayloadEncryptionSecret"`
	UserID                     uuid.UUID  `json:"userId"`
	Active                     bool       `json:"active"`
	ConnectionType             Connection `json:"connectionType"`
	Filter
	IngestStatus   *Status    `json:"ingestStatus"` // nil until something arrives
	APITokenID     *uuid.UUID `json:"apiTokenId"`   // of a source that uses an API token instead of its own
	APITokenName   *string    `json:"apiTokenName"`
	APITokenSecret *string    `json:"apiTokenSecret" db:"-"` // only when the source was made together with the token
}

// Status is what arrived last from a source.
type Status struct {
	LastReceivedAt          *time.Time     `json:"lastReceivedAt"`
	LastSavedAt             *time.Time     `json:"lastSavedAt"`
	LastSavedPointTimestamp *time.Time     `json:"lastSavedPointTimestamp"`
	LastRejectedAt          *time.Time     `json:"lastRejectedAt"`
	LastRejectionCode       *string        `json:"lastRejectionCode"`
	LastRejectionParams     jsontext.Value `json:"lastRejectionParams"`
	LastAuthFailureAt       *time.Time     `json:"lastAuthFailureAt"`
	LastAuthFailureCode     *string        `json:"lastAuthFailureCode"`
}

func invalid(detail string) error { return problem.BadRequest("INVALID_GPS_SOURCE", detail) }

func errNotFound(id uuid.UUID) error {
	return problem.NotFound("GPS_SOURCE_NOT_FOUND", "GPS source not found").With(map[string]any{"sourceId": id})
}

// Credentials are what a tracker sends, or nil for what stays as it is.
type Credentials struct {
	Username      *string
	Password      string // "" for no change
	Token         *string
	DeviceID      *string
	PayloadSecret string // to decrypt the messages of OwnTracks
}

// NewSource is a source to be added, with either credentials or an API token.
type NewSource struct {
	Type       Type
	Connection Connection
	Credentials
	Filter
	APITokenID *uuid.UUID
	NewToken   *NewToken
}

type NewToken struct {
	Name      string
	ExpiresAt *time.Time
}

func (s *Service) Add(ctx context.Context, userID uuid.UUID, n NewSource, ip string) (added *Source, err error) {
	row := &row{ID: uuid.New(), UserID: userID, Type: n.Type, Connection: n.Connection, Filter: n.Filter, Active: true}
	withAPIToken := n.APITokenID != nil || n.NewToken != nil
	switch {
	case withAPIToken && n.Type != HomeAssistant:
		return nil, invalid("Only Home Assistant sources can use an API token")
	case n.APITokenID != nil && n.NewToken != nil:
		return nil, invalid("Choose either an existing API token or a new one")
	case withAPIToken:
		n.Token, row.Connection = nil, HTTP
	}
	row.Username, row.Token, row.DeviceID = n.Username, n.Token, n.DeviceID
	if n.Type == Traccar {
		row.DeviceID = normalizeDevice(n.DeviceID)
	}
	if err := s.setSecrets(ctx, row, n.Credentials); err != nil {
		return nil, err
	}
	var tokenSecret *string
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if withAPIToken {
			if tokenSecret, err = s.connectToken(ctx, tx, row, n, ip); err != nil {
				return err
			}
		} else if err := checkUnique(ctx, tx, row); err != nil {
			return err
		}
		if err := (store{tx}).insert(ctx, row); err != nil {
			return err
		}
		added, err = store{tx}.source(ctx, userID, row.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	added.APITokenSecret = tokenSecret
	return added, nil
}

// connectToken lets a source use an API token. It returns the secret of a new one.
func (s *Service) connectToken(ctx context.Context, tx pg.DB, r *row, n NewSource, ip string) (tokenSecret *string, err error) {
	if n.NewToken != nil {
		name := n.NewToken.Name
		if strings.TrimSpace(name) == "" {
			name = "Home Assistant"
		}
		id, text, err := s.tokens.CreateToken(ctx, tx, r.UserID, name, n.NewToken.ExpiresAt, []string{"read", "gps:ingest"}, ip)
		r.APITokenID = &id
		return &text, asInvalid(err)
	}
	if err := s.tokens.RequireToken(ctx, tx, r.UserID, *n.APITokenID, "gps:ingest"); err != nil {
		return nil, asInvalid(err)
	}
	if other, err := (store{tx}).byAPIToken(ctx, *n.APITokenID); err != nil {
		return nil, err
	} else if other != nil {
		return nil, invalid("This API token is already connected to a Home Assistant source")
	}
	r.APITokenID = n.APITokenID
	return nil, nil
}

// asInvalid reports what is wrong with a token as a mistake in the source.
func asInvalid(err error) error {
	if p, ok := err.(*problem.Error); ok {
		return invalid(p.Detail)
	}
	return err
}

// setSecrets hashes and encrypts what must not be readable in the database.
func (s *Service) setSecrets(ctx context.Context, r *row, c Credentials) error {
	if c.Password != "" {
		hash, err := password.Hash(ctx, c.Password)
		if err != nil {
			return err
		}
		r.PasswordHash = hash
	}
	if r.Type != OwnTracks || strings.TrimSpace(c.PayloadSecret) == "" {
		return nil
	}
	const longest = 32 // bytes of a key
	if len(c.PayloadSecret) > longest {
		return invalid("OwnTracks encryption secret must be 32 UTF-8 bytes or fewer")
	}
	sealed, err := s.cipher.Encrypt(c.PayloadSecret)
	r.PayloadSecret, r.PayloadSecretKeyID = &sealed, new(secret.KeyID)
	return err
}

func normalizeDevice(id *string) *string {
	if id == nil || strings.TrimSpace(*id) == "" {
		return nil
	}
	return new(strings.ToLower(strings.TrimSpace(*id)))
}

// checkUnique makes sure that points can be told apart: no two sources of a user have the same credentials. For Traccar
// they may, when they are for other devices.
func checkUnique(ctx context.Context, tx pg.DB, r *row) error {
	taken := map[Type]string{OwnTracks: "Owntrack username is already used", GPSLogger: "GPSLogger username is already used",
		Colota: "Colota username is already used", Overland: "Overland token is already used", HomeAssistant: "Home assistant username is already used",
		Traccar: "Traccar device ID is already configured for this token"}[r.Type]
	if taken == "" {
		return nil
	}
	if r.Type == Traccar && r.DeviceID == nil {
		taken = "Traccar wildcard source is already configured for this token"
	}
	found, err := store{tx}.isTaken(ctx, r)
	if err == nil && found {
		err = invalid(taken)
	}
	return err
}

// Update changes a source. The type cannot be changed.
type Update struct {
	Credentials
	ClearPayloadSecret bool
	Connection         *Connection // nil for no change
	Filter
}

func (s *Service) Update(ctx context.Context, userID, id uuid.UUID, u Update) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		r, err := store{tx}.lock(ctx, userID, id)
		if err != nil {
			return err
		}
		if r == nil {
			return errNotFound(id)
		}
		hasToken := u.Token != nil && strings.TrimSpace(*u.Token) != ""
		switch {
		case r.Type.hasPassword():
			r.Username = u.Username
			if u.ClearPayloadSecret && r.Type == OwnTracks {
				r.PayloadSecret, r.PayloadSecretKeyID = nil, nil
			}
			if err := s.setSecrets(ctx, r, u.Credentials); err != nil {
				return err
			}
		case hasToken && (r.Type == Overland || r.Type == Dawarich || r.Type == HomeAssistant && r.APITokenID == nil || r.Type == Traccar):
			r.Token = u.Token
		}
		if r.Type == Traccar {
			if u.DeviceID != nil {
				r.DeviceID = normalizeDevice(u.DeviceID)
			}
			if err := checkUnique(ctx, tx, r); err != nil {
				return err
			}
		}
		if u.Connection != nil {
			r.Connection = *u.Connection
		}
		r.Filter = u.Filter
		return store{tx}.update(ctx, r)
	})
}

// Delete removes a source. Its points stay. With revokeToken, the API token it uses is revoked too.
func (s *Service) Delete(ctx context.Context, userID, id uuid.UUID, revokeToken bool, ip string) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		r, err := store{tx}.lock(ctx, userID, id)
		if err != nil {
			return err
		}
		if r == nil {
			return errNotFound(id)
		}
		if revokeToken && r.APITokenID != nil {
			if err := s.tokens.RevokeToken(ctx, tx, userID, *r.APITokenID, ip); err != nil {
				return err
			}
		}
		return store{tx}.delete(ctx, id)
	})
}
