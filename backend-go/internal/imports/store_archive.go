package imports

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// table says how the objects of an archive become rows. An object that fits a row by the key changes it, and otherwise is added.
type table struct {
	kind    string // of the IDs, for others that refer to them; or ""
	name    string
	owner   string // the column with the user
	key     string // condition for the row t of an object x
	valid   string // condition for an object that can be used
	when    string // the time that has to be in the wanted period, or ""
	columns []column
}

// column is filled with a field of the object, or with an expression that has it as $.
type column struct{ name, sqlType, field, expression string }

func oneOf(otherwise string, values ...string) string {
	return `CASE WHEN $ IN ('` + strings.Join(values, "', '") + `') THEN $ ELSE ` + otherwise + ` END`
}

func newID(kind string) string {
	return `(SELECT i.new_id FROM imported_ids i WHERE i.kind = '` + kind + `' AND i.old_id = $)`
}

func times(names ...string) (all []column) {
	fields := map[string]string{"created_at": "createdAt", "updated_at": "updatedAt"}
	for _, name := range names {
		all = append(all, column{name, "timestamptz", fields[name], `coalesce($, now())`})
	}
	return all
}

var (
	labels = table{"label", "timeline_labels", "user_id", `t.name = x.name AND t.start_time = x."startTime"`, `x.name IS NOT NULL AND x."startTime" IS NOT NULL`, `x."startTime"`,
		append([]column{{"name", "text", "name", ""}, {"start_time", "timestamptz", "startTime", ""}, {"end_time", "timestamptz", "endTime", ""}, {"source", "text", "source", ""},
			{"is_active", "bool", "isActive", `coalesce($, false) AND NOT EXISTS (SELECT 1 FROM timeline_labels o WHERE o.user_id = @user AND o.is_active AND (o.name, o.start_time) <> (x.name, x."startTime"))`},
			{"color", "text", "color", ""}, {"show_as_preset", "bool", "showAsPreset", `coalesce($, true)`}}, times("created_at", "updated_at")...)}

	templates = table{"template", "notification_templates", "user_id", `t.name = x.name`, `x.name IS NOT NULL`, "",
		append([]column{{"name", "text", "name", ""}, {"destination", "text", "destination", `coalesce($, '')`}, {"external_routing_mode", "text", "externalRoutingMode", oneOf(`'URLS'`, "URLS", "KEY_TAG")},
			{"apprise_config_key", "text", "appriseConfigKey", ""}, {"apprise_tag", "text", "appriseTag", ""}, {"title_template", "text", "titleTemplate", ""}, {"body_template", "text", "bodyTemplate", ""},
			{"default_for_enter", "bool", "defaultForEnter", `coalesce($, false) AND NOT EXISTS (SELECT 1 FROM notification_templates o WHERE o.user_id = @user AND o.default_for_enter AND o.name <> x.name)`},
			{"default_for_leave", "bool", "defaultForLeave", `coalesce($, false) AND NOT EXISTS (SELECT 1 FROM notification_templates o WHERE o.user_id = @user AND o.default_for_leave AND o.name <> x.name)`},
			{"enabled", "bool", "enabled", `coalesce($, true)`}, {"send_in_app", "bool", "sendInApp", `coalesce($, true)`}}, times("created_at", "updated_at")...)}

	trips = table{"trip", "trips", "user_id", `t.name = x.name AND t.start_time IS NOT DISTINCT FROM x."startTime"`, `x.name IS NOT NULL`, `x."startTime"`,
		append([]column{{"timeline_label_id", "int8", "timelineLabelId", newID("label")}, {"name", "text", "name", ""}, {"start_time", "timestamptz", "startTime", ""}, {"end_time", "timestamptz", "endTime", ""},
			{"status", "text", "status", oneOf(`'UPCOMING'`, "UNPLANNED", "UPCOMING", "ACTIVE", "COMPLETED", "CANCELLED")}, {"color", "text", "color", ""}, {"notes", "text", "notes", ""}}, times("created_at", "updated_at")...)}

	rules = table{"rule", "geofence_rules", "owner_user_id", `t.name = x.name`, `x.name IS NOT NULL AND x."northEastLat" IS NOT NULL AND x."southWestLat" IS NOT NULL`, "",
		append([]column{{"name", "text", "name", ""}, {"north_east_lat", "float8", "northEastLat", ""}, {"north_east_lon", "float8", "northEastLon", ""}, {"south_west_lat", "float8", "southWestLat", ""},
			{"south_west_lon", "float8", "southWestLon", ""}, {"monitor_enter", "bool", "monitorEnter", `coalesce($, true)`}, {"monitor_leave", "bool", "monitorLeave", `coalesce($, true)`},
			{"cooldown_seconds", "int4", "cooldownSeconds", `coalesce($, 120)`}, {"enter_template_id", "int8", "enterTemplateId", newID("template")}, {"leave_template_id", "int8", "leaveTemplateId", newID("template")},
			{"status", "text", "status", oneOf(`'ACTIVE'`, "ACTIVE", "PAUSED")}}, times("created_at", "updated_at")...)}

	notes = table{"", "timeline_notes", "user_id", `t.event_time = x."eventTime" AND t.content_markdown = x."contentMarkdown"`, `x."contentMarkdown" IS NOT NULL AND x."eventTime" IS NOT NULL`, `x."eventTime"`,
		append([]column{{"title", "text", "title", ""}, {"content_markdown", "text", "contentMarkdown", ""}, {"snippet", "text", "snippet", ""}, {"event_time", "timestamptz", "eventTime", ""},
			{"location", "float8", "latitude", `st_setsrid(st_makepoint(x.longitude, $), 4326)`}, {"", "float8", "longitude", ""},
			{"location_source", "text", "locationSource", oneOf(`'NONE'`, "EXPLICIT", "DERIVED_STAY", "DERIVED_TRIP_GPS", "DERIVED_TRIP_INTERPOLATED", "DERIVED_GAP_NEIGHBOR", "NONE")},
			{"anchor_type", "text", "anchorType", oneOf(`'TIMESTAMP'`, "STAY", "TRIP", "TIMESTAMP")}, {"source_item_start_time", "timestamptz", "sourceItemStartTime", ""},
			{"source_item_duration_seconds", "int8", "sourceItemDurationSeconds", ""}, {"source_start_latitude", "float8", "sourceStartLatitude", ""}, {"source_start_longitude", "float8", "sourceStartLongitude", ""},
			{"source_end_latitude", "float8", "sourceEndLatitude", ""}, {"source_end_longitude", "float8", "sourceEndLongitude", ""}, {"source_distance_meters", "int8", "sourceDistanceMeters", ""},
			{"deleted_at", "timestamptz", "deletedAt", ""}}, times("created_at", "updated_at")...)}

	samples = table{"", "weather_samples", "user_id",
		`t.provider = x.provider AND t.latitude_bucket = coalesce(x."latitudeBucket", 0) AND t.longitude_bucket = coalesce(x."longitudeBucket", 0) AND t.observed_at = x."observedAt"`,
		`x.provider IS NOT NULL AND x."observedAt" IS NOT NULL`, `x."observedAt"`,
		append([]column{{"provider", "text", "provider", ""}, {"source", "text", "source", oneOf(`'IMPORT_BACKFILL'`, "ONGOING", "IMPORT_BACKFILL", "HISTORICAL_BACKFILL", "ADMIN_BACKFILL")},
			{"requested_latitude", "float8", "requestedLatitude", `coalesce($, 0)`}, {"requested_longitude", "float8", "requestedLongitude", `coalesce($, 0)`}, {"provider_latitude", "float8", "providerLatitude", ""},
			{"provider_longitude", "float8", "providerLongitude", ""}, {"latitude_bucket", "float8", "latitudeBucket", `coalesce($, 0)`}, {"longitude_bucket", "float8", "longitudeBucket", `coalesce($, 0)`},
			{"observed_at", "timestamptz", "observedAt", ""}, {"fetched_at", "timestamptz", "fetchedAt", `coalesce($, now())`}, {"timezone", "text", "timezone", ""}, {"weather_code", "int4", "weatherCode", ""},
			{"temperature", "float8", "temperature", ""}, {"apparent_temperature", "float8", "apparentTemperature", ""}, {"humidity", "float8", "humidity", ""}, {"precipitation", "float8", "precipitation", ""},
			{"rain", "float8", "rain", ""}, {"snowfall", "float8", "snowfall", ""}, {"cloud_cover", "float8", "cloudCover", ""}, {"wind_speed", "float8", "windSpeed", ""}, {"wind_gust", "float8", "windGust", ""},
			{"wind_direction", "float8", "windDirection", ""}, {"pressure", "float8", "pressure", ""}, {"raw_data", "jsonb", "rawData", ""}}, times("created_at", "updated_at")...)}

	// ways belong to no trip until the timeline is there; then they are found by their points.
	ways = table{"", "timeline_trip_path_matches", "user_id",
		`t.provider = x.provider AND t.profile = x.profile AND t.config_hash = x."configHash" AND t.input_hash = x."inputHash"`,
		`x.provider IS NOT NULL AND x.profile IS NOT NULL AND x."configHash" IS NOT NULL AND x."inputHash" IS NOT NULL AND x."matchedSegmentsJson" IS NOT NULL AND x.status = 'MATCHED'`, `x."tripTimestamp"`,
		append([]column{{"", "timestamptz", "tripTimestamp", ""}, {"provider", "text", "provider", ""}, {"profile", "text", "profile", ""}, {"config_hash", "text", "configHash", ""}, {"input_hash", "text", "inputHash", ""},
			{"status", "text", "status", ""}, {"attempts", "int4", "attempts", `coalesce($, 0)`}, {"next_attempt_at", "timestamptz", "nextAttemptAt", `coalesce($, now())`}, {"last_attempt_at", "timestamptz", "lastAttemptAt", ""},
			{"completed_at", "timestamptz", "completedAt", `coalesce($, now())`}, {"matched_segments_json", "text", "matchedSegmentsJson", ""}, {"source", "text", "source", `coalesce($, 'ON_DEMAND')`},
			{"priority", "int4", "priority", `coalesce($, 100)`}}, times("created_at", "updated_at")...)}

	addresses = table{"address", "reverse_geocoding_location", "user_id", `t.request_coordinates && st_setsrid(st_makepoint(x."requestLongitude", x."requestLatitude"), 4326) AND t.request_coordinates = st_setsrid(st_makepoint(x."requestLongitude", x."requestLatitude"), 4326)`, // only && uses an index
		`x."requestLatitude" IS NOT NULL AND x."requestLongitude" IS NOT NULL AND x."displayName" IS NOT NULL AND x."providerName" IS NOT NULL`, "",
		[]column{{"request_coordinates", "float8", "requestLatitude", `st_setsrid(st_makepoint(x."requestLongitude", $), 4326)`}, {"", "float8", "requestLongitude", ""},
			{"result_coordinates", "float8", "resultLatitude", `st_setsrid(st_makepoint(x."resultLongitude", $), 4326)`}, {"", "float8", "resultLongitude", ""},
			{"bounding_box", "float8", "boundingBoxSouthWestLatitude", `st_makeenvelope(x."boundingBoxSouthWestLongitude", $, x."boundingBoxNorthEastLongitude", x."boundingBoxNorthEastLatitude", 4326)`},
			{"", "float8", "boundingBoxSouthWestLongitude", ""}, {"", "float8", "boundingBoxNorthEastLatitude", ""}, {"", "float8", "boundingBoxNorthEastLongitude", ""},
			{"display_name", "text", "displayName", ""}, {"name_edited", "bool", "nameEdited", `coalesce($, false)`}, {"provider_name", "text", "providerName", ""}, {"created_at", "timestamptz", "createdAt", `coalesce($, now())`},
			{"last_accessed_at", "timestamptz", "lastAccessedAt", `coalesce($, now())`}, {"city", "text", "city", ""}, {"country", "text", "country", ""}}}
)

// sql is a statement that saves one object and returns the ID of its row, or no row when the object cannot be used.
func (t *table) sql() string {
	var record, names, values, sets []string
	for _, c := range t.columns {
		field := `x."` + c.field + `"`
		record = append(record, `"`+c.field+`" `+c.sqlType)
		if c.name == "" {
			continue // only for the expression of another one
		}
		value := field
		if c.expression != "" {
			value = strings.ReplaceAll(c.expression, "$", field)
		}
		names, values = append(names, c.name), append(values, value)
		if c.name != "created_at" {
			sets = append(sets, c.name+` = `+value)
		}
	}
	valid := t.valid
	if t.when != "" {
		valid += ` AND (@from::timestamptz IS NULL OR ` + t.when + ` IS NULL OR ` + t.when + ` BETWEEN @from AND @to)`
	}
	id, value := "", ""
	if t.name == "reverse_geocoding_location" { // the only one here without a default
		id, value = "id, ", "nextval('reverse_geocoding_location_seq'), "
	}
	return `WITH x AS (SELECT * FROM jsonb_to_record(@object::jsonb) AS x(` + strings.Join(record, ", ") + `) WHERE ` + valid + `),
		known AS (SELECT t.id FROM ` + t.name + ` t, x WHERE t.` + t.owner + ` = @user AND ` + t.key + ` ORDER BY t.id LIMIT 1),
		changed AS (UPDATE ` + t.name + ` t SET ` + strings.Join(sets, ", ") + ` FROM x, known WHERE t.id = known.id RETURNING t.id),
		added AS (INSERT INTO ` + t.name + ` (` + id + t.owner + `, ` + strings.Join(names, ", ") + `) SELECT ` + value + `@user, ` + strings.Join(values, ", ") + ` FROM x WHERE NOT EXISTS (SELECT 1 FROM known) RETURNING id)
		SELECT id FROM changed UNION ALL SELECT id FROM added`
}

func (s store) prepareIDs(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `CREATE TEMP TABLE imported_ids (kind text, old_id bigint, new_id bigint, PRIMARY KEY (kind, old_id)) ON COMMIT DROP`)
	return err
}

func (s store) rememberIDs(ctx context.Context, kind string, ids map[int64]int64) error {
	var old, now []int64
	for a, b := range ids {
		old, now = append(old, a), append(now, b)
	}
	_, err := s.db.Exec(ctx, `INSERT INTO imported_ids SELECT @kind, * FROM unnest(@old::bigint[], @new::bigint[]) ON CONFLICT (kind, old_id) DO UPDATE SET new_id = excluded.new_id`,
		pg.Args{"kind": kind, "old": old, "new": now})
	return err
}

// save writes objects into a table and returns the new IDs by the old ones.
func (s store) save(ctx context.Context, t *table, read func(func(jsontext.Value) error) error, o *Options, saved func(id int64, object jsontext.Value) error) (ids map[int64]int64, err error) {
	ids, sql := map[int64]int64{}, t.sql()
	rows, analyze := 0, 500
	err = read(func(object jsontext.Value) error {
		// PostgreSQL knows nothing about the rows of this transaction, and would look through all of them for each new one.
		if rows++; rows == analyze {
			analyze *= 8
			if _, err := s.db.Exec(ctx, `ANALYZE `+t.name); err != nil {
				return err
			}
		}
		var id int64
		err := s.db.QueryRow(ctx, sql, pg.Args{"user": s.userID, "object": string(object), "from": o.From, "to": o.To}).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", t.name, err)
		}
		if t.kind != "" {
			if old := idOf(object); old != nil {
				ids[*old] = id
			}
		}
		if saved != nil {
			return saved(id, object)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if t.kind == "" || t == &addresses {
		return ids, nil
	}
	return ids, s.rememberIDs(ctx, t.kind, ids)
}

// planItems saves the stops of a trip. A stop is the same one when it has the same title and place.
func (s store) planItems(ctx context.Context, tripID int64, items string) error {
	_, err := s.db.Exec(ctx, `
		WITH x AS (SELECT *, row_number() OVER (PARTITION BY title, latitude, longitude ORDER BY n) AS nth FROM ROWS FROM (jsonb_to_recordset(@items::jsonb) AS (title text, notes text, latitude float8, longitude float8,
				"plannedDay" date, priority text, "travelMode" text, "orderIndex" int, visited bool, "visitConfidence" float8, "visitSource" text, "visitedAt" timestamptz, "manualOverrideState" text,
				"createdAt" timestamptz, "updatedAt" timestamptz)) WITH ORDINALITY AS x(title, notes, latitude, longitude, day, priority, mode, position, visited, confidence, source, visited_at, override, created_at, updated_at, n)
			WHERE title IS NOT NULL),
		known AS (SELECT x.n, i.id FROM x JOIN (SELECT *, row_number() OVER (PARTITION BY title, latitude, longitude ORDER BY id) AS nth FROM trip_plan_items WHERE trip_id = @trip) i ON i.title = x.title AND i.nth = x.nth
			AND (abs(i.latitude - x.latitude) < 1e-6 AND abs(i.longitude - x.longitude) < 1e-6 OR i.latitude IS NULL AND x.latitude IS NULL)),
		gone AS (DELETE FROM trip_plan_items WHERE id IN (SELECT id FROM known))
		INSERT INTO trip_plan_items (trip_id, title, notes, latitude, longitude, planned_day, priority, travel_mode, order_index, is_visited, visit_confidence, visit_source, visited_at, manual_override_state, created_at, updated_at)
		SELECT @trip, title, notes, latitude, longitude, day, CASE WHEN priority IN ('MUST', 'OPTIONAL') THEN priority ELSE 'OPTIONAL' END, mode, coalesce(position, 0), coalesce(visited, false), confidence,
			source, visited_at, override, coalesce(created_at, now()), coalesce(updated_at, now()) FROM x`, pg.Args{"trip": tripID, "items": items})
	return err
}

// people are other users with these email addresses.
const people = `SELECT DISTINCT ON (u.id) u.id, x."accessRole" AS role, coalesce(x."createdAt", now()) AS since FROM jsonb_to_recordset(@people::jsonb) AS x(email text, "accessRole" text, "createdAt" timestamptz)
	JOIN users u ON lower(u.email) = lower(x.email)`

func (s store) collaborators(ctx context.Context, tripID int64, list string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO trip_collaborators (trip_id, collaborator_user_id, access_role, created_at, updated_at)
		SELECT @trip, p.id, CASE WHEN p.role IN ('VIEW', 'EDIT') THEN p.role ELSE 'VIEW' END, p.since, now() FROM (`+people+`) p
		WHERE p.id <> @user AND NOT EXISTS (SELECT 1 FROM trip_collaborators c WHERE c.trip_id = @trip AND c.collaborator_user_id = p.id)`, pg.Args{"trip": tripID, "user": s.userID, "people": list})
	return err
}

func (s store) subjects(ctx context.Context, ruleID int64, list string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO geofence_rule_subjects (rule_id, subject_user_id, created_at) SELECT @rule, p.id, p.since FROM (`+people+`) p ON CONFLICT DO NOTHING`,
		pg.Args{"rule": ruleID, "people": list})
	return err
}

type locationSource struct {
	ID               *string `json:"id"`
	Type             string  `json:"type"`
	Username         *string `json:"username"`
	PasswordHash     *string `json:"passwordHash"`
	Token            *string `json:"token"`
	DeviceID         *string `json:"deviceId"`
	Secret           *string `json:"payloadEncryptionSecret"`
	Active           bool    `json:"active"`
	Connection       string  `json:"connectionType"`
	Filter           bool    `json:"filterInaccurateData"`
	MaxAccuracy      *int    `json:"maxAllowedAccuracy"`
	MaxSpeed         *int    `json:"maxAllowedSpeed"`
	Duplicates       bool    `json:"enableDuplicateDetection"`
	DuplicateMinutes *int    `json:"duplicateDetectionThresholdMinutes"`
}

// saveSource has the secret encrypted. The ID stays the same, unless another user has it. A source without a username is known by its token, and by its
// device unless the token alone tells sources of its type apart.
func (s store) saveSource(ctx context.Context, l *locationSource, keyID *string) error {
	_, err := s.db.Exec(ctx, `
		WITH known AS (SELECT id FROM gps_source_config WHERE user_id = @user AND (id::text = @id OR source_type = @type AND (username = @username
				OR username IS NULL AND @username::text IS NULL AND token IS NOT DISTINCT FROM @token AND (token IS NOT NULL AND source_type <> 'TRACCAR' OR nullif(lower(trim(device_id)), '') IS NOT DISTINCT FROM nullif(lower(trim(@device::text)), ''))))
			 ORDER BY (id::text = @id) DESC NULLS LAST LIMIT 1),
		changed AS (UPDATE gps_source_config c SET source_type = @type, username = @username, password_hash = @password, token = @token, device_id = @device, payload_encryption_secret_encrypted = @secret,
			payload_encryption_secret_key_id = @key, active = @active, connection_type = @connection, filter_inaccurate_data = @filter, max_allowed_accuracy = @accuracy, max_allowed_speed = @speed,
			enable_duplicate_detection = @duplicates, duplicate_detection_threshold_minutes = @minutes FROM known WHERE c.id = known.id)
		INSERT INTO gps_source_config (id, user_id, source_type, username, password_hash, token, device_id, payload_encryption_secret_encrypted, payload_encryption_secret_key_id, active, connection_type,
			filter_inaccurate_data, max_allowed_accuracy, max_allowed_speed, enable_duplicate_detection, duplicate_detection_threshold_minutes)
		SELECT CASE WHEN @id::text IS NULL OR EXISTS (SELECT 1 FROM gps_source_config WHERE id::text = @id) THEN gen_random_uuid() ELSE @id::uuid END, @user, @type, @username, @password, @token, @device, @secret, @key,
			@active, @connection, @filter, @accuracy, @speed, @duplicates, @minutes WHERE NOT EXISTS (SELECT 1 FROM known)`,
		pg.Args{"user": s.userID, "id": l.ID, "type": l.Type, "username": l.Username, "password": l.PasswordHash, "token": l.Token, "device": l.DeviceID, "secret": l.Secret, "key": keyID, "active": l.Active,
			"connection": l.Connection, "filter": l.Filter, "accuracy": l.MaxAccuracy, "speed": l.MaxSpeed, "duplicates": l.Duplicates, "minutes": l.DuplicateMinutes})
	return err
}

// clearFavorites also deletes the stays there, which the rebuild makes again.
func (s store) clearFavorites(ctx context.Context) error {
	if err := generation.Lock(ctx, s.db, s.userID); err != nil {
		return err
	}
	_, err := s.count(ctx, `DELETE FROM timeline_stays WHERE user_id = @user AND favorite_id IS NOT NULL`, pg.Args{})
	if err == nil {
		_, err = s.count(ctx, `DELETE FROM favorite_locations WHERE user_id = @user`, pg.Args{})
	}
	return err
}

// clearAll deletes everything a timeline is made of.
func (s store) clearAll(ctx context.Context) error {
	if err := generation.Lock(ctx, s.db, s.userID); err != nil {
		return err
	}
	for _, sql := range []string{
		`DELETE FROM timeline_notes WHERE user_id = @user`, `DELETE FROM timeline_trip_path_matches WHERE user_id = @user`, `DELETE FROM map_matching_reconciliations WHERE user_id = @user`,
		`DELETE FROM timeline_edits WHERE user_id = @user`, `DELETE FROM timeline_stays WHERE user_id = @user`, `DELETE FROM timeline_trips WHERE user_id = @user`,
		`DELETE FROM timeline_data_gaps WHERE user_id = @user`, `DELETE FROM gps_points WHERE user_id = @user`, `DELETE FROM favorite_locations WHERE user_id = @user`,
		`DELETE FROM reverse_geocoding_location WHERE user_id = @user`,
	} {
		if _, err := s.count(ctx, sql, pg.Args{}); err != nil {
			return err
		}
	}
	return nil
}

func (s store) hasCorrections(ctx context.Context) (has bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM timeline_edits WHERE user_id = @user)`, pg.Args{"user": s.userID}).Scan(&has)
	return has, err
}

func (s store) setTimezone(ctx context.Context, name string) error {
	_, err := s.count(ctx, `UPDATE users SET timezone = @name, updated_at = now() WHERE id = @user`, pg.Args{"name": name})
	return err
}

// saveWater notes which points are on water, as the other GeoPulse has found out.
func (s store) saveWater(ctx context.Context, version string, times []time.Time, onWater []bool) (int64, error) {
	return s.count(ctx, `
		INSERT INTO gps_point_environment (gps_point_id, environment_dataset_version, on_water, water_source, classified_at)
		SELECT DISTINCT ON (p.id) p.id, @version, f.on_water, 'debug-import', now() FROM unnest(@times::timestamptz[], @flags::bool[]) AS f(time, on_water)
		JOIN gps_points p ON p.user_id = @user AND p.timestamp = f.time
		ON CONFLICT (gps_point_id) DO UPDATE SET environment_dataset_version = excluded.environment_dataset_version, on_water = excluded.on_water, water_source = excluded.water_source,
			classified_at = excluded.classified_at`, pg.Args{"version": version, "times": times, "flags": onWater})
}
