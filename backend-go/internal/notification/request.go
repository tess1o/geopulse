package notification

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

var (
	sources = []string{"GEOFENCE", "TIMELINE", "IMPORT", "EXPORT", "FRIEND_INVITE", "WEATHER", "GPS_HEALTH", "BACKUP_HEALTH", "PRODUCT", "REWIND", "MEMORIES"}
	types   = []string{"GEOFENCE_ENTER", "GEOFENCE_LEAVE", "TIMELINE_REGENERATION_REQUIRED", "IMPORT_COMPLETED", "IMPORT_FAILED", "EXPORT_COMPLETED",
		"EXPORT_FAILED", "FRIEND_INVITE_RECEIVED", "FRIEND_INVITE_ACCEPTED", "WEATHER_QUOTA_REACHED", "WEATHER_QUOTA_RESTORED",
		"GPS_HEALTH_INCIDENT_OPENED", "GPS_HEALTH_INCIDENT_RESOLVED", "BACKUP_HEALTH_INCIDENT_OPENED", "BACKUP_HEALTH_INCIDENT_RESOLVED",
		"PRODUCT_RELEASE_AVAILABLE", "REWIND_READY", "MEMORIES_READY"}
)

type listQuery struct {
	filter
	page, size int
}

func readListQuery(r *http.Request) (*listQuery, error) {
	q := &listQuery{size: 25}
	if err := errors.Join(web.Int(r, "page", &q.page), web.Int(r, "size", &q.size), choice(r, "source", &q.source, sources), choice(r, "type", &q.kind, types)); err != nil {
		return nil, problem.NotFound("NOT_FOUND", "A parameter has an invalid value")
	}
	if seen := r.URL.Query().Get("seen"); seen != "" {
		q.seen = new(strings.EqualFold(seen, "true"))
	}
	check := problem.Check{Query: true}
	check.Range("page", &q.page, 0, math.MaxInt32, "must be greater than or equal to 0", "")
	check.Range("size", &q.size, 1, 100, "must be greater than or equal to 1", "must be less than or equal to 100")
	return q, check.Err()
}

// choice reads an optional parameter that has only a few values.
func choice(r *http.Request, name string, value **string, allowed []string) error {
	text := r.URL.Query().Get(name)
	if text == "" {
		return nil
	}
	*value = &text
	if !slices.Contains(allowed, text) {
		return fmt.Errorf("%s has an unknown value", name)
	}
	return nil
}

type preferencesRequest struct {
	GpsHealthEnabled  bool            `json:"gpsHealthEnabled"`
	GpsSilenceMinutes int             `json:"gpsSilenceMinutes"`
	GpsHealth         *channelRequest `json:"gpsHealth"`
	RewindEnabled     bool            `json:"rewindEnabled"`
	Rewind            *channelRequest `json:"rewind"`
	MemoriesEnabled   bool            `json:"memoriesEnabled"`
	Memories          *channelRequest `json:"memories"`
	WhatsNewEnabled   bool            `json:"whatsNewEnabled"`
}

type channelRequest struct {
	InAppEnabled     bool    `json:"inAppEnabled"`
	AppriseEnabled   bool    `json:"appriseEnabled"`
	RoutingMode      *mode   `json:"routingMode"`
	Destination      *string `json:"destination"`
	AppriseConfigKey *string `json:"appriseConfigKey"`
	AppriseTag       *string `json:"appriseTag"`
}

type mode apprise.Mode

func (m *mode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, mode(apprise.URLs), mode(apprise.KeyTag))
}

// newPreferencesRequest has the values of fields that are left out.
func newPreferencesRequest() *preferencesRequest {
	inbox := func() *channelRequest { return &channelRequest{InAppEnabled: true} }
	return &preferencesRequest{GpsHealth: inbox(), Rewind: inbox(), Memories: inbox()}
}

func (q *preferencesRequest) preferences() Preferences {
	return Preferences{q.GpsHealthEnabled, q.GpsSilenceMinutes, q.GpsHealth.channel(), q.RewindEnabled, q.Rewind.channel(), q.MemoriesEnabled, q.Memories.channel(),
		q.WhatsNewEnabled}
}

func (q *channelRequest) channel() Channel {
	if q == nil {
		return inApp()
	}
	c := Channel{q.InAppEnabled, q.AppriseEnabled, apprise.URLs, q.Destination, q.AppriseConfigKey, q.AppriseTag}
	if q.RoutingMode != nil {
		c.RoutingMode = apprise.Mode(*q.RoutingMode)
	}
	return c
}
