package audit

import (
	"net/http"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

//openapi:schema ActionType
type actionType string

const (
	actionTypeSettingChanged                      actionType = "SETTING_CHANGED"
	actionTypeSettingReset                        actionType = "SETTING_RESET"
	actionTypeAdminSettingsExported               actionType = "ADMIN_SETTINGS_EXPORTED"
	actionTypeAdminSettingsImported               actionType = "ADMIN_SETTINGS_IMPORTED"
	actionTypeAdminFullBackupCreated              actionType = "ADMIN_FULL_BACKUP_CREATED"
	actionTypeAdminFullBackupDownloaded           actionType = "ADMIN_FULL_BACKUP_DOWNLOADED"
	actionTypeAdminFullBackupImported             actionType = "ADMIN_FULL_BACKUP_IMPORTED"
	actionTypeAdminFullBackupDeleted              actionType = "ADMIN_FULL_BACKUP_DELETED"
	actionTypeAdminFullRestoreRetried             actionType = "ADMIN_FULL_RESTORE_RETRIED"
	actionTypeAdminFullRestoreDiscarded           actionType = "ADMIN_FULL_RESTORE_DISCARDED"
	actionTypeUserEnabled                         actionType = "USER_ENABLED"
	actionTypeUserDisabled                        actionType = "USER_DISABLED"
	actionTypeUserDeletionRequested               actionType = "USER_DELETION_REQUESTED"
	actionTypeUserDeleted                         actionType = "USER_DELETED"
	actionTypeUserRoleChanged                     actionType = "USER_ROLE_CHANGED"
	actionTypeUserPasswordReset                   actionType = "USER_PASSWORD_RESET"
	actionTypeOidcProviderCreated                 actionType = "OIDC_PROVIDER_CREATED"
	actionTypeOidcProviderUpdated                 actionType = "OIDC_PROVIDER_UPDATED"
	actionTypeOidcProviderDeleted                 actionType = "OIDC_PROVIDER_DELETED"
	actionTypeOidcProviderReset                   actionType = "OIDC_PROVIDER_RESET"
	actionTypeInvitationCreated                   actionType = "INVITATION_CREATED"
	actionTypeInvitationRevoked                   actionType = "INVITATION_REVOKED"
	actionTypeApiTokenCreated                     actionType = "API_TOKEN_CREATED"
	actionTypeApiTokenUpdated                     actionType = "API_TOKEN_UPDATED"
	actionTypeApiTokenRevoked                     actionType = "API_TOKEN_REVOKED"
	actionTypeApiTokenAdminRevoked                actionType = "API_TOKEN_ADMIN_REVOKED"
	actionTypeTimelineRegenerationCampaignCreated actionType = "TIMELINE_REGENERATION_CAMPAIGN_CREATED"
	actionTypeTimelineRegenerationCampaignRetried actionType = "TIMELINE_REGENERATION_CAMPAIGN_RETRIED"
	actionTypeMapMatchingHistoricalRebuild        actionType = "MAP_MATCHING_HISTORICAL_REBUILD"
	actionTypeMapMatchingCacheCleared             actionType = "MAP_MATCHING_CACHE_CLEARED"
	actionTypeGeocodingCachePurged                actionType = "GEOCODING_CACHE_PURGED"
	actionTypeAdminLogin                          actionType = "ADMIN_LOGIN"
)

var actions = []actionType{actionTypeSettingChanged, actionTypeSettingReset, actionTypeAdminSettingsExported, actionTypeAdminSettingsImported, actionTypeAdminFullBackupCreated, actionTypeAdminFullBackupDownloaded, actionTypeAdminFullBackupImported, actionTypeAdminFullBackupDeleted, actionTypeAdminFullRestoreRetried, actionTypeAdminFullRestoreDiscarded, actionTypeUserEnabled, actionTypeUserDisabled, actionTypeUserDeletionRequested, actionTypeUserDeleted, actionTypeUserRoleChanged, actionTypeUserPasswordReset, actionTypeOidcProviderCreated, actionTypeOidcProviderUpdated, actionTypeOidcProviderDeleted, actionTypeOidcProviderReset, actionTypeInvitationCreated, actionTypeInvitationRevoked, actionTypeApiTokenCreated, actionTypeApiTokenUpdated, actionTypeApiTokenRevoked, actionTypeApiTokenAdminRevoked, actionTypeTimelineRegenerationCampaignCreated, actionTypeTimelineRegenerationCampaignRetried, actionTypeMapMatchingHistoricalRebuild, actionTypeMapMatchingCacheCleared, actionTypeGeocodingCachePurged, actionTypeAdminLogin}

//openapi:schema TargetType
type targetType string

const (
	targetTypeSetting                      targetType = "SETTING"
	targetTypeUser                         targetType = "USER"
	targetTypeOidcProvider                 targetType = "OIDC_PROVIDER"
	targetTypeInvitation                   targetType = "INVITATION"
	targetTypeApiToken                     targetType = "API_TOKEN"
	targetTypeTimelineRegenerationCampaign targetType = "TIMELINE_REGENERATION_CAMPAIGN"
	targetTypeBackup                       targetType = "BACKUP"
)

var targets = []targetType{targetTypeSetting, targetTypeUser, targetTypeOidcProvider, targetTypeInvitation, targetTypeApiToken, targetTypeTimelineRegenerationCampaign, targetTypeBackup}

type handler struct{ db pg.DB }

func Routes(r *web.Router, db pg.DB) {
	h, api := handler{db}, r.API("Admin: Audit Logs")
	api.Admin("GET /admin/audit-logs", "AdminAuditLogResource_getAuditLogs", h.logs)
}

type auditQuery struct {
	web.Page
	Action, Target string
	Admin          *uuid.UUID
	From, To       *int64
}

func (q *auditQuery) Read(p *web.Parameters) {
	q.Size = 20
	p.Query("page", &q.Number, "Page number, starting at 0.")
	p.Query("size", &q.Size, "Page size, from 1 to 200. Defaults to 20.")
	p.QueryWith("adminUserId", &q.Admin, func(text string) error {
		if err := q.filterError(); err != nil {
			return err
		}
		id, err := uuid.Parse(text)
		if err != nil {
			return problem.NotFound("NOT_FOUND", "Invalid value for adminUserId")
		}
		q.Admin = &id
		return nil
	}, "Only entries for actions by this administrator.")
	p.QueryWith("from", &q.From, q.readTime("from", &q.From), "Only entries at or after this time, in epoch milliseconds.", 1735689600000)
	p.QueryWith("to", &q.To, q.readTime("to", &q.To), "Only entries at or before this time, in epoch milliseconds.", 1767225599000)
	p.Query("actionType", &q.Action, "Only entries with this action type, such as `USER_ROLE_CHANGED`.")
	p.Query("targetType", &q.Target, "Only entries about this kind of target: `SETTING`, `USER`, `OIDC_PROVIDER`, `INVITATION`, `API_TOKEN`, `TIMELINE_REGENERATION_CAMPAIGN`, or `BACKUP`.", "USER")
}

func (q *auditQuery) Validate(c *problem.Check) { q.Page.Check(c, 200) }

func (q *auditQuery) filterError() error {
	c := problem.Check{Query: true}
	q.Validate(&c)
	return c.Err()
}

func (q *auditQuery) readTime(name string, to **int64) func(string) error {
	return func(text string) error {
		if err := q.filterError(); err != nil {
			return err
		}
		ms, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return problem.NotFound("NOT_FOUND", "Invalid value for "+name)
		}
		*to = &ms
		return nil
	}
}

// List audit log entries
//
// Returns administrator actions and security events, newest first, one page at a time, with filters. Each entry has the acting administrator, action,
// target, details, and IP address.
func (h handler) logs(r *http.Request, _ uuid.UUID, q auditQuery) (page web.PageOf[Recorded], err error) {
	f := filter{Action: q.Action, Target: q.Target, Admin: q.Admin, Limit: int64(q.Size), Offset: q.Offset()}
	if q.From != nil {
		f.From = new(time.UnixMilli(*q.From))
	}
	if q.To != nil {
		f.To = new(time.UnixMilli(*q.To))
	}
	if q.Action != "" && !slices.Contains(actions, actionType(q.Action)) {
		return page, problem.BadRequest("BAD_REQUEST", "Invalid action type").With(map[string]any{"actionType": q.Action})
	}
	if q.Target != "" && !slices.Contains(targets, targetType(q.Target)) {
		return page, problem.BadRequest("BAD_REQUEST", "Invalid target type").With(map[string]any{"targetType": q.Target})
	}
	entries, total, err := list(r.Context(), h.db, f)
	return q.Page.Of(entries, total), err
}
