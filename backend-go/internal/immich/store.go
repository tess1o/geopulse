package immich

import (
	"context"
	"encoding/json/v2"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// preferences are nil when the user never entered a server.
func (s store) preferences(ctx context.Context, userID uuid.UUID) (*preferences, error) {
	var stored []byte
	err := s.db.QueryRow(ctx, `SELECT jsonb_strip_nulls(immich_preferences)::text FROM users WHERE id = @user`, pg.Args{"user": userID}).Scan(&stored)
	if err != nil || stored == nil {
		return nil, err
	}
	p := new(preferences)
	return p, json.Unmarshal(stored, p)
}

func (s store) save(ctx context.Context, userID uuid.UUID, p preferences) error {
	text, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE users SET immich_preferences = @preferences, updated_at = now() WHERE id = @user`, pg.Args{"user": userID, "preferences": text})
	return err
}

func (s store) timezone(ctx context.Context, userID uuid.UUID) (name string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(timezone, '') FROM users WHERE id = @user`, pg.Args{"user": userID}).Scan(&name)
	return name, err
}

// tracked returns the numbers of the periods with points that do not come from photos.
func (s store) tracked(ctx context.Context, userID uuid.UUID, starts, ends []time.Time) ([]int, error) {
	rows, err := s.db.Query(ctx, `SELECT (n - 1)::int FROM unnest(@starts::timestamptz[], @ends::timestamptz[]) WITH ORDINALITY AS period(start, "end", n)
		WHERE EXISTS (SELECT 1 FROM gps_points p WHERE p.user_id = @user AND p.timestamp >= start AND p.timestamp < "end" AND p.source_type IS DISTINCT FROM 'IMMICH')`,
		pg.Args{"user": userID, "starts": starts, "ends": ends})
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int])
}
