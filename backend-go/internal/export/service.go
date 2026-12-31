// Package export writes the data of a user into files: for another GeoPulse, for other programs, or to reproduce a problem without the places.
package export

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// Finished is what the user is told when a file is ready, or could not be made.
type Finished struct {
	UserID            uuid.UUID
	Type, Title, Text string
	Metadata          map[string]any
	Key               string
}

// Water knows which map of water surfaces is used now, or returns "".
type Water interface {
	Version(ctx context.Context, tx pg.DB) (string, error)
}

type Service struct {
	db         *pg.Pool
	cfg        config.Export
	settings   *settings.Store
	configs    *timelineconfig.Store
	cipher     *secret.Cipher
	water      Water
	background *background.Group
	tell       func(context.Context, Finished) error
	version    string

	mu      sync.Mutex
	jobs    map[uuid.UUID]*job
	waiting []*job // the first one is next
	running int
}

func NewService(db *pg.Pool, cfg config.Export, settings *settings.Store, configs *timelineconfig.Store, cipher *secret.Cipher, water Water, background *background.Group,
	tell func(context.Context, Finished) error, version string) *Service {
	return &Service{db: db, cfg: cfg, settings: settings, configs: configs, cipher: cipher, water: water, background: background, tell: tell, version: version, jobs: map[uuid.UUID]*job{}}
}

func (s *Service) option(ctx context.Context, name string) (int, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return 0, err
	}
	return v.Int("export." + name), nil
}

func (s *Service) lifetime(ctx context.Context) (time.Duration, error) {
	hours, err := s.option(ctx, "job-expiry-hours")
	return time.Duration(hours) * time.Hour, err
}

// start begins to make a file, or puts it behind the others.
func (s *Service) start(ctx context.Context, userID uuid.UUID, r Request) (*job, error) {
	most, err := s.option(ctx, "max-jobs-per-user")
	if err != nil {
		return nil, err
	}
	j := &job{Request: r, id: uuid.New(), userID: userID, createdAt: time.Now().UTC(), state: processing, stop: func() {}}
	s.mu.Lock()
	active := 0
	for _, other := range s.jobs {
		if other.userID == userID && !other.is(failed) {
			active++
		}
	}
	if active >= most {
		s.mu.Unlock()
		return nil, &problem.Error{Status: 429, Code: "RATE_LIMIT_EXCEEDED", Detail: "Too many active export jobs. Please wait for existing jobs to complete."}
	}
	s.jobs[j.id] = j
	s.waiting = append(s.waiting, j)
	s.mu.Unlock()
	return j, s.next(ctx)
}

// next starts waiting jobs, as many as may run at the same time.
func (s *Service) next(ctx context.Context) error {
	most, err := s.option(ctx, "concurrent-jobs-limit")
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for len(s.waiting) > 0 && s.running < max(1, most) {
		j := s.waiting[0]
		s.waiting = s.waiting[1:]
		s.running++
		s.background.Go(func(ctx context.Context) {
			working, stop := context.WithCancel(ctx)
			j.set(stop)
			s.make(working, j)
			stop()
			s.mu.Lock()
			s.running--
			s.mu.Unlock()
			if err := s.next(context.WithoutCancel(ctx)); err != nil {
				slog.Error("the next export does not start", "error", err)
			}
		})
	}
	return nil
}

func (s *Service) make(ctx context.Context, j *job) {
	f, err := s.write(ctx, j)
	if err != nil {
		slog.Error("export failed", "job", j.id, "user", j.userID, "format", j.Format, "error", err)
	}
	j.finish(f, err)
	if s.find(j.userID, j.id) == nil { // deleted meanwhile
		j.remove()
		return
	}
	if err := s.tell(context.WithoutCancel(ctx), j.finished(s.hours(ctx))); err != nil {
		slog.Error("nobody was told about an export", "job", j.id, "error", err)
	}
}

func (s *Service) hours(ctx context.Context) int {
	hours, _ := s.option(ctx, "job-expiry-hours")
	return hours
}

// write makes the file of a job. Everything in it is as it was at the beginning.
func (s *Service) write(ctx context.Context, j *job) (f *file, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
		if err != nil && f != nil {
			_ = os.Remove(f.path)
			f = nil
		}
	}()
	writer, extension, contentType := s.writerFor(j)
	if err := os.MkdirAll(s.cfg.Directory, 0o700); err != nil {
		return nil, err
	}
	f = &file{path: filepath.Join(s.cfg.Directory, j.id.String()+extension), extension: extension, contentType: contentType}
	out, err := os.OpenFile(f.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	buffer := bufio.NewWriterSize(out, 64<<10)
	err = pg.InView(ctx, s.db, func(tx pg.DB) error { return writer(ctx, store{tx, j.userID}, j, buffer) })
	if err = errors.Join(err, buffer.Flush(), out.Close()); err != nil {
		return f, err
	}
	info, err := os.Stat(f.path)
	if err != nil {
		return f, err
	}
	f.size = info.Size()
	return f, nil
}

type writer func(ctx context.Context, db store, j *job, out io.Writer) error

func (s *Service) writerFor(j *job) (w writer, extension, contentType string) {
	const zip = "application/zip"
	switch j.Format {
	case ownTracks:
		return s.writeOwnTracks, ".json", "application/json"
	case geoJSON:
		return s.writeGeoJSON, ".geojson", "application/geo+json"
	case csv:
		return s.writeCSV, ".csv", "text/csv"
	case gpx:
		if j.GPX == oneFile {
			return s.writeGPX, ".gpx", "application/gpx+xml"
		}
		return s.writeGPXFiles, ".zip", zip
	case debug:
		return s.writeDebug, ".zip", zip
	}
	return s.writeArchive, ".zip", zip
}

func (s *Service) find(userID, id uuid.UUID) *job {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j := s.jobs[id]; j != nil && j.userID == userID {
		return j
	}
	return nil
}

// list returns the jobs of a user, the latest first.
func (s *Service) list(userID uuid.UUID) (jobs []*job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, j := range s.jobs {
		if j.userID == userID {
			jobs = append(jobs, j)
		}
	}
	slices.SortFunc(jobs, func(a, b *job) int { return b.createdAt.Compare(a.createdAt) })
	return jobs
}

func (s *Service) delete(userID, id uuid.UUID) bool {
	j := s.find(userID, id)
	if j == nil {
		return false
	}
	s.drop(j)
	return true
}

func (s *Service) drop(j *job) {
	s.mu.Lock()
	delete(s.jobs, j.id)
	s.waiting = slices.DeleteFunc(s.waiting, func(other *job) bool { return other == j })
	s.mu.Unlock()
	j.remove()
}

// DeleteExpired removes jobs and files that are too old.
func (s *Service) DeleteExpired(ctx context.Context) error {
	lifetime, err := s.lifetime(ctx)
	if err != nil {
		return err
	}
	var old []*job
	s.mu.Lock()
	for _, j := range s.jobs {
		if time.Since(j.createdAt) > lifetime {
			old = append(old, j)
		}
	}
	s.mu.Unlock()
	for _, j := range old {
		s.drop(j)
	}
	return s.next(ctx)
}

// DeleteFiles removes files nobody can download any more: at the start all of them, later the old ones.
func (s *Service) DeleteFiles(ctx context.Context) error {
	hours, err := s.option(ctx, "temp-file-retention-hours")
	if err != nil {
		return err
	}
	return s.deleteFilesBefore(time.Now().Add(-time.Duration(hours) * time.Hour))
}

func (s *Service) Begin(context.Context) error { return s.deleteFilesBefore(time.Now()) }

func (s *Service) deleteFilesBefore(limit time.Time) error {
	entries, err := os.ReadDir(s.cfg.Directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, e := range entries {
		name, _, _ := strings.Cut(e.Name(), ".")
		if _, e := uuid.Parse(name); e != nil {
			continue // not one of ours
		}
		if info, e2 := e.Info(); e2 == nil && info.Mode().IsRegular() && info.ModTime().Before(limit) {
			err = errors.Join(err, os.Remove(filepath.Join(s.cfg.Directory, e.Name())))
		}
	}
	return err
}

func (j *job) finished(hours int) Finished {
	f := Finished{UserID: j.userID, Type: "EXPORT_COMPLETED", Title: "Your export is ready",
		Metadata: map[string]any{"exportJobId": j.id, "format": j.Format, "targetRoute": "/app/data-export-import?tab=export&exportJobId=" + j.id.String()}}
	if j.file != nil {
		f.Metadata["fileSizeBytes"] = j.file.size
		f.Text = fmt.Sprintf("Your %s export (%s) is ready to download. It stays available for %d hours.", j.Format.label(), size(j.file.size), hours)
	} else {
		f.Type, f.Title, f.Text = "EXPORT_FAILED", "Export failed", fmt.Sprintf("Your %s export could not be completed: %s", j.Format.label(), shorten(j.failure))
	}
	f.Key = "export:" + j.id.String() + ":" + f.Type
	return f
}

func shorten(text string) string {
	const most = 300
	if text = strings.TrimSpace(text); text == "" {
		return "unknown error"
	}
	if runes := []rune(text); len(runes) > most {
		return string(runes[:most]) + "…"
	}
	return text
}

func size(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprint(bytes, " B")
	}
	value, units := float64(bytes)/1024, []string{"KB", "MB", "GB", "TB"}
	for value >= 1024 && len(units) > 1 {
		value, units = value/1024, units[1:]
	}
	return fmt.Sprintf("%.1f %s", value, units[0])
}
