package geocode

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

func (s store) customByDisplayName(ctx context.Context) ([]*Custom, error) {
	return pg.Refs[Custom](ctx, s.db, `SELECT `+customColumns+` FROM geocoding_provider_configs ORDER BY display_name, name`, nil)
}

func (c *Custom) args() pg.Args {
	return pg.Args{"name": c.Name, "display": c.DisplayName, "type": c.Type, "url": c.URL, "enabled": c.Enabled, "language": c.Language,
		"headers": c.HeadersJSON, "keyID": c.HeadersKeyID, "delay": c.DelayMS}
}

// insertCustom returns nil when there is a provider with this name.
func (s store) insertCustom(ctx context.Context, c *Custom) (*Custom, error) {
	return pg.One[Custom](ctx, s.db, `
		INSERT INTO geocoding_provider_configs (id, name, display_name, type, url, enabled, language, headers_json, headers_key_id, delay_ms, created_at, updated_at)
		VALUES (nextval('geocoding_provider_configs_seq'), @name, @display, @type, @url, @enabled, @language, @headers, @keyID, @delay, now(), now())
		ON CONFLICT (name) DO NOTHING RETURNING `+customColumns, c.args())
}

// updateCustom returns nil when there is no provider with the old name, or another one has the new name.
func (s store) updateCustom(ctx context.Context, name string, c *Custom) (*Custom, error) {
	args := c.args()
	args["old"] = name
	changed, err := pg.One[Custom](ctx, s.db, `
		UPDATE geocoding_provider_configs SET name = @name, display_name = @display, type = @type, url = @url, enabled = @enabled, language = @language,
			headers_json = @headers, headers_key_id = @keyID, delay_ms = @delay, updated_at = now()
		WHERE name = @old RETURNING `+customColumns, args)
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" {
		return nil, nil
	}
	return changed, err
}

func (s store) deleteCustom(ctx context.Context, name string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM geocoding_provider_configs WHERE name = @name`, pg.Args{"name": name})
	return err
}

func (s store) deleteCustomExcept(ctx context.Context, names []string) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM geocoding_provider_configs WHERE name <> ALL(@names)`, pg.Args{"names": names})
	return tag.RowsAffected(), err
}

// unused are shared addresses that no stay and no correction has. A rebuild looks up addresses long before it saves the stays that refer to them, and
// would lose those that are deleted in between, so nobody may have looked them up for a day.
const unused = `g.user_id IS NULL AND coalesce(g.last_accessed_at, '-infinity') < now() - interval '1 day' AND NOT EXISTS (SELECT 1 FROM timeline_stays s WHERE s.geocoding_id = g.id)
	AND NOT EXISTS (SELECT 1 FROM timeline_edits e WHERE e.place_geocoding_id = g.id)
	AND g.id::text NOT IN (SELECT v FROM timeline_edits e CROSS JOIN LATERAL (VALUES (e.payload->>'geocodingId'), (e.payload->>'startGeocodingId'),
		(e.payload->>'endGeocodingId'), (e.payload->>'rightGeocodingId'), (e.before_values->>'geocodingId')) ids(v) WHERE v IS NOT NULL)`

func (s store) countUnused(ctx context.Context) (n int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM reverse_geocoding_location g WHERE `+unused).Scan(&n)
	return n, err
}

// lockCache waits for everybody who is about to store the ID of an address, see generation.KeepAddresses.
func (s store) lockCache(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock(@key)`, pg.Args{"key": int64(0x47504C47454F4341)})
	return err
}

func (s store) deleteUnused(ctx context.Context, most int) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM reverse_geocoding_location WHERE id = ANY(ARRAY(
		SELECT g.id FROM reverse_geocoding_location g WHERE `+unused+` LIMIT @most))`, pg.Args{"most": most})
	return tag.RowsAffected(), err
}
