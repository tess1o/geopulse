// Package settings has the settings an administrator can change at runtime. A value comes from the table system_settings,
// else from the environment, else from defaults.properties.
package settings

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

//openapi:schema ValueType
type Type string

const (
	Text    Type = "STRING"
	Boolean Type = "BOOLEAN"
	Integer Type = "INTEGER"
	Secret  Type = "ENCRYPTED" // encrypted in the database
)

type Definition struct {
	Key         string
	Type        Type
	Description string
	Default     string // from the environment or the file
}

// Category is the first part of the key: auth, geocoding, ...
func (d *Definition) Category() string {
	category, _, _ := strings.Cut(d.Key, ".")
	return category
}

//go:embed defaults.properties
var file string

// Store reads all settings at once and keeps them. Changes that are made through it are seen at once. Rows that are
// changed in the database directly are seen after a while (GEOPULSE_SETTINGS_CACHE_TTL).
type Store struct {
	db          *pg.Pool
	cipher      *secret.Cipher
	definitions []*Definition // in the order of the file
	byKey       map[string]*Definition
	keep        time.Duration

	mu     sync.Mutex
	stored map[string]row
	readAt time.Time

	checks    []check
	listeners []listener
}

func NewStore(db *pg.Pool, cfg *config.Config, cipher *secret.Cipher) *Store {
	s := &Store{db: db, cipher: cipher, keep: cfg.SettingsCache, byKey: map[string]*Definition{}}
	var comment string
	for line := range strings.Lines(file) {
		line = strings.TrimSpace(line)
		if text, ok := strings.CutPrefix(line, "# "); ok {
			comment = text
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		kind, description, _ := strings.Cut(comment, " ")
		d := &Definition{key, Type(kind), description, Default(value, cfg.Env)}
		if key == distanceUnit || key == temperatureUnit { // new users get it, so it must exist
			if checked, err := d.check(d.Default); err == nil {
				d.Default = checked
			} else {
				slog.Warn("the default in the environment is not used", "error", err)
				d.Default = Default(value, nil)
			}
		}
		s.definitions = append(s.definitions, d)
		s.byKey[key] = d
	}
	return s
}

// Definitions returns all settings there are. They must not be changed.
func (s *Store) Definitions() []*Definition { return s.definitions }

// Get returns all settings as they are now.
func (s *Store) Get(ctx context.Context) (Values, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stored == nil || time.Since(s.readAt) >= s.keep {
		stored, err := store{s.db}.load(ctx)
		if err != nil {
			return Values{}, err
		}
		s.stored, s.readAt = stored, time.Now()
	}
	return Values{s.byKey, s.stored, s.cipher}, nil
}

// Set changes a setting. It returns an InvalidError when the value is not allowed. By is who does it, or nil.
func (s *Store) Set(ctx context.Context, key, value string, by *uuid.UUID) error {
	d, r, err := s.row(Change{key, value})
	if err != nil {
		return err
	}
	return s.write(func() error { return store{s.db}.save(ctx, d, r, by) })
}

// row checks a change and returns what is to be stored.
func (s *Store) row(c Change) (d *Definition, r row, err error) {
	d, ok := s.byKey[c.Key]
	if !ok {
		return nil, row{}, InvalidError("Unknown setting key: " + c.Key)
	}
	if r.Value, err = d.check(c.Value); err != nil || d.Type != Secret {
		return d, r, err
	}
	r.KeyID = secret.KeyID
	r.Value, err = s.cipher.Encrypt(r.Value)
	return d, r, err
}

// Reset brings back the default of a setting.
func (s *Store) Reset(ctx context.Context, key string) error {
	return s.write(func() error { return store{s.db}.remove(ctx, key) })
}

// write lets nobody read while something changes, so the old value cannot be kept after it. The change must not read settings.
func (s *Store) write(change func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stored = nil
	return change()
}

// Values are all settings at one moment.
type Values struct {
	definitions map[string]*Definition
	stored      map[string]row
	cipher      *secret.Cipher
}

func (v Values) definition(key string) *Definition {
	d, ok := v.definitions[key]
	if !ok {
		panic("setting is not in defaults.properties: " + key)
	}
	return d
}

func (v Values) String(key string) string {
	d := v.definition(key)
	if d.Type == Secret {
		panic("setting is a secret: " + key)
	}
	if r, ok := v.stored[key]; ok {
		return r.Value
	}
	return d.Default
}

// Secret decrypts a setting such as an API key. It is only decrypted when it is needed.
func (v Values) Secret(key string) (string, error) {
	d := v.definition(key)
	r, ok := v.stored[key]
	if !ok || d.Type != Secret {
		return d.Default, nil
	}
	if r.plain {
		return r.Value, nil
	}
	text, err := v.cipher.Decrypt(r.Value, r.KeyID)
	if err != nil {
		return "", fmt.Errorf("setting %s: %w", key, err)
	}
	return text, nil
}

func (v Values) Bool(key string) bool { return strings.EqualFold(v.String(key), "true") }

// Int returns the default when the value is not a number.
func (v Values) Int(key string) int {
	text := v.String(key)
	n, err := strconv.Atoi(text)
	if err != nil {
		slog.Warn("setting is not a number, using the default", "setting", key, "value", text)
		n, _ = strconv.Atoi(v.definition(key).Default)
	}
	return n
}

// IsDefault tells whether nobody has changed a setting.
func (v Values) IsDefault(key string) bool {
	_, ok := v.stored[key]
	return !ok
}

// Default reads an expression like ${ENVIRONMENT_VARIABLE:default}. A variable that is empty counts as not set. Quotes
// around the value are left out, as some installations have them in their .env files.
func Default(expression string, env config.Env) string {
	value := expression
	if inner, ok := strings.CutPrefix(expression, "${"); ok {
		var name string
		name, value, _ = strings.Cut(strings.TrimSuffix(inner, "}"), ":")
		if fromEnv := env[name]; fromEnv != "" {
			value = fromEnv
		} else {
			value = Default(value, env) // it may name another variable
		}
	}
	if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		value = value[1 : len(value)-1]
	}
	return value
}
