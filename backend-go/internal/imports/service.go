// Package imports takes over data from files: of other programs, of another GeoPulse, and of debug exports. The points of a file, or all of its data, are saved in
// one transaction; then the timeline is made of them.
package imports

import (
	"context"
	"errors"
	"fmt"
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
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
)

// Coverage is told when points have changed. It returns false when the user has no coverage map.
type Coverage interface {
	PointsChanged(ctx context.Context, userID uuid.UUID) (bool, error)
}

// Water knows which map of water surfaces is used now, or returns "".
type Water interface {
	Version(ctx context.Context, tx pg.DB) (string, error)
}

// Finished is what the user is told at the end.
type Finished struct {
	UserID            uuid.UUID
	Type, Title, Text string
	Metadata          map[string]any
	Key               string
}

type Service struct {
	db         *pg.Pool
	cfg        config.Import
	settings   *settings.Store
	configs    *timelineconfig.Store
	cipher     *secret.Cipher
	timelines  *generation.Service
	rebuilds   *generation.Runner
	coverage   Coverage
	water      Water
	immich     *immich.Service
	background *background.Group
	tell       func(context.Context, Finished) error
	version    string
	slot       chan struct{} // one import at a time, because each needs much of the database

	mu      sync.Mutex
	jobs    map[uuid.UUID]*job
	uploads map[uuid.UUID]*upload
	drop    dropFolder
}

type Dependencies struct {
	DB         *pg.Pool
	Settings   *settings.Store
	Configs    *timelineconfig.Store
	Cipher     *secret.Cipher
	Timelines  *generation.Service
	Rebuilds   *generation.Runner
	Coverage   Coverage
	Water      Water
	Immich     *immich.Service
	Background *background.Group
	Tell       func(context.Context, Finished) error
}

func NewService(cfg config.Import, d Dependencies, version string) *Service {
	return &Service{db: d.DB, cfg: cfg, settings: d.Settings, configs: d.Configs, cipher: d.Cipher, timelines: d.Timelines, rebuilds: d.Rebuilds, coverage: d.Coverage, water: d.Water,
		immich: d.Immich, background: d.Background, tell: d.Tell, version: version, slot: make(chan struct{}, 1), jobs: map[uuid.UUID]*job{}, uploads: map[uuid.UUID]*upload{},
		drop: dropFolder{blocked: map[string]time.Time{}}}
}

func (s *Service) option(ctx context.Context, name string) (int, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return 0, err
	}
	return v.Int("import." + name), nil
}

// Active tells whether something is being imported for a user.
func (s *Service) Active(userID uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active(userID)
}

func (s *Service) active(userID uuid.UUID) bool {
	for _, j := range s.jobs {
		if j.userID == userID && j.active() {
			return true
		}
	}
	return false
}

var errActive = problem.Conflict("IMPORT_ACTIVE_JOB_CONFLICT", "An import job is already in progress. Please wait for it to complete.")

// start begins a job, unless the user has another one.
func (s *Service) start(j *job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active(j.userID) {
		return errActive
	}
	s.jobs[j.id] = j
	s.background.Go(func(ctx context.Context) {
		select {
		case s.slot <- struct{}{}:
			defer func() { <-s.slot }()
		case <-ctx.Done():
			return
		}
		s.run(ctx, j)
	})
	return nil
}

func (s *Service) run(ctx context.Context, j *job) {
	changed, err := s.process(ctx, j)
	if ctx.Err() != nil {
		return // the server stops
	}
	if j.path != "" {
		if e := os.Remove(j.path); e != nil && !errors.Is(e, os.ErrNotExist) {
			slog.Warn("file of an import not deleted", "file", j.path, "error", e)
		}
	}
	if changed {
		on, e := s.coverage.PointsChanged(ctx, j.userID)
		if e != nil {
			slog.Error("coverage not updated after an import", "user", j.userID, "error", e)
		}
		j.set(func() {
			if j.coverage = "off"; on {
				j.coverage = "updating"
			}
		})
	}
	if err != nil {
		slog.Error("import failed", "job", j.id, "user", j.userID, "format", j.format, "error", err)
	}
	j.finish(err)
	if e := s.tell(ctx, j.finished()); e != nil {
		slog.Error("nobody was told about an import", "job", j.id, "error", e)
	}
}

// process returns whether points were added or deleted.
func (s *Service) process(ctx context.Context, j *job) (changed bool, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	minutes, err := s.option(ctx, "transaction-timeout-minutes")
	if err != nil {
		return false, err
	}
	saving, stop := context.WithTimeout(ctx, time.Duration(max(1, minutes))*time.Minute)
	defer stop()
	var from *time.Time // when the timeline changes
	switch j.format {
	case native:
		changed, from, err = s.importArchive(saving, j)
	case debug:
		changed, from, err = s.importDebug(saving, j)
	case photos:
		changed, from, err = s.importPhotos(saving, j)
	default:
		changed, from, err = s.importPoints(saving, j)
	}
	if err != nil || from == nil {
		return changed, err
	}
	j.set(func() { j.phase, j.progress, j.text = generating, 75, "Timeline generation in progress..." })
	if err := s.rebuilds.Import(ctx, j.userID, *from, func(id uuid.UUID) { j.set(func() { j.rebuild = &id }) }); err != nil {
		return changed, fmt.Errorf("the data is imported, but the timeline was not generated: %w", err)
	}
	if j.format == debug {
		return changed, s.report(ctx, j)
	}
	return changed, nil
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

// forget takes a job off the list. Its work goes on.
func (s *Service) forget(userID, id uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobs[id]
	if j == nil || j.userID != userID {
		return false
	}
	delete(s.jobs, id)
	return true
}

const keepJobs = 24 * time.Hour

// Begin removes files from before the start: their jobs are gone.
func (s *Service) Begin(context.Context) error {
	return errors.Join(deleteOurs(s.cfg.Directory, time.Now()), deleteOurs(s.cfg.Chunks, time.Now()))
}

// Clean removes old jobs, uploads that were given up, and their files.
func (s *Service) Clean(ctx context.Context) error {
	hours, err := s.option(ctx, "temp-file-retention-hours")
	if err != nil {
		return err
	}
	s.mu.Lock()
	for id, j := range s.jobs {
		if !j.active() && time.Since(j.createdAt) > keepJobs {
			delete(s.jobs, id)
		}
	}
	var expired []*upload
	for _, u := range s.uploads {
		if u.expired() {
			expired = append(expired, u)
		}
	}
	s.mu.Unlock()
	for _, u := range expired {
		s.abort(u)
	}
	return deleteOurs(s.cfg.Directory, time.Now().Add(-time.Duration(hours)*time.Hour))
}

// deleteOurs deletes what we have named with an ID, and nothing else.
func deleteOurs(directory string, before time.Time) error {
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, e := range entries {
		name, _, _ := strings.Cut(e.Name(), ".")
		if _, invalid := uuid.Parse(name); invalid != nil {
			continue
		}
		if info, e2 := e.Info(); e2 == nil && info.ModTime().Before(before) {
			err = errors.Join(err, os.RemoveAll(filepath.Join(directory, e.Name())))
		}
	}
	return err
}

func (j *job) finished() Finished {
	j.mu.Lock()
	defer j.mu.Unlock()
	name := j.name
	if name == "" {
		name = "Your file"
	}
	f := Finished{UserID: j.userID, Type: "IMPORT_COMPLETED", Title: "Import completed", Text: name + " was imported successfully.",
		Metadata: map[string]any{"importJobId": j.id, "fileName": j.name, "targetRoute": "/app/data-export-import?tab=import"}}
	if j.state == failed {
		reason := []rune(j.failure)
		if len(reason) > 300 {
			reason = append(reason[:300], '…')
		}
		f.Type, f.Title, f.Text = "IMPORT_FAILED", "Import failed", name+" could not be imported: "+string(reason)
	}
	f.Key = "import:" + j.id.String() + ":" + f.Type
	return f
}
