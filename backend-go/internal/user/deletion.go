package user

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
)

// Deletion is the state of an account that is being deleted, which takes a while with many GPS points.
type Deletion struct {
	UserID           uuid.UUID
	UserEmail        string
	RequestedBy      *uuid.UUID
	RequestedAt      time.Time
	Status           string  // see below
	Phase            *string // the name of the step that comes next, or nil before the first
	DeletedGpsPoints int64
	Attempts         int
	LastError        *string
	CompletedAt      *time.Time
	Revision         int64 // grows with every change
}

const (
	queued    = "QUEUED"
	running   = "RUNNING"
	failed    = "FAILED" // given up until an administrator tries it again
	completed = "COMPLETED"
)

func (d *Deletion) pending() bool { return d != nil && d.Status != completed }

// Stage tells administrators what is being done.
func (d *Deletion) Stage() string {
	if d.Phase == nil {
		return "WAITING" // until no job works on the timeline of the user
	}
	if i := d.step(); i >= 0 {
		return steps[i].stage
	}
	return "FINALIZING"
}

func (d *Deletion) step() int {
	return slices.IndexFunc(steps, func(s step) bool { return s.name == *d.Phase })
}

// step deletes the rows of a user in one table, many times a part of them. Its name is in the database.
type step struct{ name, stage, table, user, key string }

var steps = []step{
	{"TIMELINE_PATH_MATCHES", "TIMELINE", "timeline_trip_path_matches", "user_id", "id"},
	{"TIMELINE_NOTES", "TIMELINE", "timeline_notes", "user_id", "id"},
	{"TRIPS", "TIMELINE", "trips", "user_id", "id"},
	{"TIMELINE_LABELS", "TIMELINE", "timeline_labels", "user_id", "id"},
	{"TIMELINE_EDITS", "TIMELINE", "timeline_edits", "user_id", "id"},
	{"TIMELINE_TRIPS", "TIMELINE", "timeline_trips", "user_id", "id"},
	{"TIMELINE_STAYS", "TIMELINE", "timeline_stays", "user_id", "id"},
	{"TIMELINE_DATA_GAPS", "TIMELINE", "timeline_data_gaps", "user_id", "id"},
	{"GEOFENCE_EVENTS_OWNED", "LOCATION_DATA", "geofence_events", "owner_user_id", "id"},
	{"GEOFENCE_EVENTS_AS_SUBJECT", "LOCATION_DATA", "geofence_events", "subject_user_id", "id"},
	{"WEATHER_SAMPLES", "LOCATION_DATA", "weather_samples", "user_id", "id"},
	{"WEATHER_SAMPLE_TARGETS", "LOCATION_DATA", "weather_sample_targets", "user_id", "id"},
	{"COVERAGE_TILE_MONTHS", "LOCATION_DATA", "coverage_tile_months", "user_id", "ctid"},
	{"COVERAGE_TILES", "LOCATION_DATA", "coverage_tiles", "user_id", "ctid"},
	{"REVERSE_GEOCODING", "LOCATION_DATA", "reverse_geocoding_location", "user_id", "id"},
	{points, "GPS_POINTS", "gps_points", "user_id", "id"},
}

const (
	points   = "GPS_POINTS"
	finalize = "FINALIZE" // comes after the steps
)

// Deleter carries out deletions that were asked for. The rows of a user go in many small transactions, so that nothing is
// locked for long and a restart loses little.
type Deleter struct {
	db *pg.Pool

	Batch        int // rows at a time
	MostAttempts int
	Retry        time.Duration // before the second attempt; later ones wait longer
	Busy         time.Duration // before looking again whether the timeline of the user is free
}

func NewDeleter(db *pg.Pool) *Deleter {
	return &Deleter{db: db, Batch: 50_000, MostAttempts: 5, Retry: time.Minute, Busy: 5 * time.Second}
}

// Run works until nothing is due.
func (w *Deleter) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		if worked, err := w.Step(ctx); err != nil || !worked {
			return err
		}
	}
	return ctx.Err()
}

// Step does one piece of work for the deletion that has waited longest. It returns false when none is due, or another
// backend works on it.
func (w *Deleter) Step(ctx context.Context) (worked bool, err error) {
	var id uuid.UUID
	var revision int64
	err = pg.InTx(ctx, w.db, func(tx pg.DB) error {
		d, err := store{tx}.claimDeletion(ctx)
		if err != nil || d == nil {
			return err
		}
		worked, id, revision = true, d.UserID, d.Revision
		return w.work(ctx, store{tx}, d)
	})
	if err == nil || !worked || ctx.Err() != nil {
		return worked, err
	}
	return true, w.fail(ctx, id, revision, err)
}

func (w *Deleter) work(ctx context.Context, st store, d *Deletion) error {
	switch {
	case d.Phase == nil:
		return w.begin(ctx, st, d)
	case *d.Phase == finalize:
		return finish(ctx, st, d)
	}
	i := d.step()
	if i < 0 {
		return problem.Internal("INTERNAL_ERROR", "unknown phase "+*d.Phase)
	}
	n, err := st.deleteRows(ctx, steps[i], d.UserID, w.Batch)
	if err != nil {
		return err
	}
	if steps[i].name == points {
		d.DeletedGpsPoints += n
	}
	if n == 0 {
		if d.Phase = new(finalize); i+1 < len(steps) {
			d.Phase = new(steps[i+1].name)
		}
	}
	d.Attempts, d.LastError = 0, nil
	return st.saveDeletion(ctx, d, 0)
}

// begin locks the user out of everything that still runs. A job of the timeline holds the row of the user, and is waited for.
func (w *Deleter) begin(ctx context.Context, st store, d *Deletion) error {
	free, exists, err := st.tryLockUser(ctx, d.UserID)
	switch {
	case err != nil:
		return err
	case !exists:
		return complete(ctx, st, d)
	case !free:
		return st.saveDeletion(ctx, d, w.Busy)
	}
	if err := st.stopWorkFor(ctx, d.UserID); err != nil {
		return err
	}
	slog.Info("deleting the data of a user", "user", d.UserID)
	d.Status, d.Phase = running, new(steps[0].name)
	return st.saveDeletion(ctx, d, 0)
}

// finish deletes what has come in since the steps, everything small, and the user.
func finish(ctx context.Context, st store, d *Deletion) error {
	if err := st.lockUser(ctx, d.UserID); err != nil {
		return err
	}
	for _, s := range steps {
		n, err := st.deleteRows(ctx, s, d.UserID, 0)
		if err != nil {
			return err
		}
		if s.name == points {
			d.DeletedGpsPoints += n
		}
	}
	if err := st.deleteUser(ctx, d.UserID); err != nil {
		return err
	}
	return complete(ctx, st, d)
}

func complete(ctx context.Context, st store, d *Deletion) error {
	d.Status, d.Phase, d.CompletedAt, d.Attempts, d.LastError = completed, new(finalize), new(time.Now().UTC()), 0, nil
	if err := st.saveDeletion(ctx, d, 0); err != nil {
		return err
	}
	by := d.RequestedBy
	if by != nil {
		if u, err := st.byID(ctx, *by); err != nil {
			return err
		} else if u == nil {
			by = nil
		}
	}
	slog.Info("deleted a user", "user", d.UserID, "points", d.DeletedGpsPoints)
	return audit.Log(ctx, st.db, audit.Entry{Admin: by, Action: "USER_DELETED", Target: "USER", TargetID: d.UserID.String(),
		Details: map[string]any{"email": d.UserEmail, "deletedGpsPoints": d.DeletedGpsPoints}})
}

// fail notes that a step did not work, unless somebody has worked on the deletion since.
func (w *Deleter) fail(ctx context.Context, id uuid.UUID, revision int64, cause error) error {
	return pg.InTx(ctx, w.db, func(tx pg.DB) error {
		d, err := store{tx}.lockDeletion(ctx, id)
		if err != nil || d == nil || d.Revision != revision || d.Status != queued && d.Status != running {
			return err
		}
		text := strings.ToValidUTF8(cause.Error(), "")
		d.Attempts, d.LastError = d.Attempts+1, new(text[:min(len(text), 2000)])
		if d.Attempts >= w.MostAttempts {
			d.Status = failed
			slog.Error("the deletion of a user is given up; an administrator can try it again", "user", id, "error", cause)
		} else {
			slog.Warn("a step of the deletion of a user failed, trying again later", "user", id, "attempt", d.Attempts, "error", cause)
		}
		return store{tx}.saveDeletion(ctx, d, time.Duration(d.Attempts)*w.Retry)
	})
}
