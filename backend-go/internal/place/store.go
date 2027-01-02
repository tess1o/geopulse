package place

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// store reads the places and stays of one user.
type store struct {
	db     pg.DB
	userID uuid.UUID
}

func (s store) timezone(ctx context.Context) (name string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(timezone, '') FROM users WHERE id = @user`, pg.Args{"user": s.userID}).Scan(&name)
	return name, err
}

// place is a favorite or an address.
type place struct {
	Name          string
	City, Country *string
	Provider      *string    // of an address
	HistoryID     *uuid.UUID // of a favorite
	IsArea        bool
	Latitude      float64 // of an area: of a point inside
	Longitude     float64
	North, East   *float64 // the bounds of an area, or of an address that has some
	South, West   *float64
	Outline       jsontext.Value // of an area
}

func (p *place) geometry() Geometry {
	g := Geometry{Type: "point", Latitude: p.Latitude, Longitude: p.Longitude, Coordinates: placeOutline(p.Outline)}
	if p.IsArea {
		g.Type = "area"
	}
	if p.North != nil {
		g.NorthEast, g.SouthWest = &[2]float64{*p.North, *p.East}, &[2]float64{*p.South, *p.West}
	}
	return g
}

const selectFavorite = `
	SELECT f.name, f.city, f.country, NULL AS provider, f.history_id, f.type = 'AREA' AS is_area,
		st_y(inside.point) AS latitude, st_x(inside.point) AS longitude, st_ymax(area) AS north, st_xmax(area) AS east,
		st_ymin(area) AS south, st_xmin(area) AS west, st_asgeojson(st_flipcoordinates(area), 15)::jsonb #> '{coordinates,0}' AS outline
	FROM favorite_locations f
	CROSS JOIN LATERAL (SELECT CASE WHEN f.type = 'AREA' THEN st_pointonsurface(f.geometry) ELSE f.geometry END AS point) inside
	CROSS JOIN LATERAL (SELECT CASE WHEN f.type = 'AREA' THEN f.geometry END AS area) shape
	WHERE f.id = @id AND f.user_id = @user`

const selectAddress = `
	SELECT g.display_name AS name, g.city, g.country, g.provider_name AS provider, NULL::uuid AS history_id, false AS is_area,
		st_y(point) AS latitude, st_x(point) AS longitude, st_ymax(g.bounding_box) AS north, st_xmax(g.bounding_box) AS east,
		st_ymin(g.bounding_box) AS south, st_xmin(g.bounding_box) AS west, NULL::jsonb AS outline
	FROM reverse_geocoding_location g
	CROSS JOIN LATERAL (SELECT coalesce(g.result_coordinates, g.request_coordinates) AS point) at
	WHERE g.id = @id AND ` + geocode.VisibleResult

// place returns nil when there is no such place, or none this user may see.
func (s store) place(ctx context.Context, where Where) (*place, error) {
	args := pg.Args{"id": where.ID, "user": s.userID}
	switch where.Kind {
	case Favorite:
		return pg.One[place](ctx, s.db, selectFavorite, args)
	case Address:
		return pg.One[place](ctx, s.db, selectAddress, args)
	}
	return nil, nil
}

type nearFavorite struct {
	Name        string
	Inside      bool // the coordinate is in this area
	Latitude    float64
	Longitude   float64 // where the favorite is nearest to the coordinate
	TotalVisits int64
}

func (s store) nearFavorite(ctx context.Context, id int64, lat, lon float64) (*nearFavorite, error) {
	return pg.One[nearFavorite](ctx, s.db, `
		SELECT f.name, f.type = 'AREA' AND st_contains(f.geometry, p) AS inside, st_y(nearest) AS latitude, st_x(nearest) AS longitude,
			(SELECT count(*) FROM timeline_stays s WHERE s.favorite_id = f.id AND s.user_id = @user) AS total_visits
		FROM favorite_locations f
		CROSS JOIN LATERAL (SELECT st_setsrid(st_makepoint(@lon, @lat), 4326) AS p) point
		CROSS JOIN LATERAL (SELECT st_closestpoint(f.geometry, p) AS nearest) closest
		WHERE f.id = @id AND f.user_id = @user`, pg.Args{"id": id, "user": s.userID, "lat": lat, "lon": lon})
}

// photoWindow returns nil when there is no such place.
func (s store) photoWindow(ctx context.Context, where Where, radius float64) (*PhotoWindow, error) {
	target := `SELECT f.geometry AS target FROM favorite_locations f WHERE f.id = @id AND f.user_id = @user`
	if where.Kind == Address {
		target = `SELECT coalesce(g.result_coordinates, g.request_coordinates) AS target FROM reverse_geocoding_location g
			WHERE g.id = @id AND ` + geocode.VisibleResult
	} else if where.Kind != Favorite {
		return nil, nil
	}
	return pg.One[PhotoWindow](ctx, s.db, `
		SELECT min(s.timestamp) AS min_visit, max(s.timestamp + s.stay_duration * interval '1 second') AS max_visit,
			count(s.id) AS nearby_stay_count, @radius::float8 AS radius_meters
		FROM (`+target+`) place
		LEFT JOIN timeline_stays s ON s.user_id = @user AND st_dwithin(s.location::geography, target::geography, @radius)
		GROUP BY target`, pg.Args{"id": where.ID, "user": s.userID, "radius": radius})
}

// stays are those of the user with their favorite or address. A stay has only one of the two.
const stays = ` FROM timeline_stays s
	LEFT JOIN favorite_locations f ON f.id = s.favorite_id
	LEFT JOIN reverse_geocoding_location g ON g.id = s.geocoding_id
	WHERE s.user_id = @user`

const (
	cityName    = `coalesce(f.city, g.city)`
	countryName = `coalesce(f.country, g.country)`
	placeType   = `CASE WHEN s.favorite_id IS NOT NULL THEN 'favorite' ELSE 'geocoding' END`
	placeID     = `coalesce(s.favorite_id, s.geocoding_id)`

	uniquePlaces = `count(DISTINCT (` + placeType + `, ` + placeID + `)) FILTER (WHERE ` + placeID + ` IS NOT NULL)`
)

// at selects the stays at a place or in a region.
func (s store) at(where Where) (condition string, args pg.Args) {
	args = pg.Args{"user": s.userID}
	switch where.Kind {
	case Favorite:
		condition, args["place"] = ` AND s.favorite_id = @place`, where.ID
	case Address:
		condition, args["place"] = ` AND s.geocoding_id = @place`, where.ID
	case City:
		condition, args["place"] = ` AND `+cityName+` = @place`, where.Name
	case Country:
		condition, args["place"] = ` AND `+countryName+` = @place`, where.Name
	default:
		condition = ` AND false`
	}
	return condition, args
}

type statistics struct {
	Statistics
	UniquePlaces int64
	Country      *string // the most frequent one: cities in several countries have the same name
	Latitude     float64 // the middle of the visits
	Longitude    float64
}

func (s store) statistics(ctx context.Context, where Where) (*statistics, error) {
	condition, args := s.at(where)
	return pg.One[statistics](ctx, s.db, `
		SELECT count(*) AS total_visits,
			count(*) FILTER (WHERE s.timestamp >= now() - interval '7 days') AS visits_this_week,
			count(*) FILTER (WHERE s.timestamp >= now() - interval '30 days') AS visits_this_month,
			count(*) FILTER (WHERE s.timestamp >= now() - interval '365 days') AS visits_this_year,
			coalesce(sum(s.stay_duration), 0)::bigint AS total_duration, coalesce(trunc(avg(s.stay_duration)), 0)::bigint AS average_duration,
			coalesce(min(s.stay_duration), 0) AS min_duration, coalesce(max(s.stay_duration), 0) AS max_duration,
			min(s.timestamp) AS first_visit, max(s.timestamp) AS last_visit, `+uniquePlaces+` AS unique_places,
			mode() WITHIN GROUP (ORDER BY `+countryName+`) AS country,
			coalesce(avg(st_y(s.location)), 0) AS latitude, coalesce(avg(st_x(s.location)), 0) AS longitude`+stays+condition, args)
}

func (s store) count(ctx context.Context, where Where) (total int64, err error) {
	condition, args := s.at(where)
	err = s.db.QueryRow(ctx, `SELECT count(*)`+stays+condition, args).Scan(&total)
	return total, err
}

// arrivals returns when visits began, the oldest first.
func (s store) arrivals(ctx context.Context, where Where) ([]time.Time, error) {
	condition, args := s.at(where)
	rows, err := s.db.Query(ctx, `SELECT s.timestamp`+stays+condition+` ORDER BY s.timestamp`, args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[time.Time])
}

var sortColumns = map[string]string{"stayduration": "s.stay_duration", "locationname": "s.location_name"}

func (s store) selectVisits(where Where, sortBy string, ascending bool) (statement string, args pg.Args) {
	condition, args := s.at(where)
	city, direction := `NULL`, ` DESC`
	if where.Kind == City || where.Kind == Country {
		city = `CASE WHEN g.id IS NOT NULL THEN g.city ELSE f.city END`
	}
	if ascending {
		direction = ` ASC`
	}
	order := ` ORDER BY `
	if column, ok := sortColumns[strings.ToLower(sortBy)]; ok {
		order += column + direction + `, `
	}
	return `SELECT s.id, s.timestamp, s.stay_duration, st_y(s.location) AS latitude, st_x(s.location) AS longitude, s.location_name, ` +
		city + ` AS city` + stays + condition + order + `s.timestamp` + direction + `, s.id` + direction, args
}

func (s store) visits(ctx context.Context, where Where, page Page) ([]Visit, error) {
	statement, args := s.selectVisits(where, page.SortBy, page.Ascending)
	args["offset"], args["limit"] = int64(page.Number)*int64(page.Size), page.Size
	return pg.List[Visit](ctx, s.db, statement+` OFFSET @offset LIMIT @limit`, args)
}

// eachVisit hands over all visits one after another, without holding them in memory.
func (s store) eachVisit(ctx context.Context, where Where, sortBy string, ascending bool, work func(*Visit) error) error {
	statement, args := s.selectVisits(where, sortBy, ascending)
	rows, err := s.db.Query(ctx, statement, args)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		visit, err := pgx.RowToStructByName[Visit](rows)
		if err != nil {
			return err
		}
		if err := work(&visit); err != nil {
			return err
		}
	}
	return rows.Err()
}
