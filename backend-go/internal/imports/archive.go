package imports

import (
	"archive/zip"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"iter"
	"slices"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/correction"
	"github.com/tess1o/geopulse/backend-go/internal/favorite"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/lenient"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// archiveFiles are the files of an archive of GeoPulse with the type of data they have. The timeline itself is not imported: it is made again.
var archiveFiles = []struct{ name, dataType string }{
	{"raw-gps-data.json", rawPoints}, {"favorites.json", "favorites"}, {"user-info.json", "userinfo"}, {"location-sources.json", "locationsources"},
	{"reverse-geocoding.json", "reversegeocodinglocation"}, {"timeline-labels.json", "timelinelabels"}, {"timeline-overrides.json", "timelineedits"}, {"timeline-edits.json", "timelineedits"},
	{"trip-workspace.json", "tripworkspace"}, {"notification-templates.json", "notificationtemplates"}, {"geofencing.json", "geofencing"}, {"notes.json", "notes"},
	{"weather-samples.json", "weathersamples"}, {"map-matching.json", "mapmatching"},
}

// Bytes in memory at once, of installations that have 512 MB: a file that is read as a whole, and a record of one that is not.
const (
	maxEntry  = 64 << 20
	maxRecord = 32 << 20
)

type archive struct {
	*zip.ReadCloser
	version string
	types   []string // of data in it
	wanted  *Options
}

func openArchive(path string, o *Options) (*archive, error) {
	file, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("File is not a valid ZIP archive: %w", err)
	}
	a := &archive{ReadCloser: file, wanted: o}
	if err := a.check(); err != nil {
		file.Close()
		return nil, err
	}
	return a, nil
}

func (a *archive) check() error {
	text, err := a.entry("metadata.json")
	if err != nil {
		return err
	}
	if text == nil {
		return errors.New("Invalid import file: missing metadata.json")
	}
	var metadata struct {
		Version string `json:"version"`
	}
	if err := lenient.Unmarshal(text, &metadata); err != nil {
		return err
	}
	if !slices.Contains([]string{"1.0", "1.1", "1.2"}, metadata.Version) {
		return fmt.Errorf("Unsupported export version: %s", metadata.Version)
	}
	a.version = metadata.Version
	for _, f := range archiveFiles {
		if a.find(f.name) != nil && !slices.Contains(a.types, f.dataType) {
			a.types = append(a.types, f.dataType)
		}
	}
	if a.types == nil {
		return errors.New("Invalid import file: no data files found")
	}
	return nil
}

func (a *archive) find(name string) *zip.File {
	for _, f := range a.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// wants tells whether a file is there and shall be imported.
func (a *archive) wants(name string) bool {
	for _, f := range archiveFiles {
		if f.name == name {
			return a.find(name) != nil && (a.wanted.Types == nil || slices.Contains(a.wanted.Types, f.dataType))
		}
	}
	return false
}

// entry reads a whole file, or returns nil when it is not there.
func (a *archive) entry(name string) ([]byte, error) {
	f := a.find(name)
	if f == nil {
		return nil, nil
	}
	in, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer in.Close()
	text, err := io.ReadAll(io.LimitReader(in, maxEntry+1))
	if err == nil && len(text) > maxEntry {
		err = fmt.Errorf("%s is too large", name)
	}
	return text, err
}

// objects reads the lists of a file by their names. A file that is not wanted has none.
func (a *archive) objects(name string) (map[string]jsontext.Value, error) {
	if !a.wants(name) {
		return nil, nil
	}
	text, err := a.entry(name)
	if err != nil {
		return nil, err
	}
	fields := map[string]jsontext.Value{}
	return fields, json.Unmarshal(text, &fields)
}

// rows reads one record at a time. The callback must finish using it before the next record is read.
func (a *archive) rows(name, key string) func(func(jsontext.Value) error) error {
	return func(visit func(jsontext.Value) error) error {
		f := a.find(name)
		if f == nil {
			return nil
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		defer in.Close()
		d := boundedDecoder(in, maxRecord)
		if d.PeekKind() == 'n' {
			err = d.SkipValue()
		} else {
			err = field(d, func(name string) (bool, error) {
				if name != key || d.PeekKind() != '[' {
					return false, nil
				}
				return true, list(d, key, func(row *jsontext.Value) error { return visit(*row) })
			})
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if _, err := d.ReadToken(); !errors.Is(err, io.EOF) {
			return errors.Join(fmt.Errorf("invalid data after the object in %s", name), err)
		}
		return nil
	}
}

func values(list jsontext.Value) (all []jsontext.Value, err error) {
	if list.Kind() != '[' {
		return nil, nil
	}
	return all, json.Unmarshal(list, &all)
}

func idOf(object jsontext.Value) *int64 {
	var o struct {
		ID *int64 `json:"id"`
	}
	_ = lenient.Unmarshal(object, &o)
	return o.ID
}

type archivedPoint struct {
	ID       int64      `json:"id"`
	Time     *time.Time `json:"timestamp"`
	Lat      *float64   `json:"latitude"`
	Lon      *float64   `json:"longitude"`
	Accuracy *float64   `json:"accuracy"`
	Altitude *float64   `json:"altitude"`
	Speed    *float64   `json:"speed"` // km/h
	Battery  *float64   `json:"battery"`
	Device   *string    `json:"deviceId"`
	Source   string     `json:"source"`
}

type archivedTelemetry struct {
	ID        int64          `json:"id"`
	Time      time.Time      `json:"timestamp"`
	Telemetry jsontext.Value `json:"telemetry"`
}

// telemetry gives the telemetry of points, which has a file of its own with the same order as the points.
func (a *archive) telemetry() iter.Seq2[*archivedTelemetry, error] {
	return func(yield func(*archivedTelemetry, error) bool) {
		const name = "raw-gps-telemetry.json"
		f := a.find(name)
		if f == nil { // it is from the Java backend
			return
		}
		in, err := f.Open()
		if err != nil {
			yield(nil, err)
			return
		}
		defer in.Close()
		stopped := errors.New("stopped")
		d := boundedDecoder(in, maxRecord)
		if err := field(d, func(name string) (bool, error) {
			if name != "points" {
				return false, nil
			}
			return true, list(d, "'points'", func(t *archivedTelemetry) error {
				if !yield(t, nil) {
					return stopped
				}
				return nil
			})
		}); err != nil && !errors.Is(err, stopped) {
			yield(nil, fmt.Errorf("%s: %w", name, err))
		}
	}
}

func (a *archive) points(each each) error {
	f := a.find("raw-gps-data.json")
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	next, stop := iter.Pull2(a.telemetry())
	defer stop()
	more, err, ok := next()
	d := boundedDecoder(in, maxRecord)
	return field(d, func(name string) (bool, error) {
		if name != "points" {
			return false, nil
		}
		return true, list(d, "'points'", func(q *archivedPoint) error {
			if q.Time == nil || q.Lat == nil || q.Lon == nil {
				return nil
			}
			p := point{time: q.Time.UTC(), lat: *q.Lat, lon: *q.Lon, accuracy: q.Accuracy, altitude: q.Altitude, velocity: q.Speed, battery: q.Battery, device: "geopulse-import", source: "GPX"}
			if q.Device != nil {
				p.device = *q.Device
			}
			if gpssource.IsType(q.Source) || q.Source == "IMMICH" {
				p.source = q.Source
			}
			for ok && err == nil && (more.Time.Before(p.time) || more.Time.Equal(p.time) && more.ID < q.ID) {
				more, err, ok = next()
			}
			if err != nil {
				return err
			}
			if ok && more.ID == q.ID && more.Time.Equal(p.time) {
				p.telemetry = telemetry(more.Telemetry)
			}
			if !p.valid() {
				return nil
			}
			return each(&p)
		})
	})
}

// importArchive saves everything of an archive or nothing.
func (s *Service) importArchive(ctx context.Context, j *job) (changed bool, from *time.Time, err error) {
	a, err := openArchive(j.path, &j.Options)
	if err != nil {
		return false, nil, err
	}
	defer a.Close()
	var c contents
	if a.wants("raw-gps-data.json") {
		if err := a.points(func(p *point) error { c.add(p); return nil }); err != nil {
			return false, nil, err
		}
	}
	j.set(func() {
		j.types, j.state, j.phase, j.progress, j.text = a.types, processing, importing, 25, "Importing data..."
	})
	err = s.inTx(ctx, func(tx pg.DB) error {
		if err := generation.KeepAddresses(ctx, tx); err != nil {
			return err
		}
		im := &importer{Service: s, store: store{tx, j.userID}, job: j, archive: a}
		if constFile := "reverse-geocoding.json"; a.wants(constFile) {
			// Native imports keep the imported cache entries even when the user-data transaction rolls back.
			if err := s.inTx(ctx, func(cache pg.DB) (err error) {
				im.ids.Addresses, err = (store{cache, j.userID}).save(ctx, &addresses, a.rows(constFile, "locations"), &j.Options, nil)
				return err
			}); err != nil {
				return err
			}
		}
		if err := im.all(ctx, c); err != nil {
			return err
		}
		changed, from = im.changed, im.from
		if from == nil {
			return nil
		}
		return s.timelines.RequestRebuild(ctx, tx, j.userID, *from)
	})
	if err != nil {
		return false, nil, err
	}
	return changed, from, nil
}

// importer is the work on one archive in one transaction.
type importer struct {
	*Service
	store
	*job
	archive *archive

	changed bool       // points
	from    *time.Time // when the timeline changes
	ids     correction.References
}

func (im *importer) rebuildFrom(t *time.Time) {
	if t != nil && (im.from == nil || t.Before(*im.from)) {
		im.from = t
	}
}

func (im *importer) all(ctx context.Context, c contents) error {
	if err := im.prepareIDs(ctx); err != nil {
		return err
	}
	for _, step := range []struct {
		percent int
		work    func(context.Context) error
	}{
		{35, im.favorites},
		{65, func(ctx context.Context) error { return im.points(ctx, c) }},
		{66, func(ctx context.Context) error {
			_, err := im.rows(ctx, "timeline-labels.json", "timelineLabels", &labels, nil)
			return err
		}},
		{67, im.trips},
		{68, im.corrections},
		{69, func(ctx context.Context) error {
			_, err := im.rows(ctx, "notes.json", "notes", &notes, nil)
			return err
		}},
		{70, im.options},
		{71, im.sources},
		{72, func(ctx context.Context) error {
			_, err := im.rows(ctx, "notification-templates.json", "templates", &templates, nil)
			return err
		}},
		{73, im.rules},
		{74, func(ctx context.Context) error {
			_, err := im.rows(ctx, "weather-samples.json", "samples", &samples, nil)
			return err
		}},
		{75, func(ctx context.Context) error {
			_, err := im.rows(ctx, "map-matching.json", "pathMatches", &ways, nil)
			return err
		}},
	} {
		if err := step.work(ctx); err != nil {
			return err
		}
		im.say(step.percent, "Importing data...")
	}
	return nil
}

// rows saves a list of a file into a table.
func (im *importer) rows(ctx context.Context, file, field string, t *table, saved func(int64, jsontext.Value) error) (map[int64]int64, error) {
	if !im.archive.wants(file) {
		return nil, nil
	}
	return im.save(ctx, t, im.archive.rows(file, field), &im.Options, saved)
}

func (im *importer) favorites(ctx context.Context) error {
	lists, err := im.archive.objects("favorites.json")
	if err != nil || lists == nil {
		return err
	}
	var points, areas []favorite.Imported
	for field, into := range map[string]*[]favorite.Imported{"points": &points, "areas": &areas} {
		if lists[field] != nil {
			if err := lenient.Unmarshal(lists[field], into); err != nil {
				return err
			}
		}
	}
	if im.Clear {
		if err := im.clearFavorites(ctx); err != nil {
			return err
		}
		im.rebuildFrom(new(time.Unix(0, 0)))
	}
	im.ids.Favorites, err = favorite.Import(ctx, im.db(), im.job.userID, points, areas)
	return err
}

func (im *importer) db() pg.DB { return im.store.db }

func (im *importer) points(ctx context.Context, c contents) error {
	if c.points == 0 {
		return nil
	}
	deleted, err := im.clearPoints(ctx, im.store, im.job, c)
	if err != nil {
		return err
	}
	size, err := im.option(ctx, "bulk-insert-batch-size")
	if err != nil {
		return err
	}
	w := &writer{db: im.store, job: im.job, size: size, expected: c.points, begin: 35, end: 65}
	if err := im.archive.points(func(p *point) error { return w.add(ctx, p) }); err != nil {
		return err
	}
	if err := w.flush(ctx); err != nil {
		return err
	}
	if im.changed = deleted > 0 || w.saved > 0; im.changed {
		im.rebuildFrom(&c.first)
	}
	return nil
}

func (im *importer) trips(ctx context.Context) (err error) {
	im.ids.Trips, err = im.rows(ctx, "trip-workspace.json", "trips", &trips, func(id int64, object jsontext.Value) error {
		var more struct {
			Items  jsontext.Value `json:"planItems"`
			People jsontext.Value `json:"collaborators"`
		}
		if err := json.Unmarshal(object, &more); err != nil {
			return err
		}
		if more.Items.Kind() == '[' {
			if err := im.planItems(ctx, id, string(more.Items)); err != nil {
				return err
			}
		}
		if more.People.Kind() == '[' {
			return im.collaborators(ctx, id, string(more.People))
		}
		return nil
	})
	return err
}

func (im *importer) rules(ctx context.Context) error {
	_, err := im.rows(ctx, "geofencing.json", "rules", &rules, func(id int64, object jsontext.Value) error {
		var more struct {
			People jsontext.Value `json:"subjects"`
		}
		if err := json.Unmarshal(object, &more); err != nil || more.People.Kind() != '[' {
			return err
		}
		return im.subjects(ctx, id, string(more.People))
	})
	return err
}

func (im *importer) corrections(ctx context.Context) error {
	lists, err := im.archive.objects("timeline-edits.json")
	if err != nil {
		return err
	}
	old, err := im.archive.objects("timeline-overrides.json")
	if err != nil {
		return err
	}
	from, err := im.saveCorrections(ctx, lists["edits"], old, im.store, &im.Options, im.ids)
	im.rebuildFrom(from)
	return err
}

// saveCorrections takes those of old versions only when there are no others.
func (s *Service) saveCorrections(ctx context.Context, edits jsontext.Value, old map[string]jsontext.Value, db store, o *Options, ids correction.References) (from *time.Time, err error) {
	var all []correction.Imported
	if edits != nil {
		if err := lenient.Unmarshal(edits, &all); err != nil {
			return nil, err
		}
	}
	all = slices.DeleteFunc(all, func(c correction.Imported) bool { return c.AffectedFrom != nil && !o.includes(*c.AffectedFrom) })
	if len(all) == 0 && old != nil {
		if all, err = convertOverrides(old, o); err != nil {
			return nil, err
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	session, err := s.timelines.In(ctx, db.db, db.userID)
	if err != nil {
		return nil, err
	}
	return correction.Import(ctx, session, all, ids)
}

func (im *importer) options(ctx context.Context) error {
	lists, err := im.archive.objects("user-info.json")
	if err != nil || lists == nil {
		return err
	}
	var user struct {
		Preferences map[string]any `json:"preferences"`
	}
	if lists["user"] != nil {
		if err := json.Unmarshal(lists["user"], &user); err != nil {
			return err
		}
	}
	if im.archive.version != "1.2" {
		speedInKmh(user.Preferences)
	}
	return timelineconfig.Import(ctx, im.db(), im.job.userID, user.Preferences)
}

// speedInKmh converts an option that old versions had in meters per second.
func speedInKmh(options map[string]any) {
	const name = "staypointVelocityThreshold"
	if v, ok := options[name].(float64); ok {
		options[name] = v * 3.6
	}
}

func (im *importer) sources(ctx context.Context) error {
	lists, err := im.archive.objects("location-sources.json")
	if err != nil || lists == nil {
		return err
	}
	var all []locationSource
	if lists["sources"] != nil {
		if err := lenient.Unmarshal(lists["sources"], &all); err != nil {
			return err
		}
	}
	for i := range all {
		l := &all[i]
		if !gpssource.IsType(l.Type) {
			continue
		}
		if l.Connection == "" {
			l.Connection = "HTTP"
		}
		var key *string
		if l.Secret != nil && *l.Secret != "" {
			sealed, err := im.cipher.Encrypt(*l.Secret)
			if err != nil {
				return err
			}
			l.Secret, key = &sealed, new(secret.KeyID)
		} else {
			l.Secret = nil
		}
		if err := im.saveSource(ctx, l, key); err != nil {
			return err
		}
	}
	return nil
}
