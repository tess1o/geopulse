package generation

import (
	"context"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const (
	storedStays = `SELECT s.timestamp AS start, s.timestamp + s.stay_duration * interval '1 second' AS "end",
		s.explanation->'start' AS start_reason, s.explanation->'end' AS end_reason FROM timeline_stays s WHERE s.user_id = @user`

	// untouched selects stays as they were detected. A rebuild cannot start at a stay that comes from an edit: what the
	// edit was made on would be outside of it.
	untouched = ` AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.user_id = @user AND e.status = 'ACTIVE'
		AND e.anchor_start < s.timestamp + s.stay_duration * interval '1 second' AND e.anchor_end >= s.timestamp)`
)

func (t *Session) stayBefore(ctx context.Context, before Micros, filter string) (*storedStay, error) {
	return pg.One[storedStay](ctx, t.Tx, storedStays+filter+` AND s.timestamp < @before ORDER BY s.timestamp DESC LIMIT 1`,
		pg.Args{"user": t.UserID, "before": before.Time()})
}

// untouchedStaysFrom returns the next two stays that no edit touches, or fewer at the end of the timeline.
func (t *Session) untouchedStaysFrom(ctx context.Context, from Micros) ([]storedStay, error) {
	return pg.List[storedStay](ctx, t.Tx, storedStays+untouched+` AND s.timestamp >= @from ORDER BY s.timestamp LIMIT 2`,
		pg.Args{"user": t.UserID, "from": from.Time()})
}

// tripStart is how a stored trip begins.
type tripStart struct {
	Start  Micros
	Reason *storedReason
}

// tripBetween returns the first trip that begins between two moments, or nil.
func (t *Session) tripBetween(ctx context.Context, after, before Micros) (*tripStart, error) {
	return pg.One[tripStart](ctx, t.Tx, `
		SELECT timestamp AS start, explanation->'start' AS reason FROM timeline_trips
		WHERE user_id = @user AND timestamp > @after AND timestamp < @before ORDER BY timestamp LIMIT 1`,
		pg.Args{"user": t.UserID, "after": after.Time(), "before": before.Time()})
}
