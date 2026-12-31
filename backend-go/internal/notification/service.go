// Package notification has the inbox of each user: what happened while they were away. Some messages also go to a chat or a
// phone, through Apprise.
package notification

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Geofences have a mark of their own for events the user has seen.
type Geofences interface {
	MarkSeen(ctx context.Context, tx pg.DB, ownerID uuid.UUID, eventID int64, at time.Time) error
	MarkAllSeen(ctx context.Context, tx pg.DB, ownerID uuid.UUID, at time.Time) error
}

type Service struct {
	db           *pg.Pool
	settings     *settings.Store
	apprise      *apprise.Client
	geofences    Geofences
	latestBackup func(directory string) (time.Time, error)
	version      string
	memories     Memories
	nothing      map[uuid.UUID]time.Time // when there were no memories for a user
}

func NewService(db *pg.Pool, settings *settings.Store, geofences Geofences, latestBackup func(directory string) (time.Time, error), version string) *Service {
	return &Service{db: db, settings: settings, apprise: apprise.NewClient(settings), geofences: geofences, latestBackup: latestBackup, version: version, nothing: map[uuid.UUID]time.Time{}}
}

// Notification is a message as its user sees it.
type Notification struct {
	ID             int64          `json:"id"`
	Source         string         `json:"source"`
	Type           string         `json:"type"`
	Title          *string        `json:"title"`
	Message        string         `json:"message"`
	OccurredAt     time.Time      `json:"occurredAt"`
	SeenAt         *time.Time     `json:"seenAt"`
	Seen           bool           `json:"seen"`
	DeliveryStatus *string        `json:"deliveryStatus"` // to another service, or nil
	ObjectRef      *string        `json:"objectRef"`
	Metadata       jsontext.Value `json:"metadata"`
}

const geofence = "GEOFENCE" // the source of what Geofences know

// Message is a notification to be sent.
type Message struct {
	UserID    uuid.UUID
	Source    string
	Type      string
	Title     string
	Text      string
	Metadata  any
	DedupeKey string   // a second message with the same key is not sent
	Channel   *Channel // nil is for the inbox only
	status    *string
}

// Publish sends a message and returns it as it is in the inbox, or the earlier one with the same key.
func (s *Service) Publish(ctx context.Context, m Message) (*Notification, error) {
	earlier, err := store{s.db}.byKey(ctx, m.DedupeKey)
	if err != nil || earlier != nil {
		return earlier, err
	}
	s.deliver(ctx, &m)
	if err := (store{s.db}).add(ctx, &m); err != nil {
		return nil, err
	}
	return store{s.db}.byKey(ctx, m.DedupeKey)
}

// deliver sends a message to the other service the user has chosen, and notes how that went.
func (s *Service) deliver(ctx context.Context, m *Message) {
	if m.Channel == nil || !m.Channel.AppriseEnabled {
		return
	}
	m.status = new("SENT")
	if err := s.apprise.Send(ctx, m.Channel.route(), m.Title, m.Text); err != nil {
		m.status = new("FAILED")
		slog.Warn("notification not delivered", "user", m.UserID, "type", m.Type, "error", err)
	}
}

// PublishToAdmins puts a message for each administrator into their inbox. About is what the message is about, for the page that shows it.
func (s *Service) PublishToAdmins(ctx context.Context, tx pg.DB, about string, m Message) error {
	return store{tx}.addForAdmins(ctx, about, &m)
}

func errNotFound() error { return problem.NotFound("NOTIFICATION_NOT_FOUND", "Notification not found") }

func (s *Service) MarkSeen(ctx context.Context, userID uuid.UUID, id int64) (n *Notification, err error) {
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if n, err = (store{tx}).markSeen(ctx, userID, id, time.Now()); err != nil {
			return err
		}
		if n == nil {
			return errNotFound()
		}
		if n.Source != geofence {
			return nil
		}
		if n.ObjectRef == nil {
			return errNotFound()
		}
		event, err := strconv.ParseInt(strings.TrimSpace(*n.ObjectRef), 10, 64)
		if err != nil {
			return errNotFound()
		}
		return s.geofences.MarkSeen(ctx, tx, userID, event, *n.SeenAt)
	})
	return n, err
}

// MarkAllSeen returns how many notifications were new.
func (s *Service) MarkAllSeen(ctx context.Context, userID uuid.UUID) (count int64, err error) {
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		now := time.Now()
		if count, err = (store{tx}).markAllSeen(ctx, userID, now); err != nil {
			return err
		}
		return s.geofences.MarkAllSeen(ctx, tx, userID, now)
	})
	return count, err
}

// DeleteOld removes notifications after the time administrators have set.
func (s *Service) DeleteOld(ctx context.Context) error {
	v, err := s.settings.Get(ctx)
	if err != nil || !v.Bool("system.notifications.user-notifications.cleanup.enabled") {
		return err
	}
	days := max(1, v.Int("system.notifications.user-notifications.retention-days"))
	deleted, err := store{s.db}.deleteBefore(ctx, time.Now().AddDate(0, 0, -days))
	if deleted > 0 {
		slog.Info("old notifications deleted", "count", deleted, "days", days)
	}
	return err
}

var errUserGone = errors.New("the user does not exist")
