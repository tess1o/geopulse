// Package health remembers whether the servers of others that GeoPulse uses do their work, for the administrators.
package health

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Service is a kind of server.
//
//openapi:schema ExternalIntegrationType
type Service string

const (
	Weather     Service = "WEATHER"
	Geocoding   Service = "GEOCODING"
	MapMatching Service = "MAP_MATCHING"
	Immich      Service = "IMMICH" // nothing is known about these two yet
	Memos       Service = "MEMOS"
)

//openapi:schema ExternalIntegrationHealthStatus
type Status string

const (
	Healthy       Status = "HEALTHY"
	ProviderQuota Status = "PROVIDER_QUOTA_EXCEEDED"
	OwnQuota      Status = "INTERNAL_QUOTA_EXCEEDED" // the daily limit of GeoPulse
	Unavailable   Status = "PROVIDER_UNAVAILABLE"
	CircuitOpen   Status = "CIRCUIT_OPEN" // it failed so often that it is not asked for a while
	Misconfigured Status = "CONFIG_ERROR"
)

// State is what is known about a server.
//
//openapi:schema ExternalIntegrationHealthDto
type State struct {
	Service           Service    `json:"integrationType"`
	Provider          string     `json:"providerKey"`
	Status            Status     `json:"status"`
	IncidentStartedAt *time.Time `json:"incidentStartedAt"`
	LastSuccessAt     *time.Time `json:"lastSuccessAt"`
	LastFailureAt     *time.Time `json:"lastFailureAt"`
	LastErrorCode     *string    `json:"lastErrorCode"`
	LastErrorMessage  *string    `json:"lastErrorMessage"`
	BlockedUntil      *time.Time `json:"circuitOpenUntil"`
	NextProbeAt       *time.Time `json:"nextProbeAt"`
	Failures          int        `json:"failureCount"` // since the last success
}

// Blocked tells whether the server must not be asked at the moment. Nothing is known about a nil state.
func (s *State) Blocked(now time.Time) bool {
	return s != nil && s.Status != Healthy && s.BlockedUntil != nil && s.BlockedUntil.After(now)
}

// OverQuota tells whether the server was asked too often.
func (s *State) OverQuota() bool {
	return s != nil && (s.Status == ProviderQuota || s.Status == OwnQuota)
}

// Store keeps the latest state of each server.
type Store struct{ db pg.DB }

func NewStore(db pg.DB) *Store { return &Store{db} }

// Succeeded notes an answer.
func (s *Store) Succeeded(ctx context.Context, service Service, provider string) {
	s.log(s.succeeded(ctx, service, provider), service, provider)
}

// Failed notes that there was none. The code is a short name of the reason.
func (s *Store) Failed(ctx context.Context, service Service, provider string, status Status, code, message string) {
	s.log(s.failed(ctx, service, provider, status, code, shorten(message), nil), service, provider)
}

// Recovered is like Succeeded for those who want to know what was before.
func (s *Store) Recovered(ctx context.Context, service Service, provider string) (before *State, err error) {
	if before, err = s.Of(ctx, service, provider); err != nil {
		return nil, err
	}
	return before, s.succeeded(ctx, service, provider)
}

// Block notes a failure after which the server is left alone for a while. It returns what was before.
func (s *Store) Block(ctx context.Context, service Service, provider string, status Status, code, message string, until time.Time) (before *State, err error) {
	if before, err = s.Of(ctx, service, provider); err != nil {
		return nil, err
	}
	return before, s.failed(ctx, service, provider, status, code, shorten(message), &until)
}

// log is all that happens when the state cannot be saved: the work itself must not fail because of that.
func (s *Store) log(err error, service Service, provider string) {
	if err != nil {
		slog.Warn("state of a server not saved", "service", service, "provider", provider, "error", err)
	}
}

func shorten(message string) string {
	const most = 1000 // characters the column takes
	message = strings.Join(strings.Fields(message), " ")
	if utf8.RuneCountInString(message) > most {
		message = string([]rune(message)[:most])
	}
	return message
}
