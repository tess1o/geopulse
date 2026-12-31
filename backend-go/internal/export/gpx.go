package export

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/javatext"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// gpxFile writes GPX. Waypoints must come before tracks. The first error is returned by close.
type gpxFile struct {
	out io.Writer
	err error
}

func newGPX(out io.Writer, name, description string) *gpxFile {
	g := &gpxFile{out: out}
	g.write(`<?xml version="1.0" encoding="UTF-8"?><gpx version="1.1" creator="GeoPulse" xmlns="http://www.topografix.com/GPX/1/1"><metadata>`)
	g.element("name", name)
	if description != "" {
		g.element("desc", description)
	}
	g.element("time", javatext.Instant(time.Now()))
	g.write(`</metadata>`)
	return g
}

func (g *gpxFile) write(text string) {
	if g.err == nil {
		_, g.err = io.WriteString(g.out, text)
	}
}

func (g *gpxFile) element(name, text string) {
	var escaped bytes.Buffer
	_ = xml.EscapeText(&escaped, []byte(text))
	g.write("<" + name + ">" + escaped.String() + "</" + name + ">")
}

func (g *gpxFile) close() error {
	g.write(`</gpx>`)
	return g.err
}

func at(lat, lon float64) string {
	return ` lat="` + javatext.Decimal(lat) + `" lon="` + javatext.Decimal(lon) + `">`
}

func (g *gpxFile) waypoint(lat, lon float64, t time.Time, name, description, symbol string) {
	g.write(`<wpt` + at(lat, lon))
	g.element("time", javatext.Instant(t))
	g.element("name", name)
	if description != "" {
		g.element("desc", description)
	}
	g.element("sym", symbol)
	g.write(`</wpt>`)
}

func (g *gpxFile) stay(s *stay) {
	g.waypoint(s.Lat, s.Lon, s.Start, named(s.Name, "Unknown Location"), "Duration: "+lasts(s.Seconds), "Flag")
}

func named(name, otherwise string) string {
	if name == "" {
		return otherwise
	}
	return name
}

func lasts(seconds int64) string {
	if hours := seconds / 3600; hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, seconds%3600/60)
	}
	return fmt.Sprintf("%dm", seconds/60)
}

func (g *gpxFile) beginTrack(name, description string) {
	g.write(`<trk>`)
	g.element("name", name)
	g.element("desc", description)
	g.write(`<trkseg>`)
}

func (g *gpxFile) endTrack() { g.write(`</trkseg></trk>`) }

func (g *gpxFile) point(p *point) error {
	g.write(`<trkpt` + at(p.Lat, p.Lon))
	if p.Altitude != nil {
		g.element("ele", javatext.Decimal(*p.Altitude))
	}
	g.element("time", javatext.Instant(p.Time))
	if p.Velocity != nil {
		g.element("speed", javatext.Decimal(*p.Velocity/3.6)) // m/s
	}
	g.write(`</trkpt>`)
	return g.err
}

func (g *gpxFile) track(name, description string, points []point) {
	if len(points) == 0 {
		return
	}
	g.beginTrack(name, description)
	for i := range points {
		_ = g.point(&points[i])
	}
	g.endTrack()
}

func (g *gpxFile) trip(t *trip, points []point) {
	km := fmt.Sprintf("%.1f", float64(t.Meters)/1000)
	g.track(fmt.Sprintf("Trip: %s (%s km, %s)", t.Start.UTC().Format("15:04"), km, t.Movement),
		fmt.Sprintf("%d GPS points, Duration: %d min, Distance: %s km", len(points), t.Seconds/60, km), points)
}

func (s *Service) pointLimit(ctx context.Context) (int, error) {
	return s.option(ctx, "trip-point-limit")
}

func (s *Service) writeGPX(ctx context.Context, db store, j *job, out io.Writer) error {
	limit, err := s.pointLimit(ctx)
	if err != nil {
		return err
	}
	g := newGPX(out, "GeoPulse Export", "GPS tracks and waypoints exported from GeoPulse")
	stays, err := db.stays(ctx, j.From, j.To)
	if err != nil {
		return err
	}
	for i := range stays {
		g.stay(&stays[i])
	}
	started := false
	if err := s.eachPoint(ctx, db, j, func(p *point) error {
		if !started {
			g.beginTrack("Raw GPS Data", "All GPS points for the selected date range")
			started = true
		}
		return g.point(p)
	}); err != nil {
		return err
	}
	if started {
		g.endTrack()
	}
	j.report(90, "exportingTimelineTrips", "Exporting timeline trips...", nil)
	trips, err := db.trips(ctx, j.From, j.To)
	if err != nil {
		return err
	}
	for i := range trips {
		points, err := db.firstPoints(ctx, trips[i].Start, trips[i].end(), limit)
		if err != nil {
			return err
		}
		g.trip(&trips[i], points)
	}
	return g.close()
}

// writeGPXFiles writes a ZIP file with a file for each trip and stay, or for each day.
func (s *Service) writeGPXFiles(ctx context.Context, db store, j *job, out io.Writer) error {
	limit, err := s.pointLimit(ctx)
	if err != nil {
		return err
	}
	j.report(10, "loadingTripsAndStays", "Loading trips and stays...", nil)
	trips, err := db.trips(ctx, j.From, j.To)
	if err != nil {
		return err
	}
	stays, err := db.stays(ctx, j.From, j.To)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(out)
	if j.GPX == perDay {
		err = writeDays(ctx, db, j, archive, trips, stays, limit)
	} else {
		err = writeEach(ctx, db, j, archive, trips, stays, limit)
	}
	if err != nil {
		return err
	}
	j.report(90, "finalizingZip", "Finalizing ZIP archive...", nil)
	return archive.Close()
}

func writeEach(ctx context.Context, db store, j *job, archive *zip.Writer, trips []trip, stays []stay, limit int) error {
	total := len(trips) + len(stays)
	add := func(done int, name string, start time.Time, write func(io.Writer) error) error {
		file, err := archive.Create(name + "_" + strings.ReplaceAll(start.UTC().Format("2006-01-02T15:04:05"), ":", "-") + ".gpx")
		if err == nil {
			err = write(file)
		}
		if done%10 == 0 || done == total {
			j.report(10+80*done/total, "exportingGpxFilesCount", fmt.Sprintf("Exporting GPX files: %d / %d", done, total), map[string]any{"processed": done, "total": total})
		}
		return err
	}
	for i := range trips {
		if err := add(i+1, fmt.Sprint("trip_", i+1), trips[i].Start, func(w io.Writer) error { return writeTrip(ctx, db, w, &trips[i], limit) }); err != nil {
			return err
		}
	}
	for i := range stays {
		if err := add(len(trips)+i+1, fmt.Sprint("stay_", i+1), stays[i].Start, func(w io.Writer) error { return writeStay(ctx, db, w, &stays[i], limit) }); err != nil {
			return err
		}
	}
	return nil
}

func writeDays(ctx context.Context, db store, j *job, archive *zip.Writer, trips []trip, stays []stay, limit int) error {
	var days []string
	day := func(t time.Time) string { return t.UTC().Format(time.DateOnly) }
	for i := range trips {
		days = append(days, day(trips[i].Start))
	}
	for i := range stays {
		days = append(days, day(stays[i].Start))
	}
	slices.Sort(days)
	days = slices.Compact(days)
	for n, d := range days {
		file, err := archive.Create("day_" + d + ".gpx")
		if err != nil {
			return err
		}
		g := newGPX(file, "GeoPulse Export - "+d, "GPS tracks and waypoints for "+d)
		for i := range stays {
			if day(stays[i].Start) == d {
				g.stay(&stays[i])
			}
		}
		for i := range trips {
			if day(trips[i].Start) == d {
				points, err := db.firstPoints(ctx, trips[i].Start, trips[i].end(), limit)
				if err != nil {
					return err
				}
				g.trip(&trips[i], points)
			}
		}
		for i := range stays {
			if day(stays[i].Start) == d {
				points, err := db.firstPoints(ctx, stays[i].Start, stays[i].end(), limit)
				if err != nil {
					return err
				}
				g.track(fmt.Sprintf("Stay: %s (%s)", named(stays[i].Name, "Unknown"), lasts(stays[i].Seconds)), fmt.Sprintf("%d GPS points during stay", len(points)), points)
			}
		}
		if err := g.close(); err != nil {
			return err
		}
		if (n+1)%5 == 0 || n+1 == len(days) {
			j.report(20+70*(n+1)/len(days), "createdDailyGpxFilesCount", fmt.Sprintf("Created %d / %d daily GPX files", n+1, len(days)), map[string]any{"created": n + 1, "total": len(days)})
		}
	}
	return nil
}

func writeTrip(ctx context.Context, db store, out io.Writer, t *trip, limit int) error {
	points, err := db.firstPoints(ctx, t.Start, t.end(), limit)
	if err != nil {
		return err
	}
	g := newGPX(out, "GeoPulse Trip Export", "")
	g.waypoint(t.StartLat, t.StartLon, t.Start, "Trip Start", "", "Flag, Green")
	g.waypoint(t.EndLat, t.EndLon, t.end(), "Trip End", "", "Flag, Red")
	g.trip(t, points)
	return g.close()
}

func writeStay(ctx context.Context, db store, out io.Writer, s *stay, limit int) error {
	points, err := db.firstPoints(ctx, s.Start, s.end(), limit)
	if err != nil {
		return err
	}
	g := newGPX(out, "GeoPulse Stay Export", "")
	g.stay(s)
	g.track("Stay GPS Track", fmt.Sprintf("%d GPS points during stay", len(points)), points)
	return g.close()
}

// Trip returns one trip as GPX.
func (s *Service) Trip(ctx context.Context, userID uuid.UUID, id int64) ([]byte, error) {
	db := store{s.db, userID}
	limit, err := s.pointLimit(ctx)
	if err != nil {
		return nil, err
	}
	t, err := db.trip(ctx, id)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, problem.NotFound("TRIP_NOT_FOUND", "Trip not found")
	}
	var out bytes.Buffer
	err = writeTrip(ctx, db, &out, t, limit)
	return out.Bytes(), err
}

// Stay returns one stay as GPX.
func (s *Service) Stay(ctx context.Context, userID uuid.UUID, id int64) ([]byte, error) {
	db := store{s.db, userID}
	limit, err := s.pointLimit(ctx)
	if err != nil {
		return nil, err
	}
	found, err := db.stay(ctx, id)
	if err != nil {
		return nil, err
	}
	if found == nil {
		return nil, problem.NotFound("STAY_NOT_FOUND", "Stay not found")
	}
	var out bytes.Buffer
	err = writeStay(ctx, db, &out, found, limit)
	return out.Bytes(), err
}
