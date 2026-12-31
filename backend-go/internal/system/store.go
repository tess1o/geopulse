package system

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

type activity struct {
	Users, ActiveUsers, Points, RecentPoints int64
	LatestReceived                           *time.Time
}

// activity is about the last day. Many points are not counted: PostgreSQL knows about how many there are.
func (s store) activity(ctx context.Context) (*activity, error) {
	return pg.One[activity](ctx, s.db, activitySQL, nil)
}

const activitySQL = `
		WITH recent AS (SELECT count(*) AS points, count(DISTINCT user_id) AS users FROM gps_points WHERE timestamp >= now() - interval '1 day'),
		about AS (
			SELECT CASE WHEN reltuples < 0 OR relpages = 0 THEN 0 ELSE (reltuples / relpages * pg_relation_size(oid) / current_setting('block_size')::int)::bigint END AS points
			FROM pg_class WHERE oid = 'gps_points'::regclass)
		SELECT (SELECT count(*) FROM users) AS users, recent.users AS active_users, recent.points AS recent_points,
			CASE WHEN about.points < 200000 THEN (SELECT count(*) FROM gps_points) ELSE about.points END AS points,
			(SELECT max(latest.created_at) FROM users u CROSS JOIN LATERAL (
				SELECT created_at FROM gps_points g WHERE g.user_id = u.id AND created_at IS NOT NULL ORDER BY created_at DESC LIMIT 1) latest) AS latest_received
		FROM recent, about`

// userCounts are the numbers of one user for the metrics.
type userCounts struct {
	Email                                 string
	Points, Favorites, Stays, Trips, Gaps int64
	LatestPoint                           *time.Time
}

func (s store) perUser(ctx context.Context) ([]userCounts, error) {
	return pg.List[userCounts](ctx, s.db, `
		SELECT u.email, (SELECT count(*) FROM gps_points x WHERE x.user_id = u.id) AS points, (SELECT max(timestamp) FROM gps_points x WHERE x.user_id = u.id) AS latest_point,
			(SELECT count(*) FROM favorite_locations x WHERE x.user_id = u.id) AS favorites, (SELECT count(*) FROM timeline_stays x WHERE x.user_id = u.id) AS stays,
			(SELECT count(*) FROM timeline_trips x WHERE x.user_id = u.id) AS trips, (SELECT count(*) FROM timeline_data_gaps x WHERE x.user_id = u.id) AS gaps
		FROM users u ORDER BY u.email`, nil)
}

type totals struct{ ActiveDay, ActiveWeek, PointsDay, Addresses int64 }

func (s store) totals(ctx context.Context) (*totals, error) {
	return pg.One[totals](ctx, s.db, `
		SELECT count(DISTINCT user_id) FILTER (WHERE timestamp >= now() - interval '1 day') AS active_day, count(DISTINCT user_id) AS active_week,
			count(*) FILTER (WHERE timestamp >= now() - interval '1 day') AS points_day, (SELECT count(*) FROM reverse_geocoding_location) AS addresses
		FROM gps_points WHERE timestamp >= now() - interval '7 days'`, nil)
}
