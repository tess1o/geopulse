package imports

import (
	"archive/zip"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/correction"
	"github.com/tess1o/geopulse/backend-go/internal/favorite"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

// A debug import takes over what the debug export of another user has, makes the timeline of it, and tells whether it is the same as there.

type debugOptions struct {
	clear, config, timezone bool

	// what the report needs after the timeline was made
	files   debugFiles
	result  debugCounts
	applied bool // the options
	zoned   bool // the time zone
}

type debugCounts struct {
	points, water            int64
	places, areas, addresses int
	datasetVersion           string
	latest                   time.Time
}

//openapi:schema Range
type period struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type debugMetadata struct {
	Version       string           `json:"export_version"`
	Date          moment           `json:"export_date"`
	AppVersion    *string          `json:"app_version"`
	Timezone      *string          `json:"timezone"`
	Issue         debugIssue       `json:"issue"`
	Requested     *period          `json:"requested_range"`
	Exported      *period          `json:"exported_range"`
	Original      *period          `json:"original_date_range"`
	Points        int              `json:"gps_point_count"`
	Sources       []map[string]any `json:"gps_sources"`
	TimelineState map[string]any   `json:"timeline_status"`
	Water         struct {
		Boats   *bool `json:"boat_enabled"`
		Dataset bool  `json:"dataset_available"`
	} `json:"water"`
}

//openapi:schema Issue
type debugIssue struct {
	Description *string    `json:"description"`
	Time        *time.Time `json:"time"`
}

type debugFiles struct {
	metadata  debugMetadata
	options   map[string]any
	places    []favorite.Imported
	areas     []debugArea
	edits     jsontext.Value
	overrides map[string]jsontext.Value
	timeline  *debugTimeline
}

// debugArea has other names for the corners than the archive.
type debugArea struct {
	favorite.Imported
	North2 *float64 `json:"northEastLat"`
	East2  *float64 `json:"northEastLon"`
	South2 *float64 `json:"southWestLat"`
	West2  *float64 `json:"southWestLon"`
}

const debugPoints = "gps_data.json"

func hasDebugPoints(path string) bool {
	file, err := zip.OpenReader(path)
	if err != nil {
		return false
	}
	defer file.Close()
	return slices.ContainsFunc(file.File, func(f *zip.File) bool { return f.Name == debugPoints })
}

func readDebug(a *archive) (f debugFiles, err error) {
	f.metadata.Version = "1.0"
	var edits map[string]jsontext.Value
	for name, into := range map[string]any{"metadata.json": &f.metadata, "timeline_config.json": &f.options, "favorite_locations.json": &f.places, "favorite_areas.json": &f.areas,
		"timeline_edits.json": &edits, "timeline_overrides.json": &f.overrides, "timeline.json": &f.timeline} {
		text, err := a.entry(name)
		if err != nil {
			return f, err
		}
		if text == nil {
			continue
		}
		if err := json.Unmarshal(text, into, lenient.Values, jsontext.AllowDuplicateNames(true)); err != nil {
			return f, fmt.Errorf("%s: %w", name, err)
		}
	}
	for i := range f.areas {
		area := &f.areas[i]
		if area.North == nil {
			area.North, area.East, area.South, area.West = area.North2, area.East2, area.South2, area.West2
		}
	}
	f.edits = edits["edits"]
	return f, nil
}

type debugPoint struct {
	message
	Millis        *int64 `json:"tst_ms"`
	CreatedAt     *int64 `json:"created_at"`
	CreatedMillis *int64 `json:"created_at_ms"`
	Source        string `json:"source_type"`
	OnWater       *bool  `json:"on_water"`
}

func (s *Service) importDebug(ctx context.Context, j *job) (changed bool, from *time.Time, err error) {
	j.set(func() { j.state, j.phase, j.progress, j.text = processing, importing, 30, "Reading debug export..." })
	file, err := zip.OpenReader(j.path)
	if err != nil {
		return false, nil, fmt.Errorf("File is not a valid ZIP archive: %w", err)
	}
	a := &archive{ReadCloser: file, wanted: &j.Options}
	defer a.Close()
	d := j.debug
	if d.files, err = readDebug(a); err != nil {
		return false, nil, err
	}
	err = s.inTx(ctx, func(tx pg.DB) error {
		if err := generation.KeepAddresses(ctx, tx); err != nil {
			return err
		}
		db := store{tx, j.userID}
		if d.clear {
			if err := db.clearAll(ctx); err != nil {
				return err
			}
		}
		if err := db.prepareIDs(ctx); err != nil {
			return err
		}
		areas := make([]favorite.Imported, len(d.files.areas))
		for i := range areas {
			areas[i] = d.files.areas[i].Imported
		}
		var ids correction.References
		if ids.Favorites, err = favorite.Import(ctx, tx, j.userID, d.files.places, areas); err != nil {
			return err
		}
		if ids.Addresses, err = db.save(ctx, &addresses, a.rows("reverse_geocoding.json", "locations"), &j.Options, nil); err != nil {
			return err
		}
		d.result.places, d.result.areas, d.result.addresses = len(d.files.places), len(areas), len(ids.Addresses)
		if err := s.addDebugPoints(ctx, db, j, a); err != nil {
			return err
		}
		if _, err := s.saveCorrections(ctx, d.files.edits, d.files.overrides, db, &j.Options, ids); err != nil {
			return err
		}
		if d.config && d.files.options != nil {
			if d.files.metadata.Version == "1.0" {
				speedInKmh(d.files.options)
			}
			if err := timelineconfig.Import(ctx, tx, j.userID, d.files.options); err != nil {
				return err
			}
			d.applied = true
		}
		if name := d.files.metadata.Timezone; d.timezone && name != nil {
			if _, err := zone.Load(*name); err == nil {
				if err := db.setTimezone(ctx, *name); err != nil {
					return err
				}
				d.zoned = true
			}
		}
		return s.timelines.RequestRebuild(ctx, tx, j.userID, time.Unix(0, 0))
	})
	if err != nil {
		return false, nil, err
	}
	return true, new(time.Unix(0, 0)), nil
}

func (s *Service) addDebugPoints(ctx context.Context, db store, j *job, a *archive) error {
	j.say(40, "Importing GPS points...")
	d := j.debug
	version, err := s.water.Version(ctx, db.db)
	if err != nil {
		return err
	}
	d.result.datasetVersion = version
	in, err := a.find(debugPoints).Open()
	if err != nil {
		return err
	}
	defer in.Close()
	w := &writer{db: db, job: j, size: 500, expected: d.files.metadata.Points, begin: 40, end: 74}
	var times []time.Time
	var flags []bool
	flush := func() error {
		if err := w.flush(ctx); err != nil || version == "" || len(times) == 0 {
			return err
		}
		n, err := db.saveWater(ctx, version, times, flags)
		d.result.water += n
		times, flags = times[:0], flags[:0]
		return err
	}
	err = list(newDecoder(in), debugPoints, func(q *debugPoint) error {
		p, ok := q.point("Unknown Device")
		if !ok {
			return errors.New("a GPS point has no time or place")
		}
		if p.telemetry = nil; q.Millis != nil {
			p.time = time.UnixMilli(*q.Millis).UTC()
		}
		switch { // so that the points can be replayed as they came
		case q.CreatedMillis != nil:
			p.arrived = new(time.UnixMilli(*q.CreatedMillis))
		case q.CreatedAt != nil:
			p.arrived = new(time.Unix(*q.CreatedAt, 0))
		}
		if gpssource.IsType(q.Source) || q.Source == "IMMICH" {
			p.source = q.Source
		}
		if p.time.After(d.result.latest) {
			d.result.latest = p.time
		}
		w.batch = append(w.batch, p)
		if q.OnWater != nil {
			times, flags = append(times, p.time), append(flags, *q.OnWater)
		}
		if len(w.batch) >= w.size {
			return flush()
		}
		return nil
	})
	if err == nil {
		err = flush()
	}
	d.result.points = int64(w.saved)
	return err
}

//openapi:schema DebugImportReport
type debugReport struct {
	Version         string           `json:"exportVersion"`
	ExporterVersion *string          `json:"exporterAppVersion"`
	ImporterVersion string           `json:"importerAppVersion"`
	Date            *time.Time       `json:"exportDate"`
	Timezone        *string          `json:"timezone"`
	Zoned           bool             `json:"timezoneApplied"`
	Applied         bool             `json:"timelineConfigApplied"`
	Issue           debugIssue       `json:"issue"`
	Requested       *period          `json:"requestedRange"`
	Exported        *period          `json:"exportedRange"`
	Imported        debugImported    `json:"imported"`
	Sources         []map[string]any `json:"gpsSources"`
	TimelineState   map[string]any   `json:"timelineStatus"`
	Water           debugWater       `json:"water"`
	Comparison      comparison       `json:"comparison"`
	Warnings        []debugWarning   `json:"warnings"`
}

//openapi:schema Imported
type debugImported struct {
	Points      int64 `json:"gpsPoints"`
	Places      int   `json:"favoriteLocations"`
	Areas       int   `json:"favoriteAreas"`
	Addresses   int   `json:"geocodingLocations"`
	Corrections bool  `json:"overrides"`
}

//openapi:schema Water
type debugWater struct {
	Boats    bool  `json:"boatEnabled"`
	Exporter bool  `json:"exporterDatasetAvailable"`
	Importer bool  `json:"importerDatasetAvailable"`
	Flags    int64 `json:"flagsImported"`
}

//openapi:schema Warning
type debugWarning struct {
	Code       string         `json:"code"`
	Parameters map[string]any `json:"params"`
}

// report compares the timelines and says what else may be different.
func (s *Service) report(ctx context.Context, j *job) error {
	d, m := j.debug, &j.debug.files.metadata
	r := &debugReport{Version: m.Version, ExporterVersion: m.AppVersion, ImporterVersion: s.version, Timezone: m.Timezone, Zoned: d.zoned, Applied: d.applied, Issue: m.Issue, Requested: m.Requested,
		Exported: m.Exported, Sources: m.Sources, TimelineState: m.TimelineState, Warnings: []debugWarning{},
		Imported: debugImported{d.result.points, d.result.places, d.result.areas, d.result.addresses, d.files.edits != nil || d.files.overrides != nil},
		Water:    debugWater{Exporter: m.Water.Dataset, Importer: d.result.datasetVersion != "", Flags: d.result.water}}
	if !m.Date.IsZero() {
		r.Date = &m.Date.Time
	}
	if r.Exported == nil {
		r.Exported = m.Original
	}
	if r.Requested == nil {
		r.Requested = r.Exported
	}
	if r.Sources == nil {
		r.Sources = []map[string]any{}
	}
	if r.Water.Boats, _ = d.files.options["boatEnabled"].(bool); m.Water.Boats != nil {
		r.Water.Boats = *m.Water.Boats
	}
	r.Comparison = comparison{Rows: []comparedRow{}}
	if p := r.Requested; p != nil {
		r.Comparison.From, r.Comparison.To = &p.Start, &p.End
		if d.files.timeline != nil {
			now, err := store{s.db, j.userID}.events(ctx, p.Start, p.End)
			if err != nil {
				return err
			}
			r.Comparison = compare(d.files.timeline.events(p.Start, p.End), now, *p, d.result.latest)
		}
	}
	r.warn(d)
	j.set(func() { j.report = r })
	return nil
}

func (r *debugReport) warn(d *debugOptions) {
	add := func(applies bool, code string, parameters map[string]any) {
		if parameters == nil {
			parameters = map[string]any{}
		}
		if applies {
			r.Warnings = append(r.Warnings, debugWarning{code, parameters})
		}
	}
	c := &r.Comparison
	add(!c.Available, "TIMELINE_NOT_IN_EXPORT", nil)
	add(c.Available && !c.Matches, "TIMELINE_DIFFERS", map[string]any{"different": c.Different, "missing": c.Missing, "extra": c.Extra})
	add(isOlder(r.Version, "1.2"), "OLD_EXPORT_FORMAT", map[string]any{"version": r.Version})
	if v := r.ExporterVersion; v != nil {
		add(*v != r.ImporterVersion, "APP_VERSION_DIFFERS", map[string]any{"exporterVersion": *v, "importerVersion": r.ImporterVersion})
	}
	if n, ok := r.TimelineState["points_received_after_last_build"].(float64); ok {
		add(n > 0, "TIMELINE_STALE", map[string]any{"points": int64(n)})
	}
	if rebuild, ok := r.TimelineState["pending_rebuild"].(map[string]any); ok {
		failure, failed := rebuild["last_error"].(string)
		parameters := map[string]any{"from": fmt.Sprint(rebuild["rebuild_from"]), "error": failure}
		add(failed, "REBUILD_FAILING", parameters)
		add(!failed, "REBUILD_PENDING", parameters)
	}
	add(slices.ContainsFunc(r.Sources, func(s map[string]any) bool {
		return s["active"] == true && (s["filter_inaccurate_data"] == true || s["duplicate_detection_enabled"] == true)
	}), "GPS_FILTERS_ACTIVE", nil)
	add(r.Water.Boats && !r.Water.Exporter, "WATER_FLAGS_NOT_EXPORTED", nil)
	add(r.Water.Boats && r.Water.Exporter && !r.Water.Importer, "WATER_DATASET_MISSING", nil)
	add(!r.Applied && d.files.options == nil, "TIMELINE_CONFIG_NOT_IN_EXPORT", nil)
	add(!r.Applied && d.files.options != nil, "TIMELINE_CONFIG_NOT_APPLIED", nil)
	add(!d.clear, "EXISTING_DATA_KEPT", nil)
}

func isOlder(version, than string) bool {
	parts := func(v string) (numbers []int) {
		for _, part := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(part)
			numbers = append(numbers, n)
		}
		return numbers
	}
	return slices.Compare(parts(version), parts(than)) < 0
}
