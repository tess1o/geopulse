package imports

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const rawPoints = "rawgps"

// contents are what a file has, counted before anything is saved.
type contents struct {
	points      int
	first, last time.Time
}

func (c *contents) add(p *point) {
	if c.points++; c.points == 1 || p.time.Before(c.first) {
		c.first = p.time
	}
	if p.time.After(c.last) {
		c.last = p.time
	}
}

func inspect(format Format, path string) (c contents, err error) {
	if err = read(format, path, func(p *point) error { c.add(p); return nil }); err == nil && c.points == 0 {
		err = fmt.Errorf("%s file contains no valid GPS data", format)
	}
	return c, err
}

// importPoints saves the points of a file. It returns from when the timeline has to be made again.
func (s *Service) importPoints(ctx context.Context, j *job) (changed bool, from *time.Time, err error) {
	c, err := inspect(j.format, j.path)
	if err != nil {
		return false, nil, err
	}
	j.set(func() {
		j.state, j.phase, j.progress, j.text = processing, importing, 25, "Parsing and inserting GPS data..."
	})
	batch, err := s.option(ctx, map[Format]string{gpxZip: "gpx", google: "googletimeline"}[j.format]+map[bool]string{true: "", false: string(j.format)}[j.format == gpxZip || j.format == google]+"-streaming-batch-size")
	if err != nil {
		return false, nil, err
	}
	err = s.inTx(ctx, func(tx pg.DB) error {
		db := store{tx, j.userID}
		deleted, err := s.clearPoints(ctx, db, j, c)
		if err != nil {
			return err
		}
		w := &writer{db: db, job: j, size: batch, expected: c.points, begin: 20, end: 70}
		if err := read(j.format, j.path, func(p *point) error { return w.add(ctx, p) }); err != nil {
			return err
		}
		if err := w.flush(ctx); err != nil {
			return err
		}
		if changed = deleted > 0 || w.saved > 0; changed {
			from = &c.first
			return s.timelines.RequestRebuild(ctx, tx, j.userID, c.first)
		}
		return nil
	})
	if err != nil {
		return false, nil, err
	}
	return changed, from, nil
}

// clearPoints deletes the points of the period of a file, if that is wanted.
func (s *Service) clearPoints(ctx context.Context, db store, j *job, c contents) (deleted int64, err error) {
	if !j.Clear || c.points == 0 {
		return 0, nil
	}
	from, to := c.first, c.last
	if j.From != nil {
		if j.From.After(from) {
			from = *j.From
		}
		if j.To.Before(to) {
			to = *j.To
		}
	}
	if to.Before(from) {
		return 0, nil
	}
	j.set(func() { j.phase, j.progress, j.text = clearing, 20, "Clearing existing data in date range..." })
	deleted, err = db.deletePoints(ctx, from, to)
	j.set(func() { j.phase = importing })
	return deleted, err
}

// writer saves points in batches, and leaves out those the user has already.
type writer struct {
	db         store
	job        *job
	size       int
	expected   int
	begin, end int // percent

	batch       []point
	done, saved int
}

func (w *writer) add(ctx context.Context, p *point) error {
	if !w.job.includes(p.time) {
		return nil
	}
	if w.batch = append(w.batch, *p); len(w.batch) < max(1, w.size) {
		return nil
	}
	return w.flush(ctx)
}

func (w *writer) flush(ctx context.Context) error {
	if len(w.batch) == 0 {
		return nil
	}
	saved, err := w.db.insertPoints(ctx, w.batch)
	if err != nil {
		return saveError{errors.Join(errors.New("points not saved"), err)}
	}
	w.done, w.saved = w.done+len(w.batch), w.saved+int(saved)
	w.batch = w.batch[:0]
	percent := w.begin
	if w.expected > 0 {
		percent = min(w.end, w.begin+w.done*(w.end-w.begin)/w.expected)
	}
	w.job.say(percent, fmt.Sprintf("Importing to database: %d / %d GPS points processed", w.done, w.expected))
	return nil
}

const photoAccuracy = 25 // meters

// importPhotos adds stays where photos were taken. Those of an earlier import in the same period are replaced.
func (s *Service) importPhotos(ctx context.Context, j *job) (changed bool, from *time.Time, err error) {
	j.say(5, "Reading photos from Immich...")
	plan, err := s.immich.Plan(ctx, j.userID, *j.photos)
	if err != nil {
		return false, nil, err
	}
	if len(plan.Stays) == 0 {
		return false, nil, fmt.Errorf("None of the %d photos found can be added: they have no location, are not yours, or are on days that already have GPS data", plan.Found)
	}
	first, last := plan.Stays[0].Start, plan.Stays[len(plan.Stays)-1].End
	if j.photos.From != nil {
		first, last = *j.photos.From, *j.photos.To
	}
	j.set(func() { j.state, j.phase, j.progress, j.text = processing, importing, 25, "Adding photo stays..." })
	err = s.inTx(ctx, func(tx pg.DB) error {
		db := store{tx, j.userID}
		if _, err := db.deletePhotoPoints(ctx, first, last); err != nil {
			return err
		}
		w := &writer{db: db, job: j, size: 5000, begin: 25, end: 70}
		for i := range plan.Stays {
			stay := &plan.Stays[i]
			for _, t := range stay.Times() {
				if err := w.add(ctx, &point{time: t, lat: stay.Lat, lon: stay.Lon, accuracy: new(float64(photoAccuracy)), source: "IMMICH"}); err != nil {
					return err
				}
			}
		}
		if err := w.flush(ctx); err != nil {
			return err
		}
		return s.timelines.RequestRebuild(ctx, tx, j.userID, first)
	})
	return err == nil, &first, err
}
