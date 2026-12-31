package notification

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// incident is something that is wrong until it is right again. Users are told once at the start and once at the end.
type incident struct {
	id     string
	kind   string // GPS_HEALTH or BACKUP_HEALTH, also the source of the notifications
	userID *uuid.UUID
	since  *time.Time // nil when all is well
}

// begin and end store the change of an incident together with the messages about it, which are delivered before.
func (s *Service) begin(ctx context.Context, i incident, now time.Time, messages ...Message) error {
	return s.change(ctx, messages, func(st store) error { return st.openIncident(ctx, i, now) })
}

func (s *Service) end(ctx context.Context, i incident, now time.Time, messages ...Message) error {
	return s.change(ctx, messages, func(st store) error { return st.closeIncident(ctx, i, now) })
}

func (s *Service) change(ctx context.Context, messages []Message, save func(store) error) error {
	for i := range messages {
		s.deliver(ctx, &messages[i])
	}
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		for i := range messages {
			if err := (store{tx}).add(ctx, &messages[i]); err != nil {
				return err
			}
		}
		return save(store{tx})
	})
}

// monitored is a user who wants to know when no points arrive.
type monitored struct {
	UserID       uuid.UUID
	Preferences  []byte
	Since        *time.Time // of the incident
	LastReceived *time.Time
}

// CheckTracking tells users that no points arrive any more, and when they arrive again.
func (s *Service) CheckTracking(ctx context.Context, now time.Time) error {
	users, err := store{s.db}.monitored(ctx)
	if err != nil {
		return err
	}
	for _, u := range users {
		if err := s.checkTracking(ctx, &u, now); err != nil {
			slog.Warn("cannot check whether points arrive", "user", u.UserID, "error", err)
		}
	}
	return nil
}

func (s *Service) checkTracking(ctx context.Context, u *monitored, now time.Time) error {
	p, err := parseStored(u.Preferences)
	if err != nil {
		return err
	}
	if p.MonitoringSince == nil { // set in the database or by an old version
		p.MonitoringSince = &instant{now.UTC()}
		return store{s.db}.savePreferences(ctx, u.UserID, p)
	}
	allowed := time.Duration(p.GpsSilenceMinutes) * time.Minute
	if u.Since == nil && now.Before(p.MonitoringSince.Add(allowed)) {
		return nil
	}
	quiet := u.LastReceived == nil || u.LastReceived.Before(now.Add(-allowed))
	i := incident{"gps-health:" + u.UserID.String(), "GPS_HEALTH", &u.UserID, u.Since}
	m := Message{UserID: u.UserID, Source: i.kind, Channel: &p.GpsHealth,
		Metadata: map[string]any{"state": "opened", "latestReceivedAt": u.LastReceived, "targetRoute": "/app/notifications"}}
	switch {
	case quiet && u.Since == nil:
		slog.Warn("no points arrive", "user", u.UserID, "minutes", p.GpsSilenceMinutes)
		m.Type, m.Title = "GPS_HEALTH_INCIDENT_OPENED", "GPS tracking is quiet"
		m.Text = fmt.Sprintf("GeoPulse has not received a GPS point for %d minutes.", p.GpsSilenceMinutes)
		m.DedupeKey = fmt.Sprintf("%s:opened:%d", i.id, now.UnixMilli())
		return s.begin(ctx, i, now, m)
	case !quiet && u.Since != nil:
		slog.Info("points arrive again", "user", u.UserID, "after", now.Sub(*u.Since).Round(time.Minute))
		m.Type, m.Title, m.Text = "GPS_HEALTH_INCIDENT_RESOLVED", "GPS tracking resumed", "GeoPulse is receiving GPS points again."
		m.Metadata.(map[string]any)["state"] = "resolved"
		m.DedupeKey = fmt.Sprintf("%s:resolved:%d", i.id, u.Since.UnixMilli())
		return s.end(ctx, i, now, m)
	}
	return nil
}

// CheckBackups tells administrators that the latest backup is too old, and when there is a new one.
func (s *Service) CheckBackups(ctx context.Context, now time.Time) error {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return err
	}
	days := v.Int("backup.health.max-age-days")
	if !v.Bool("backup.scheduled.enabled") || days == 0 {
		return nil
	}
	latest, err := s.latestBackup(v.String("backup.local.path"))
	if err != nil {
		return err
	}
	i := incident{id: "backup-health:global", kind: "BACKUP_HEALTH"}
	if i.since, err = (store{s.db}).incidentSince(ctx, i.id); err != nil {
		return err
	}
	stale := latest.Before(now.AddDate(0, 0, -days))
	if stale == (i.since != nil) {
		return nil
	}
	metadata := map[string]any{"latestBackupAt": nil, "targetRoute": "/app/admin/backups", "state": "resolved"}
	if !latest.IsZero() {
		metadata["latestBackupAt"] = latest.UTC()
	}
	m := Message{Source: i.kind, Type: "BACKUP_HEALTH_INCIDENT_RESOLVED", Title: "Backup health restored", Text: "A current local backup is available again.", Metadata: metadata}
	change, moment := s.end, i.since
	if stale {
		m.Type, m.Title, change, moment, metadata["state"] = "BACKUP_HEALTH_INCIDENT_OPENED", "Backup needs attention", s.begin, &now, "opened"
		if m.Text = "No local full backup has been found. Configure or run a backup."; !latest.IsZero() {
			m.Text = fmt.Sprintf("The latest local backup is %d day(s) old; the configured maximum is %d day(s).", max(1, int(now.Sub(latest).Hours()/24)), days)
		}
	}
	admins, err := store{s.db}.administrators(ctx)
	if err != nil {
		return err
	}
	var messages []Message
	for _, id := range admins {
		m.UserID, m.DedupeKey = id, fmt.Sprintf("backup-health:%s:%s:%d", id, m.Type, moment.UnixMilli())
		messages = append(messages, m)
	}
	if err := change(ctx, i, now, messages...); err != nil {
		return err
	}
	if !v.Bool("backup.health.apprise.enabled") {
		return nil
	}
	const setting = "backup.health.apprise."
	to := apprise.Route{Mode: apprise.Mode(strings.ToUpper(v.String(setting + "routing-mode"))), URLs: v.String(setting + "destination"),
		ConfigKey: v.String(setting + "config-key"), Tag: v.String(setting + "tag")}
	if err := s.apprise.Send(ctx, to, m.Title, m.Text); err != nil {
		slog.Warn("backup warning not delivered", "error", err)
	}
	return nil
}

// AnnounceRewind tells users on the first morning of a month that the summary of the last one is ready.
func (s *Service) AnnounceRewind(ctx context.Context, now time.Time) error {
	const nine = 9 // in the time zone of the user
	users, err := store{s.db}.usersWho(ctx, "rewindEnabled")
	if err != nil {
		return err
	}
	for _, u := range users {
		location, err := zone.Load(u.Timezone)
		if err != nil {
			slog.Warn("cannot tell whether the month has ended", "user", u.ID, "error", err)
			continue
		}
		local := now.In(location)
		if local.Day() != 1 || local.Hour() != nine {
			continue
		}
		if err := s.announceRewind(ctx, &u, local); err != nil {
			slog.Warn("the summary of the month is not announced", "user", u.ID, "error", err)
		}
	}
	return nil
}

func (s *Service) announceRewind(ctx context.Context, u *rewindUser, firstOfMonth time.Time) error {
	p, err := parseStored(u.Preferences)
	if err != nil {
		return err
	}
	end := time.Date(firstOfMonth.Year(), firstOfMonth.Month(), 1, 0, 0, 0, 0, firstOfMonth.Location())
	start := end.AddDate(0, -1, 0)
	if recorded, err := (store{s.db}).hasPoints(ctx, u.ID, start, end); err != nil || !recorded {
		return err
	}
	period := start.Format("2006-01")
	_, err = s.Publish(ctx, Message{UserID: u.ID, Source: "REWIND", Type: "REWIND_READY", Title: "Your " + start.Month().String() + " Rewind is ready",
		Text: "Your completed monthly location story is ready to explore.", Channel: &p.Rewind, DedupeKey: "rewind:" + u.ID.String() + ":" + period,
		Metadata: map[string]any{"rewindPeriod": period, "targetRoute": fmt.Sprintf("/app/rewind?viewMode=monthly&year=%d&month=%d", start.Year(), start.Month())}})
	return err
}

// Memories are what the user did in the same week of the years before.
type Memories interface {
	Ready(ctx context.Context, userID uuid.UUID, zone *time.Location, sunday, now time.Time) (int, error)
}

// Memories connects the package that finds them.
func (s *Service) Memories(m Memories) { s.memories = m }

// AnnounceMemories tells users between Sunday and Monday at nine in the morning that there are memories. Weeks without any are looked at again later: something may be imported.
func (s *Service) AnnounceMemories(ctx context.Context, now time.Time) error {
	const nine, again = 9, time.Hour
	users, err := store{s.db}.usersWho(ctx, "memoriesEnabled")
	if err != nil {
		return err
	}
	for _, u := range users {
		location := zone.OrUTC(u.Timezone)
		local := now.In(location)
		sunday := time.Date(local.Year(), local.Month(), local.Day()-int(local.Weekday()), nine, 0, 0, 0, location)
		if local.Before(sunday) || !local.Before(sunday.AddDate(0, 0, 1)) || s.nothing[u.ID].After(now.Add(-again)) {
			continue
		}
		delete(s.nothing, u.ID)
		if err := s.announceMemories(ctx, &u, location, sunday, now); err != nil {
			slog.Warn("the memories of the week are not announced", "user", u.ID, "error", err)
		}
	}
	return nil
}

func (s *Service) announceMemories(ctx context.Context, u *rewindUser, location *time.Location, sunday, now time.Time) error {
	edition := sunday.Format(time.DateOnly)
	key := "memories:" + u.ID.String() + ":" + edition
	if known, err := (store{s.db}).published(ctx, key); err != nil || known {
		return err
	}
	p, err := parseStored(u.Preferences)
	if err != nil {
		return err
	}
	n, err := s.memories.Ready(ctx, u.ID, location, sunday, now)
	if err != nil {
		return err
	}
	if n == 0 {
		s.nothing[u.ID] = now
		return nil
	}
	title := fmt.Sprintf("You have %d memories this week", n)
	if n == 1 {
		title = "You have 1 memory this week"
	}
	_, err = s.Publish(ctx, Message{UserID: u.ID, Source: "MEMORIES", Type: "MEMORIES_READY", Title: title, Text: "Open GeoPulse to see them.", Channel: &p.Memories, DedupeKey: key,
		Metadata: map[string]any{"editionDate": edition, "count": n, "targetRoute": "/app/memories?edition=" + edition}})
	return err
}
