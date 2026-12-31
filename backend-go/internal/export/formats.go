package export

import (
	"context"
	stdcsv "encoding/csv"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"strconv"

	"github.com/tess1o/geopulse/backend-go/internal/javatext"
)

// eachPoint reports the progress from 10 to 90 percent while it goes through the points of a job.
func (s *Service) eachPoint(ctx context.Context, db store, j *job, each func(*point) error) error {
	batch, err := s.option(ctx, "batch-size")
	if err != nil {
		return err
	}
	j.report(10, "startingStreamGps", "Starting to stream GPS data...", nil)
	_, err = db.points(ctx, j.From, j.To, func(p *point, number, total int64) error {
		if number%int64(max(1, batch)) == 0 {
			j.report(10+int(80*number/total), "streamingRecordsProgress", fmt.Sprintf("Exporting GPS points: %d / %d records", number, total), map[string]any{"written": number, "total": total})
		}
		return each(p)
	})
	return err
}

func (s *Service) writeCSV(ctx context.Context, db store, j *job, out io.Writer) error {
	w := stdcsv.NewWriter(out)
	if err := w.Write([]string{"timestamp", "latitude", "longitude", "accuracy", "velocity", "altitude", "battery", "device_id", "source_type", "telemetry"}); err != nil {
		return err
	}
	number := func(v *float64) string {
		if v == nil {
			return ""
		}
		return javatext.Decimal(*v)
	}
	text := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	if err := s.eachPoint(ctx, db, j, func(p *point) error {
		return w.Write([]string{javatext.Instant(p.Time), javatext.Decimal(p.Lat), javatext.Decimal(p.Lon), number(p.Accuracy), number(p.Velocity), number(p.Altitude),
			number(p.Battery), text(p.DeviceID), text(p.SourceType), text(p.Telemetry)})
	}); err != nil {
		return err
	}
	w.Flush()
	return w.Error()
}

type feature struct {
	Type     string `json:"type"`
	ID       string `json:"id"`
	Geometry struct {
		Type        string    `json:"type"`
		Coordinates []float64 `json:"coordinates"`
	} `json:"geometry"`
	Properties struct {
		Timestamp  string   `json:"timestamp"`
		Altitude   *float64 `json:"altitude,omitzero"`
		Velocity   *float64 `json:"velocity,omitzero"`
		Accuracy   *float64 `json:"accuracy,omitzero"`
		Battery    *int     `json:"battery,omitzero"`
		DeviceID   *string  `json:"deviceId,omitzero"`
		SourceType *string  `json:"sourceType,omitzero"`
	} `json:"properties"`
}

func (s *Service) writeGeoJSON(ctx context.Context, db store, j *job, out io.Writer) error {
	return s.writeList(ctx, db, j, out, `{"type":"FeatureCollection","features":[`, "]}", func(p *point) any {
		f := feature{Type: "Feature", ID: strconv.FormatInt(p.ID, 10)}
		f.Geometry.Type, f.Geometry.Coordinates = "Point", []float64{p.Lon, p.Lat}
		if p.Altitude != nil {
			f.Geometry.Coordinates = append(f.Geometry.Coordinates, *p.Altitude)
		}
		q := &f.Properties
		q.Timestamp, q.Altitude, q.Velocity, q.Accuracy, q.DeviceID, q.SourceType = javatext.Instant(p.Time), p.Altitude, p.Velocity, p.Accuracy, p.DeviceID, p.SourceType
		if p.Battery != nil {
			q.Battery = new(int(*p.Battery))
		}
		return f
	})
}

// writeList writes a JSON array with one value for each point.
func (s *Service) writeList(ctx context.Context, db store, j *job, out io.Writer, before, after string, value func(*point) any) error {
	if _, err := io.WriteString(out, before); err != nil {
		return err
	}
	first := true
	if err := s.eachPoint(ctx, db, j, func(p *point) error {
		if !first {
			if _, err := io.WriteString(out, ","); err != nil {
				return err
			}
		}
		first = false
		return json.MarshalWrite(out, value(p))
	}); err != nil {
		return err
	}
	_, err := io.WriteString(out, after)
	return err
}

// location is a message of OwnTracks.
type location struct {
	Type      string         `json:"_type"`
	Accuracy  *float64       `json:"acc"`
	Altitude  *float64       `json:"alt"`
	Battery   *float64       `json:"batt"`
	Lat       float64        `json:"lat"`
	Lon       float64        `json:"lon"`
	DeviceID  *string        `json:"tid"`
	Time      int64          `json:"tst"`
	Velocity  *float64       `json:"vel"`
	CreatedAt *int64         `json:"created_at"`
	Telemetry jsontext.Value `json:"ext,omitzero"`
}

func (s *Service) writeOwnTracks(ctx context.Context, db store, j *job, out io.Writer) error {
	before, after := "[", "]"
	if j.OwnTracks != array { // as its command line program ocat writes it
		total, err := db.count(ctx, j.From, j.To)
		if err != nil {
			return err
		}
		before, after = fmt.Sprintf(`{"count":%d,"locations":[`, total), "]}"
	}
	return s.writeList(ctx, db, j, out, before, after, func(p *point) any {
		l := location{Type: "location", Accuracy: p.Accuracy, Altitude: p.Altitude, Battery: p.Battery, Lat: p.Lat, Lon: p.Lon, DeviceID: p.DeviceID, Time: p.Time.Unix(), Velocity: p.Velocity}
		if p.CreatedAt != nil {
			l.CreatedAt = new(p.CreatedAt.Unix())
		}
		if p.Telemetry != nil {
			l.Telemetry = jsontext.Value(*p.Telemetry)
		}
		return l
	})
}
