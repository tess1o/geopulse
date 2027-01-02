package user

import (
	"context"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/tiles"
)

// Only the preferences a user has changed are stored. These are the defaults of the others; those that are not here have
// none and are left out.
var (
	defaultUI = map[string]any{"distanceUnit": "KILOMETERS", "temperatureUnit": "CELSIUS", "timeFormat": "24h", "language": "en"}

	defaultDisplay = map[string]any{
		"mapRenderMode": "VECTOR", "pathSimplificationEnabled": true, "pathSimplificationTolerance": 15.0, "pathMaxPoints": 0,
		"pathAdaptiveSimplification": true, "showCurrentLocationTelemetry": true, "showUnknownActivity": true, "enable3dBuildingsByDefault": false,
		"mapMatchingEnabled": false, "mapMatchingExcludedMovementTypes": []any{}, "colorScheme": "DEFAULT", "pathColorMode": "SINGLE",
		"pathOutlineEnabled": false, "pathWidth": 4, "showMapScale": true}

	languages = []string{"en", "uk", "de", "nl", "zh"}

	matchable = []string{"WALK", "RUNNING", "BICYCLE", "CAR", "MOTORCYCLE", "PUBLIC_TRANSPORT"} // movements that follow roads
)

// language returns English for one that is not supported.
func language(name string) string {
	if name = strings.ToLower(strings.TrimSpace(name)); slices.Contains(languages, name) {
		return name
	}
	return "en"
}

func withDefaults(changed, defaults map[string]any) map[string]any {
	merged := maps.Clone(defaults)
	maps.Copy(merged, changed)
	return merged
}

// patch applies changes to preferences. An empty text brings back the default. What is not in changes stays.
func patch(current, changes map[string]any) map[string]any {
	merged := maps.Clone(current)
	if merged == nil {
		merged = map[string]any{}
	}
	for name, value := range changes {
		if text, ok := value.(string); ok {
			if text = strings.TrimSpace(text); text == "" {
				delete(merged, name)
				continue
			}
			value = text
		}
		merged[name] = value
	}
	return merged
}

type displayPreferences map[string]any

func (displayPreferences) SchemaOf() any { return displayRequest{} }

//openapi:schema TimelineDisplaySettings
type DisplaySettings struct {
	Preferences  displayPreferences `json:"preferences"`
	Capabilities capabilities       `json:"capabilities"`
}

//openapi:schema TimelineDisplayCapabilities
type capabilities struct {
	MapMatchingAvailable bool    `json:"mapMatchingAvailable"`
	PanoramaxAvailable   bool    `json:"panoramaxAvailable"`
	PanoramaxEndpoint    *string `json:"panoramaxEndpoint,omitzero"`
}

func displaySettings(u *User, v settings.Values) DisplaySettings {
	d := DisplaySettings{Preferences: withDefaults(u.Display, defaultDisplay)}
	d.Capabilities.MapMatchingAvailable = mapMatchingAvailable(v)
	if endpoint := strings.TrimSpace(v.String("panoramax.endpoint")); endpoint != "" && v.Bool("panoramax.enabled") {
		d.Capabilities.PanoramaxAvailable, d.Capabilities.PanoramaxEndpoint = true, &endpoint
	}
	if !d.Capabilities.MapMatchingAvailable {
		d.Preferences["mapMatchingEnabled"] = false
	}
	return d
}

func mapMatchingAvailable(v settings.Values) bool {
	return v.Bool("map-matching.enabled") && strings.TrimSpace(v.String("map-matching.valhalla.base-url")) != ""
}

func (s *Service) Display(ctx context.Context, userID uuid.UUID) (DisplaySettings, error) {
	p, err := s.Profile(ctx, userID)
	if err != nil {
		return DisplaySettings{}, err
	}
	return p.TimelineDisplay, nil
}

// MapAppearance is the part of the display settings that visitors of a shared link need. It must not have the address of a map server, which may contain a key.
func (s *Service) MapAppearance(ctx context.Context, userID uuid.UUID) (map[string]any, error) {
	display, err := s.Display(ctx, userID)
	appearance := map[string]any{}
	for _, name := range []string{"colorScheme", "defaultPathColor", "activePathColor", "speedBandPalette", "heatmapGradient", "pathColorMode", "dayPalette", "pathOutlineEnabled", "pathWidth"} {
		if value := display.Preferences[name]; value != nil {
			appearance[name] = value
		}
	}
	return appearance, err
}

func (s *Service) UpdateDisplay(ctx context.Context, userID uuid.UUID, changes map[string]any) (DisplaySettings, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return DisplaySettings{}, err
	}
	// Only switching it on is refused. Who had it on before the administrator switched it off can still save the rest.
	if changes["mapMatchingEnabled"] == true && !mapMatchingAvailable(v) {
		return DisplaySettings{}, errPreferences
	}
	err = pg.InTx(ctx, s.db, func(tx pg.DB) error {
		u, err := store{tx}.toChange(ctx, userID)
		if err != nil {
			return err
		}
		u.Display = patch(u.Display, changes)
		if address, ok := u.Display["customMapTileUrl"].(string); ok && !tiles.IsRaster(address) {
			return errPreferences
		}
		if style, ok := u.Display["customMapStyleUrl"].(string); ok && !tiles.IsStyle(style) {
			return errPreferences
		}
		if excluded, ok := u.Display["mapMatchingExcludedMovementTypes"].([]any); ok {
			for _, kind := range excluded {
				if name, _ := kind.(string); !slices.Contains(matchable, name) {
					return errPreferences
				}
			}
			u.Display["mapMatchingExcludedMovementTypes"] = slices.DeleteFunc(slices.Clone(matchable), func(kind string) bool {
				return !slices.Contains(excluded, any(kind))
			})
		}
		return store{tx}.update(ctx, u)
	})
	if err != nil {
		return DisplaySettings{}, err
	}
	return s.Display(ctx, userID)
}

var errPreferences = problem.BadRequest("INVALID_TIMELINE_PREFERENCES", "Invalid timeline preferences")
