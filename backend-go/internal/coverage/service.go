// Package coverage shows where somebody has been: cells of seven sizes with the number of visits. A run makes them from the GPS points in the background.
package coverage

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

type Service struct {
	db         *pg.Pool
	cfg        config.Coverage
	background *background.Group
	runs       runner
	waits      func(uuid.UUID) bool // or nil
	metrics    *metrics.Registry    // or nil
}

func NewService(db *pg.Pool, cfg config.Coverage, background *background.Group) *Service {
	return &Service{db: db, cfg: cfg, background: background, runs: runner{slots: make(chan struct{}, cfg.AtOnce), again: map[uuid.UUID]bool{}}}
}

// Status is what a run does, or what is left to do.
//
//openapi:schema CoverageStatus
type Status struct {
	Enabled       bool       `json:"userEnabled"`
	Processing    bool       `json:"processing"`
	HasCells      bool       `json:"hasCells"`
	LastProcessed *time.Time `json:"lastProcessed"`
	StartedAt     *time.Time `json:"processingStartedAt"`
	// Progress while months are being rebuilt, the map is being updated or new points are being added, also while processing is stopped; null when there is
	// nothing to do.
	Progress *Progress `json:"progress"`
	// Changes whenever the coverage map or the area total changes.
	Revision int64 `json:"revision" example:"42"` // changes with the tiles of all time
	// Whether the lifetime coverage is being rebuilt as a whole, as after enabling coverage or an update. The map shows the previous coverage meanwhile and
	// the summary is unavailable.
	Rebuilding bool `json:"rebuilding"` // the tiles of all time are not complete
	// How the last run ended with an error; null when it did not. The work left stays marked, and the next run, started by the scheduler or by turning
	// coverage on, continues it.
	LastFailure *Failure `json:"lastFailure"`
}

//openapi:schema CoverageProgress
type Progress struct {
	// What processing is doing. While processing is false, the phase it stopped in.
	Phase phase `json:"phase"`
	// Months of history still to rebuild. New GPS changes can raise it.
	MonthsLeft int64 `json:"monthsRemaining" example:"122"`
	// First day of the UTC month being rebuilt; null outside the REBUILDING phase.
	Month *string `json:"month" example:"2016-03-01" openapi:"as=LocalDate"` // 2026-01-01
}

//openapi:schema CoverageFailure
type Failure struct {
	// When the run failed.
	At time.Time `json:"failedAt"`
	// What the run was doing when it failed.
	Phase *phase `json:"phase"`
	// First day of the UTC month it was rebuilding; null outside the REBUILDING phase.
	Month *string `json:"month" example:"2016-03-01" openapi:"as=LocalDate"`
}

func (s *Service) Status(ctx context.Context, userID uuid.UUID) (*Status, error) {
	st, err := store{s.db, userID}.state(ctx)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return &Status{}, nil
	}
	out := &Status{Enabled: st.Enabled, Processing: st.Processing, HasCells: st.HasTiles, LastProcessed: utc(st.Timestamp), StartedAt: utc(st.StartedAt), Progress: st.progress(),
		Revision: st.Revision, Rebuilding: st.SumsOutdated || st.FullBuildRequested}
	if st.FailedAt != nil {
		out.LastFailure = &Failure{st.FailedAt.UTC(), st.FailedPhase, day(st.FailedMonth)}
	}
	return out, nil
}

// progress is nil when there is nothing to do. Without a run it follows from what is left, so it is right after a restart too.
func (st *state) progress() *Progress {
	switch {
	case st.Processing && st.Phase != nil:
		p := &Progress{Phase: *st.Phase, MonthsLeft: st.MonthsLeft}
		if p.Phase == rebuilding {
			p.Month = day(st.Month)
		}
		return p
	case st.FullBuildRequested:
		return &Progress{Phase: planning, MonthsLeft: st.MonthsLeft}
	case st.MonthsLeft > 0:
		return &Progress{Phase: rebuilding, MonthsLeft: st.MonthsLeft, Month: day(st.Month)}
	case st.SumsOutdated:
		return &Progress{Phase: updatingMap}
	}
	return nil
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	return new(t.UTC())
}

func day(t *time.Time) *string {
	if t == nil {
		return nil
	}
	return new(t.Format(time.DateOnly))
}

// Enable switches coverage on or off. Changes of the points are tracked while it is off, so switching it on again only makes what has changed.
func (s *Service) Enable(ctx context.Context, userID uuid.UUID, on bool) error {
	err := pg.InTx(ctx, s.db, func(tx pg.DB) error {
		db := store{tx, userID}
		if err := db.enable(ctx, on); err != nil || !on {
			return err
		}
		return db.requestFullBuild(ctx, true)
	})
	if err != nil || !on {
		return err
	}
	return s.start(ctx, userID)
}

// Recalculate makes everything again.
func (s *Service) Recalculate(ctx context.Context, userID uuid.UUID) error {
	if err := (store{s.db, userID}).requestFullBuild(ctx, false); err != nil {
		return err
	}
	return s.start(ctx, userID)
}

// PointsChanged starts a run after a change of points, whose months are marked already. It returns false when the user has no coverage.
func (s *Service) PointsChanged(ctx context.Context, userID uuid.UUID) (bool, error) {
	on, err := store{s.db, userID}.enabled(ctx)
	if err != nil || !on {
		return false, err
	}
	return true, s.start(ctx, userID)
}

// Recover ends the runs that were going on when the server stopped. The regular job continues them.
func (s *Service) Recover(ctx context.Context) error {
	runs, err := endAll(ctx, s.db)
	if runs > 0 {
		slog.Warn("coverage runs were interrupted", "users", runs)
	}
	return err
}

// WaitFor lets the regular job leave out users for whom points are being imported: the import starts a run at its end.
func (s *Service) WaitFor(importing func(userID uuid.UUID) bool) { s.waits = importing }

// UpdateAll is the regular job, which adds the new points of everybody.
func (s *Service) UpdateAll(ctx context.Context) (err error) {
	defer func(begun time.Time) {
		s.metrics.Since("geopulse_coverage_job_duration_seconds", begun, "component", "coverage", "trigger", "scheduled", "mode", "incremental", "result", metrics.Result(err))
	}(time.Now())
	users, err := pending(ctx, s.db)
	if err != nil {
		return err
	}
	var all sync.WaitGroup
	limit := make(chan struct{}, cap(s.runs.slots)) // the others are not shown as waiting
	for _, id := range users {
		if s.waits != nil && s.waits(id) {
			continue
		}
		select {
		case limit <- struct{}{}:
		case <-ctx.Done():
			all.Wait()
			return ctx.Err()
		}
		all.Go(func() {
			defer func() { <-limit }()
			token, err := store{s.db, id}.begin(ctx)
			if err != nil {
				slog.Error("coverage run not started", "user", id, "error", err)
			} else if token != nil {
				s.process(ctx, id, *token)
			}
		})
	}
	all.Wait()
	return nil
}

var (
	errDisabled   = problem.Forbidden("COVERAGE_DISABLED", "Coverage is not enabled for this user")
	errRebuilding = problem.Conflict("COVERAGE_REBUILDING", "Coverage is being rebuilt")
)

// open returns the store of a user who has coverage.
func (s *Service) open(ctx context.Context, userID uuid.UUID) (store, error) {
	db := store{s.db, userID}
	on, err := db.enabled(ctx)
	if err == nil && !on {
		err = errDisabled
	}
	return db, err
}

//openapi:schema CoverageSummary
type Summary struct {
	Grid  int     `json:"gridMeters"`
	Cells int64   `json:"totalCells"`
	Area  float64 `json:"areaSquareKm"`
}

func (db store) summary(ctx context.Context, grid int) (*Summary, error) {
	st, err := db.state(ctx)
	if err != nil {
		return nil, err
	}
	if st == nil || st.SumsOutdated || st.FullBuildRequested {
		return nil, errRebuilding
	}
	count, err := db.countCells(ctx, grid)
	return &Summary{grid, count, float64(count) * float64(grid) * float64(grid) / 1e6}, err
}

const (
	halfWorld     = 20037508.342789244 // meters from the middle of a web map to its edge
	maxZoom       = 24
	maxCells      = 12_000 // of a view
	maxCellsAside = 512    // of a tile: half a pixel for each
)

// tileBox are the cells a tile of the map touches, or an error when they would be too small to see.
func tileBox(z int, x, y int64, grid int) (box, error) {
	invalid := func(detail string, values ...any) (box, error) {
		return box{}, problem.BadRequest("INVALID_COVERAGE_TILE", fmt.Sprintf(detail, values...))
	}
	if z < 0 || z > maxZoom {
		return invalid("Tile zoom must be between 0 and %d", maxZoom)
	}
	tiles := int64(1) << z
	if x < 0 || x >= tiles || y < 0 || y >= tiles {
		return invalid("Tile x and y must be between 0 and %d at zoom %d", tiles-1, z)
	}
	size, side := float64(grid), 2*halfWorld/float64(tiles)
	if side/size > maxCellsAside && grid != grids[len(grids)-1] {
		return invalid("Grid %d m is too fine for zoom %d", grid, z)
	}
	// The conversions keep the compiler from multiplying and adding in one step, which it does on ARM only. Without that, all processors and the Java backend
	// round alike; a tile that ends at 0 may then have a row of cells more, which nobody sees.
	west, north := -halfWorld+float64(float64(x)*side), halfWorld-float64(float64(y)*side)
	return box{grid, floor(west / size), ceil((west+side)/size) - 1, floor((north - side) / size), ceil(north/size) - 1}, nil
}

// viewBox are the cells between two corners in degrees.
func viewBox(west, south, east, north float64, grid int) box {
	meters := func(longitude float64) float64 { return longitude * halfWorld / 180 }
	up := func(latitude float64) float64 {
		latitude = max(-89.9, min(latitude, 89.9)) // the poles are infinitely far away
		return math.Log(math.Tan((90+latitude)*math.Pi/360)) * halfWorld / math.Pi
	}
	size := float64(grid)
	return box{grid, floor(meters(west) / size), floor(meters(east) / size), floor(up(south) / size), floor(up(north) / size)}
}

func floor(v float64) int64 { return int64(math.Floor(v)) }
func ceil(v float64) int64  { return int64(math.Ceil(v)) }

// Measure lets this package count and measure its work.
func (s *Service) Measure(m *metrics.Registry) { s.metrics = m }
