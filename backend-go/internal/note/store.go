package note

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

type row struct {
	ID              int64
	Title           *string
	ContentMarkdown string
	Snippet         *string
	EventTime       time.Time
	Latitude        *float64
	Longitude       *float64
	LocationSource  string
	AnchorType      string
	AnchorID        *int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (r *row) note() Note {
	return Note{ID: &r.ID, Source: geopulse, Title: r.Title, ContentMarkdown: r.ContentMarkdown, Snippet: r.Snippet, EventTime: r.EventTime,
		Latitude: r.Latitude, Longitude: r.Longitude, LocationSource: locationSource(r.LocationSource), AnchorType: anchor(r.AnchorType), AnchorID: r.AnchorID,
		Editable: true, CreatedAt: r.CreatedAt, UpdatedAt: &r.UpdatedAt}
}

const columns = `id, title, content_markdown, snippet, event_time, st_y(location) AS latitude, st_x(location) AS longitude, location_source, anchor_type,
	CASE anchor_type WHEN 'STAY' THEN stay_id WHEN 'TRIP' THEN trip_id END AS anchor_id, created_at, updated_at`

func (s store) notes(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]Note, error) {
	rows, err := pg.List[row](ctx, s.db, `SELECT `+columns+` FROM timeline_notes
		WHERE user_id = @user AND deleted_at IS NULL AND event_time BETWEEN @from AND @to`, pg.Args{"user": userID, "from": from, "to": to})
	notes := make([]Note, len(rows))
	for i := range rows {
		notes[i] = rows[i].note()
	}
	return notes, err
}

// insert saves a note, together with what is needed to find its stay or trip again when the timeline is rebuilt.
func (s store) insert(ctx context.Context, userID uuid.UUID, n *Note, at *item) error {
	args := pg.Args{"user": userID, "title": n.Title, "content": n.ContentMarkdown, "snippet": n.Snippet, "time": n.EventTime, "lat": n.Latitude,
		"lon": n.Longitude, "source": n.LocationSource, "anchor": n.AnchorType, "id": n.AnchorID,
		"start": nil, "seconds": nil, "startLat": nil, "startLon": nil, "endLat": nil, "endLon": nil, "distance": nil}
	if at != nil {
		args["start"], args["seconds"], args["startLat"], args["startLon"] = at.Start, int64(at.End.Sub(at.Start)/time.Second), at.StartLat, at.StartLon
		if at.Kind == atTrip {
			args["endLat"], args["endLon"], args["distance"] = at.EndLat, at.EndLon, at.Distance
		}
	}
	saved, err := pg.One[row](ctx, s.db, `
		INSERT INTO timeline_notes (user_id, title, content_markdown, snippet, event_time, location, location_source, anchor_type, stay_id, trip_id,
			source_item_start_time, source_item_duration_seconds, source_start_latitude, source_start_longitude, source_end_latitude,
			source_end_longitude, source_distance_meters)
		VALUES (@user, @title, @content, @snippet, @time, st_setsrid(st_makepoint(@lon::float8, @lat::float8), 4326), @source, @anchor::text,
			CASE WHEN @anchor = 'STAY' THEN @id::int8 END, CASE WHEN @anchor = 'TRIP' THEN @id::int8 END,
			@start::timestamptz, @seconds::int8, @startLat::float8, @startLon::float8, @endLat::float8, @endLon::float8, @distance::int8)
		RETURNING `+columns, args)
	if err == nil {
		*n = saved.note()
	}
	return err
}

// update returns nil when the user has no such note.
func (s store) update(ctx context.Context, userID uuid.UUID, id int64, title *string, content, snippet string, eventTime *time.Time, to *point) (*Note, error) {
	args := pg.Args{"user": userID, "id": id, "title": title, "content": content, "snippet": snippet, "time": eventTime, "moved": to != nil, "lat": 0.0, "lon": 0.0}
	if to != nil {
		args["lat"], args["lon"] = to.Lat, to.Lon
	}
	r, err := pg.One[row](ctx, s.db, `
		UPDATE timeline_notes SET title = @title, content_markdown = @content, snippet = @snippet, event_time = coalesce(@time, event_time),
			location = CASE WHEN @moved THEN st_setsrid(st_makepoint(@lon, @lat), 4326) ELSE location END,
			location_source = CASE WHEN @moved THEN 'EXPLICIT' ELSE location_source END, updated_at = now()
		WHERE id = @id AND user_id = @user AND deleted_at IS NULL RETURNING `+columns, args)
	if err != nil || r == nil {
		return nil, err
	}
	n := r.note()
	return &n, nil
}

func (s store) delete(ctx context.Context, userID uuid.UUID, id int64) (bool, error) {
	tag, err := s.db.Exec(ctx, `UPDATE timeline_notes SET deleted_at = now(), updated_at = now() WHERE id = @id AND user_id = @user AND deleted_at IS NULL`,
		pg.Args{"id": id, "user": userID})
	return tag.RowsAffected() > 0, err
}

const (
	selectStays = `SELECT 'STAY' AS kind, id, timestamp AS start, timestamp + greatest(stay_duration, 0) * interval '1 second' AS "end",
		location_name AS name, NULL::int8 AS distance, st_y(location) AS start_lat, st_x(location) AS start_lon, st_y(location) AS end_lat, st_x(location) AS end_lon
		FROM timeline_stays WHERE user_id = @user `
	selectTrips = `SELECT 'TRIP' AS kind, id, timestamp AS start, timestamp + greatest(trip_duration, 0) * interval '1 second' AS "end",
		NULL AS name, distance_meters AS distance, st_y(start_point) AS start_lat, st_x(start_point) AS start_lon, st_y(end_point) AS end_lat, st_x(end_point) AS end_lon
		FROM timeline_trips WHERE user_id = @user `
)

// item returns nil when the user has no such stay or trip.
func (s store) item(ctx context.Context, userID uuid.UUID, kind anchor, id int64) (*item, error) {
	sql := selectStays
	if kind == atTrip {
		sql = selectTrips
	}
	return pg.One[item](ctx, s.db, sql+`AND id = @id`, pg.Args{"user": userID, "id": id})
}

// around returns the last stay and trip that began before a moment, and the first that began after it, if they are at
// least partly in the period.
func (s store) around(ctx context.Context, userID uuid.UUID, at, from, to time.Time) ([]item, error) {
	const before, after = `AND timestamp <= @at ORDER BY timestamp DESC LIMIT 1`, `AND timestamp > @at ORDER BY timestamp LIMIT 1`
	return pg.List[item](ctx, s.db, `
		SELECT * FROM ((`+selectStays+before+`) UNION ALL (`+selectStays+after+`) UNION ALL (`+selectTrips+before+`) UNION ALL (`+selectTrips+after+`)) i
		WHERE start BETWEEN @from AND @to OR start < @from AND "end" > @from ORDER BY kind, start`, pg.Args{"user": userID, "at": at, "from": from, "to": to})
}

type recordedPoint struct {
	Time     time.Time
	Lat, Lon float64
}

// pointsAround returns the last point up to a moment and the first from then on, within a period.
func (s store) pointsAround(ctx context.Context, userID uuid.UUID, at, from, to time.Time) ([]recordedPoint, error) {
	const points = `SELECT timestamp AS time, st_y(coordinates) AS lat, st_x(coordinates) AS lon FROM gps_points WHERE user_id = @user `
	return pg.List[recordedPoint](ctx, s.db, `(`+points+`AND timestamp BETWEEN @from AND @at ORDER BY timestamp DESC LIMIT 1) UNION ALL
		(`+points+`AND timestamp BETWEEN @at AND @to ORDER BY timestamp LIMIT 1) ORDER BY time`, pg.Args{"user": userID, "at": at, "from": from, "to": to})
}

// preferences returns the defaults and false when the user has not configured a Memos server.
func (s store) preferences(ctx context.Context, userID uuid.UUID) (p Preferences, configured bool, err error) {
	p = defaultPreferences()
	var stored []byte
	err = s.db.QueryRow(ctx, `SELECT jsonb_strip_nulls(memos_preferences)::text FROM users WHERE id = @user`, pg.Args{"user": userID}).Scan(&stored)
	if err != nil || stored == nil {
		return p, false, err
	}
	err = json.Unmarshal(stored, &p)
	p.clean()
	return p, true, err
}

func (s store) savePreferences(ctx context.Context, userID uuid.UUID, p Preferences) error {
	text, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE users SET memos_preferences = @preferences, updated_at = now() WHERE id = @user`, pg.Args{"user": userID, "preferences": text})
	return err
}
