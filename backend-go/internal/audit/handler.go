package audit

import (
	"net/http"
	"slices"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// The values that can be asked for.
var (
	actions = []string{"SETTING_CHANGED", "SETTING_RESET", "ADMIN_SETTINGS_EXPORTED", "ADMIN_SETTINGS_IMPORTED", "ADMIN_FULL_BACKUP_CREATED",
		"ADMIN_FULL_BACKUP_DOWNLOADED", "ADMIN_FULL_BACKUP_IMPORTED", "ADMIN_FULL_BACKUP_DELETED", "ADMIN_FULL_RESTORE_RETRIED", "ADMIN_FULL_RESTORE_DISCARDED",
		"USER_ENABLED", "USER_DISABLED", "USER_DELETION_REQUESTED", "USER_DELETED", "USER_ROLE_CHANGED", "USER_PASSWORD_RESET", "OIDC_PROVIDER_CREATED",
		"OIDC_PROVIDER_UPDATED", "OIDC_PROVIDER_DELETED", "OIDC_PROVIDER_RESET", "INVITATION_CREATED", "INVITATION_REVOKED", "API_TOKEN_CREATED",
		"API_TOKEN_UPDATED", "API_TOKEN_REVOKED", "API_TOKEN_ADMIN_REVOKED", "TIMELINE_REGENERATION_CAMPAIGN_CREATED", "TIMELINE_REGENERATION_CAMPAIGN_RETRIED",
		"MAP_MATCHING_HISTORICAL_REBUILD", "MAP_MATCHING_CACHE_CLEARED", "GEOCODING_CACHE_PURGED", "ADMIN_LOGIN"}
	targets = []string{"SETTING", "USER", "OIDC_PROVIDER", "INVITATION", "API_TOKEN", "TIMELINE_REGENERATION_CAMPAIGN", "BACKUP"}
)

func Routes(r *web.Router, db pg.DB) {
	r.Admin("GET /admin/audit-logs", func(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
		page, err := web.ReadPage(r, 20, 200)
		if err != nil {
			return err
		}
		f := filter{Limit: int64(page.Size), Offset: page.Offset()}
		if f.Admin, err = web.UUID(r, "adminUserId"); err != nil {
			return err
		}
		for name, to := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
			ms, err := web.Integer(r, name)
			if err != nil {
				return err
			}
			if ms != nil {
				*to = new(time.UnixMilli(*ms))
			}
		}
		q := r.URL.Query()
		if f.Action = q.Get("actionType"); f.Action != "" && !slices.Contains(actions, f.Action) {
			return problem.BadRequest("BAD_REQUEST", "Invalid action type").With(map[string]any{"actionType": f.Action})
		}
		if f.Target = q.Get("targetType"); f.Target != "" && !slices.Contains(targets, f.Target) {
			return problem.BadRequest("BAD_REQUEST", "Invalid target type").With(map[string]any{"targetType": f.Target})
		}
		entries, total, err := list(r.Context(), db, f)
		if err != nil {
			return err
		}
		return web.WritePage(w, page, entries, total)
	})
}
