package auth

import (
	"context"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// usable locks a user out as soon as an administrator disables them or their deletion is requested.
const usable = `u.is_active AND NOT EXISTS (SELECT 1 FROM user_deletions d WHERE d.user_id = u.id AND d.status <> 'COMPLETED')`

// session is a row of user_sessions. Only hashes of tokens are stored, so a leaked database has no usable sessions.
type session struct {
	ID                uuid.UUID
	UserID            uuid.UUID
	Role              string
	LastSeenAt        time.Time
	AbsoluteExpiresAt time.Time
}

func (s store) insertSession(ctx context.Context, id uuid.UUID, tokenHash, clientType string, o Origin, now, idle, absolute time.Time) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_sessions (id, user_id, client_type, auth_method, token_hash, user_agent, ip_address,
			oidc_provider, idp_subject, idp_session_id, idp_id_token, created_at, last_seen_at, idle_expires_at, absolute_expires_at)
		VALUES (@id, @user, @client, @method, @token, left(@agent, 500), left(@ip, 45),
			nullif(@provider, ''), nullif(@subject, ''), nullif(@sid, ''), nullif(@idToken, ''), @now, @now, @idle, @absolute)`,
		pg.Args{"id": id, "user": o.UserID, "client": clientType, "method": o.Method, "token": tokenHash, "agent": o.UserAgent, "ip": o.IP,
			"provider": o.Provider, "subject": o.Subject, "sid": o.ProviderSession, "idToken": o.IDToken, "now": now, "idle": idle, "absolute": absolute})
	return err
}

// findSession returns nil unless the token belongs to a running session of a user who may use it.
func (s store) findSession(ctx context.Context, tokenHash, clientType string) (*session, error) {
	return pg.One[session](ctx, s.db, `
		SELECT s.id, s.user_id, u.role, s.last_seen_at, s.absolute_expires_at
		FROM user_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = @token AND s.client_type = @client AND s.revoked_at IS NULL
		  AND s.idle_expires_at > now() AND s.absolute_expires_at > now() AND (s.client_type = 'BROWSER' OR s.access_expires_at > now())
		  AND `+usable, pg.Args{"token": tokenHash, "client": clientType})
}

func (s store) touchSession(ctx context.Context, id uuid.UUID, now, idle time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE user_sessions SET last_seen_at = @now, idle_expires_at = @idle WHERE id = @id`,
		pg.Args{"id": id, "now": now, "idle": idle})
	return err
}

// setTokens gives a session of a program new tokens. The hash of the refresh token it replaces is kept, see Refresh.
func (s store) setTokens(ctx context.Context, id uuid.UUID, access, refresh, replaced string, now, expires, idle time.Time) error {
	_, err := s.db.Exec(ctx, `
		UPDATE user_sessions SET token_hash = @access, refresh_token_hash = @refresh, access_expires_at = @expires, last_seen_at = @now,
			idle_expires_at = @idle, previous_refresh_token_hash = nullif(@replaced, ''), refresh_rotated_at = CASE WHEN @replaced <> '' THEN @now::timestamptz END
		WHERE id = @id`,
		pg.Args{"id": id, "access": access, "refresh": refresh, "replaced": replaced, "now": now, "expires": expires, "idle": idle})
	return err
}

// lockRefreshed returns the running session of a refresh token, or nil. Others who refresh it at the same moment wait.
func (s store) lockRefreshed(ctx context.Context, tokenHash string) (*session, error) {
	return pg.One[session](ctx, s.db, `
		SELECT s.id, s.user_id, u.role, s.last_seen_at, s.absolute_expires_at
		FROM user_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.refresh_token_hash = @token AND s.revoked_at IS NULL AND s.idle_expires_at > now() AND s.absolute_expires_at > now()
		  AND `+usable+` FOR UPDATE OF s`, pg.Args{"token": tokenHash})
}

// revokeReused ends the session of a refresh token that was replaced a while ago. It returns whether there was one.
func (s store) revokeReused(ctx context.Context, tokenHash string, grace time.Duration) (bool, error) {
	tag, err := s.db.Exec(ctx, `
		UPDATE user_sessions SET revoked_at = now(), revoked_reason = 'REFRESH_TOKEN_REUSE', idp_id_token = NULL
		WHERE previous_refresh_token_hash = @token AND revoked_at IS NULL AND refresh_rotated_at < now() - @grace::interval`,
		pg.Args{"token": tokenHash, "grace": grace})
	return tag.RowsAffected() > 0, err
}

// Ended is a session that was just ended, with what is needed to sign out at the provider too.
type Ended struct {
	Provider string
	IDToken  string
}

// revokeSession returns nil when the token has no running session.
func (s store) revokeSession(ctx context.Context, tokenHash, reason string) (*Ended, error) {
	return pg.One[Ended](ctx, s.db, `
		WITH ended AS (SELECT id, client_type, oidc_provider, idp_id_token FROM user_sessions WHERE token_hash = @token AND revoked_at IS NULL FOR UPDATE)
		UPDATE user_sessions s SET revoked_at = now(), revoked_reason = @reason, idp_id_token = NULL FROM ended WHERE s.id = ended.id
		RETURNING CASE WHEN ended.client_type = 'BROWSER' THEN coalesce(ended.oidc_provider, '') ELSE '' END AS provider,
			coalesce(ended.idp_id_token, '') AS id_token`, pg.Args{"token": tokenHash, "reason": reason})
}

func (s store) revokeSessions(ctx context.Context, userID uuid.UUID, keep *uuid.UUID, reason string) error {
	_, err := s.db.Exec(ctx, `
		UPDATE user_sessions SET revoked_at = now(), revoked_reason = @reason, idp_id_token = NULL
		WHERE user_id = @user AND revoked_at IS NULL AND id IS DISTINCT FROM @keep`, pg.Args{"user": userID, "keep": keep, "reason": reason})
	return err
}

// revokeOfProvider ends the sessions of one session at a provider, or of one of its users when sid is "".
func (s store) revokeOfProvider(ctx context.Context, provider, subject, sid string, before time.Time) error {
	_, err := s.db.Exec(ctx, `
		UPDATE user_sessions SET revoked_at = now(), revoked_reason = 'IDP_LOGOUT', idp_id_token = NULL
		WHERE oidc_provider = @provider AND created_at <= @before AND revoked_at IS NULL
		  AND CASE WHEN @sid <> '' THEN idp_session_id = @sid ELSE idp_subject = @subject END`,
		pg.Args{"provider": provider, "subject": subject, "sid": sid, "before": before})
	return err
}

func (s store) deleteEndedSessions(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM user_sessions
		WHERE revoked_at < @before OR idle_expires_at < @before OR absolute_expires_at < @before`, pg.Args{"before": before})
	return tag.RowsAffected(), err
}

// Token is an API token a user has made for another program.
type Token struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	UserEmail  string
	Name       string
	Preview    string // its beginning and end
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
	RevokedBy  *uuid.UUID
	LastUsedAt *time.Time
	LastUsedIP *string
	Status     string // ACTIVE, REVOKED or EXPIRED
	Scopes     string // separated by commas
}

const selectTokens = `
	SELECT t.id, t.user_id, u.email AS user_email, t.name, t.token_prefix || '...' || t.token_suffix AS preview, t.created_at, t.expires_at,
		t.revoked_at, t.revoked_by, t.last_used_at, t.last_used_ip, t.scopes,
		CASE WHEN t.revoked_at IS NOT NULL THEN 'REVOKED' WHEN t.expires_at <= now() THEN 'EXPIRED' ELSE 'ACTIVE' END AS status
	FROM user_api_tokens t JOIN users u ON u.id = t.user_id `

func (s store) tokens(ctx context.Context, userID uuid.UUID) ([]Token, error) {
	return pg.List[Token](ctx, s.db, selectTokens+`WHERE t.user_id = @user ORDER BY t.created_at DESC`, pg.Args{"user": userID})
}

// lockToken returns nil when the user has no such token.
func (s store) lockToken(ctx context.Context, userID, id uuid.UUID) (*Token, error) {
	return pg.One[Token](ctx, s.db, selectTokens+`WHERE t.id = @id AND t.user_id = @user FOR UPDATE OF t`, pg.Args{"id": id, "user": userID})
}

func (s store) insertToken(ctx context.Context, t *Token, hash, prefix, suffix string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_api_tokens (id, user_id, name, token_hash, token_prefix, token_suffix, expires_at, scopes)
		VALUES (@id, @user, @name, @hash, @prefix, @suffix, @expires, @scopes)`,
		pg.Args{"id": t.ID, "user": t.UserID, "name": t.Name, "hash": hash, "prefix": prefix, "suffix": suffix, "expires": t.ExpiresAt, "scopes": t.Scopes})
	return err
}

func (s store) updateToken(ctx context.Context, id uuid.UUID, name string, expires *time.Time) error {
	_, err := s.db.Exec(ctx, `UPDATE user_api_tokens SET name = @name, expires_at = @expires WHERE id = @id`,
		pg.Args{"id": id, "name": name, "expires": expires})
	return err
}

func (s store) revokeToken(ctx context.Context, id, by uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE user_api_tokens SET revoked_at = now(), revoked_by = @by WHERE id = @id`, pg.Args{"id": id, "by": by})
	return err
}

type tokenUse struct {
	ID     uuid.UUID
	UserID uuid.UUID
	Role   string
	Scopes string
}

// useToken returns nil when the token is not valid. When and from where a token was used is stored every five minutes at
// most.
func (s store) useToken(ctx context.Context, tokenHash, ip string) (*tokenUse, error) {
	return pg.One[tokenUse](ctx, s.db, `
		WITH token AS (
			SELECT t.id, t.user_id, u.role, t.scopes FROM user_api_tokens t JOIN users u ON u.id = t.user_id
			WHERE t.token_hash = @token AND t.revoked_at IS NULL AND (t.expires_at IS NULL OR t.expires_at > now()) AND `+usable+`),
		used AS (
			UPDATE user_api_tokens t SET last_used_at = now(), last_used_ip = left(@ip, 45) FROM token
			WHERE t.id = token.id AND (t.last_used_at IS NULL OR t.last_used_at <= now() - interval '5 minutes'
				OR t.last_used_ip IS DISTINCT FROM left(@ip, 45)))
		SELECT id, user_id, role, scopes FROM token`, pg.Args{"token": tokenHash, "ip": ip})
}

func (s store) insertCode(ctx context.Context, userID uuid.UUID, code string, now, expires time.Time) error {
	_, err := s.db.Exec(ctx, `INSERT INTO mobile_auth_codes (id, code, user_id, created_at, expires_at) VALUES (@id, @code, @user, @now, @expires)`,
		pg.Args{"id": uuid.New(), "code": code, "user": userID, "now": now, "expires": expires})
	return err
}

// useCode returns the user of a code, or nil when it is not valid any more. A code works once.
func (s store) useCode(ctx context.Context, code string) (*uuid.UUID, error) {
	type used struct {
		UserID uuid.UUID
		Valid  bool
	}
	u, err := pg.One[used](ctx, s.db, `UPDATE mobile_auth_codes SET deleted_at = now() WHERE code = @code AND deleted_at IS NULL
		RETURNING user_id, expires_at > now() AS valid`, pg.Args{"code": code})
	if err != nil || u == nil || !u.Valid {
		return nil, err
	}
	return &u.UserID, nil
}

func (s store) deleteOldCodes(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `DELETE FROM mobile_auth_codes WHERE deleted_at IS NOT NULL OR expires_at < now()`)
	return err
}

// invitationStatus returns PENDING, USED, EXPIRED or REVOKED, or "" for an unknown token. With lock, nobody else can use
// the invitation until the transaction ends.
func (s store) invitationStatus(ctx context.Context, token string, lock bool) (string, error) {
	type row struct{ Status string }
	sql := `SELECT CASE WHEN revoked THEN 'REVOKED' WHEN used THEN 'USED' WHEN expires_at <= now() THEN 'EXPIRED' ELSE 'PENDING' END AS status
		FROM user_invitations WHERE token = @token`
	if lock {
		sql += ` FOR UPDATE`
	}
	r, err := pg.One[row](ctx, s.db, sql, pg.Args{"token": token})
	if err != nil || r == nil {
		return "", err
	}
	return r.Status, nil
}

func (s store) useInvitation(ctx context.Context, token string, by uuid.UUID) error {
	_, err := s.db.Exec(ctx, `UPDATE user_invitations SET used = true, used_at = now(), used_by = @by WHERE token = @token`,
		pg.Args{"token": token, "by": by})
	return err
}

func (s store) insertInvitation(ctx context.Context, i *Invitation) error {
	_, err := s.db.Exec(ctx, `INSERT INTO user_invitations (id, token, created_by, created_at, expires_at, used, revoked)
		VALUES (@id, @token, @by, now(), @expires, false, false)`, pg.Args{"id": i.ID, "token": i.Token, "by": i.CreatedBy, "expires": i.ExpiresAt})
	return err
}

// revokeInvitation returns false when nobody could use the invitation anyway.
func (s store) revokeInvitation(ctx context.Context, id uuid.UUID) (bool, error) {
	tag, err := s.db.Exec(ctx, `UPDATE user_invitations SET revoked = true, revoked_at = now() WHERE id = @id AND NOT used AND NOT revoked`, pg.Args{"id": id})
	return tag.RowsAffected() > 0, err
}

const selectInvitations = `
	WITH found AS (
		SELECT i.id, i.token, i.created_at, i.expires_at, i.used_at, i.revoked_at, i.created_by, c.email AS creator_email, c.full_name AS creator_name,
			u.id AS used_by, u.email AS user_email, u.full_name AS user_name,
			CASE WHEN i.revoked THEN 'REVOKED' WHEN i.used THEN 'USED' WHEN i.expires_at <= now() THEN 'EXPIRED' ELSE 'PENDING' END AS status
		FROM user_invitations i LEFT JOIN users c ON c.id = i.created_by LEFT JOIN users u ON u.id = i.used_by) `

// invitations returns those with a status, or all when it is "", and how many there are. What has happened last comes first.
func (s store) invitations(ctx context.Context, status string, limit, offset int64) (list []Invitation, total int64, err error) {
	args := pg.Args{"status": status, "limit": limit, "offset": offset}
	const chosen = `WHERE @status::text = '' OR status = @status`
	if err := s.db.QueryRow(ctx, selectInvitations+`SELECT count(*) FROM found `+chosen, args).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err = pg.List[Invitation](ctx, s.db, selectInvitations+`SELECT * FROM found `+chosen+`
		ORDER BY CASE @status::text WHEN 'USED' THEN used_at WHEN 'EXPIRED' THEN expires_at WHEN 'REVOKED' THEN revoked_at ELSE created_at END DESC, id
		LIMIT @limit OFFSET @offset`, args)
	return list, total, err
}

// allTokens returns the API tokens of everybody, or of one user and with one status, and how many there are.
func (s store) allTokens(ctx context.Context, userID *uuid.UUID, status string, limit, offset int64) (list []Token, total int64, err error) {
	args := pg.Args{"user": userID, "status": status, "limit": limit, "offset": offset}
	found := `WITH found AS (` + selectTokens + `WHERE @user::uuid IS NULL OR t.user_id = @user) `
	const chosen = `WHERE @status::text = '' OR status = @status`
	if err := s.db.QueryRow(ctx, found+`SELECT count(*) FROM found `+chosen, args).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err = pg.List[Token](ctx, s.db, found+`SELECT * FROM found `+chosen+` ORDER BY created_at DESC, id LIMIT @limit OFFSET @offset`, args)
	return list, total, err
}

// ownerOfToken returns nil when there is no such token.
func (s store) ownerOfToken(ctx context.Context, id uuid.UUID) (*uuid.UUID, error) {
	type row struct{ UserID uuid.UUID }
	r, err := pg.One[row](ctx, s.db, `SELECT user_id FROM user_api_tokens WHERE id = @id`, pg.Args{"id": id})
	if err != nil || r == nil {
		return nil, err
	}
	return &r.UserID, nil
}
