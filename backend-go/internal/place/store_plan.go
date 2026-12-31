package place

import (
	"context"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// forPlan returns favorites, those that apply at a time first, and then addresses.
func (s store) forPlan(ctx context.Context, text string, at time.Time, most int) ([]PlanPlace, error) {
	args := pg.Args{"user": s.userID, "pattern": "%" + text + "%", "at": at, "most": most}
	favorites, err := pg.List[PlanPlace](ctx, s.db, `
		SELECT 'favorite-' || lower(f.type) AS source_type, f.name AS title, nullif(concat_ws(' • ', nullif(btrim(f.city), ''), nullif(btrim(f.country), '')), '') AS subtitle,
			st_y(point) AS latitude, st_x(point) AS longitude, f.id AS favorite_id, lower(f.type) AS favorite_type, NULL::bigint AS geocoding_id, NULL AS provider_name,
			f.valid_from, f.valid_until, CASE WHEN f.valid_until <= @at THEN 'PAST' WHEN f.valid_from > @at THEN 'SCHEDULED' ELSE 'ACTIVE' END AS favorite_status
		FROM favorite_locations f CROSS JOIN LATERAL (SELECT CASE WHEN f.type = 'POINT' THEN f.geometry ELSE st_pointonsurface(f.geometry) END AS point) inside
		WHERE f.user_id = @user AND lower(f.name) LIKE lower(@pattern) ESCAPE ''
		ORDER BY coalesce(f.valid_from > @at, false) OR coalesce(f.valid_until <= @at, false), f.name, f.id LIMIT @most`, args)
	if err != nil {
		return nil, err
	}
	delete(args, "at")
	addresses, err := pg.List[PlanPlace](ctx, s.db, `
		SELECT 'geocoding' AS source_type, g.display_name AS title,
			nullif(concat_ws(' • ', nullif(btrim(g.city), ''), nullif(btrim(g.country), ''), nullif(btrim(g.provider_name), '')), '') AS subtitle,
			st_y(point) AS latitude, st_x(point) AS longitude, NULL::bigint AS favorite_id, NULL AS favorite_type, g.id AS geocoding_id, g.provider_name,
			NULL::timestamptz AS valid_from, NULL::timestamptz AS valid_until, NULL AS favorite_status
		FROM reverse_geocoding_location g CROSS JOIN LATERAL (SELECT coalesce(g.result_coordinates, g.request_coordinates) AS point) at
		WHERE `+geocode.VisibleResult+` AND lower(g.display_name) LIKE lower(@pattern) ESCAPE ''
		ORDER BY g.last_accessed_at DESC, g.id LIMIT @most`, args)
	return append(favorites, addresses...), err
}
