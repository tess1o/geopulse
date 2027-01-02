package ingest

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"
)

// moment is a time as trackers write it: as text with or without a time zone, or as seconds or milliseconds since 1970.
type moment struct{ time.Time }

func (moment) SchemaOf() any { return time.Time{} }

func (m *moment) UnmarshalJSON(data []byte) error {
	t, ok := parseMoment(data)
	if !ok {
		return errors.New("not a time")
	}
	m.Time = t
	return nil
}

// Of a time zone the colon or the minutes may be missing, and all of it for UTC.
var layouts = []string{time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05Z07", "2006-01-02T15:04:05", "2006-01-02T15:04Z07:00", "2006-01-02T15:04"}

func parseMoment(value jsontext.Value) (time.Time, bool) {
	text := string(value)
	if value.Kind() == '"' {
		if json.Unmarshal(value, &text) != nil {
			return time.Time{}, false
		}
	}
	text = strings.TrimSpace(text)
	if seconds, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(seconds) {
		const laterIsMilliseconds = 1e10 // the year 2286 in seconds
		if seconds > laterIsMilliseconds {
			seconds /= 1000
		}
		if math.Abs(seconds) > laterIsMilliseconds {
			return time.Time{}, false
		}
		return time.UnixMicro(int64(math.Round(seconds * 1e6))).UTC(), true
	}
	if len(text) > 10 && text[10] == ' ' {
		text = text[:10] + "T" + text[11:]
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, text); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
