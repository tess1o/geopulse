package generation

import (
	"context"
	"fmt"
	"slices"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/overlap"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// storedEvents reads stays, trips and gaps with the same columns. Each has its own condition, because the columns the
// indexes are on have different names.
const storedEvents = `
	SELECT * FROM (
		(SELECT 0 AS kind, id, timestamp AS start, timestamp + stay_duration * interval '1 second' AS "end",
			st_y(location) AS lat, st_x(location) AS lon, 0::float8 AS end_lat, 0::float8 AS end_lon, 0::float8 AS distance, location_name AS name,
			coalesce(visit_name, '') AS visit_name, coalesce(favorite_id, 0) AS favorite, coalesce(geocoding_id, 0) AS geocoding,
			'' AS type, false AS manual, NULL::jsonb AS route
		FROM timeline_stays WHERE user_id = @user AND %s)
		UNION ALL
		(SELECT 1, id, timestamp, timestamp + trip_duration * interval '1 second', st_y(start_point), st_x(start_point), st_y(end_point),
			st_x(end_point), distance_meters, '', '', 0, 0, coalesce(movement_type, 'UNKNOWN'), movement_type_source = 'MANUAL', manual_route
		FROM timeline_trips WHERE user_id = @user AND %s)
		UNION ALL
		(SELECT 2, id, start_time, end_time, 0, 0, 0, 0, 0, '', '', 0, 0, '', false, NULL
		FROM timeline_data_gaps WHERE user_id = @user AND %s)) e
	ORDER BY start, "end", kind`

func (t *Session) loadEvents(ctx context.Context, stays, trips, gaps string, args pg.Args) ([]*Event, error) {
	args["user"] = t.UserID
	rows, err := t.Tx.Query(ctx, fmt.Sprintf(storedEvents, stays, trips, gaps), args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Event, error) {
		e, kind, m, kindOfTrip := &Event{}, 0, Manual{}, ""
		err := row.Scan(&kind, &e.ID, &e.Start, &e.End, &e.Lat, &e.Lon, &e.EndLat, &e.EndLon, &e.Distance, &e.Place.Name, &m.VisitName,
			&e.Place.FavoriteID, &e.Place.GeocodingID, &kindOfTrip, &m.Type, &m.Route)
		e.Kind, e.Type = Kind(kind), TripType(kindOfTrip)
		if m.VisitName != "" || m.Type || m.Route != nil {
			e.Manual = &m
		}
		return e, err
	})
}

// Events returns the stored events that share some time with a period. A trip without duration and a data gap also count
// when they only touch it.
func (t *Session) Events(ctx context.Context, from, to Micros) ([]*Event, error) {
	return t.loadEvents(ctx,
		`timestamp >= `+overlap.EarliestStay+` AND timestamp < @to AND timestamp + stay_duration * interval '1 second' > @from`,
		`timestamp >= `+overlap.EarliestTrip+` AND (timestamp < @to AND (timestamp + trip_duration * interval '1 second' > @from OR trip_duration = 0 AND timestamp = @from) AND @from < @to
			OR @from = @to AND timestamp = @from AND trip_duration = 0)`,
		`start_time >= `+overlap.EarliestGap+` AND start_time <= @to AND end_time >= @from`, pg.Args{"from": from.Time(), "to": to.Time()})
}

func (t *Session) eventsStarting(ctx context.Context, from, to Micros) ([]*Event, error) {
	return t.loadEvents(ctx, `timestamp >= @from AND timestamp < @to`, `timestamp >= @from AND timestamp < @to`,
		`start_time >= @from AND start_time < @to`, pg.Args{"from": from.Time(), "to": to.Time()})
}

// Neighbors returns up to n events that end before a period and as many that start after it.
func (t *Session) Neighbors(ctx context.Context, from, to Micros, n int) ([]*Event, error) {
	before, err := t.loadEvents(ctx, `timestamp < @from ORDER BY timestamp DESC LIMIT @n`, `timestamp < @from ORDER BY timestamp DESC LIMIT @n`,
		`start_time < @from ORDER BY start_time DESC LIMIT @n`, pg.Args{"from": from.Time(), "n": n})
	if err != nil {
		return nil, err
	}
	after, err := t.loadEvents(ctx, `timestamp >= @to ORDER BY timestamp LIMIT @n`, `timestamp >= @to ORDER BY timestamp LIMIT @n`,
		`start_time >= @to ORDER BY start_time LIMIT @n`, pg.Args{"to": to.Time(), "n": n})
	if err != nil {
		return nil, err
	}
	before = keep(before, func(e *Event) bool { return e.End <= from })
	after = keep(after, func(e *Event) bool { return e.Start != from || e.End != to })
	return slices.Concat(before[max(0, len(before)-n):], after[:min(n, len(after))]), nil
}

// saveEffects stores which rows the edits made or changed, for the history and for finding what depends on an edit. An
// edit without effect keeps its old rows if it reaches back before the rebuilt period.
func saveEffects(ctx context.Context, tx pg.DB, userID uuid.UUID, folded *Folded, from Micros) error {
	var applied, unapplied, edits, starts, ends []int64
	var kinds []string
	for _, effect := range folded.Applied {
		applied = append(applied, effect.Edit.ID)
		for _, e := range effect.Events {
			edits, kinds = append(edits, effect.Edit.ID), append(kinds, e.Kind.String())
			starts, ends = append(starts, int64(e.Start)), append(ends, int64(e.End))
		}
	}
	for _, e := range folded.Unapplied {
		if e.AffectedFrom >= from {
			unapplied = append(unapplied, e.ID)
		}
	}
	if len(applied)+len(unapplied) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM timeline_correction_effects WHERE correction_id = ANY(@edits)`,
			pg.Args{"edits": slices.Concat(applied, unapplied)}); err != nil {
			return err
		}
	}
	if len(edits) > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO timeline_correction_effects (correction_id, target_type, target_id, applied_at)
			SELECT edit, kind, target, now() FROM (
				SELECT e.*, CASE kind
					WHEN 'STAY' THEN (SELECT id FROM timeline_stays WHERE user_id = @user AND timestamp = start AND stay_duration = seconds ORDER BY id LIMIT 1)
					WHEN 'TRIP' THEN (SELECT id FROM timeline_trips WHERE user_id = @user AND timestamp = start AND trip_duration = seconds ORDER BY id LIMIT 1)
					ELSE (SELECT id FROM timeline_data_gaps WHERE user_id = @user AND start_time = start AND end_time = stop ORDER BY id LIMIT 1) END AS target
				FROM (SELECT edit, kind, 'epoch'::timestamptz + a * interval '1 microsecond' AS start, 'epoch'::timestamptz + b * interval '1 microsecond' AS stop,
						(b - a) / 1000000 AS seconds, ord
					FROM unnest(@edits::int8[], @kinds::text[], @starts::int8[], @ends::int8[]) WITH ORDINALITY AS u(edit, kind, a, b, ord)) e) found
			WHERE target IS NOT NULL ORDER BY ord ON CONFLICT DO NOTHING`,
			pg.Args{"user": userID, "edits": edits, "kinds": kinds, "starts": starts, "ends": ends}); err != nil {
			return err
		}
	}
	// Rows of the rebuilt period have new IDs, also for edits this rebuild did not look at
	_, err := tx.Exec(ctx, `
		DELETE FROM timeline_correction_effects c USING timeline_edits e
		WHERE e.id = c.correction_id AND e.user_id = @user AND CASE c.target_type
			WHEN 'STAY' THEN NOT EXISTS (SELECT 1 FROM timeline_stays WHERE id = c.target_id)
			WHEN 'TRIP' THEN NOT EXISTS (SELECT 1 FROM timeline_trips WHERE id = c.target_id)
			ELSE NOT EXISTS (SELECT 1 FROM timeline_data_gaps WHERE id = c.target_id) END`, pg.Args{"user": userID})
	return err
}
