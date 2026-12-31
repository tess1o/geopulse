package trip

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const selectStops = `
	SELECT id, trip_id, title, notes, latitude, longitude, planned_day::text AS planned_day, priority, travel_mode, order_index, is_visited, visit_confidence, visit_source,
		visited_at, manual_override_state AS override_state, created_at, updated_at
	FROM trip_plan_items WHERE trip_id = @trip`

// stops returns the plan in its order: by day, those without a day last.
func (s store) stops(ctx context.Context, tripID int64) ([]Stop, error) {
	return pg.List[Stop](ctx, s.db, selectStops+` ORDER BY planned_day NULLS LAST, order_index, created_at, id`, pg.Args{"trip": tripID})
}

func (s store) stop(ctx context.Context, tripID, id int64) (*Stop, error) {
	return pg.One[Stop](ctx, s.db, selectStops+` AND id = @id`, pg.Args{"trip": tripID, "id": id})
}

func (v *StopValues) args(tripID int64) pg.Args {
	return pg.Args{"trip": tripID, "title": v.Title, "notes": v.Notes, "lat": v.Latitude, "lon": v.Longitude, "day": v.Day, "priority": v.Priority, "mode": v.Mode, "order": v.Order}
}

const nextOrder = `(SELECT coalesce(max(order_index) + 1, 0) FROM trip_plan_items WHERE trip_id = @trip)`

func (s store) insertStop(ctx context.Context, tripID int64, v StopValues) (id int64, err error) {
	err = s.db.QueryRow(ctx, `INSERT INTO trip_plan_items (trip_id, title, notes, latitude, longitude, planned_day, priority, travel_mode, order_index)
		VALUES (@trip, @title, @notes, @lat, @lon, @day::text::date, coalesce(nullif(@priority, ''), 'OPTIONAL'), @mode, coalesce(@order::int, `+nextOrder+`)) RETURNING id`,
		v.args(tripID)).Scan(&id)
	return id, err
}

// updateStop moves a stop to the end when it gets another day without a position.
func (s store) updateStop(ctx context.Context, tripID, id int64, v StopValues) (found bool, err error) {
	args := v.args(tripID)
	args["id"] = id
	done, err := s.db.Exec(ctx, `
		UPDATE trip_plan_items SET title = @title, notes = @notes, latitude = @lat, longitude = @lon, planned_day = @day::text::date,
			priority = coalesce(nullif(@priority, ''), priority), travel_mode = @mode, updated_at = now(),
			order_index = coalesce(@order::int, CASE WHEN planned_day IS DISTINCT FROM @day::text::date THEN `+nextOrder+` ELSE order_index END)
		WHERE trip_id = @trip AND id = @id`, args)
	return done.RowsAffected() > 0, err
}

func (s store) deleteStop(ctx context.Context, tripID, id int64) (found bool, err error) {
	done, err := s.db.Exec(ctx, `DELETE FROM trip_plan_items WHERE trip_id = @trip AND id = @id`, pg.Args{"trip": tripID, "id": id})
	return done.RowsAffected() > 0, err
}

func (s store) reorder(ctx context.Context, tripID int64, order []StopOrder) error {
	ids, days := make([]int64, len(order)), make([]*Day, len(order))
	for i, o := range order {
		ids[i], days[i] = o.ID, o.Day
	}
	_, err := s.db.Exec(ctx, `
		UPDATE trip_plan_items i SET order_index = o.position - 1, planned_day = o.day::date, updated_at = now()
		FROM unnest(@ids::bigint[], @days::text[]) WITH ORDINALITY AS o(id, day, position)
		WHERE i.id = o.id AND i.trip_id = @trip AND (i.order_index, i.planned_day) IS DISTINCT FROM (o.position - 1, o.day::date)`,
		pg.Args{"trip": tripID, "ids": ids, "days": days})
	return err
}

// override stores what the user has decided about a visit. Without a state it is open again.
func (s store) override(ctx context.Context, tripID, id int64, state, source *string, visitedAt *time.Time) (found bool, err error) {
	done, err := s.db.Exec(ctx, `
		UPDATE trip_plan_items SET is_visited = coalesce(@state = 'CONFIRMED', false), visit_source = @source, manual_override_state = @state, visited_at = @at,
			visit_confidence = CASE WHEN @state = 'CONFIRMED' THEN visit_confidence END, updated_at = now()
		WHERE trip_id = @trip AND id = @id`, pg.Args{"trip": tripID, "id": id, "state": state, "source": source, "at": visitedAt})
	return done.RowsAffected() > 0, err
}

// openStop is a stop that can be matched with a stay: it has a position, its trip has dates, and the user has not decided about it.
type openStop struct {
	ID                  int64
	Title               string
	Latitude, Longitude float64
}

// openStops returns those of one trip, or of all trips of the owner.
func (s store) openStops(ctx context.Context, owner uuid.UUID, tripID *int64) ([]openStop, error) {
	return pg.List[openStop](ctx, s.db, `
		SELECT i.id, i.title, i.latitude, i.longitude FROM trip_plan_items i JOIN trips t ON t.id = i.trip_id
		WHERE t.user_id = @owner AND (@trip::bigint IS NULL OR t.id = @trip) AND t.status <> 'UNPLANNED' AND t.start_time IS NOT NULL
			AND i.latitude IS NOT NULL AND i.longitude IS NOT NULL AND i.manual_override_state IS NULL
		ORDER BY i.id FOR NO KEY UPDATE OF i`, pg.Args{"owner": owner, "trip": tripID})
}

type stay struct {
	ID                  int64
	Start               time.Time
	Duration            int64
	Name                string
	Latitude, Longitude float64
}

// staysNear returns the stays during the trip of each stop that are not farther away, or only a little. They cannot be deleted until the transaction ends.
func (s store) staysNear(ctx context.Context, owner uuid.UUID, stops []openStop, meters float64) (map[int64][]stay, error) {
	ids := make([]int64, len(stops))
	for i, stop := range stops {
		ids[i] = stop.ID
	}
	const start, end = `s.timestamp`, `s.timestamp + s.stay_duration * interval '1 second'`
	rows, err := s.db.Query(ctx, `
		SELECT i.id, s.id, s.timestamp, s.stay_duration, s.location_name, st_y(s.location), st_x(s.location)
		FROM trip_plan_items i
		JOIN trips t ON t.id = i.trip_id
		JOIN timeline_stays s ON s.user_id = @owner AND (`+start+` BETWEEN t.start_time AND t.end_time OR `+start+` < t.start_time AND `+end+` > t.start_time)
			AND st_dwithin(s.location::geography, st_setsrid(st_makepoint(i.longitude, i.latitude), 4326)::geography, @meters * 1.01 + 1)
		WHERE i.id = ANY(@ids) ORDER BY i.id, s.timestamp, s.id FOR KEY SHARE OF s SKIP LOCKED`, pg.Args{"owner": owner, "ids": ids, "meters": meters})
	if err != nil {
		return nil, err
	}
	near := map[int64][]stay{}
	var stop int64
	var f stay
	_, err = pgx.ForEachRow(rows, []any{&stop, &f.ID, &f.Start, &f.Duration, &f.Name, &f.Latitude, &f.Longitude}, func() error {
		near[stop] = append(near[stop], f)
		return nil
	})
	return near, err
}

// saveMatches replaces what was found before. A stop that was visited for sure is marked, and stays so.
func (s store) saveMatches(ctx context.Context, matches []match) error {
	n := len(matches)
	stops, stays, durations := make([]int64, n), make([]*int64, n), make([]*int64, n)
	distances, confidences, decisions, times := make([]*float64, n), make([]float64, n), make([]string, n), make([]*time.Time, n)
	for i, m := range matches {
		stops[i], confidences[i], decisions[i] = m.stop, m.confidence, m.decision
		if m.stay != nil {
			stays[i], durations[i], distances[i], times[i] = &m.stay.ID, &m.stay.Duration, &matches[i].distance, &m.stay.Start
		}
	}
	args := pg.Args{"stops": stops, "stays": stays, "durations": durations, "distances": distances, "confidences": confidences, "decisions": decisions, "times": times}
	for _, statement := range []string{
		`DELETE FROM trip_place_visit_match WHERE plan_item_id = ANY(@stops)`,
		`INSERT INTO trip_place_visit_match (trip_id, plan_item_id, stay_id, distance_meters, dwell_seconds, confidence, decision)
			SELECT i.trip_id, i.id, m.stay, m.distance, m.duration, m.confidence, m.decision
			FROM unnest(@stops::bigint[], @stays::bigint[], @distances::float8[], @durations::bigint[], @confidences::float8[], @decisions::text[])
				AS m(stop, stay, distance, duration, confidence, decision)
			JOIN trip_plan_items i ON i.id = m.stop`,
		`UPDATE trip_plan_items i SET is_visited = true, visit_source = 'AUTO', visit_confidence = m.confidence, visited_at = m.time, updated_at = now()
			FROM unnest(@stops::bigint[], @confidences::float8[], @decisions::text[], @times::timestamptz[]) AS m(stop, confidence, decision, time)
			WHERE i.id = m.stop AND m.decision = '` + autoMatched + `' AND i.visit_source IS DISTINCT FROM 'MANUAL'
				AND (i.is_visited, i.visit_source, i.visit_confidence, i.visited_at) IS DISTINCT FROM (true, 'AUTO', m.confidence, m.time)`,
	} {
		if _, err := s.db.Exec(ctx, statement, args); err != nil {
			return err
		}
	}
	return nil
}

// foundMatch is a stop with the latest match that is stored for it.
type foundMatch struct {
	Suggestion
	HasPosition    bool
	Decided        bool // by the user
	VisitedByMatch bool
}

func (s store) matches(ctx context.Context, tripID int64) ([]foundMatch, error) {
	return pg.List[foundMatch](ctx, s.db, `
		SELECT i.id AS plan_item_id, i.title AS plan_item_title, s.id AS matched_stay_id, s.location_name AS matched_location_name, s.timestamp AS matched_stay_start,
			m.dwell_seconds AS matched_stay_duration, m.distance_meters, m.confidence, coalesce(m.decision, '') AS decision, false AS applied, NULL AS reason,
			i.latitude IS NOT NULL AND i.longitude IS NOT NULL AS has_position, i.manual_override_state IS NOT NULL AS decided,
			i.is_visited AND coalesce(i.visit_source = 'AUTO', false) AS visited_by_match
		FROM trip_plan_items i
		LEFT JOIN LATERAL (SELECT * FROM trip_place_visit_match m WHERE m.trip_id = i.trip_id AND m.plan_item_id = i.id ORDER BY m.created_at DESC, m.id DESC LIMIT 1) m ON true
		LEFT JOIN timeline_stays s ON s.id = m.stay_id
		WHERE i.trip_id = @trip ORDER BY i.planned_day NULLS LAST, i.order_index, i.created_at, i.id`, pg.Args{"trip": tripID})
}
