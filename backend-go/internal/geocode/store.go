package geocode

import (
	"context"
	"slices"
	"strings"
	"time"
	"uuid"

	"golang.org/x/text/unicode/norm"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

type Custom struct {
	Name, DisplayName, Type, URL string
	Enabled                      bool
	Language, HeadersJSON        *string
	HeadersKeyID                 *string
	DelayMS                      *int
	ID                           int64
	CreatedAt, UpdatedAt         time.Time
}

const customColumns = `name, display_name, type, url, enabled, language, headers_json, headers_key_id, delay_ms, id, created_at, updated_at`

func (s store) customByName(ctx context.Context, name string) (*Custom, error) {
	return pg.One[Custom](ctx, s.db, `SELECT `+customColumns+` FROM geocoding_provider_configs WHERE name = @name`, pg.Args{"name": name})
}

func (s store) custom(ctx context.Context) ([]*Custom, error) {
	return pg.Refs[Custom](ctx, s.db, `SELECT `+customColumns+` FROM geocoding_provider_configs ORDER BY name`, pg.Args{})
}

func (s store) save(ctx context.Context, a *Address, lat, lon, maxArea float64) (id int64, err error) {
	err = s.db.QueryRow(ctx, `
		INSERT INTO reverse_geocoding_location (id, request_coordinates, result_coordinates, bounding_box, display_name,
			provider_name, city, country, created_at, last_accessed_at)
		SELECT nextval('reverse_geocoding_location_seq'), st_setsrid(st_makepoint(@lon, @lat), 4326), st_setsrid(st_makepoint(@resultLon, @resultLat), 4326),
			CASE WHEN geopulse_geocoding_bbox_area_km2(box) <= @maxArea THEN box END, @name, @provider, @city, @country, now(), now()
		FROM (SELECT st_makeenvelope(b[1], b[2], b[3], b[4], 4326) AS box FROM (SELECT @box::float8[] AS b) edges) answer
		ON CONFLICT (st_asbinary(request_coordinates)) WHERE user_id IS NULL DO UPDATE
		SET result_coordinates = excluded.result_coordinates, bounding_box = excluded.bounding_box, display_name = excluded.display_name,
			provider_name = excluded.provider_name, city = excluded.city, country = excluded.country, last_accessed_at = now()
		RETURNING id`, pg.Args{"lat": lat, "lon": lon, "resultLat": a.ResultLatitude, "resultLon": a.ResultLongitude,
		"name": a.Name, "provider": a.Provider, "city": a.City, "country": a.Country, "box": a.Box, "maxArea": maxArea}).Scan(&id)
	return id, err
}

func (s store) normalize(ctx context.Context, userID uuid.UUID, city, country string) (string, string, error) {
	var newCity, newCountry *string
	err := s.db.QueryRow(ctx, `
		SELECT (SELECT target_city FROM user_location_normalization_rules
				WHERE user_id = @user AND rule_type = 'CITY' AND source_city_norm = @city ORDER BY id LIMIT 1),
			(SELECT target_country FROM user_location_normalization_rules
				WHERE user_id = @user AND rule_type = 'COUNTRY' AND source_country_norm = @country ORDER BY id LIMIT 1)`,
		pg.Args{"user": userID, "city": ruleKey(city), "country": ruleKey(country)}).Scan(&newCity, &newCountry)
	if newCity != nil {
		city = strings.TrimSpace(*newCity)
	}
	if newCountry != nil {
		country = strings.TrimSpace(*newCountry)
	}
	return city, country, err
}

func ruleKey(name string) string {
	return strings.TrimSpace(strings.ToLower(norm.NFKC.String(strings.TrimSpace(name))))
}

func (s store) normalizedAddress(ctx context.Context, userID uuid.UUID, row *result, a *Address) (*Address, error) {
	city, country, err := s.normalize(ctx, userID, text(a.City), text(a.Country))
	if err != nil {
		return nil, err
	}
	a.City, a.Country = optional(city), optional(country)
	if row.DisplayName == a.Name && row.ProviderName == a.Provider && equal(row.City, a.City) && equal(row.Country, a.Country) &&
		equal(row.ResultLatitude, a.ResultLatitude) && equal(row.ResultLongitude, a.ResultLongitude) && slices.Equal(row.Box, a.Box) {
		return nil, nil
	}
	return a, nil
}

func equal[T comparable](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func text(name *string) string {
	if name == nil {
		return ""
	}
	return *name
}
