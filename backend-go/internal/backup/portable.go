package backup

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/oidc"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
)

// Portable is what administrators have set up, for another installation. It contains passwords and keys as they are.
type Portable struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Scope         string               `json:"scope"`
	Excluded      string               `json:"excludedConfigurationSummary"`
	ExportedAt    *time.Time           `json:"exportedAt"`
	Settings      []setting            `json:"settings"`
	OIDC          []oidc.Definition    `json:"oidcProviders"`
	Geocoding     []geocode.Definition `json:"customGeocodingProviders"`
}

//openapi:schema SettingBackupDto
type setting struct {
	Key      string         `json:"key"`
	Category string         `json:"category"`
	Type     *settings.Type `json:"valueType"`
	Value    *string        `json:"value"`
}

const portableVersion = 1

// notPortable are settings about this server. They are neither exported nor changed by an import.
var notPortable = []string{"import.drop-folder.path", "backup.password", "auth.oidc.tls.ca-cert-path"}

// Transfer exports and imports the settings.
type Transfer struct {
	settings  *settings.Store
	oidc      *oidc.Service
	geocoding *geocode.Geocoder
}

func NewTransfer(values *settings.Store, providers *oidc.Service, geocoding *geocode.Geocoder) *Transfer {
	return &Transfer{values, providers, geocoding}
}

func (t *Transfer) export(ctx context.Context) (*Portable, error) {
	v, err := t.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	p := &Portable{SchemaVersion: portableVersion, Scope: "admin-managed-portable-settings", ExportedAt: new(time.Now().UTC()),
		Excluded: "Deployment/runtime infrastructure such as database, JWT keys, cookie/CORS, local filesystem paths, encryption key locations, metrics, warmup, and scheduler tuning is not included."}
	for _, d := range t.settings.Definitions() {
		if portable(d.Key) {
			text := ""
			if d.Type == settings.Secret {
				if text, err = v.Secret(d.Key); err != nil {
					return nil, err
				}
			} else {
				text = v.String(d.Key)
			}
			p.Settings = append(p.Settings, setting{d.Key, d.Category(), new(d.Type), &text})
		}
	}
	if p.OIDC, err = t.oidc.Definitions(ctx); err != nil {
		return nil, err
	}
	p.Geocoding, err = t.geocoding.Definitions(ctx)
	return p, err
}

func portable(key string) bool {
	for _, not := range notPortable {
		if key == not {
			return false
		}
	}
	return true
}

//openapi:schema AdminSettingsImportResult
type imported struct {
	Settings          int      `json:"settingsImported"`
	OIDC              int      `json:"oidcProvidersImported"`
	OIDCRemoved       int      `json:"oidcProvidersRemoved"`
	OIDCSwitchedOff   int      `json:"oidcEnvironmentOverridesCreated"`
	Geocoding         int      `json:"customGeocodingProvidersImported"`
	GeocodingRemoved  int      `json:"customGeocodingProvidersRemoved"`
	UnsupportedValues []string `json:"unsupportedSettings"`
}

func errPortable(detail string) error {
	return problem.BadRequest("INVALID_ADMIN_SETTINGS_BACKUP", detail)
}

// load makes settings and providers the same as in the file: all of it or nothing. Settings that are not in the file get their defaults.
func (t *Transfer) load(ctx context.Context, by settings.By, file []byte) (*imported, error) {
	var p *Portable
	if err := json.Unmarshal(file, &p); err != nil {
		return nil, errPortable("The file is not a backup of settings")
	}
	if p == nil {
		return nil, errPortable("Settings backup file is empty")
	}
	if p.SchemaVersion != portableVersion {
		return nil, errPortable(fmt.Sprintf("Unsupported admin settings backup schema version: %d", p.SchemaVersion))
	}
	result := &imported{OIDC: len(p.OIDC), Geocoding: len(p.Geocoding), UnsupportedValues: []string{}}
	changes, err := t.changes(p, result)
	if err != nil {
		return nil, err
	}
	result.Settings = len(changes)
	before, err := t.oidc.Definitions(ctx)
	if err != nil {
		return nil, err
	}
	err = t.settings.Replace(ctx, by, changes, notPortable, func(tx pg.DB) (err error) {
		removed, err := t.geocoding.ReplaceProviders(ctx, tx, p.Geocoding)
		if err != nil {
			return err
		}
		result.GeocodingRemoved = int(removed)
		if result.OIDCRemoved, result.OIDCSwitchedOff, err = t.oidc.ReplaceProviders(ctx, tx, by.ID, before, p.OIDC); err != nil {
			return err
		}
		return audit.Log(ctx, tx, audit.Entry{Admin: &by.ID, Action: "ADMIN_SETTINGS_IMPORTED", Target: "SETTING", TargetID: "admin-settings-backup", IP: by.IP,
			Details: map[string]any{"settingsImported": result.Settings, "oidcProvidersImported": result.OIDC, "oidcProvidersRemoved": result.OIDCRemoved,
				"oidcEnvironmentOverridesCreated": result.OIDCSwitchedOff, "customGeocodingProvidersImported": result.Geocoding,
				"customGeocodingProvidersRemoved": result.GeocodingRemoved, "unsupportedSettings": result.UnsupportedValues}})
	})
	if why, ok := settings.Invalid(err); ok {
		return nil, errPortable(why)
	}
	if wrong, ok := errors.AsType[*problem.Error](err); ok && wrong.Status == 400 {
		return nil, errPortable(wrong.Detail)
	}
	return result, err
}

func (t *Transfer) changes(p *Portable, result *imported) (changes []settings.Change, err error) {
	types := map[string]settings.Type{}
	for _, d := range t.settings.Definitions() {
		types[d.Key] = d.Type
	}
	seen := map[string]bool{}
	for _, s := range p.Settings {
		kind, known := types[s.Key]
		value := ""
		if s.Value != nil {
			value = *s.Value
		}
		switch {
		case strings.TrimSpace(s.Key) == "":
			return nil, errPortable("Settings backup contains a setting without a key")
		case !known || !portable(s.Key):
			result.UnsupportedValues = append(result.UnsupportedValues, s.Key)
			continue
		case s.Key == "system.logging.application-level" && strings.EqualFold(strings.TrimSpace(value), "inherit"):
			continue // the default, which cannot be set
		case s.Type != nil && *s.Type != kind:
			return nil, errPortable(fmt.Sprintf("Setting %s has value type %s but expected %s", s.Key, *s.Type, kind))
		case seen[s.Key]:
			return nil, errPortable("Duplicate setting in backup: " + s.Key)
		}
		seen[s.Key] = true
		changes = append(changes, settings.Change{Key: s.Key, Value: value})
	}
	return changes, nil
}
