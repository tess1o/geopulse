package settings

import (
	"context"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// row is a setting somebody has changed.
type row struct {
	Key   string
	Value string // encrypted if it is a secret
	KeyID string
	plain bool `db:"-"` // not encrypted, because it is not stored yet
}

func (s store) load(ctx context.Context) (map[string]row, error) {
	rows, err := pg.List[row](ctx, s.db, `SELECT key, value, coalesce(encryption_key_id, '') AS key_id FROM system_settings`, nil)
	stored := map[string]row{}
	for _, r := range rows {
		stored[r.Key] = r
	}
	return stored, err
}

func (s store) save(ctx context.Context, d *Definition, r row, by *uuid.UUID) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO system_settings (key, value, value_type, category, description, updated_by, updated_at, encryption_key_id)
		VALUES (@key, @value, @type, @category, @description, @by, now(), nullif(@keyID, ''))
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_by = excluded.updated_by, updated_at = excluded.updated_at,
			encryption_key_id = excluded.encryption_key_id`,
		pg.Args{"key": d.Key, "value": r.Value, "type": d.Type, "category": d.Category(), "description": d.Description, "by": by, "keyID": r.KeyID})
	return err
}

func (s store) remove(ctx context.Context, key string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM system_settings WHERE key = @key`, pg.Args{"key": key})
	return err
}

// removeExcept brings back the defaults of all other settings.
func (s store) removeExcept(ctx context.Context, keys []string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM system_settings WHERE key <> ALL(@keys)`, pg.Args{"keys": keys})
	return err
}
