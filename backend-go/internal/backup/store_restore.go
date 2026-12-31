package backup

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"encoding/json/jsontext"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
)

func marshal(v any) ([]byte, error) { return json.Marshal(v) }

// snapshot runs work in a transaction that does not see later changes. Its ID lets pg_dump see the same.
func (s *session) snapshot(ctx context.Context, work func(s *session, id string) error) error {
	return s.in(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(s *session) error {
		id, err := value[string](ctx, s, `SELECT pg_export_snapshot()`)
		if err != nil {
			return err
		}
		return work(s, id)
	})
}

// extensionVersions returns the versions to install: those of the backup, or the usual ones of a newer PostgreSQL that does not have them.
func (s *session) extensionVersions(ctx context.Context, m *manifest, major int) (map[string]string, error) {
	versions := map[string]string{}
	for name, version := range m.Extensions {
		if ok, err := value[bool](ctx, s, `SELECT EXISTS (SELECT 1 FROM pg_available_extension_versions WHERE name = $1 AND version = $2)`, name, version); err != nil {
			return nil, err
		} else if !ok {
			version = ""
			if m.PostgresMajor < major {
				if version, err = value[string](ctx, s, `SELECT coalesce((SELECT default_version FROM pg_available_extensions WHERE name = $1), '')`, name); err != nil {
					return nil, err
				}
			}
		}
		if version == "" {
			return nil, failure("Required PostgreSQL extension version is not available: " + name)
		}
		versions[name] = version
	}
	return versions, nil
}

// createDatabase makes an empty one with the language of another.
func (s *session) createDatabase(ctx context.Context, name string, like uint32, owner string) error {
	rows, err := s.texts(ctx, `SELECT pg_encoding_to_char(encoding)::text, datcollate, datctype, datlocprovider::text FROM pg_database WHERE oid = $1`, like)
	if err != nil {
		return err
	}
	if len(rows) != 1 || *rows[0][3] != "c" {
		return failure("Native restore currently requires a libc database locale")
	}
	l := rows[0]
	return s.exec(ctx, `CREATE DATABASE `+quote(name)+` WITH TEMPLATE template0 OWNER `+quote(owner)+` ENCODING `+literal(*l[0])+` LC_COLLATE `+literal(*l[1])+` LC_CTYPE `+literal(*l[2]))
}

// installExtensions returns the schemas there are then. The user of the application may use the tables of the extensions.
func (s *session) installExtensions(ctx context.Context, versions map[string]string, owner string) (map[string]bool, error) {
	for name, version := range versions {
		if err := s.exec(ctx, `CREATE EXTENSION IF NOT EXISTS `+quote(name)+` VERSION `+literal(version)+` CASCADE`); err != nil {
			return nil, err
		}
	}
	tables, err := s.texts(ctx, `SELECT n.nspname::text, c.relname::text FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_depend d ON d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'e' WHERE c.relkind = 'r'`)
	if err != nil {
		return nil, err
	}
	for _, t := range tables {
		if err := errors.Join(s.exec(ctx, `GRANT USAGE ON SCHEMA `+quote(*t[0])+` TO `+quote(owner)),
			s.exec(ctx, `GRANT SELECT, INSERT, UPDATE, DELETE ON `+quote(*t[0], *t[1])+` TO `+quote(owner))); err != nil {
			return nil, err
		}
	}
	names, err := s.texts(ctx, `SELECT nspname::text FROM pg_namespace WHERE nspname NOT LIKE 'pg\_%' AND nspname <> 'information_schema'`)
	schemas := map[string]bool{}
	for _, n := range names {
		schemas[*n[0]] = true
	}
	return schemas, err
}

// backupSettings returns the settings of backups as JSON. They are about this installation, so a restore keeps them.
func (s *session) backupSettings(ctx context.Context) (string, error) {
	return value[string](ctx, s, `SELECT coalesce(jsonb_agg(to_jsonb(s) || '{"updated_by": null}'), '[]')::text FROM system_settings s WHERE key LIKE 'backup.%'`)
}

func (s *session) keepSettings(ctx context.Context, settings string) error {
	if err := s.exec(ctx, `DELETE FROM system_settings WHERE key LIKE 'backup.%'`); err != nil {
		return err
	}
	return s.exec(ctx, `INSERT INTO system_settings SELECT * FROM jsonb_populate_recordset(NULL::system_settings, $1::text::jsonb)`, settings)
}

// secrets are the columns with encrypted values.
var secrets = []struct{ table, id, column, keyID, condition string }{
	{"system_settings", "key", "value", "encryption_key_id", "value_type = 'ENCRYPTED'"},
	{"oidc_providers", "name", "client_secret_encrypted", "client_secret_key_id", "true"},
	{"geocoding_provider_configs", "id", "headers_json", "headers_key_id", "true"},
	{"gps_source_config", "id", "payload_encryption_secret_encrypted", "payload_encryption_secret_key_id", "true"},
	{"users", "id", "ai_settings_encrypted", "ai_settings_key_id", "true"},
}

// replaceSecrets encrypts all secrets with the key of this installation, and keeps its settings of backups.
func (s *session) replaceSecrets(ctx context.Context, source, target *secret.Cipher, settings string) error {
	return s.in(ctx, pgx.TxOptions{}, func(s *session) error {
		for _, c := range secrets {
			rows, err := s.texts(ctx, fmt.Sprintf(`SELECT %s::text, %s, coalesce(%s, '') FROM %s WHERE %s AND %[2]s <> ''`, c.id, c.column, c.keyID, c.table, c.condition))
			if err != nil {
				return err
			}
			for _, r := range rows {
				plain, err := source.Decrypt(*r[1], *r[2])
				if err == nil && c.table == "users" {
					plain, err = replaceInner(plain, *r[2], source, target)
				}
				if err != nil {
					return fmt.Errorf("secret in %s: %w", c.table, err)
				}
				sealed, err := target.Encrypt(plain)
				if err != nil {
					return err
				}
				if err := s.exec(ctx, fmt.Sprintf(`UPDATE %s SET %s = $1, %s = $2 WHERE %s::text = $3`, c.table, c.column, c.keyID, c.id), sealed, secret.KeyID, *r[0]); err != nil {
					return err
				}
			}
		}
		return s.keepSettings(ctx, settings)
	})
}

// replaceInner is for the settings of the AI chat, in which the API key is encrypted once more.
func replaceInner(plain, keyID string, source, target *secret.Cipher) (string, error) {
	const name = "openaiApiKey"
	var options map[string]jsontext.Value
	if err := json.Unmarshal([]byte(plain), &options); err != nil {
		return "", err
	}
	var sealed string
	if v := options[name]; v == nil || v.Kind() != '"' {
		return plain, nil
	} else if err := json.Unmarshal(v, &sealed); err != nil || strings.TrimSpace(sealed) == "" {
		return plain, err
	}
	key, err := source.Decrypt(sealed, keyID)
	if err != nil {
		return "", err
	}
	if sealed, err = target.Encrypt(key); err != nil {
		return "", err
	}
	if options[name], err = json.Marshal(sealed); err != nil {
		return "", err
	}
	text, err := json.Marshal(options)
	return string(text), err
}

// validate fails when the application could not be used with this database.
func (s *session) validate(ctx context.Context) error {
	if point, err := value[string](ctx, s, `SELECT ST_AsText(ST_SetSRID(ST_MakePoint(1, 2), 4326))`); err != nil || point != "POINT(1 2)" {
		return errors.Join(failure("PostGIS validation failed"), err)
	}
	for _, c := range []struct {
		sql string // true is good
		why failure
	}{
		{`SELECT EXISTS (SELECT 1 FROM users u WHERE role = 'ADMIN' AND is_active
			AND (nullif(password_hash, '') IS NOT NULL OR EXISTS (SELECT 1 FROM user_oidc_connections o WHERE o.user_id = u.id)))`,
			"The backup does not contain an active administrator with login credentials"},
		{`SELECT NOT EXISTS (SELECT 1 FROM pg_constraint WHERE connamespace = 'public'::regnamespace AND NOT convalidated)`, "Restored database contains unvalidated constraints"},
	} {
		if ok, err := value[bool](ctx, s, c.sql); err != nil {
			return err
		} else if !ok {
			return c.why
		}
	}
	// Sequences that count one by one must be ahead of the IDs there are.
	sequences, err := s.texts(ctx, `
		SELECT ns.nspname::text, seq.relname::text, nt.nspname::text, tbl.relname::text, a.attname::text
		FROM pg_class seq JOIN pg_sequence s ON s.seqrelid = seq.oid JOIN pg_namespace ns ON ns.oid = seq.relnamespace
		JOIN pg_depend d ON d.classid = 'pg_class'::regclass AND d.objid = seq.oid AND d.deptype IN ('a', 'i')
		JOIN pg_class tbl ON tbl.oid = d.refobjid JOIN pg_namespace nt ON nt.oid = tbl.relnamespace
		JOIN pg_attribute a ON a.attrelid = tbl.oid AND a.attnum = d.refobjsubid WHERE ns.nspname = 'public' AND s.seqincrement = 1`)
	if err != nil {
		return err
	}
	for _, q := range sequences {
		ok, err := value[bool](ctx, s, `SELECT last_value + CASE WHEN is_called THEN 1 ELSE 0 END > coalesce((SELECT max(`+quote(*q[4])+`) FROM `+quote(*q[2], *q[3])+`), 0) FROM `+quote(*q[0], *q[1]))
		if err != nil {
			return err
		}
		if !ok {
			return failure("Restored sequence would generate duplicate IDs")
		}
	}
	return nil
}

var _ pg.DB = (*pgx.Conn)(nil)
