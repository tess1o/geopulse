package geonames

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

func (s store) profileTimezone(ctx context.Context, userID uuid.UUID) (value string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(timezone, '') FROM users WHERE id = $1`, userID).Scan(&value)
	return value, err
}

func (s store) hasCities(ctx context.Context) (has bool, err error) {
	return has, s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM geonames_city)`).Scan(&has)
}

func (s store) count(ctx context.Context, table string) (count int, err error) {
	return count, s.db.QueryRow(ctx, `SELECT count(*) FROM `+pgx.Identifier{table}.Sanitize()).Scan(&count)
}

type nearest struct {
	Name        *string // nil when there are no cities
	CountryCode string
	Timezone    string
	Distance    float64 // meters
}

// nearest returns the nearest city of each coordinate. Coordinates are rounded to about a kilometer and looked up once each,
// because most of them are at the same few places. Distances are from there.
func (s store) nearest(ctx context.Context, lats, lons []float64) ([]nearest, error) {
	return pg.List[nearest](ctx, s.db, `
		WITH input AS MATERIALIZED (
			SELECT ord, round(lat::numeric, 2) AS lat, round(lon::numeric, 2) AS lon
			FROM unnest(@lats::float8[], @lons::float8[]) WITH ORDINALITY AS i(lat, lon, ord)
		), found AS MATERIALIZED (
			SELECT c.lat, c.lon, n.*
			FROM (SELECT DISTINCT lat, lon, st_setsrid(st_makepoint(lon::float8, lat::float8), 4326) AS point FROM input) c
			LEFT JOIN LATERAL (
				SELECT g.name, g.country_code, g.timezone, st_distancesphere(st_setsrid(st_makepoint(g.longitude, g.latitude), 4326), c.point) AS distance
				FROM geonames_city g
				ORDER BY st_setsrid(st_makepoint(g.longitude, g.latitude), 4326)::geography <-> c.point::geography LIMIT 1) n ON true
		)
		SELECT name, coalesce(country_code, '') AS country_code, coalesce(timezone, '') AS timezone, coalesce(distance, 0) AS distance
		FROM input JOIN found USING (lat, lon) ORDER BY ord`, pg.Args{"lats": lats, "lons": lons})
}

// country returns the one with most cities in these time zones, or "".
func (s store) country(ctx context.Context, timezones []string) (code string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT coalesce((SELECT trim(country_code) FROM geonames_city WHERE timezone = ANY(@zones) AND country_code IS NOT NULL
			GROUP BY country_code ORDER BY count(*) DESC, country_code LIMIT 1), '')`, pg.Args{"zones": timezones}).Scan(&code)
	return code, err
}

// replace puts new rows into a table instead of the old ones, if there are at least so many. Until then nobody notices. Of rows
// with the same key the last one counts.
func (s store) replace(ctx context.Context, d *dataset, rows pgx.CopyFromSource, least int) (count int, err error) {
	table, key := pgx.Identifier{d.table}.Sanitize(), pgx.Identifier{d.columns[0]}.Sanitize()
	if _, err := s.db.Exec(ctx, `CREATE TEMP TABLE incoming ON COMMIT DROP AS SELECT 0::bigint AS line, t.* FROM `+table+` t WITH NO DATA`); err != nil {
		return 0, err
	}
	if _, err := pg.Copy(ctx, s.db, "incoming", append([]string{"line"}, d.columns...), rows); err != nil {
		return 0, err
	}
	if err := s.db.QueryRow(ctx, `SELECT count(DISTINCT `+key+`) FROM incoming`).Scan(&count); err != nil {
		return 0, err
	}
	if count < least {
		return count, errTooFew(count, least)
	}
	if _, err := s.db.Exec(ctx, `TRUNCATE TABLE `+table); err != nil {
		return 0, err
	}
	var columns string
	for i, name := range d.columns {
		if i > 0 {
			columns += ", "
		}
		columns += pgx.Identifier{name}.Sanitize()
	}
	_, err = s.db.Exec(ctx, `INSERT INTO `+table+` (`+columns+`) SELECT DISTINCT ON (`+key+`) `+columns+` FROM incoming ORDER BY `+key+`, line DESC`)
	return count, err
}

// city returns the nearest city with the name of its country, or "" when it is farther away than within meters.
func (s store) city(ctx context.Context, lat, lon, within float64) (name, country string, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(n.name, ''), coalesce(c.country_name, n.country_code, '') FROM (
			SELECT g.name, g.country_code, st_distancesphere(st_setsrid(st_makepoint(g.longitude, g.latitude), 4326), st_setsrid(st_makepoint(@lon, @lat), 4326)) AS distance
			FROM geonames_city g ORDER BY st_setsrid(st_makepoint(g.longitude, g.latitude), 4326)::geography <-> st_setsrid(st_makepoint(@lon, @lat), 4326)::geography,
				coalesce(g.population, 0) DESC LIMIT 1) n
		LEFT JOIN geonames_country c ON c.iso_alpha2 = n.country_code WHERE n.distance <= @within`, pg.Args{"lat": lat, "lon": lon, "within": within}).Scan(&name, &country)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return name, country, err
}
