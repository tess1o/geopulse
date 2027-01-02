package notification

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

//openapi:schema NotificationPreferencesDto
type Preferences struct {
	GpsHealthEnabled  bool    `json:"gpsHealthEnabled"` // when their phone stops sending points
	GpsSilenceMinutes int     `json:"gpsSilenceMinutes"`
	GpsHealth         Channel `json:"gpsHealth"`
	RewindEnabled     bool    `json:"rewindEnabled"` // when the summary of a month is ready
	Rewind            Channel `json:"rewind"`
	MemoriesEnabled   bool    `json:"memoriesEnabled"`
	Memories          Channel `json:"memories"`
	WhatsNewEnabled   bool    `json:"whatsNewEnabled"`
}

//openapi:schema Channel
type Channel struct {
	InAppEnabled     bool         `json:"inAppEnabled" example:"true"`
	AppriseEnabled   bool         `json:"appriseEnabled" example:"false"`
	RoutingMode      apprise.Mode `json:"routingMode" example:"URLS"`
	Destination      *string      `json:"destination" example:"tgram://bottoken/ChatID"`
	AppriseConfigKey *string      `json:"appriseConfigKey" example:"geopulse"`
	AppriseTag       *string      `json:"appriseTag" example:"family"`
}

func inApp() Channel { return Channel{InAppEnabled: true, RoutingMode: apprise.URLs} }

func (c *Channel) route() apprise.Route {
	text := func(s *string) string { return *cmp.Or(s, new("")) }
	return apprise.Route{Mode: c.RoutingMode, URLs: text(c.Destination), ConfigKey: text(c.AppriseConfigKey), Tag: text(c.AppriseTag)}
}

const (
	defaultSilence = 60
	mostSilence    = 7 * 24 * 60 // minutes
)

// stored is what the table users has.
type stored struct {
	Preferences
	// MonitoringSince is when the user asked to be told about missing points. What was before that does not count.
	MonitoringSince *instant `json:"gpsMonitoringStartedAt"`
}

func parseStored(text []byte) (*stored, error) {
	p := &stored{Preferences: Preferences{GpsSilenceMinutes: defaultSilence, GpsHealth: inApp(), Rewind: inApp(), Memories: inApp(), WhatsNewEnabled: true}}
	if err := json.Unmarshal(text, p); err != nil {
		return nil, err
	}
	if p.GpsSilenceMinutes < 1 {
		p.GpsSilenceMinutes = defaultSilence
	}
	return p, nil
}

// instant is a time that is stored in seconds, as the Java backend does.
type instant struct{ time.Time }

func (i instant) MarshalJSON() ([]byte, error) {
	return fmt.Appendf(nil, "%d.%06d", i.Unix(), i.Nanosecond()/1000), nil
}

func (i *instant) UnmarshalJSON(data []byte) error {
	if seconds, err := strconv.ParseFloat(string(data), 64); err == nil {
		i.Time = time.UnixMicro(int64(seconds * 1e6)).UTC()
		return nil
	}
	return json.Unmarshal(data, &i.Time)
}

func (s *Service) Preferences(ctx context.Context, userID uuid.UUID) (*Preferences, error) {
	p, err := store{s.db}.preferences(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &p.Preferences, nil
}

func (s *Service) ChangePreferences(ctx context.Context, userID uuid.UUID, p Preferences) (*Preferences, error) {
	invalid := func(detail string) error { return problem.BadRequest("INVALID_NOTIFICATION_PREFERENCES", detail) }
	if p.GpsSilenceMinutes < 1 || p.GpsSilenceMinutes > mostSilence {
		return nil, invalid("GPS silence threshold must be between 1 and " + strconv.Itoa(mostSilence) + " minutes")
	}
	for _, c := range []struct {
		name string
		*Channel
	}{{"GPS health", &p.GpsHealth}, {"Rewind", &p.Rewind}, {"Memories", &p.Memories}} {
		c.Destination, c.AppriseConfigKey, c.AppriseTag = trim(c.Destination), trim(c.AppriseConfigKey), trim(c.AppriseTag)
		needed := c.Destination
		if c.RoutingMode == apprise.KeyTag {
			needed = c.AppriseConfigKey
		}
		if c.AppriseEnabled && needed == nil {
			return nil, invalid(c.name + " Apprise destination is required when external delivery is enabled")
		}
	}
	err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		before, err := store{tx}.preferences(ctx, userID)
		if err != nil {
			return err
		}
		after := &stored{Preferences: p, MonitoringSince: before.MonitoringSince}
		if p.GpsHealthEnabled && !before.GpsHealthEnabled {
			after.MonitoringSince = &instant{time.Now().UTC()}
		}
		return store{tx}.savePreferences(ctx, userID, after)
	})
	return &p, err
}

// trim returns nil for a text without content.
func trim(text *string) *string {
	if text == nil || strings.TrimSpace(*text) == "" {
		return nil
	}
	return new(strings.TrimSpace(*text))
}
