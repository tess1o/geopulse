package gps

import (
	"bufio"
	"context"
	"io"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/javatext"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const milesPerKilometer = 0.621371

// WriteCSV writes the points a filter selects, the oldest first, as they come from the database. The speed is in the unit the
// user has chosen.
func (s *Service) WriteCSV(ctx context.Context, w io.Writer, userID uuid.UUID, f Filter) error {
	miles, err := store{s.db}.usesMiles(ctx, userID)
	if err != nil {
		return err
	}
	unit, factor := "km/h", 1.0
	if miles {
		unit, factor = "mph", milesPerKilometer
	}
	out := bufio.NewWriterSize(w, 64<<10)
	out.WriteString("timestamp,latitude,longitude,accuracy,battery,velocity(" + unit + "),altitude,sourceType,telemetry\n")
	optional := func(v pg.Float) string {
		if !v.Valid {
			return ""
		}
		return javatext.Decimal(v.V)
	}
	err = store{s.db}.each(ctx, userID, f, func(p *Point) error {
		telemetry := p.Telemetry
		if err := telemetry.Compact(); err != nil || string(telemetry) == "{}" {
			telemetry = nil
		}
		source := ""
		if p.SourceType != nil {
			source = *p.SourceType
		}
		for i, value := range []string{javatext.Instant(p.Timestamp), javatext.Decimal(p.Latitude), javatext.Decimal(p.Longitude), optional(p.Accuracy), optional(p.Battery),
			javatext.Decimal(p.Velocity.V * factor), optional(p.Altitude), source, string(telemetry)} {
			if i > 0 {
				out.WriteByte(',')
			}
			if strings.ContainsAny(value, ",\"\n\r") {
				value = `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
			}
			out.WriteString(value)
		}
		return out.WriteByte('\n')
	})
	if err != nil {
		return err
	}
	return out.Flush()
}
