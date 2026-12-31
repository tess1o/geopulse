package label

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

const (
	columns = `id, user_id, name, start_time, end_time, source, is_active, color, show_as_preset, created_at, updated_at`
	ofUser  = `SELECT ` + columns + ` FROM timeline_labels WHERE user_id = @user `
)

func (s store) all(ctx context.Context, userID uuid.UUID) ([]Label, error) {
	return pg.List[Label](ctx, s.db, ofUser+`ORDER BY start_time DESC, id`, pg.Args{"user": userID})
}

// overlapping returns the labels that share at least a moment with a period, except one.
func (s store) overlapping(ctx context.Context, userID uuid.UUID, from, to time.Time, except *int64) ([]Label, error) {
	return pg.List[Label](ctx, s.db, ofUser+`AND start_time <= @to AND end_time >= @from AND id IS DISTINCT FROM @except ORDER BY start_time, id`,
		pg.Args{"user": userID, "from": from, "to": to, "except": except})
}

// active returns nil when OwnTracks does not record a label now.
func (s store) active(ctx context.Context, userID uuid.UUID) (*Label, error) {
	return pg.One[Label](ctx, s.db, ofUser+`AND is_active LIMIT 1`, pg.Args{"user": userID})
}

func (s store) lock(ctx context.Context, userID uuid.UUID, id int64) (*Label, error) {
	return pg.One[Label](ctx, s.db, ofUser+`AND id = @id FOR UPDATE`, pg.Args{"user": userID, "id": id})
}

func (s store) insert(ctx context.Context, userID uuid.UUID, v Values) (*Label, error) {
	return pg.One[Label](ctx, s.db, `
		INSERT INTO timeline_labels (user_id, name, start_time, end_time, source, is_active, color, show_as_preset)
		VALUES (@user, @name, @start, @end, 'manual', false, @color, coalesce(@preset, true)) RETURNING `+columns,
		pg.Args{"user": userID, "name": v.Name, "start": v.Start, "end": v.End, "color": v.Color, "preset": v.ShowAsPreset})
}

func (s store) update(ctx context.Context, id int64, v Values) (*Label, error) {
	return pg.One[Label](ctx, s.db, `
		UPDATE timeline_labels SET name = @name, start_time = @start, end_time = @end, color = @color, show_as_preset = coalesce(@preset, show_as_preset),
			updated_at = now() WHERE id = @id RETURNING `+columns,
		pg.Args{"id": id, "name": v.Name, "start": v.Start, "end": v.End, "color": v.Color, "preset": v.ShowAsPreset})
}

// delete leaves a trip that was made from the label as it is.
func (s store) delete(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM timeline_labels WHERE id = @id`, pg.Args{"id": id})
	return err
}

// record begins a label without an end, for OwnTracks.
func (s store) record(ctx context.Context, userID uuid.UUID, name string, start time.Time) error {
	_, err := s.db.Exec(ctx, `INSERT INTO timeline_labels (user_id, name, start_time, source, is_active, show_as_preset) VALUES (@user, @name, @start, 'owntracks', true, true)`,
		pg.Args{"user": userID, "name": name, "start": start})
	return err
}

func (s store) end(ctx context.Context, id int64, at time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE timeline_labels SET end_time = @at, is_active = false, updated_at = now() WHERE id = @id`, pg.Args{"id": id, "at": at})
	return err
}

func (s store) insertForTrip(ctx context.Context, userID uuid.UUID, name string, start, end time.Time, color *string) (id int64, err error) {
	err = s.db.QueryRow(ctx, `
		INSERT INTO timeline_labels (user_id, name, start_time, end_time, source, is_active, color, show_as_preset)
		VALUES (@user, @name, @start, @end, 'trip', false, @color, true) RETURNING id`,
		pg.Args{"user": userID, "name": name, "start": start, "end": end, "color": color}).Scan(&id)
	return id, err
}

// followTrip returns false when OwnTracks is recording the label.
func (s store) followTrip(ctx context.Context, id int64, name string, start, end time.Time, color *string) (bool, error) {
	changed, err := s.db.Exec(ctx, `
		UPDATE timeline_labels SET name = @name, start_time = @start, end_time = @end, color = @color, updated_at = now()
		WHERE id = @id AND NOT (coalesce(is_active, false) AND lower(coalesce(source, '')) = 'owntracks')`,
		pg.Args{"id": id, "name": name, "start": start, "end": end, "color": color})
	return changed.RowsAffected() > 0, err
}
