package gps

import (
	"encoding/json/v2"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
)

// TelemetryValue is one telemetry value as text.
//
//openapi:schema GpsTelemetryDisplayDTO
type TelemetryValue struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Value string  `json:"value"`
	Unit  *string `json:"unit"`
	Type  string  `json:"type"`
}

// render returns the values for the GPS data page and for the popup of the current location. Both are nil when there
// is nothing to show at all.
func render(fields []gpssource.Field, stored []byte) (gpsData, popup []TelemetryValue) {
	var values map[string]any
	if len(fields) == 0 || len(stored) == 0 || json.Unmarshal(stored, &values) != nil {
		return nil, nil
	}
	gpsData, popup = []TelemetryValue{}, []TelemetryValue{}
	for _, f := range fields {
		text := format(&f, values[f.Key])
		if !f.Enabled || strings.TrimSpace(text) == "" {
			continue
		}
		v := TelemetryValue{f.Key, f.Label, text, f.Unit, f.Type}
		if f.ShowInGpsData {
			gpsData = append(gpsData, v)
		}
		if f.ShowInCurrentPopup {
			popup = append(popup, v)
		}
	}
	if len(gpsData) == 0 && len(popup) == 0 {
		return nil, nil
	}
	return gpsData, popup
}

func format(f *gpssource.Field, value any) string {
	if value == nil {
		return ""
	}
	text := plainText(value)
	switch f.Type {
	case "boolean":
		return formatBoolean(f, value, text)
	case "number":
		if number, err := strconv.ParseFloat(strings.TrimSpace(text), 64); err == nil {
			return strconv.FormatFloat(math.Copysign(math.Floor(math.Abs(number)*100+0.5)/100, number)+0, 'f', -1, 64)
		}
	}
	return text
}

func formatBoolean(f *gpssource.Field, value any, text string) string {
	if number, ok := value.(float64); ok {
		if number != 0 {
			return "Yes"
		}
		return "No"
	}
	isOneOf := func(custom []string, usual ...string) bool {
		text := strings.ToLower(strings.TrimSpace(text))
		return slices.Contains(usual, text) ||
			slices.ContainsFunc(custom, func(s string) bool { return text != "" && strings.ToLower(strings.TrimSpace(s)) == text })
	}
	switch {
	case isOneOf(f.TrueValues, "1", "true", "yes", "on"):
		return "Yes"
	case isOneOf(f.FalseValues, "0", "false", "no", "off"):
		return "No"
	}
	return text
}

func plainText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	text, _ := json.Marshal(value)
	return string(text)
}
