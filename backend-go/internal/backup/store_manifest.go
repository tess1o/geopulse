package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"slices"
	"strings"
	"time"
)

// manifest describes a backup. It has the format of the Java backend.
type manifest struct {
	FormatVersion      int               `json:"formatVersion"`
	ApplicationVersion string            `json:"applicationVersion"`
	CreatedAt          string            `json:"createdAt"`
	PostgresMajor      int               `json:"postgresMajor"`
	Extensions         map[string]string `json:"extensions"`
	Migrations         [][]*string       `json:"migrations"`
	Schema             [][]*string       `json:"schema"` // columns and constraints
	SchemaFingerprint  string            `json:"schemaFingerprint"`
	DumpSHA256         string            `json:"dumpSha256"`
	KeyFingerprint     string            `json:"sourceKeyFingerprint"`
}

// The texts are those the Java driver makes of the values, because the hash of all must be the same.
const (
	selectMigrations = `SELECT version::text, description::text, type::text, script::text, checksum::text, CASE WHEN success THEN 't' ELSE 'f' END
		FROM flyway_schema_history ORDER BY installed_rank`
	selectColumns = `
		SELECT c.relname::text, a.attname::text, format_type(a.atttypid, a.atttypmod), a.attnotnull::text, coalesce(pg_get_expr(d.adbin, d.adrelid), '')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		LEFT JOIN pg_attrdef d ON d.adrelid = c.oid AND d.adnum = a.attnum
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p')
		  AND NOT EXISTS (SELECT 1 FROM pg_depend e WHERE e.classid = 'pg_class'::regclass AND e.objid = c.oid AND e.deptype = 'e')`
	selectConstraints = `
		SELECT conrelid::regclass::text, conname::text, contype::text,
			ARRAY(SELECT a.attname FROM unnest(conkey) WITH ORDINALITY k(attnum, ord) JOIN pg_attribute a ON a.attrelid = conrelid AND a.attnum = k.attnum ORDER BY ord)::text,
			confrelid::regclass::text,
			ARRAY(SELECT a.attname FROM unnest(confkey) WITH ORDINALITY k(attnum, ord) JOIN pg_attribute a ON a.attrelid = confrelid AND a.attnum = k.attnum ORDER BY ord)::text,
			confupdtype::text, confdeltype::text, condeferrable::text, condeferred::text, convalidated::text
		FROM pg_constraint WHERE connamespace = 'public'::regnamespace AND contype <> 'n'`
)

func (s *session) describe(ctx context.Context, version string) (*manifest, error) {
	m := &manifest{FormatVersion: 1, ApplicationVersion: version, CreatedAt: instant(time.Now()), Extensions: map[string]string{}}
	number, err := value[int](ctx, s, `SELECT current_setting('server_version_num')::int`)
	if err != nil {
		return nil, err
	}
	m.PostgresMajor = number / 10_000
	extensions, err := s.texts(ctx, `SELECT extname::text, extversion FROM pg_extension`)
	if err != nil {
		return nil, err
	}
	for _, e := range extensions {
		m.Extensions[*e[0]] = *e[1]
	}
	if m.Migrations, err = s.texts(ctx, selectMigrations); err != nil {
		return nil, err
	}
	for _, sql := range []string{selectColumns, selectConstraints} {
		rows, err := s.texts(ctx, sql)
		if err != nil {
			return nil, err
		}
		m.Schema = append(m.Schema, rows...)
	}
	slices.SortFunc(m.Schema, func(a, b []*string) int { return strings.Compare(shown(a), shown(b)) })
	text, err := json.Marshal(m.Schema)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(text)
	m.SchemaFingerprint = hex.EncodeToString(sum[:])
	return m, nil
}

// shown is a row as Java prints lists, which is what it sorts by.
func shown(row []*string) string {
	parts := make([]string, len(row))
	for i, p := range row {
		if parts[i] = "null"; p != nil {
			parts[i] = *p
		}
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func same(a, b [][]*string) bool {
	return slices.EqualFunc(a, b, func(x, y []*string) bool { return shown(x) == shown(y) })
}
