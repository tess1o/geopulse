package place

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

const visitSums = `count(*) AS visit_count, sum(s.stay_duration)::bigint AS total_duration, ` + uniquePlaces + ` AS unique_places`

const middle = `avg(st_y(s.location)) AS latitude, avg(st_x(s.location)) AS longitude`

func (s store) cities(ctx context.Context) ([]CitySummary, error) {
	return pg.List[CitySummary](ctx, s.db, `SELECT `+cityName+` AS city_name, `+countryName+` AS country, `+visitSums+stays+
		` AND `+cityName+` IS NOT NULL GROUP BY 1, 2 ORDER BY visit_count DESC, 1, 2`, pg.Args{"user": s.userID})
}

func (s store) countries(ctx context.Context) ([]CountrySummary, error) {
	return pg.List[CountrySummary](ctx, s.db, `SELECT `+countryName+` AS country_name, count(DISTINCT `+cityName+`) AS city_count, `+visitSums+stays+
		` AND `+countryName+` IS NOT NULL GROUP BY 1 ORDER BY visit_count DESC, 1`, pg.Args{"user": s.userID})
}

func (s store) citiesIn(ctx context.Context, country string) ([]CityInCountry, error) {
	return pg.List[CityInCountry](ctx, s.db, `SELECT `+cityName+` AS city_name, `+visitSums+`, `+middle+stays+
		` AND `+countryName+` = @country AND `+cityName+` IS NOT NULL GROUP BY 1 ORDER BY visit_count DESC, 1`,
		pg.Args{"user": s.userID, "country": country})
}

func (s store) topPlaces(ctx context.Context, where Where, limit int) ([]TopPlace, error) {
	condition, args := s.at(where)
	args["limit"] = limit
	return pg.List[TopPlace](ctx, s.db, `SELECT `+placeType+` AS type, `+placeID+` AS id, s.location_name AS name, count(*) AS visit_count,
		sum(s.stay_duration)::bigint AS total_duration, `+middle+stays+condition+`
		GROUP BY 1, 2, 3 ORDER BY visit_count DESC, total_duration DESC, 1, 2, 3 LIMIT @limit`, args)
}

func (s store) mapPlaces(ctx context.Context, f MapFilter) ([]MapPlace, error) {
	args := pg.Args{"user": s.userID, "from": f.From, "to": f.To, "least": f.MinVisits, "limit": f.Limit}
	conditions := ` AND ` + placeID + ` IS NOT NULL
		AND (@from::timestamptz IS NULL OR s.timestamp >= @from) AND (@to::timestamptz IS NULL OR s.timestamp <= @to)`
	if v := f.View; v != nil {
		args["south"], args["north"], args["west"], args["east"] = v.South, v.North, v.West, v.East
		conditions += ` AND st_y(s.location) BETWEEN @south AND @north AND `
		if v.West <= v.East {
			conditions += `st_x(s.location) BETWEEN @west AND @east`
		} else { // the 180th meridian is in view
			conditions += `(st_x(s.location) >= @west OR st_x(s.location) <= @east)`
		}
	}
	return pg.List[MapPlace](ctx, s.db, `SELECT `+placeType+` AS type, `+placeID+` AS id, max(s.location_name) AS location_name,
		count(*) AS visit_count, max(s.timestamp) AS last_visit, `+middle+`, max(`+cityName+`) AS city, max(`+countryName+`) AS country`+stays+conditions+`
		GROUP BY 1, 2 HAVING count(*) >= @least ORDER BY last_visit DESC, 1, 2 LIMIT @limit`, args)
}

// searches find each kind by a part of its name. A backslash in it has no special meaning, but % and _ have, as in Java.
var searches = map[Kind]string{
	Favorite: `
		SELECT 'place' AS type, f.name, st_y(point) AS latitude, st_x(point) AS longitude, f.name AS display_name, 'favorite' AS category, f.id,
			f.country, (SELECT count(*) FROM timeline_stays s WHERE s.favorite_id = f.id AND s.user_id = @user) AS visit_count, f.valid_from, f.valid_until
		FROM favorite_locations f CROSS JOIN LATERAL st_pointonsurface(f.geometry) point
		WHERE f.user_id = @user AND lower(f.name) LIKE lower(@pattern) ESCAPE ''
		ORDER BY coalesce(f.valid_from > @at::timestamptz, false) OR coalesce(f.valid_until <= @at, false), f.name, f.id LIMIT @limit`,
	Address: `
		SELECT 'place' AS type, g.display_name AS name, st_y(point) AS latitude, st_x(point) AS longitude, g.display_name, 'geocoding' AS category, g.id,
			g.country, (SELECT count(*) FROM timeline_stays s WHERE s.geocoding_id = g.id AND s.user_id = @user) AS visit_count,
			NULL::timestamptz AS valid_from, NULL::timestamptz AS valid_until
		FROM reverse_geocoding_location g CROSS JOIN LATERAL (SELECT coalesce(g.result_coordinates, g.request_coordinates) AS point) at
		WHERE ` + geocode.VisibleResult + ` AND lower(g.display_name) LIKE lower(@pattern) ESCAPE ''
		ORDER BY g.last_accessed_at DESC, g.id LIMIT @limit`,
	City: `
		SELECT 'city' AS type, ` + cityName + ` AS name, ` + region + `, concat_ws(', ', ` + cityName + `, ` + countryName + `) AS display_name,
			` + countryName + ` AS country, count(*) AS visit_count` + stays + ` AND lower(` + cityName + `) LIKE lower(@pattern) ESCAPE ''
		GROUP BY ` + cityName + `, ` + countryName + ` ORDER BY visit_count DESC, name, country LIMIT @limit`,
	Country: `
		SELECT 'country' AS type, ` + countryName + ` AS name, ` + region + `, ` + countryName + ` AS display_name,
			NULL AS country, count(*) AS visit_count` + stays + ` AND lower(` + countryName + `) LIKE lower(@pattern) ESCAPE ''
		GROUP BY ` + countryName + ` ORDER BY visit_count DESC, name LIMIT @limit`,
}

// region fills the columns that only places have.
const region = `NULL::float8 AS latitude, NULL::float8 AS longitude, NULL AS category, NULL::bigint AS id,
	NULL::timestamptz AS valid_from, NULL::timestamptz AS valid_until`

func (s store) search(ctx context.Context, kind Kind, text string, at *time.Time, limit int) ([]Match, error) {
	args := pg.Args{"user": s.userID, "pattern": "%" + text + "%", "limit": limit}
	if kind == Favorite {
		args["at"] = at
	}
	return pg.List[Match](ctx, s.db, searches[kind], args)
}
