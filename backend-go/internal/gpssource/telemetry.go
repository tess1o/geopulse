package gpssource

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"slices"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Field is how a user wants to see one of the other values a tracker sends, such as the voltage of the battery.
//
//openapi:schema GpsTelemetryMappingEntry
type Field struct {
	Key                string   `json:"key" example:"batt"`
	Label              string   `json:"label" example:"Battery"`
	Type               string   `json:"type" example:"number"` // boolean, number or string
	Unit               *string  `json:"unit" example:"%"`
	Enabled            bool     `json:"enabled" example:"true"`
	Order              *int     `json:"order" example:"1"`
	TrueValues         []string `json:"trueValues,omitzero" example:"[\"1\", \"true\"]"` // of a boolean, in addition to the usual ones
	FalseValues        []string `json:"falseValues,omitzero" example:"[\"0\", \"false\"]"`
	ShowInGpsData      bool     `json:"showInGpsData" example:"true"`
	ShowInCurrentPopup bool     `json:"showInCurrentPopup" example:"true"`
}

// UnmarshalJSONFrom makes missing switches mean "on".
func (f *Field) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	type plain Field
	v := plain{Enabled: true, ShowInGpsData: true, ShowInCurrentPopup: true}
	if err := json.UnmarshalDecode(d, &v); err != nil {
		return err
	}
	*f = Field(v)
	return nil
}

var usual = func() []Field {
	yesNo := func(order int, key, label string) Field {
		return Field{key, label, "boolean", nil, true, &order, []string{"1", "true", "yes", "on"}, []string{"0", "false", "no", "off"}, true, true}
	}
	number := func(order int, key, label, unit string, shown bool) Field {
		f := Field{key, label, "number", &unit, shown, &order, nil, nil, shown, shown}
		if unit == "" {
			f.Unit = nil
		}
		return f
	}
	return []Field{yesNo(10, "ignition", "Ignition"), yesNo(20, "armed", "Armed"), yesNo(30, "doors", "Doors"),
		number(40, "batt_v", "Battery Voltage", "V", true), number(50, "batt_ina", "Battery INA", "V", true), number(60, "sats", "Satellites", "", true),
		number(70, "rssi", "Signal RSSI", "dBm", true), number(80, "lte_pct", "LTE Signal", "%", true), number(90, "pitch", "Pitch", "deg", true),
		number(100, "roll", "Roll", "deg", true), number(110, "geofence_lat", "Geofence Latitude", "deg", false),
		number(120, "geofence_lon", "Geofence Longitude", "deg", false), number(130, "geofence_radius", "Geofence Radius", "m", false)}
}()

// usualFields are those of a user who has not changed them.
func usualFields(t Type) []Field {
	if t == OwnTracks || t == GPSLogger {
		return usual
	}
	return []Field{}
}

// Fields returns what a user wants to see of the points of each type.
func Fields(ctx context.Context, db pg.DB, userID uuid.UUID) (map[Type][]Field, error) {
	fields := map[Type][]Field{OwnTracks: usualFields(OwnTracks), GPSLogger: usualFields(GPSLogger)}
	rows, err := store{db}.fields(ctx, userID)
	for _, r := range rows {
		fields[r.SourceType] = tidy(r.Mapping)
	}
	return fields, err
}

// tidy sorts fields and removes what makes no difference.
func tidy(fields []Field) []Field {
	fields = slices.DeleteFunc(append([]Field{}, fields...), func(f Field) bool { return strings.TrimSpace(f.Key) == "" })
	for i := range fields {
		f := &fields[i]
		f.Key = strings.TrimSpace(f.Key)
		f.Label = cmp.Or(strings.TrimSpace(f.Label), f.Key)
		if f.Type = strings.ToLower(strings.TrimSpace(f.Type)); f.Type != "boolean" && f.Type != "number" {
			f.Type = "string"
		}
		if f.Unit != nil {
			if f.Unit = new(strings.TrimSpace(*f.Unit)); *f.Unit == "" {
				f.Unit = nil
			}
		}
		f.TrueValues, f.FalseValues = lower(f.TrueValues), lower(f.FalseValues)
	}
	order := func(f Field) int { return *cmp.Or(f.Order, new(math.MaxInt)) }
	slices.SortStableFunc(fields, func(a, b Field) int { return cmp.Or(cmp.Compare(order(a), order(b)), cmp.Compare(a.Key, b.Key)) })
	return fields
}

// lower returns nil when nothing is left.
func lower(values []string) (result []string) {
	for _, v := range values {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" && !slices.Contains(result, v) {
			result = append(result, v)
		}
	}
	return result
}
