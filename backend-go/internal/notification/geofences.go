package notification

import (
	"context"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// AddGeofenceEvent shows an event in the inbox of the owner of the geofence. The event itself is sent to other services by package geofence.
func (s *Service) AddGeofenceEvent(ctx context.Context, tx pg.DB, owner uuid.UUID, eventID int64, kind, title, text string, at time.Time, delivery string, metadata map[string]any) error {
	id := strconv.FormatInt(eventID, 10)
	return store{tx}.addEvent(ctx, id, at, &Message{UserID: owner, Source: geofenceSource, Type: kind, Title: title, Text: text, Metadata: metadata, DedupeKey: "geofence-event:" + id, status: &delivery})
}

func (s *Service) GeofenceEventDelivered(ctx context.Context, tx pg.DB, owner uuid.UUID, eventID int64, delivery string) error {
	return store{tx}.setDelivery(ctx, owner, geofenceSource, strconv.FormatInt(eventID, 10), delivery)
}

// GeofenceEventsSeen marks the notification of one event, or of all when the ID is nil.
func (s *Service) GeofenceEventsSeen(ctx context.Context, tx pg.DB, owner uuid.UUID, eventID *int64, at time.Time) error {
	var about *string
	if eventID != nil {
		about = new(strconv.FormatInt(*eventID, 10))
	}
	return store{tx}.markSeenAbout(ctx, owner, geofenceSource, about, at)
}
