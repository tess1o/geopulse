package settings

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Change is a new value of a setting.
type Change struct{ Key, Value string }

// By is the administrator who changes something.
type By struct {
	ID uuid.UUID
	IP string
}

// Checker looks at settings that depend on each other. The values are those after the changes, and db is the transaction
// that makes them. It returns an InvalidError when they do not fit together. It must not read settings from the Store.
type Checker func(ctx context.Context, db pg.DB, v Values, changes []Change) error

type check struct {
	prefix string
	run    Checker
}

// Check lets a feature check the settings that begin with its prefix when several are changed together.
func (s *Store) Check(prefix string, run Checker) { s.checks = append(s.checks, check{prefix, run}) }

type listener struct {
	prefix string
	run    func(ctx context.Context, key string) error
}

// OnChange tells a feature that an administrator has changed one of its settings.
func (s *Store) OnChange(prefix string, run func(ctx context.Context, key string) error) {
	s.listeners = append(s.listeners, listener{prefix, run})
}

func (s *Store) tell(ctx context.Context, keys ...string) {
	for _, key := range keys {
		for _, l := range s.listeners {
			if !strings.HasPrefix(key, l.prefix) {
				continue
			}
			if err := l.run(ctx, key); err != nil { // the setting is changed all the same
				slog.Error("a changed setting has no effect yet", "setting", key, "error", err)
			}
		}
	}
}

// Change changes one setting for an administrator.
func (s *Store) Change(ctx context.Context, by By, c Change) error {
	return s.change(ctx, by, []Change{c}, false)
}

// ChangeTogether changes all of the settings or none. In addition it checks whether they fit together.
func (s *Store) ChangeTogether(ctx context.Context, by By, changes []Change) error {
	return s.change(ctx, by, changes, true)
}

func (s *Store) change(ctx context.Context, by By, changes []Change, check bool) error {
	before, err := s.Get(ctx)
	if err != nil {
		return err
	}
	after := before.with(changes)
	err = s.write(func() error {
		return pg.InTx(ctx, s.db, func(tx pg.DB) error {
			if check {
				if err := s.checkAll(ctx, tx, after, changes); err != nil {
					return err
				}
			}
			for _, c := range changes {
				d, r, err := s.row(c)
				if err != nil {
					return err
				}
				if err := (store{tx}).save(ctx, d, r, &by.ID); err != nil {
					return err
				}
				if err := logChange(ctx, tx, by, "SETTING_CHANGED", d, map[string]any{"oldValue": before.shown(d), "newValue": c.Value}); err != nil {
					return err
				}
			}
			return nil
		})
	})
	if err == nil {
		s.tell(context.WithoutCancel(ctx), keys(changes)...)
	}
	return err
}

func keys(changes []Change) []string {
	names := make([]string, len(changes))
	for i, c := range changes {
		names[i] = c.Key
	}
	return names
}

func (s *Store) checkAll(ctx context.Context, tx pg.DB, v Values, changes []Change) error {
	for _, c := range s.checks {
		mine := slices.DeleteFunc(slices.Clone(changes), func(change Change) bool { return !strings.HasPrefix(change.Key, c.prefix) })
		if len(mine) == 0 {
			continue
		}
		if err := c.run(ctx, tx, v, mine); err != nil {
			return err
		}
	}
	return nil
}

// ResetFor brings back the default of a setting for an administrator, and returns it.
func (s *Store) ResetFor(ctx context.Context, by By, key string) (string, error) {
	before, err := s.Get(ctx)
	if err != nil {
		return "", err
	}
	old := ""
	d, ok := s.byKey[key]
	if ok {
		old = before.shown(d)
	} else {
		d = &Definition{Key: key} // perhaps of an older version
	}
	err = s.write(func() error {
		return pg.InTx(ctx, s.db, func(tx pg.DB) error {
			if err := (store{tx}).remove(ctx, key); err != nil {
				return err
			}
			return logChange(ctx, tx, by, "SETTING_RESET", d, map[string]any{"oldValue": old})
		})
	})
	if err != nil {
		return "", err
	}
	s.tell(context.WithoutCancel(ctx), key)
	return d.Default, nil
}

// logChange writes no secrets into the audit log. An Apprise destination often has a password in it.
func logChange(ctx context.Context, tx pg.DB, by By, action string, d *Definition, details map[string]any) error {
	switch {
	case d.Key == applicationLogLevel:
		details = map[string]any{}
	case d.Type == Secret || d.Key == "backup.health.apprise.destination":
		details = map[string]any{"redacted": true}
	}
	return audit.Log(ctx, tx, audit.Entry{Admin: &by.ID, Action: action, Target: "SETTING", TargetID: d.Key, Details: details, IP: by.IP})
}

// Replace gives settings new values and all others their defaults, except those in keep, which stay as they are. Also is done
// first, in the same transaction.
func (s *Store) Replace(ctx context.Context, by By, changes []Change, keep []string, also func(tx pg.DB) error) error {
	before, err := s.Get(ctx)
	if err != nil {
		return err
	}
	after := Values{s.byKey, map[string]row{}, s.cipher}
	for _, key := range keep {
		if r, ok := before.stored[key]; ok {
			after.stored[key] = r
		}
	}
	after = after.with(changes)
	var all []Change
	for _, d := range s.definitions {
		if d.Type != Secret {
			all = append(all, Change{d.Key, after.String(d.Key)})
		}
	}
	err = s.write(func() error {
		return pg.InTx(ctx, s.db, func(tx pg.DB) error {
			if err := also(tx); err != nil {
				return err
			}
			if err := s.checkAll(ctx, tx, after, all); err != nil {
				return err
			}
			if err := (store{tx}).removeExcept(ctx, append(keys(changes), keep...)); err != nil {
				return err
			}
			for _, c := range changes {
				d, r, err := s.row(c)
				if err != nil {
					return err
				}
				if err := (store{tx}).save(ctx, d, r, &by.ID); err != nil {
					return err
				}
			}
			return nil
		})
	})
	if err == nil {
		s.tell(context.WithoutCancel(ctx), slices.Collect(maps.Keys(s.byKey))...)
	}
	return err
}

// with returns the values as they will be after changes.
func (v Values) with(changes []Change) Values {
	v.stored = maps.Clone(v.stored)
	for _, c := range changes {
		v.stored[c.Key] = row{Value: c.Value, plain: true}
	}
	return v
}

// shown is a value for the audit log.
func (v Values) shown(d *Definition) string {
	if d.Type == Secret {
		return ""
	}
	return v.String(d.Key)
}

// Info is a setting as administrators see it.
//
//openapi:schema SettingInfo
type Info struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Type        Type   `json:"valueType"`
	Category    string `json:"category"`
	Description string `json:"description"`
	IsDefault   bool   `json:"isDefault"`
	Default     string `json:"defaultValue"`
}

const masked = "********"

// Categories are those on the settings page.
var Categories = []string{"auth", "geocoding", "weather", "poi", "map-matching", "panoramax", "ai", "gps", "import", "export", "system"}

// Category returns the settings of one category. Secrets are masked.
func (s *Store) Category(ctx context.Context, category string) ([]Info, error) {
	v, err := s.Get(ctx)
	if err != nil {
		return nil, err
	}
	list := []Info{}
	for _, d := range s.definitions {
		if d.Category() != category {
			continue
		}
		i := Info{d.Key, "", d.Type, category, d.Description, v.IsDefault(d.Key), d.Default}
		if d.Type == Secret {
			// One that cannot be decrypted is there as well, and should be replaced.
			if text, err := v.Secret(d.Key); text != "" || err != nil {
				i.Value = masked
			}
			if i.Default != "" {
				i.Default = masked
			}
		} else {
			i.Value = v.String(d.Key)
		}
		list = append(list, i)
	}
	if category == "import" {
		who := process()
		list = append(list, Info{"import.drop-folder.runtime-identity", who, Text, category, "Effective user/group running GeoPulse (read-only)", true, who})
	}
	return list, nil
}

// process says as whom the server runs, which must be able to read the drop folder.
func process() string {
	uid := strconv.Itoa(os.Geteuid())
	name := "unknown"
	if u, err := user.LookupId(uid); err == nil {
		name = cmp.Or(u.Username, name)
	}
	return "user=" + name + " uid=" + uid + " gid=" + strconv.Itoa(os.Getegid())
}

// Invalid tells whether an error is about a value that is not allowed, and why.
func Invalid(err error) (string, bool) {
	var invalid InvalidError
	ok := errors.As(err, &invalid)
	return string(invalid), ok
}
