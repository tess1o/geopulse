package gps

import (
	"context"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/overlap"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// eligible are the points of a period that count for the timeline.
const eligible = ` FROM gps_points WHERE user_id = @user AND timestamp >= @from AND timestamp <= @to AND coordinates IS NOT NULL
	AND (@maxAccuracy::float8 IS NULL OR accuracy IS NULL OR accuracy <= @maxAccuracy)`

func (s store) path(ctx context.Context, userID uuid.UUID, from, to time.Time, maxAccuracy *float64) ([]PathPoint, error) {
	return pg.List[PathPoint](ctx, s.db, `SELECT id, st_x(coordinates) AS longitude, st_y(coordinates) AS latitude, timestamp, accuracy, altitude, velocity, source_type, telemetry`+
		eligible+` ORDER BY timestamp`, pg.Args{"user": userID, "from": from, "to": to, "maxAccuracy": maxAccuracy})
}

// legs returns the points of each interval. When there are more than most, every second, third or so is enough, with the first and the last.
func (s store) legs(ctx context.Context, userID uuid.UUID, intervals []Interval, maxAccuracy *float64, most int) ([][]PathPoint, error) {
	legs := make([][]PathPoint, len(intervals))
	starts, ends := make([]time.Time, len(intervals)), make([]time.Time, len(intervals))
	for i, v := range intervals {
		starts[i], ends[i] = v.Start, v.End
	}
	type row struct {
		Leg                 int
		Longitude, Latitude float64
		Timestamp           time.Time
		Altitude            pg.Float
	}
	rows, err := pg.List[row](ctx, s.db, `
		SELECT leg, longitude, latitude, timestamp, altitude FROM (
			SELECT l.leg - 1 AS leg, st_x(g.coordinates) AS longitude, st_y(g.coordinates) AS latitude, g.timestamp, g.altitude,
				row_number() OVER (PARTITION BY l.leg ORDER BY g.timestamp) AS position, count(*) OVER (PARTITION BY l.leg) AS total
			FROM unnest(@starts::timestamptz[], @ends::timestamptz[]) WITH ORDINALITY AS l(starts, ends, leg)
			JOIN gps_points g ON g.user_id = @user AND g.timestamp >= l.starts AND g.timestamp <= l.ends
			WHERE g.coordinates IS NOT NULL AND (@maxAccuracy::float8 IS NULL OR g.accuracy IS NULL OR g.accuracy <= @maxAccuracy)
		) points
		WHERE position = total OR (position - 1) % ceil(total::numeric / @most::int)::bigint = 0
		ORDER BY leg, timestamp`, pg.Args{"user": userID, "starts": starts, "ends": ends, "maxAccuracy": maxAccuracy, "most": most})
	for _, r := range rows {
		legs[r.Leg] = append(legs[r.Leg], PathPoint{Longitude: r.Longitude, Latitude: r.Latitude, Timestamp: r.Timestamp, Altitude: r.Altitude})
	}
	return legs, err
}

// MapPoint is a point as a dot on the map.
//
//openapi:schema RawGpsPointMapPointDTO
type MapPoint struct {
	ID         int64     `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	Latitude   float64   `json:"latitude"`
	Longitude  float64   `json:"longitude"`
	Accuracy   pg.Float  `json:"accuracy"`
	Battery    pg.Float  `json:"battery"`
	Velocity   pg.Float  `json:"velocity"`
	Altitude   pg.Float  `json:"altitude"`
	SourceType *string   `json:"sourceType"`
}

// dots returns the first points of a period, and how many there are.
func (s store) dots(ctx context.Context, userID uuid.UUID, from, to time.Time, maxAccuracy *float64, limit int) (points []MapPoint, total int64, err error) {
	args := pg.Args{"user": userID, "from": from, "to": to, "maxAccuracy": maxAccuracy, "limit": limit}
	if err := s.db.QueryRow(ctx, `SELECT count(*)`+eligible, args).Scan(&total); err != nil {
		return nil, 0, err
	}
	points, err = pg.List[MapPoint](ctx, s.db, `SELECT id, timestamp, st_y(coordinates) AS latitude, st_x(coordinates) AS longitude, accuracy, battery, velocity, altitude, source_type`+
		eligible+` ORDER BY timestamp LIMIT @limit`, args)
	return points, total, err
}

// spans returns the stays and trips of the range, sorted by start. Of two with the same start the trip comes first.
func (s store) spans(ctx context.Context, userID uuid.UUID, from, to time.Time) ([]span, error) {
	return pg.List[span](ctx, s.db, `
		SELECT * FROM (
			SELECT true AS trip, timestamp AS start, trip_duration AS duration FROM timeline_trips
			WHERE user_id = @user AND timestamp >= `+overlap.EarliestTrip+` AND ((timestamp >= @from AND timestamp <= @to)
				OR (timestamp < @from AND timestamp + trip_duration * interval '1 second' > @from))
			UNION ALL
			SELECT false, timestamp, stay_duration FROM timeline_stays
			WHERE user_id = @user AND timestamp >= `+overlap.EarliestStay+` AND ((timestamp >= @from AND timestamp <= @to)
				OR (timestamp < @from AND timestamp + stay_duration * interval '1 second' > @from))) spans
		ORDER BY start, trip DESC`, pg.Args{"user": userID, "from": from, "to": to})
}

const (
	selectPoints = `SELECT id, timestamp, st_y(coordinates) AS latitude, st_x(coordinates) AS longitude, accuracy, battery, velocity, altitude, source_type, telemetry FROM gps_points `

	// With IDs, nothing else counts.
	filtered = `WHERE user_id = @user AND coordinates IS NOT NULL AND CASE WHEN cardinality(@ids::int8[]) > 0 THEN id = ANY(@ids) ELSE
		(@from::timestamptz IS NULL OR timestamp >= @from) AND (@to::timestamptz IS NULL OR timestamp <= @to)
		AND (@accuracyMin::float8 IS NULL OR accuracy >= @accuracyMin) AND (@accuracyMax::float8 IS NULL OR accuracy <= @accuracyMax)
		AND (@speedMin::float8 IS NULL OR velocity >= @speedMin) AND (@speedMax::float8 IS NULL OR velocity <= @speedMax)
		AND (coalesce(cardinality(@sources::text[]), 0) = 0 OR source_type = ANY(@sources)) END`
)

func (f *Filter) args(userID uuid.UUID) pg.Args {
	return pg.Args{"user": userID, "ids": f.IDs, "from": f.From, "to": f.To, "accuracyMin": f.AccuracyMin, "accuracyMax": f.AccuracyMax,
		"speedMin": f.SpeedMin, "speedMax": f.SpeedMax, "sources": f.Sources}
}

func (s store) count(ctx context.Context, userID uuid.UUID, f Filter) (total int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM gps_points `+filtered, f.args(userID)).Scan(&total)
	return total, err
}

func (s store) page(ctx context.Context, userID uuid.UUID, f Filter, o Order, page, size int) (points []Point, total int64, err error) {
	if total, err = s.count(ctx, userID, f); err != nil {
		return nil, 0, err
	}
	args := f.args(userID)
	args["size"], args["offset"] = size, int64(page)*int64(size)
	direction := " DESC"
	if o.Ascending {
		direction = " ASC"
	}
	points, err = pg.List[Point](ctx, s.db, selectPoints+filtered+` ORDER BY `+string(o.By)+direction+`, id`+direction+` LIMIT @size OFFSET @offset`, args)
	return points, total, err
}

// each calls work for every point without keeping them, however many there are.
func (s store) each(ctx context.Context, userID uuid.UUID, f Filter, work func(*Point) error) error {
	rows, err := s.db.Query(ctx, selectPoints+filtered+` AND timestamp IS NOT NULL ORDER BY timestamp, id`, f.args(userID))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		p, err := pgx.RowToStructByName[Point](rows)
		if err != nil {
			return err
		}
		if err := work(&p); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s store) usesMiles(ctx context.Context, userID uuid.UUID) (miles bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(ui_preferences->>'distanceUnit' = 'MILES', false) FROM users WHERE id = @user`, pg.Args{"user": userID}).Scan(&miles)
	return miles, err
}

// latest returns at most one point.
func (s store) latest(ctx context.Context, userID uuid.UUID) ([]Point, error) {
	return pg.List[Point](ctx, s.db, selectPoints+`WHERE user_id = @user ORDER BY timestamp DESC LIMIT 1`, pg.Args{"user": userID})
}

type status struct {
	Total      int64
	Timestamp  *time.Time
	ReceivedAt *time.Time
	SourceType *string
	DeviceID   *string
}

func (s store) status(ctx context.Context, userID uuid.UUID) (*status, error) {
	return pg.One[status](ctx, s.db, `
		SELECT (SELECT count(*) FROM gps_points WHERE user_id = @user) AS total, p.timestamp, p.created_at AS received_at, p.source_type, p.device_id
		FROM (SELECT 1) one LEFT JOIN LATERAL (SELECT * FROM gps_points WHERE user_id = @user ORDER BY timestamp DESC LIMIT 1) p ON true`, pg.Args{"user": userID})
}

// Summary counts the points of a user.
//
//openapi:schema GpsPointSummaryDTO
type Summary struct {
	TotalPoints    int64      `json:"totalPoints"`
	PointsToday    int64      `json:"pointsToday"`
	FirstPointDate *time.Time `json:"firstPointDate"`
	LastPointDate  *time.Time `json:"lastPointDate"`
	FilteredPoints *int64     `json:"filteredPoints" db:"-"` // nil without a filter
}

func (s store) timezone(ctx context.Context, userID uuid.UUID) (name string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(timezone, '') FROM users WHERE id = @user`, pg.Args{"user": userID}).Scan(&name)
	return name, err
}

func (s store) summary(ctx context.Context, userID uuid.UUID, today, tomorrow time.Time) (*Summary, error) {
	return pg.One[Summary](ctx, s.db, `SELECT count(*) AS total_points, count(*) FILTER (WHERE timestamp >= @today AND timestamp < @tomorrow) AS points_today,
		min(timestamp) AS first_point_date, max(timestamp) AS last_point_date FROM gps_points WHERE user_id = @user`,
		pg.Args{"user": userID, "today": today, "tomorrow": tomorrow})
}

type ownedPoint struct {
	UserID              uuid.UUID
	Timestamp           time.Time
	Latitude, Longitude float64
}

// byIDs leaves out points that do not exist.
func (s store) byIDs(ctx context.Context, ids []int64) ([]ownedPoint, error) {
	return pg.List[ownedPoint](ctx, s.db, `SELECT user_id, timestamp, st_y(coordinates) AS latitude, st_x(coordinates) AS longitude FROM gps_points
		WHERE id = ANY(@ids) AND timestamp IS NOT NULL AND coordinates IS NOT NULL`, pg.Args{"ids": ids})
}

func (s store) inOrder(ctx context.Context, ids []int64) ([]Point, error) {
	return pg.List[Point](ctx, s.db, selectPoints+`WHERE id = ANY(@ids) ORDER BY array_position(@ids, id)`, pg.Args{"ids": ids})
}

// update returns false when there is another point at this place and time.
func (s store) update(ctx context.Context, e Edit) (bool, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE gps_points p SET coordinates = st_setsrid(st_makepoint(@lon, @lat), 4326), velocity = @velocity, accuracy = @accuracy
		WHERE id = @id AND NOT EXISTS (SELECT 1 FROM gps_points o WHERE o.user_id = p.user_id AND o.timestamp = p.timestamp AND o.id <> p.id
			AND o.coordinates = st_setsrid(st_makepoint(@lon, @lat), 4326))`,
		pg.Args{"id": e.ID, "lat": e.Lat, "lon": e.Lon, "velocity": e.Velocity, "accuracy": e.Accuracy})
	return tag.RowsAffected() > 0, err
}

func (s store) delete(ctx context.Context, ids []int64) error {
	_, err := s.db.Exec(ctx, `DELETE FROM gps_points WHERE id = ANY(@ids)`, pg.Args{"ids": ids})
	return err
}

// deleteOfSource also returns when the first of the points was, or nil when there were none.
func (s store) deleteOfSource(ctx context.Context, userID uuid.UUID, sourceType string) (count int, first *time.Time, err error) {
	err = s.db.QueryRow(ctx, `WITH deleted AS (DELETE FROM gps_points WHERE user_id = @user AND source_type = @source RETURNING timestamp)
		SELECT count(*)::int, min(timestamp) FROM deleted`, pg.Args{"user": userID, "source": sourceType}).Scan(&count, &first)
	return count, first, err
}

func (s store) deleteEverything(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM gps_points WHERE user_id = @user`, pg.Args{"user": userID})
	return err
}
