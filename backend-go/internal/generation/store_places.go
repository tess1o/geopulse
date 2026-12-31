package generation

import (
	"context"
	"fmt"
	"strconv"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/tess1o/geopulse/backend-go/internal/geo"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// favoritesSQL finds for each coordinate the favorite it belongs to: an area around it, else the edge of an area, else
// the nearest point. The index only knows boxes in degrees, so candidates come from a box that is surely large enough.
const favoritesSQL = `
	SELECT c.ord - 1 AS i, f.id, f.name, f.type = 'POINT' AS is_point, st_y(st_centroid(f.geometry)) AS lat, st_x(st_centroid(f.geometry)) AS lon
	FROM (
		SELECT ord, lat, st_setsrid(st_makepoint(lon, lat), 4326) AS point, 'epoch'::timestamptz + at * interval '1 microsecond' AS at,
			greatest(@radius::float8, @edge::float8) * 1.1 AS reach
		FROM unnest(@lats::float8[], @lons::float8[], @times::int8[]) WITH ORDINALITY AS c(lat, lon, at, ord)) c
	CROSS JOIN LATERAL (
		SELECT f.* FROM favorite_locations f
		WHERE f.user_id = @user
		  AND f.geometry && st_expand(c.point, c.reach / (111000 * cos(radians(least(abs(c.lat), 89)))), c.reach / 110000)
		  AND (f.valid_from IS NULL OR f.valid_from <= c.at) AND (f.valid_until IS NULL OR c.at < f.valid_until)
		  AND (f.type = 'POINT' AND st_dwithin(f.geometry::geography, c.point::geography, @radius)
			OR f.type = 'AREA' AND (st_covers(f.geometry, c.point)
				OR st_dwithin(st_boundary(f.geometry)::geography, c.point::geography, @edge)))
		ORDER BY CASE WHEN f.type = 'AREA' AND st_covers(f.geometry, c.point) THEN 1 WHEN f.type = 'AREA' THEN 2 ELSE 3 END,
			st_distance(f.geometry::geography, c.point::geography), st_area(f.geometry), f.id
		LIMIT 1) f`

// addressesSQL finds a known address for each coordinate: the user's own before the shared one, a close one before one
// whose bounding box contains the coordinate. The two halves are separate because each can use its own index.
var addressesSQL = `
	SELECT c.ord - 1 AS i, g.id, g.display_name AS name
	FROM (SELECT ord, st_setsrid(st_makepoint(lon, lat), 4326) AS point
		FROM unnest(@lats::float8[], @lons::float8[]) WITH ORDINALITY AS c(lat, lon, ord)) c
	CROSS JOIN LATERAL (
		SELECT id FROM (` + knownAddress(0, "r.user_id = @user") + ` UNION ALL ` + knownAddress(1, "r.user_id IS NULL") + `) known
		ORDER BY owner, match, last_accessed_at DESC LIMIT 1) best
	JOIN reverse_geocoding_location g ON g.id = best.id`

func knownAddress(order int, owner string) string {
	const near = `(st_dwithin(r.result_coordinates::geography, c.point::geography, @near)
		OR st_dwithin(r.request_coordinates::geography, c.point::geography, @near))`
	return fmt.Sprintf(`
		SELECT r.id, %d AS owner, r.last_accessed_at, CASE WHEN %s THEN 0 ELSE 1 END AS match
		FROM reverse_geocoding_location r
		WHERE %s AND (%s OR r.bounding_box IS NOT NULL AND geopulse_geocoding_bbox_area_km2(r.bounding_box) <= @maxArea
			AND st_contains(r.bounding_box, c.point))`, order, near, owner, near)
}

func matchFavorites(ctx context.Context, tx pg.DB, userID uuid.UUID, radius int, stays []*Event) error {
	lats, lons, times := make([]float64, len(stays)), make([]float64, len(stays)), make([]int64, len(stays))
	for i, stay := range stays {
		lats[i], lons[i], times[i] = geo.Round(stay.Lat), geo.Round(stay.Lon), int64(stay.Start)
	}
	rows, err := tx.Query(ctx, favoritesSQL, pg.Args{"user": userID, "radius": radius, "edge": areaEdgeMeters,
		"lats": lats, "lons": lons, "times": times})
	if err != nil {
		return err
	}
	var i, id int64
	var name string
	var isPoint bool
	var lat, lon float64
	_, err = pgx.ForEachRow(rows, []any{&i, &id, &name, &isPoint, &lat, &lon}, func() error {
		stays[i].Place = Place{Name: name, FavoriteID: id}
		if isPoint {
			stays[i].Lat, stays[i].Lon = lat, lon
		}
		return nil
	})
	return err
}

// knownAddresses finds stored addresses. The result has the index of each coordinate that has one.
func (t *Session) knownAddresses(ctx context.Context, maxArea float64, lats, lons []float64) (map[int]Place, error) {
	rows, err := t.Tx.Query(ctx, addressesSQL, pg.Args{"user": t.UserID, "lats": lats, "lons": lons, "near": cacheRadiusMeters, "maxArea": maxArea})
	if err != nil {
		return nil, err
	}
	known := map[int]Place{}
	var i int
	var place Place
	_, err = pgx.ForEachRow(rows, []any{&i, &place.GeocodingID, &place.Name}, func() error {
		known[i] = place
		return nil
	})
	return known, err
}

// loadAreas returns the user's favorite areas, the smallest first.
func loadAreas(ctx context.Context, tx pg.DB, userID uuid.UUID) ([]Area, error) {
	type row struct {
		ID                    int64
		ValidFrom, ValidUntil pgtype.Timestamptz
		Lons, Lats            []float64
	}
	rows, err := pg.List[row](ctx, tx, `
		SELECT f.id, f.valid_from, f.valid_until, ring.lons, ring.lats
		FROM favorite_locations f, LATERAL (
			SELECT array_agg(st_x(p.geom) ORDER BY p.path) AS lons, array_agg(st_y(p.geom) ORDER BY p.path) AS lats
			FROM st_dumppoints(f.geometry) p) ring
		WHERE f.user_id = @user AND f.type = 'AREA' ORDER BY st_area(f.geometry), f.id`, pg.Args{"user": userID})
	if err != nil {
		return nil, err
	}
	areas := make([]Area, len(rows))
	for i, r := range rows {
		areas[i] = Area{ID: r.ID, Ring: geo.NewRing(r.Lons, r.Lats), From: -1 << 62, Till: 1 << 62}
		if r.ValidFrom.Valid {
			areas[i].From = Micros(r.ValidFrom.Time.UnixMicro())
		}
		if r.ValidUntil.Valid {
			areas[i].Till = Micros(r.ValidUntil.Time.UnixMicro())
		}
	}
	return areas, nil
}

func favoritePoint(ctx context.Context, db pg.DB, id int64) (lat, lon *float64, err error) {
	err = db.QueryRow(ctx, `SELECT max(st_y(geometry)), max(st_x(geometry)) FROM favorite_locations WHERE id = $1 AND type = 'POINT'`, id).Scan(&lat, &lon)
	return lat, lon, err
}

// markRenamed leaves the new name of a favorite to the next rebuild.
func markRenamed(ctx context.Context, tx pg.DB, favoriteID int64) error {
	_, err := tx.Exec(ctx, `UPDATE favorite_locations SET name_refresh_pending = true WHERE id = $1`, favoriteID)
	return err
}

// favoriteUsedSince returns when the timeline or a correction first refers to a favorite, or nil.
func favoriteUsedSince(ctx context.Context, tx pg.DB, userID uuid.UUID, favoriteID int64) (since *time.Time, err error) {
	err = tx.QueryRow(ctx, `
		SELECT least(
			(SELECT min(timestamp) FROM timeline_stays WHERE user_id = @user AND favorite_id = @id),
			(SELECT min(anchor_start) FROM timeline_edits WHERE user_id = @user AND (place_favorite_id = @id
				OR @text IN (payload->>'favoriteId', payload->>'startFavoriteId', payload->>'endFavoriteId', payload->>'rightFavoriteId'))))`,
		pg.Args{"user": userID, "id": favoriteID, "text": strconv.FormatInt(favoriteID, 10)}).Scan(&since)
	return since, err
}

func deleteStaysAt(ctx context.Context, tx pg.DB, userID uuid.UUID, favoriteID int64) error {
	_, err := tx.Exec(ctx, `DELETE FROM timeline_stays WHERE user_id = $1 AND favorite_id = $2`, userID, favoriteID)
	return err
}
