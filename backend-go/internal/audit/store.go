// Package audit records what administrators do, and what users do that administrators should know.
package audit

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type Entry struct {
	Admin    *uuid.UUID // who did it, or nil
	Action   string     // like API_TOKEN_CREATED
	Target   string     // like API_TOKEN
	TargetID string
	Details  map[string]any
	IP       string
}

// Log saves an entry in the transaction that makes the change. The email is kept with it, so it still names the
// administrator after their account is deleted.
func Log(ctx context.Context, tx pg.DB, e Entry) error {
	details, err := json.Marshal(e.Details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (timestamp, admin_user_id, admin_email, action_type, target_type, target_id, details, ip_address)
		VALUES (now(), @admin, (SELECT email FROM users WHERE id = @admin), @action, @target, @id, @details, left(nullif(@ip, ''), 45))`,
		pg.Args{"admin": e.Admin, "action": e.Action, "target": e.Target, "id": e.TargetID, "details": details, "ip": e.IP})
	if err == nil {
		slog.Info("audit", "admin", e.Admin, "action", e.Action, "target", e.Target, "id", e.TargetID)
	}
	return err
}

//openapi:schema AuditLogResponse
type Recorded struct {
	ID          int64                     `json:"id"`
	Timestamp   time.Time                 `json:"timestamp"`
	AdminUserID *uuid.UUID                `json:"adminUserId"`
	AdminEmail  string                    `json:"adminEmail"`
	ActionType  actionType                `json:"actionType"`
	TargetType  *targetType               `json:"targetType"`
	TargetID    *string                   `json:"targetId"`
	Details     web.JSON[*map[string]any] `json:"details"`
	IPAddress   *string                   `json:"ipAddress"`
}

// filter says which entries to list. What is empty does not matter.
type filter struct {
	Action, Target string
	Admin          *uuid.UUID
	From, To       *time.Time
	Limit, Offset  int64
}

func list(ctx context.Context, db pg.DB, f filter) (entries []Recorded, total int64, err error) {
	args := pg.Args{"action": f.Action, "target": f.Target, "admin": f.Admin, "from": f.From, "to": f.To, "limit": f.Limit, "offset": f.Offset}
	const found = `FROM audit_log a LEFT JOIN users u ON u.id = a.admin_user_id
		WHERE (@action::text = '' OR a.action_type = @action) AND (@target::text = '' OR a.target_type = @target)
		  AND (@admin::uuid IS NULL OR a.admin_user_id = @admin)
		  AND (@from::timestamptz IS NULL OR a.timestamp >= @from) AND (@to::timestamptz IS NULL OR a.timestamp <= @to) `
	if err := db.QueryRow(ctx, `SELECT count(*) `+found, args).Scan(&total); err != nil {
		return nil, 0, err
	}
	entries, err = pg.List[Recorded](ctx, db, `SELECT a.id, a.timestamp, a.admin_user_id, coalesce(u.email, a.admin_email, 'Unknown') AS admin_email,
		a.action_type, a.target_type, a.target_id, a.details, a.ip_address `+found+`ORDER BY a.timestamp DESC, a.id DESC LIMIT @limit OFFSET @offset`, args)
	return entries, total, err
}
