package timeline

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type explainedEvent struct {
	Start, End                time.Time
	Latitude, Longitude       *float64
	EndLatitude, EndLongitude *float64
	Explanation               *reasons
}

func (s *Store) explainedEvent(ctx context.Context, userID uuid.UUID, id int64, kind string) (*explainedEvent, error) {
	var query string
	switch kind {
	case "STAY":
		query = `SELECT timestamp AS start, timestamp + stay_duration * interval '1 second' AS "end",
			st_y(location) AS latitude, st_x(location) AS longitude, null::float8 AS end_latitude, null::float8 AS end_longitude,
			explanation FROM timeline_stays WHERE id = @id AND user_id = @user`
	case "TRIP":
		query = `SELECT timestamp AS start, timestamp + trip_duration * interval '1 second' AS "end",
			st_y(start_point) AS latitude, st_x(start_point) AS longitude, st_y(end_point) AS end_latitude, st_x(end_point) AS end_longitude,
			explanation FROM timeline_trips WHERE id = @id AND user_id = @user`
	case "DATA_GAP":
		query = `SELECT start_time AS start, end_time AS "end", null::float8 AS latitude, null::float8 AS longitude,
			null::float8 AS end_latitude, null::float8 AS end_longitude, explanation FROM timeline_data_gaps WHERE id = @id AND user_id = @user`
	}
	return pg.One[explainedEvent](ctx, s.db, query, pg.Args{"id": id, "user": userID})
}

func (s *Store) explanationPoints(ctx context.Context, userID uuid.UUID, from, to time.Time, inclusive, newestFirst bool) ([]explanationPoint, error) {
	query := `SELECT timestamp, st_y(coordinates) AS latitude, st_x(coordinates) AS longitude, accuracy, velocity AS speed
		FROM gps_points WHERE user_id = @user`
	switch {
	case inclusive:
		query += ` AND timestamp BETWEEN @from AND @to ORDER BY timestamp, id`
	case newestFirst:
		query += ` AND timestamp > @from AND timestamp < @to ORDER BY timestamp DESC, id DESC LIMIT @limit`
	default:
		query += ` AND timestamp > @from AND timestamp < @to ORDER BY timestamp, id LIMIT @limit`
	}
	return pg.List[explanationPoint](ctx, s.db, query, pg.Args{"user": userID, "from": from, "to": to, "limit": contextPoints * 5})
}

//openapi:schema TimelineExplanationIngestionFilter
type ingestionFilter struct {
	// Source type, e.g. OWNTRACKS.
	SourceType *string `json:"sourceType,omitzero"`
	// Username or device of the source, when it has one.
	Name *string `json:"name,omitzero"`
	// Points less accurate than this, in meters, are not stored.
	Accuracy *int `json:"maxAccuracyMeters,omitzero"`
	// Points faster than this, in km/h, are not stored.
	Speed *int `json:"maxSpeedKmh,omitzero"`
	// Points that repeat the previous location within this many minutes are not stored.
	Duplicate *int `json:"duplicateThresholdMinutes,omitzero"`
}

func (s *Store) ingestionFilters(ctx context.Context, userID uuid.UUID, minutes int) ([]ingestionFilter, error) {
	return pg.List[ingestionFilter](ctx, s.db, `
		SELECT source_type, coalesce(username, device_id) AS name,
			CASE WHEN filter_inaccurate_data THEN max_allowed_accuracy END AS accuracy,
			CASE WHEN filter_inaccurate_data THEN max_allowed_speed END AS speed,
			CASE WHEN enable_duplicate_detection THEN coalesce(duplicate_detection_threshold_minutes, @minutes) END AS duplicate
		FROM gps_source_config WHERE user_id = @user AND active
			AND (enable_duplicate_detection OR filter_inaccurate_data AND (max_allowed_accuracy IS NOT NULL OR max_allowed_speed IS NOT NULL))
		ORDER BY id`, pg.Args{"user": userID, "minutes": minutes})
}
