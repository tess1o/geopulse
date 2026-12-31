package user

import (
	"context"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// sortable are the fields accounts can be sorted by, with the names in the API.
var sortable = map[string]string{"id": "u.id", "email": "u.email", "fullName": "u.full_name", "role": "u.role", "active": "u.is_active", "isActive": "u.is_active",
	"emailVerified": "u.emailverified", "timezone": "u.timezone", "createdAt": "u.created_at", "updatedAt": "u.updated_at"}

const foundAccounts = ` WHERE @text::text = '' OR lower(u.email) LIKE @text OR lower(u.full_name) LIKE @text`

func like(text string) string {
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return "%" + strings.ToLower(text) + "%"
}

func (s store) countAccounts(ctx context.Context, text string) (n int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM users u`+foundAccounts, pg.Args{"text": like(text)}).Scan(&n)
	return n, err
}

// selectAccounts counts points only of users who are not being deleted. The page is chosen first, so only its users are counted.
const selectAccounts = `
	SELECT u.id, u.email, u.full_name, u.role, u.is_active, u.emailverified AS email_verified, u.avatar, u.timezone, u.created_at, u.updated_at,
		coalesce(u.password_hash, '') ~ '\S' AS has_password,
		ARRAY(SELECT c.provider_name::text FROM user_oidc_connections c WHERE c.user_id = u.id ORDER BY c.provider_name) AS linked_providers,
		CASE WHEN NOT d.pending THEN (SELECT count(*) FROM gps_points p WHERE p.user_id = u.id) END AS gps_points_count,
		CASE WHEN NOT d.pending THEN (SELECT max(p.timestamp) FROM gps_points p WHERE p.user_id = u.id) END AS last_gps_point_at
	FROM users u CROSS JOIN LATERAL (
		SELECT EXISTS (SELECT 1 FROM user_deletions d WHERE d.user_id = u.id AND d.status <> 'COMPLETED') AS pending) d `

func (s store) accounts(ctx context.Context, q Search) ([]Account, error) {
	order := sortable[q.SortBy]
	if q.Descending {
		order += " DESC"
	}
	return pg.List[Account](ctx, s.db, selectAccounts+foundAccounts+` ORDER BY `+order+`, u.id LIMIT @limit OFFSET @offset`,
		pg.Args{"text": like(q.Text), "limit": q.Limit, "offset": q.Offset})
}

// account returns nil when there is no such user.
func (s store) account(ctx context.Context, id uuid.UUID) (*Account, error) {
	return pg.One[Account](ctx, s.db, selectAccounts+`WHERE u.id = @id`, pg.Args{"id": id})
}

// addDeletions fills in who of them is being deleted.
func (s store) addDeletions(ctx context.Context, accounts []Account) error {
	ids := make([]uuid.UUID, len(accounts))
	for i, a := range accounts {
		ids[i] = a.ID
	}
	deletions, err := pg.Refs[Deletion](ctx, s.db, selectDeletions+`WHERE user_id = ANY(@ids) AND status <> 'COMPLETED'`, pg.Args{"ids": ids})
	for _, d := range deletions {
		for i := range accounts {
			if accounts[i].ID == d.UserID {
				accounts[i].Deletion = d
			}
		}
	}
	return err
}

func (s store) setActive(ctx context.Context, id uuid.UUID, active bool) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET is_active = @active, updated_at = now() WHERE id = @id`, pg.Args{"id": id, "active": active})
	return err
}

func (s store) setRole(ctx context.Context, id uuid.UUID, role string) error {
	_, err := s.db.Exec(ctx, `UPDATE users SET role = @role, updated_at = now() WHERE id = @id`, pg.Args{"id": id, "role": role})
	return err
}

// activate returns false when the account was not disabled.
func (s store) activate(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := s.db.Exec(ctx, `UPDATE users SET is_active = true, updated_at = now() WHERE id = @id AND NOT is_active`, pg.Args{"id": id})
	return tag.RowsAffected() > 0, err
}
