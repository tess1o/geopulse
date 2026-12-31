package gpssource

import (
	"context"
	"encoding/json/v2"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// row is a source with its secrets.
type row struct {
	ID                 uuid.UUID
	UserID             uuid.UUID
	Type               Type
	Connection         Connection
	Active             bool
	Username           *string
	PasswordHash       string
	Token              *string
	DeviceID           *string
	PayloadSecret      *string // encrypted
	PayloadSecretKeyID *string
	APITokenID         *uuid.UUID
	Filter
}

const (
	selectSources = `
		SELECT s.id, s.source_type AS type, s.username, s.token, s.device_id, coalesce(trim(s.payload_encryption_secret_encrypted), '') <> '' AS has_payload_encryption_secret,
			s.user_id, s.active, s.connection_type, s.filter_inaccurate_data, s.max_allowed_accuracy, s.max_allowed_speed, s.enable_duplicate_detection,
			s.duplicate_detection_threshold_minutes, s.api_token_id, t.name AS api_token_name,
			CASE WHEN i.source_config_id IS NOT NULL THEN jsonb_build_object('lastReceivedAt', i.last_received_at, 'lastSavedAt', i.last_saved_at,
				'lastSavedPointTimestamp', i.last_saved_point_timestamp, 'lastRejectedAt', i.last_rejected_at, 'lastRejectionCode', i.last_rejection_code,
				'lastRejectionParams', coalesce(nullif(trim(i.last_rejection_params), ''), '{}')::jsonb, 'lastAuthFailureAt', i.last_auth_failure_at,
				'lastAuthFailureCode', i.last_auth_failure_code) END AS ingest_status
		FROM gps_source_config s LEFT JOIN user_api_tokens t ON t.id = s.api_token_id LEFT JOIN gps_source_ingest_status i ON i.source_config_id = s.id `

	selectRow = `SELECT id, user_id, source_type AS type, connection_type AS connection, active, username, coalesce(password_hash, '') AS password_hash, token, device_id,
		payload_encryption_secret_encrypted AS payload_secret, payload_encryption_secret_key_id AS payload_secret_key_id, api_token_id,
		filter_inaccurate_data, max_allowed_accuracy, max_allowed_speed, enable_duplicate_detection, duplicate_detection_threshold_minutes FROM gps_source_config `
)

func (s store) sources(ctx context.Context, userID uuid.UUID) ([]Source, error) {
	return pg.List[Source](ctx, s.db, selectSources+`WHERE s.user_id = @user ORDER BY s.source_type, coalesce(s.username, t.name, s.device_id, ''), s.id`, pg.Args{"user": userID})
}

func (s store) source(ctx context.Context, userID, id uuid.UUID) (*Source, error) {
	return pg.One[Source](ctx, s.db, selectSources+`WHERE s.id = @id AND s.user_id = @user`, pg.Args{"id": id, "user": userID})
}

// ofAPIToken returns the source of a user that uses this token, or nil.
func (s store) ofAPIToken(ctx context.Context, userID, tokenID uuid.UUID) (*Source, error) {
	return pg.One[Source](ctx, s.db, selectSources+`WHERE s.api_token_id = @token AND s.user_id = @user AND s.source_type = 'HOME_ASSISTANT'`,
		pg.Args{"token": tokenID, "user": userID})
}

func (s store) byAPIToken(ctx context.Context, tokenID uuid.UUID) (*row, error) {
	return pg.One[row](ctx, s.db, selectRow+`WHERE api_token_id = @token AND source_type = 'HOME_ASSISTANT'`, pg.Args{"token": tokenID})
}

// lock returns nil when the user has no such source.
func (s store) lock(ctx context.Context, userID, id uuid.UUID) (*row, error) {
	return pg.One[row](ctx, s.db, selectRow+`WHERE id = @id AND user_id = @user FOR UPDATE`, pg.Args{"id": id, "user": userID})
}

// isTaken tells whether the user has another source of this type with the same credentials.
func (s store) isTaken(ctx context.Context, r *row) (taken bool, err error) {
	var same string
	switch {
	case r.Type.hasPassword():
		same = `username = @username`
	case r.Type == Traccar: // without a token no points can arrive, so there is nothing to tell apart
		same = `token = @token AND nullif(lower(trim(device_id)), '') IS NOT DISTINCT FROM @device`
	default:
		same = `token IS NOT DISTINCT FROM @token`
	}
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM gps_source_config WHERE user_id = @user AND source_type = @type AND id <> @id AND `+same+`)`,
		pg.Args{"user": r.UserID, "type": r.Type, "id": r.ID, "username": r.Username, "token": r.Token, "device": r.DeviceID}).Scan(&taken)
	return taken, err
}

func (r *row) args() pg.Args {
	return pg.Args{"id": r.ID, "user": r.UserID, "type": r.Type, "connection": r.Connection, "username": r.Username, "password": r.PasswordHash, "token": r.Token,
		"device": r.DeviceID, "secret": r.PayloadSecret, "secretKey": r.PayloadSecretKeyID, "apiToken": r.APITokenID, "filter": r.FilterInaccurateData,
		"accuracy": r.MaxAllowedAccuracy, "speed": r.MaxAllowedSpeed, "duplicates": r.EnableDuplicateDetection, "minutes": r.DuplicateDetectionThresholdMinutes}
}

func (s store) insert(ctx context.Context, r *row) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO gps_source_config (id, user_id, source_type, connection_type, active, username, password_hash, token, device_id, payload_encryption_secret_encrypted,
			payload_encryption_secret_key_id, api_token_id, filter_inaccurate_data, max_allowed_accuracy, max_allowed_speed, enable_duplicate_detection,
			duplicate_detection_threshold_minutes)
		VALUES (@id, @user, @type, @connection, true, @username, @password, @token, @device, @secret, @secretKey, @apiToken, @filter, @accuracy, @speed, @duplicates, @minutes)`,
		r.args())
	return err
}

func (s store) update(ctx context.Context, r *row) error {
	_, err := s.db.Exec(ctx, `
		UPDATE gps_source_config SET connection_type = @connection, username = @username, password_hash = @password, token = @token, device_id = @device,
			payload_encryption_secret_encrypted = @secret, payload_encryption_secret_key_id = @secretKey, filter_inaccurate_data = @filter,
			max_allowed_accuracy = @accuracy, max_allowed_speed = @speed, enable_duplicate_detection = @duplicates, duplicate_detection_threshold_minutes = @minutes
		WHERE id = @id`, r.args())
	return err
}

// activate returns false when the user has no such source.
func (s store) activate(ctx context.Context, userID, id uuid.UUID, active bool) (bool, error) {
	tag, err := s.db.Exec(ctx, `UPDATE gps_source_config SET active = @active WHERE id = @id AND user_id = @user`, pg.Args{"id": id, "user": userID, "active": active})
	return tag.RowsAffected() > 0, err
}

func (s store) delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM gps_source_config WHERE id = @id`, pg.Args{"id": id})
	return err
}

type fieldsRow struct {
	SourceType Type
	Mapping    []Field
}

func (s store) fields(ctx context.Context, userID uuid.UUID) ([]fieldsRow, error) {
	return pg.List[fieldsRow](ctx, s.db, `SELECT source_type, mapping FROM gps_source_type_telemetry_config WHERE user_id = @user`, pg.Args{"user": userID})
}

func (s store) saveFields(ctx context.Context, userID uuid.UUID, t Type, fields []Field) error {
	text, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO gps_source_type_telemetry_config (id, user_id, source_type, mapping) VALUES (@id, @user, @type, @mapping)
		ON CONFLICT (user_id, source_type) DO UPDATE SET mapping = excluded.mapping`, pg.Args{"id": uuid.New(), "user": userID, "type": t, "mapping": string(text)})
	return err
}

func (s store) deleteFields(ctx context.Context, userID uuid.UUID, t Type) error {
	_, err := s.db.Exec(ctx, `DELETE FROM gps_source_type_telemetry_config WHERE user_id = @user AND source_type = @type`, pg.Args{"user": userID, "type": t})
	return err
}
