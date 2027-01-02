package geocode

import (
	"cmp"
	"context"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

//openapi:schema ReverseGeocodingDTO
type result struct {
	ID              int64     `json:"id"`
	Longitude       float64   `json:"longitude"`
	Latitude        float64   `json:"latitude"`
	DisplayName     string    `json:"displayName"`
	City            *string   `json:"city"`
	Country         *string   `json:"country"`
	ProviderName    string    `json:"providerName"`
	CreatedAt       time.Time `json:"createdAt"`
	LastAccessedAt  time.Time `json:"lastAccessedAt"`
	UserSpecific    bool      `json:"userSpecific"`
	ResultLatitude  *float64  `json:"-"`
	ResultLongitude *float64  `json:"-"`
	Box             []float64 `json:"-"`
	Snapshot        string    `json:"-"`
}

const resultColumns = `g.id, st_x(g.request_coordinates) AS longitude, st_y(g.request_coordinates) AS latitude,
	g.display_name, g.city, g.country, g.provider_name, g.created_at, g.last_accessed_at, g.user_id IS NOT NULL AS user_specific,
	st_y(g.result_coordinates) AS result_latitude, st_x(g.result_coordinates) AS result_longitude,
	CASE WHEN g.bounding_box IS NOT NULL THEN ARRAY[st_xmin(g.bounding_box), st_ymin(g.bounding_box),
		st_xmax(g.bounding_box), st_ymax(g.bounding_box)] END AS box,
	jsonb_build_array(g.display_name, g.city, g.country, g.provider_name, g.request_coordinates::text,
		g.result_coordinates::text, g.bounding_box::text, g.user_id)::text AS snapshot`

const usedByStays = `EXISTS (SELECT 1 FROM timeline_stays s WHERE s.user_id = @user AND s.geocoding_id = g.id)`
const appearsOnPage = `(g.user_id = @user OR (g.user_id IS NULL AND ` + usedByStays + `))`

// VisibleResult is the condition for results @user may see: their own, and shared ones that their stays or corrections use. The table is g.
const VisibleResult = `(g.user_id = @user OR (g.user_id IS NULL AND (` + usedByStays + ` OR EXISTS (
	SELECT 1 FROM timeline_edits e WHERE e.user_id = @user AND (
		e.place_geocoding_id = g.id OR g.id::text IN (e.payload->>'geocodingId', e.payload->>'startGeocodingId',
		e.payload->>'endGeocodingId', e.payload->>'rightGeocodingId', e.before_values->>'geocodingId'))))))`

type resultFilter struct {
	provider, search, field, direction string
	page, limit                        int
}

var sortColumns = map[string]string{
	"displayname": "display_name", "city": "city", "country": "country", "providername": "provider_name", "createdat": "created_at",
}

const filteredResults = ` FROM reverse_geocoding_location g WHERE ` + appearsOnPage + `
	AND (@provider = '' OR g.provider_name = @provider)
	AND (@search = '' OR lower(g.display_name) LIKE lower('%' || @search || '%')
		OR lower(g.city) LIKE lower('%' || @search || '%') OR lower(g.country) LIKE lower('%' || @search || '%'))`

func (s store) page(ctx context.Context, userID uuid.UUID, f resultFilter) ([]result, int64, error) {
	args := pg.Args{"user": userID, "provider": filterValue(f.provider), "search": filterValue(f.search),
		"offset": int64(f.page-1) * int64(f.limit), "limit": f.limit}
	var total int64
	if err := s.db.QueryRow(ctx, `SELECT count(*)`+filteredResults, args).Scan(&total); err != nil {
		return nil, 0, err
	}
	field := cmp.Or(sortColumns[strings.ToLower(f.field)], "last_accessed_at")
	direction := " DESC"
	if strings.EqualFold(f.direction, "asc") {
		direction = " ASC"
	}
	rows, err := pg.List[result](ctx, s.db, `SELECT `+resultColumns+filteredResults+
		` ORDER BY `+field+direction+`, g.id DESC OFFSET @offset LIMIT @limit`, args)
	return rows, total, err
}

func filterValue(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return value
}

func (s store) visible(ctx context.Context, userID uuid.UUID, id int64) (*result, error) {
	return pg.One[result](ctx, s.db, `SELECT `+resultColumns+` FROM reverse_geocoding_location g WHERE g.id = @id AND `+VisibleResult,
		pg.Args{"id": id, "user": userID})
}

type distinctValues struct {
	Cities, Countries, Providers []string
}

func (s store) distinct(ctx context.Context, userID uuid.UUID) (values distinctValues, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT coalesce(array_agg(DISTINCT city ORDER BY city) FILTER (WHERE btrim(city) <> ''), '{}'),
			coalesce(array_agg(DISTINCT country ORDER BY country) FILTER (WHERE btrim(country) <> ''), '{}'),
			coalesce(array_agg(DISTINCT provider_name ORDER BY provider_name) FILTER (WHERE provider_name IS NOT NULL), '{}')
		FROM reverse_geocoding_location g WHERE `+appearsOnPage, pg.Args{"user": userID}).Scan(&values.Cities, &values.Countries, &values.Providers)
	return values, err
}

func (s store) editable(ctx context.Context, userID uuid.UUID, id int64, a *Address, maxArea float64) (*result, error) {
	args := pg.Args{"id": id, "user": userID, "name": a.Name, "city": a.City, "country": a.Country, "provider": a.Provider,
		"resultLat": a.ResultLatitude, "resultLon": a.ResultLongitude, "box": a.Box, "area": maxArea}
	const newResult = `st_setsrid(st_makepoint(@resultLon, @resultLat), 4326)`
	const newBox = `(SELECT CASE WHEN geopulse_geocoding_bbox_area_km2(box) <= @area THEN box END
			FROM (SELECT st_makeenvelope(b[1], b[2], b[3], b[4], 4326) AS box FROM (SELECT @box::float8[] AS b) edges) envelope)`
	return pg.One[result](ctx, s.db, `
		WITH changed AS (
			UPDATE reverse_geocoding_location SET name_edited = @provider = '' AND (name_edited OR display_name <> @name), display_name = @name, city = @city, country = @country,
				provider_name = coalesce(nullif(@provider, ''), provider_name),
				result_coordinates = CASE WHEN @provider = '' THEN result_coordinates ELSE `+newResult+` END,
				bounding_box = CASE WHEN @provider = '' THEN bounding_box ELSE `+newBox+` END, last_accessed_at = now()
			WHERE id = @id AND user_id = @user RETURNING *
		), copied AS (
			INSERT INTO reverse_geocoding_location (id, request_coordinates, result_coordinates, bounding_box, display_name,
				provider_name, city, country, created_at, last_accessed_at, user_id, name_edited)
			SELECT nextval('reverse_geocoding_location_seq'), request_coordinates,
				CASE WHEN @provider = '' THEN result_coordinates ELSE `+newResult+` END,
				CASE WHEN @provider <> '' THEN `+newBox+`
					WHEN geopulse_geocoding_bbox_area_km2(bounding_box) <= @area THEN bounding_box END,
				@name, coalesce(nullif(@provider, ''), provider_name), @city, @country, now(), now(), @user, @provider = '' AND display_name <> @name
			FROM reverse_geocoding_location WHERE id = @id AND user_id IS NULL RETURNING *
		)
		SELECT `+resultColumns+` FROM (SELECT * FROM changed UNION ALL SELECT * FROM copied) g`, args)
}

func (s store) resultIDs(ctx context.Context, userID uuid.UUID, provider string) ([]int64, error) {
	rows, err := pg.List[struct{ ID int64 }](ctx, s.db, `SELECT g.id`+filteredResults+` ORDER BY g.last_accessed_at DESC, g.id DESC`,
		pg.Args{"user": userID, "provider": filterValue(provider), "search": ""})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	return ids, nil
}
