package geofence

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// Point is where a user was at a time.
type Point struct {
	ID       int64
	Time     time.Time
	Lat, Lon float64
}

// Watch looks at new points of a user, in the order they came. A problem with that must not lose the points, so it is only logged.
func (s *Service) Watch(ctx context.Context, tx pg.DB, userID uuid.UUID, points []Point) {
	if err := pg.Try(ctx, tx, func(tx pg.DB) error { return s.watch(ctx, store{tx}, userID, points) }); err != nil && ctx.Err() == nil {
		slog.Error("points not compared with geofences", "user", userID, "error", err)
	}
}

func (s *Service) watch(ctx context.Context, db store, userID uuid.UUID, points []Point) error {
	// Two devices may send at the same time; without the lock both would see the same state and tell the same.
	watched, err := db.lockWatched(ctx, userID)
	if err != nil || !watched {
		return err
	}
	rules, err := db.watching(ctx, userID)
	if err != nil {
		return err
	}
	for i := range rules {
		r := &rules[i]
		changed := false
		for _, p := range points {
			kind, seen := r.move(p)
			changed = changed || seen
			if kind == "" {
				continue
			}
			if err := s.tell(ctx, db, r, p, kind); err != nil {
				return err
			}
		}
		if changed {
			if err := db.saveState(ctx, r, userID); err != nil {
				return err
			}
		}
	}
	return nil
}

// move brings the state of a rule up to a point, and returns what is to be told: that somebody entered, left, or nothing.
func (r *watchedRule) move(p Point) (kind Kind, seen bool) {
	inside := p.Lat >= r.South && p.Lat <= r.North && p.Lon >= r.West && p.Lon <= r.East
	kind, wanted := leave, r.Leave
	if inside {
		kind, wanted = enter, r.Enter
	}
	if r.Inside == nil { // the first point: only being inside is news
		r.Inside, r.ToldInside, r.ChangedAt = &inside, &inside, &p.Time
		r.PointID, r.PointTime = &p.ID, &p.Time
		if !inside || !wanted {
			return "", true
		}
		r.ToldAt = &p.Time
		return kind, true
	}
	if r.PointTime != nil && p.Time.Before(*r.PointTime) {
		return "", false // it comes late, from a queue of the phone. What is known is newer.
	}
	r.PointID, r.PointTime = &p.ID, &p.Time
	if *r.Inside != inside {
		r.Inside, r.ChangedAt = &inside, &p.Time
	} else if r.ToldInside != nil && *r.ToldInside == inside {
		return "", true
	}
	if !wanted {
		r.ToldInside = &inside
		return "", true
	}
	if r.ToldAt != nil && r.Cooldown > 0 && int(p.Time.Sub(*r.ToldAt).Seconds()) < r.Cooldown {
		return "", true // it is told later, if it is still so
	}
	r.ToldInside, r.ToldAt = &inside, &p.Time
	return kind, true
}

func (s *Service) tell(ctx context.Context, db store, r *watchedRule, p Point, kind Kind) error {
	verb, selected := "left", r.LeaveTemplate
	if kind == enter {
		verb, selected = "entered", r.EnterTemplate
	}
	t, err := db.templateFor(ctx, r.OwnerID, selected, kind)
	if err != nil {
		return err
	}
	local := localTime(p.Time, r.Timezone, r.DateFormat, r.TimeFormat)
	e := newEvent{rule: r, point: p, kind: kind, delivery: skipped,
		title: "Geofence Alert: " + r.Name, text: fmt.Sprintf("%s %s geofence '%s' at %s", r.Subject, verb, r.Name, local)}
	if t != nil {
		values := map[string]string{"subjectName": r.Subject, "eventCode": string(kind), "eventVerb": verb, "geofenceName": r.Name, "timestamp": local,
			"timestampUtc": p.Time.UTC().Format(time.RFC3339Nano), "lat": decimal(p.Lat), "lon": decimal(p.Lon)}
		if t.Title != nil {
			e.title = render(*t.Title, values)
		}
		if t.Body != nil {
			e.text = render(*t.Body, values)
		}
		e.template = &t.ID
		if t.hasRoute() {
			e.delivery = pending
		}
	}
	id, err := db.insertEvent(ctx, &e)
	if err != nil || t == nil || !t.InApp {
		return err
	}
	return s.inbox.AddGeofenceEvent(ctx, db.db, r.OwnerID, id, "GEOFENCE_"+string(kind), e.title, e.text, p.Time, string(e.delivery), map[string]any{"ruleId": r.ID, "ruleName": r.Name,
		"subjectUserId": r.SubjectID, "subjectDisplayName": r.Subject, "eventCode": kind, "eventVerb": verb, "lat": p.Lat, "lon": p.Lon})
}

// decimal writes a coordinate with at least one decimal.
func decimal(v float64) string {
	text := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}

var dateLayouts = map[string]string{"MDY": "01/02/2006", "DMY": "02/01/2006", "DMY_DOT": "02.01.2006", "YMD": "2006-01-02",
	"US": "01/02/2006", "EU": "02/01/2006", "ISO": "2006-01-02", "DD/MM/YYYY": "02/01/2006", "DD-MM-YYYY": "02/01/2006", "YYYY-MM-DD": "2006-01-02"}

// localTime writes a time as the owner of a rule wants to read it.
func localTime(t time.Time, timezone, dateFormat, timeFormat string) string {
	location, err := zone.Load(strings.TrimSpace(timezone))
	if err != nil {
		location = time.UTC
	}
	layout, ok := dateLayouts[strings.ToUpper(strings.TrimSpace(dateFormat))]
	if !ok {
		layout = dateLayouts["MDY"]
	}
	if strings.EqualFold(strings.TrimSpace(timeFormat), "12h") {
		layout += " 3:04:05 PM"
	} else {
		layout += " 15:04:05"
	}
	return t.In(location).Format(layout)
}

var macro = regexp.MustCompile(`\{\{\s*([a-zA-Z][a-zA-Z0-9]*)\s*}}`)

// render replaces the {{names}} it knows.
func render(text string, values map[string]string) string {
	return macro.ReplaceAllStringFunc(text, func(m string) string {
		if value, ok := values[macro.FindStringSubmatch(m)[1]]; ok {
			return value
		}
		return m
	})
}
