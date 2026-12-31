// Package geofence tells users when they or their friends enter or leave an area. A rule names the area and who is watched, a template how the message
// looks and where it goes. Rules are looked at when points arrive, in the same transaction.
package geofence

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Inbox shows events to their owner as notifications. All of it runs in the transaction that changes the event.
type Inbox interface {
	AddGeofenceEvent(ctx context.Context, tx pg.DB, owner uuid.UUID, eventID int64, kind, title, text string, at time.Time, delivery string, metadata map[string]any) error
	GeofenceEventDelivered(ctx context.Context, tx pg.DB, owner uuid.UUID, eventID int64, delivery string) error
	GeofenceEventsSeen(ctx context.Context, tx pg.DB, owner uuid.UUID, eventID *int64, at time.Time) error // all of them when the ID is nil
}

type Service struct {
	db       *pg.Pool
	settings *settings.Store
	apprise  *apprise.Client
	inbox    Inbox
}

func NewService(db *pg.Pool, settings *settings.Store, inbox Inbox) *Service {
	return &Service{db, settings, apprise.NewClient(settings), inbox}
}

func errRule() *problem.Error {
	return problem.BadRequest("INVALID_GEOFENCE_RULE", "Invalid geofence rule")
}

func errNoRule(id int64) error {
	return problem.NotFound("GEOFENCE_RULE_NOT_FOUND", "Geofence rule not found").With(map[string]any{"ruleId": id})
}

// RuleValues are what users enter for a rule. What is nil does not change, except for the templates.
type RuleValues struct {
	Name                         *string
	Subjects                     []uuid.UUID
	North, East, South, West     *float64
	Enter, Leave                 *bool
	Cooldown                     *int   // seconds in which no other event is wanted
	EnterTemplate, LeaveTemplate *int64 // nil: the default one
	Status                       *RuleStatus
}

func (s *Service) CreateRule(ctx context.Context, owner uuid.UUID, v RuleValues) (r *Rule, err error) {
	return r, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db := store{tx}
		if err := db.check(ctx, owner, &v, nil); err != nil {
			return err
		}
		id, err := db.insertRule(ctx, owner, &v)
		if err != nil {
			return err
		}
		if err := db.setSubjects(ctx, id, v.Subjects); err != nil {
			return err
		}
		r, err = db.rule(ctx, owner, id)
		return err
	})
}

func (s *Service) UpdateRule(ctx context.Context, owner uuid.UUID, id int64, v RuleValues) (r *Rule, err error) {
	return r, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db := store{tx}
		if err := db.lockRule(ctx, owner, id); err != nil {
			return err
		}
		before, err := db.rule(ctx, owner, id)
		if err != nil {
			return err
		}
		if before == nil {
			return errNoRule(id)
		}
		if err := db.check(ctx, owner, &v, before); err != nil {
			if p, ok := errors.AsType[*problem.Error](err); ok {
				return p.With(map[string]any{"ruleId": id})
			}
			return err
		}
		if err := db.updateRule(ctx, id, &v); err != nil {
			return err
		}
		if v.Subjects != nil {
			if err := db.setSubjects(ctx, id, v.Subjects); err != nil {
				return err
			}
		}
		r, err = db.rule(ctx, owner, id)
		return err
	})
}

// check looks at a rule as it would be. Friends must let the owner see where they are now, when they are added.
func (s store) check(ctx context.Context, owner uuid.UUID, v *RuleValues, before *Rule) error {
	after, known := Rule{}, []uuid.UUID{owner}
	if before != nil {
		after = *before
		for _, subject := range before.Subjects {
			known = append(known, subject.UserID)
		}
	}
	set(&after.North, v.North)
	set(&after.East, v.East)
	set(&after.South, v.South)
	set(&after.West, v.West)
	set(&after.Enter, v.Enter)
	set(&after.Leave, v.Leave)
	if after.North < after.South || after.East < after.West || !after.Enter && !after.Leave || v.Subjects != nil && len(v.Subjects) == 0 {
		return errRule()
	}
	allowed, err := s.mayWatch(ctx, owner, v.Subjects, known)
	if err != nil {
		return err
	}
	own, err := s.ownsTemplates(ctx, owner, v.EnterTemplate, v.LeaveTemplate)
	if err == nil && !(allowed && own) {
		return errRule()
	}
	return err
}

func set[T any](to *T, value *T) {
	if value != nil {
		*to = *value
	}
}

func (s *Service) DeleteRule(ctx context.Context, owner uuid.UUID, id int64) error {
	found, err := store{s.db}.deleteRule(ctx, owner, id)
	if err == nil && !found {
		return errNoRule(id)
	}
	return err
}

// MarkSeen keeps the time when an event was seen before.
func (s *Service) MarkSeen(ctx context.Context, owner uuid.UUID, id int64) (e *Event, err error) {
	return e, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		if err := (Events{}).MarkSeen(ctx, tx, owner, id, time.Now()); err != nil {
			return err
		}
		if e, err = (store{tx}).event(ctx, owner, id); err != nil {
			return err
		}
		if e == nil {
			return problem.NotFound("GEOFENCE_EVENT_NOT_FOUND", "Geofence event not found").With(map[string]any{"eventId": id})
		}
		return s.inbox.GeofenceEventsSeen(ctx, tx, owner, &id, *e.SeenAt)
	})
}

func (s *Service) MarkAllSeen(ctx context.Context, owner uuid.UUID) (n int64, err error) {
	return n, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		now := time.Now()
		if n, err = (store{tx}).markAllSeen(ctx, owner, now); err != nil {
			return err
		}
		return s.inbox.GeofenceEventsSeen(ctx, tx, owner, nil, now)
	})
}

// Deliver sends events to where their templates say. What fails is tried again the next time, five times in all.
func (s *Service) Deliver(ctx context.Context) error {
	waiting, err := store{s.db}.pending(ctx)
	if err != nil || len(waiting) == 0 {
		return err
	}
	ready, err := s.apprise.Ready(ctx)
	if err != nil {
		return err
	}
	for _, d := range waiting {
		status, failure, attempt := skipped, "", 0
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case !ready:
			failure = "Apprise delivery disabled or not configured"
		case !d.hasRoute():
			failure = "No enabled template external routing configured"
		default:
			attempt, status = 1, sent
			if err := s.apprise.Send(ctx, d.route(), d.Title, d.Text); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if failure, status = err.Error(), pending; d.Attempts+1 >= mostAttempts {
					status = failed
				}
				slog.Warn("geofence event not delivered", "event", d.ID, "attempt", d.Attempts+1, "error", err)
			}
		}
		err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
			if err := (store{tx}).delivered(ctx, d.ID, status, failure, attempt); err != nil {
				return err
			}
			return s.inbox.GeofenceEventDelivered(ctx, tx, d.OwnerID, d.ID, string(status))
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// DeleteOld removes events as old as an administrator wants.
func (s *Service) DeleteOld(ctx context.Context) error {
	v, err := s.settings.Get(ctx)
	if err != nil || !v.Bool("system.notifications.geofence-events.cleanup.enabled") {
		return err
	}
	n, err := store{s.db}.deleteOld(ctx, max(1, v.Int("system.notifications.geofence-events.retention-days")))
	if n > 0 {
		slog.Info("old geofence events deleted", "events", n)
	}
	return err
}

// Try sends a message to where a template would send it, or only asks whether the server is there when no destination is given.
func (s *Service) Try(ctx context.Context, to apprise.Route, title, text string) apprise.Result {
	return s.apprise.Test(ctx, to, title, text)
}
