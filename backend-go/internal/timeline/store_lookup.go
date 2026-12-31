package timeline

import (
	"context"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

func lookupArgs(userID uuid.UUID, lat, lon float64) pg.Args {
	return pg.Args{"user": userID, "lat": lat, "lon": lon, "radius": lookupRadius, "boundary": lookupBoundary, "limit": lookupLimit}
}

const lookupTarget = `WITH target AS (SELECT st_setsrid(st_makepoint(@lon, @lat), 4326) AS p)`

func (s *Store) lookupFavorites(ctx context.Context, userID uuid.UUID, lat, lon float64) ([]lookupFavorite, error) {
	return pg.List[lookupFavorite](ctx, s.db, lookupTarget+`
		SELECT f.id, f.name, st_y(st_pointonsurface(f.geometry)) AS latitude, st_x(st_pointonsurface(f.geometry)) AS longitude,
			lower(f.type) AS type, CASE WHEN f.type = 'AREA' THEN 'inside area' ELSE 'nearby point' END AS relation,
			0::float8 AS distance, f.valid_from AS "from", f.valid_until AS until, f.history_id
		FROM favorite_locations f CROSS JOIN target
		WHERE f.user_id = @user AND (
			f.type = 'POINT' AND st_dwithin(f.geometry::geography, p::geography, @radius)
			OR f.type = 'AREA' AND (st_covers(f.geometry, p) OR st_dwithin(st_boundary(f.geometry)::geography, p::geography, @boundary)))
		ORDER BY CASE WHEN f.type = 'AREA' AND st_covers(f.geometry, p) THEN 1 WHEN f.type = 'AREA' THEN 2 ELSE 3 END,
			st_distance(f.geometry::geography, p::geography), st_area(f.geometry), f.id`, lookupArgs(userID, lat, lon))
}

const visitColumns = `s.id, s.timestamp, s.stay_duration, s.location_name, st_y(s.location) AS latitude,
	st_x(s.location) AS longitude, s.favorite_id, s.geocoding_id, st_distance(s.location::geography, p::geography) AS distance`

func (s *Store) lookupVisits(ctx context.Context, userID uuid.UUID, lat, lon float64) ([]lookupVisit, error) {
	return pg.List[lookupVisit](ctx, s.db, lookupTarget+`
		SELECT `+visitColumns+`, area.id AS area_id, coalesce(area.name, f.name) AS favorite_name
		FROM target CROSS JOIN timeline_stays s
		LEFT JOIN favorite_locations area ON area.user_id = @user AND area.type = 'AREA'
			AND (area.valid_from IS NULL OR area.valid_from <= s.timestamp)
			AND (area.valid_until IS NULL OR area.valid_until > s.timestamp)
			AND (st_covers(area.geometry, s.location) OR st_dwithin(st_boundary(area.geometry)::geography, s.location::geography, @boundary))
		LEFT JOIN favorite_locations f ON f.id = s.favorite_id AND f.user_id = @user
		WHERE s.user_id = @user AND (st_dwithin(s.location::geography, p::geography, @radius)
			OR (area.id IS NOT NULL AND (st_covers(area.geometry, p) OR st_dwithin(st_boundary(area.geometry)::geography, p::geography, @boundary))))
		ORDER BY distance, s.timestamp DESC, s.id, area.id`, lookupArgs(userID, lat, lon))
}

func (s *Store) nearestVisits(ctx context.Context, userID uuid.UUID, lat, lon float64) ([]lookupVisit, error) {
	return pg.List[lookupVisit](ctx, s.db, lookupTarget+`,
		bound AS MATERIALIZED (
			SELECT max(distance) + 0.000001 AS radius FROM (
				SELECT st_distance(s.location::geography, p::geography) AS distance
				FROM target CROSS JOIN timeline_stays s WHERE s.user_id = @user
				ORDER BY s.location::geography <-> p::geography LIMIT @limit) nearest)
		SELECT `+visitColumns+`, null::bigint AS area_id, null::text AS favorite_name
		FROM target CROSS JOIN bound CROSS JOIN timeline_stays s
		WHERE s.user_id = @user AND st_dwithin(s.location::geography, p::geography, bound.radius)
		ORDER BY distance, s.id LIMIT @limit`, lookupArgs(userID, lat, lon))
}
