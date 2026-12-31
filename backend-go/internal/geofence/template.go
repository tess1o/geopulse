package geofence

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

func errTemplate() *problem.Error {
	return problem.BadRequest("INVALID_NOTIFICATION_TEMPLATE", "Invalid notification template")
}

func errNoTemplate(id int64) error {
	return problem.NotFound("NOTIFICATION_TEMPLATE_NOT_FOUND", "Notification template not found").With(map[string]any{"templateId": id})
}

// TemplateValues are what users enter for a template. What is nil does not change.
type TemplateValues struct {
	Name, Destination, ConfigKey, Tag, Title, Body *string
	Mode                                           *apprise.Mode
	ForEnter, ForLeave, Enabled, InApp             *bool
}

// known are the names a template may use.
var known = []string{"subjectName", "eventCode", "eventVerb", "geofenceName", "timestamp", "timestampUtc", "lat", "lon"}

func validMacros(text *string) bool {
	if text == nil {
		return true
	}
	for _, m := range macro.FindAllStringSubmatch(*text, -1) {
		if !slices.Contains(known, m[1]) {
			return false
		}
	}
	rest := macro.ReplaceAllString(*text, "")
	return !strings.Contains(rest, "{{") && !strings.Contains(rest, "}}")
}

func trimmed(text string) *string {
	if text = strings.TrimSpace(text); text == "" {
		return nil
	}
	return &text
}

// change returns the template with new values.
func (t Template) change(v *TemplateValues) (Template, error) {
	set(&t.Mode, v.Mode)
	set(&t.ForEnter, v.ForEnter)
	set(&t.ForLeave, v.ForLeave)
	set(&t.Enabled, v.Enabled)
	set(&t.InApp, v.InApp)
	if v.Name != nil {
		t.Name = strings.TrimSpace(*v.Name)
	}
	for to, value := range map[**string]*string{&t.ConfigKey: v.ConfigKey, &t.Tag: v.Tag, &t.Title: v.Title, &t.Body: v.Body} {
		if value != nil {
			*to = trimmed(*value)
		}
	}
	if v.Destination != nil {
		t.Destination = new("")
		if t.Mode == apprise.URLs {
			urls, err := apprise.ParseURLs(*v.Destination)
			if err != nil {
				return t, errTemplate()
			}
			t.Destination = new(strings.Join(urls, "\n"))
		}
	}
	if t.Mode == apprise.URLs {
		if _, err := apprise.ParseURLs(*t.Destination); err != nil {
			return t, errTemplate()
		}
		t.ConfigKey, t.Tag = nil, nil
	}
	tooLong := func(text *string, most int) bool { return text != nil && utf8.RuneCountInString(*text) > most }
	if t.Name == "" || tooLong(&t.Name, 120) || tooLong(t.ConfigKey, 255) || tooLong(t.Tag, 255) || !validMacros(t.Title) || !validMacros(t.Body) ||
		t.Enabled && !t.InApp && !t.hasRoute() {
		return t, errTemplate()
	}
	return t, nil
}

// hasRoute tells whether messages go anywhere else than to the inbox.
func (t *Template) hasRoute() bool {
	if !t.Enabled {
		return false
	}
	if t.Mode == apprise.KeyTag {
		return t.ConfigKey != nil
	}
	return strings.TrimSpace(*t.Destination) != ""
}

// SaveTemplate changes a template, or makes a new one when the ID is nil. There is one default for entering and one for leaving.
func (s *Service) SaveTemplate(ctx context.Context, userID uuid.UUID, id *int64, v TemplateValues) (t *Template, err error) {
	return t, pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db := store{tx}
		if err := db.lockTemplates(ctx, userID); err != nil {
			return err
		}
		before := &Template{Mode: apprise.URLs, Destination: new(""), Enabled: true, InApp: true}
		if id != nil {
			if before, err = db.template(ctx, userID, *id); err != nil {
				return err
			} else if before == nil {
				return errNoTemplate(*id)
			}
		}
		after, err := before.change(&v)
		if err != nil {
			if p, ok := errors.AsType[*problem.Error](err); ok && id != nil {
				return p.With(map[string]any{"templateId": *id})
			}
			return err
		}
		if reflect.DeepEqual(*before, after) { // the latest change comes first in the list, and this is none
			t = before
			return nil
		}
		if err := db.clearDefaults(ctx, userID, after.ID, after.ForEnter, after.ForLeave); err != nil {
			return err
		}
		saved, err := db.saveTemplate(ctx, userID, &after)
		if err != nil {
			return err
		}
		t, err = db.template(ctx, userID, saved)
		return err
	})
}

// DeleteTemplate leaves the rules and events that used it without one.
func (s *Service) DeleteTemplate(ctx context.Context, userID uuid.UUID, id int64) error {
	found, err := store{s.db}.deleteTemplate(ctx, userID, id)
	if err == nil && !found {
		return errNoTemplate(id)
	}
	return err
}
