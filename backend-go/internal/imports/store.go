package imports

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/overlap"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct {
	db     pg.DB
	userID uuid.UUID
}

func (s *Service) inTx(ctx context.Context, work func(pg.DB) error) error {
	return pg.InTx(ctx, s.db, func(tx pg.DB) error {
		// The import context supplies its own transaction deadline.
		if _, err := tx.Exec(ctx, `SET LOCAL transaction_timeout = 0`); err != nil {
			return err
		}
		return work(tx)
	})
}

func (s store) count(ctx context.Context, sql string, args pg.Args) (int64, error) {
	args["user"] = s.userID
	tag, err := s.db.Exec(ctx, sql, args)
	return tag.RowsAffected(), err
}

func (s store) deletePoints(ctx context.Context, from, to time.Time) (int64, error) {
	return s.count(ctx, `DELETE FROM gps_points WHERE user_id = @user AND timestamp BETWEEN @from AND @to`, pg.Args{"from": from, "to": to})
}

func (s store) deletePhotoPoints(ctx context.Context, from, to time.Time) (int64, error) {
	return s.count(ctx, `DELETE FROM gps_points WHERE user_id = @user AND source_type = 'IMMICH' AND timestamp BETWEEN @from AND @to`, pg.Args{"from": from, "to": to})
}

// insertPoints returns how many points are new.
func (s store) insertPoints(ctx context.Context, points []point) (int64, error) {
	n := len(points)
	times, lats, lons := make([]time.Time, n), make([]float64, n), make([]float64, n)
	accuracy, altitude, velocity, battery := make([]*float64, n), make([]*float64, n), make([]*float64, n), make([]*float64, n)
	devices, sources, telemetry := make([]string, n), make([]string, n), make([]*string, n)
	arrived := make([]*time.Time, n)
	for i := range points {
		p := &points[i]
		times[i], lats[i], lons[i] = p.time, geo.Round(p.lat), geo.Round(p.lon)
		accuracy[i], altitude[i], velocity[i], battery[i] = p.accuracy, p.altitude, p.velocity, p.battery
		devices[i], sources[i], telemetry[i] = p.device, p.source, p.telemetry
		arrived[i] = p.arrived
	}
	return s.count(ctx, `
		INSERT INTO gps_points (user_id, device_id, coordinates, timestamp, accuracy, battery, velocity, altitude, source_type, created_at, telemetry)
		SELECT @user, nullif(device, ''), st_setsrid(st_makepoint(lon, lat), 4326), time, accuracy, battery, velocity, altitude, source, coalesce(arrived, now()), telemetry::jsonb
		FROM unnest(@times::timestamptz[], @lats::float8[], @lons::float8[], @accuracy::float8[], @altitude::float8[], @velocity::float8[], @battery::float8[], @devices::text[], @sources::text[],
			@telemetry::text[], @arrived::timestamptz[]) AS p(time, lat, lon, accuracy, altitude, velocity, battery, device, source, telemetry, arrived)
		ON CONFLICT DO NOTHING`, pg.Args{"times": times, "lats": lats, "lons": lons, "accuracy": accuracy, "altitude": altitude, "velocity": velocity, "battery": battery,
		"devices": devices, "sources": sources, "telemetry": telemetry, "arrived": arrived})
}

func (s store) userByEmail(ctx context.Context, email string) (*uuid.UUID, error) {
	type row struct{ ID uuid.UUID }
	u, err := pg.One[row](ctx, s.db, `SELECT id FROM users WHERE lower(email) = lower(@email) AND is_active`, pg.Args{"email": email})
	if err != nil || u == nil {
		return nil, err
	}
	return &u.ID, nil
}

// events are the timeline as it is now.
func (s store) events(ctx context.Context, from, to time.Time) ([]event, error) {
	return pg.List[event](ctx, s.db, `
		SELECT 'STAY' AS type, timestamp AS start, timestamp + make_interval(secs => stay_duration) AS end, stay_duration AS seconds, NULL::text AS movement, explanation
			FROM timeline_stays WHERE user_id = @user AND timestamp >= `+overlap.EarliestStay+` AND timestamp <= @to AND timestamp + make_interval(secs => stay_duration) >= @from
		UNION ALL SELECT 'TRIP', timestamp, timestamp + make_interval(secs => trip_duration), trip_duration, movement_type, explanation
			FROM timeline_trips WHERE user_id = @user AND timestamp >= `+overlap.EarliestTrip+` AND timestamp <= @to AND timestamp + make_interval(secs => trip_duration) >= @from
		UNION ALL SELECT 'GAP', start_time, end_time, duration_seconds, NULL, explanation FROM timeline_data_gaps WHERE user_id = @user AND start_time >= `+overlap.EarliestGap+` AND start_time <= @to AND end_time >= @from`,
		pg.Args{"user": s.userID, "from": from, "to": to})
}
