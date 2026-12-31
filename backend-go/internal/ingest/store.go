package ingest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

const selectSources = `SELECT id, user_id, source_type AS type, active, coalesce(password_hash, '') AS password_hash, device_id, filter_inaccurate_data, max_allowed_accuracy,
	max_allowed_speed, enable_duplicate_detection, duplicate_detection_threshold_minutes, payload_encryption_secret_encrypted, payload_encryption_secret_key_id
	FROM gps_source_config `

func (s store) byUsername(ctx context.Context, sourceType, username string) (*Source, error) {
	return pg.One[Source](ctx, s.db, selectSources+`WHERE username = @username AND source_type = @type AND active LIMIT 1`,
		pg.Args{"username": username, "type": sourceType})
}

// byTopic finds the source of a message over MQTT, where the broker checks the password.
func (s store) byTopic(ctx context.Context, username string) (*Source, error) {
	return pg.One[Source](ctx, s.db, selectSources+`WHERE username = @username AND connection_type = 'MQTT' AND active LIMIT 1`, pg.Args{"username": username})
}

func (s store) byToken(ctx context.Context, sourceType, token string) ([]Source, error) {
	return pg.List[Source](ctx, s.db, selectSources+`WHERE token = @token AND source_type = @type AND active`, pg.Args{"token": token, "type": sourceType})
}

// byAPIToken also returns a source that is switched off.
func (s store) byAPIToken(ctx context.Context, sourceType string, id uuid.UUID) (*Source, error) {
	return pg.One[Source](ctx, s.db, selectSources+`WHERE api_token_id = @id AND source_type = @type`, pg.Args{"id": id, "type": sourceType})
}

// hasNear tells whether the source has sent a point at about the same place and time.
func (s store) hasNear(ctx context.Context, src *Source, p *Point, minutes int) (found bool, err error) {
	const near = 0.0001 // degrees, up to 11 meters
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM gps_points WHERE user_id = @user AND source_type = @type
		AND timestamp BETWEEN @time::timestamptz - @minutes::int * interval '1 minute' AND @time::timestamptz + @minutes::int * interval '1 minute'
		AND abs(coalesce(st_y(coordinates), 0) - @lat) < @near AND abs(coalesce(st_x(coordinates), 0) - @lon) < @near)`,
		pg.Args{"user": src.UserID, "type": src.Type, "time": p.Time, "minutes": minutes, "lat": p.Lat, "lon": p.Lon, "near": near}).Scan(&found)
	return found, err
}

func (s store) hasAt(ctx context.Context, src *Source, at time.Time) (found bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM gps_points WHERE user_id = @user AND source_type = @type AND timestamp = @time)`,
		pg.Args{"user": src.UserID, "type": src.Type, "time": at}).Scan(&found)
	return found, err
}

// insert returns false when the user has a point at this place and time.
// insert returns 0 when there is a point at the same time already.
func (s store) insert(ctx context.Context, src *Source, p *Point) (id int64, err error) {
	err = s.db.QueryRow(ctx, `
		INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, battery, velocity, altitude, source_type, created_at, telemetry)
		VALUES (@user, nullif(@device, ''), st_setsrid(st_makepoint(@lon, @lat), 4326), @time, @accuracy, @battery, @speed, @altitude, @type, now(), @telemetry)
		ON CONFLICT DO NOTHING RETURNING id`, pg.Args{"user": src.UserID, "device": p.Device, "lat": geo.Round(p.Lat), "lon": geo.Round(p.Lon), "time": p.Time,
		"accuracy": p.Accuracy, "battery": p.Battery, "speed": p.Speed, "altitude": p.Altitude, "type": src.Type, "telemetry": p.Telemetry}).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (s store) recordReceived(ctx context.Context, id uuid.UUID, sum *Summary) error {
	args := pg.Args{"id": id, "saved": sum.Saved > 0, "time": sum.newest, "code": nil, "params": nil}
	if sum.rejected != nil {
		args["code"] = sum.rejected.Code
		if len(sum.rejected.Params) > 0 {
			params, err := json.Marshal(sum.rejected.Params)
			if err != nil {
				return err
			}
			args["params"] = string(params)
		}
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO gps_source_ingest_status AS s (source_config_id, last_received_at, last_saved_at, last_saved_point_timestamp,
			last_rejected_at, last_rejection_code, last_rejection_params)
		VALUES (@id, now(), CASE WHEN @saved THEN now() END, CASE WHEN @saved THEN @time::timestamptz END,
			CASE WHEN @code::text IS NOT NULL THEN now() END, @code, @params)
		ON CONFLICT (source_config_id) DO UPDATE SET last_received_at = excluded.last_received_at,
			last_saved_at = coalesce(excluded.last_saved_at, s.last_saved_at),
			last_saved_point_timestamp = greatest(s.last_saved_point_timestamp, excluded.last_saved_point_timestamp),
			last_rejected_at = coalesce(excluded.last_rejected_at, s.last_rejected_at),
			last_rejection_code = coalesce(excluded.last_rejection_code, s.last_rejection_code),
			last_rejection_params = CASE WHEN excluded.last_rejection_code IS NULL THEN s.last_rejection_params ELSE excluded.last_rejection_params END`, args)
	return err
}

// recordRefused notes that a tracker came with a wrong password.
func (s store) recordRefused(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO gps_source_ingest_status (source_config_id, last_auth_failure_at, last_auth_failure_code) VALUES (@id, now(), 'INVALID_CREDENTIALS')
		ON CONFLICT (source_config_id) DO UPDATE SET last_auth_failure_at = excluded.last_auth_failure_at, last_auth_failure_code = excluded.last_auth_failure_code`,
		pg.Args{"id": id})
	return err
}
