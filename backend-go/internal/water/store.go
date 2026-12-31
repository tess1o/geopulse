package water

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

type store struct{ db pg.DB }

// installed names the map of water surfaces in the database; NULL when there is none. A new import makes a new name.
const installed = `(SELECT string_agg(dataset_name || ':' || coalesce(source_version, 'unknown') || ':' || feature_count || ':' || extract(epoch FROM imported_at)::bigint, '|' ORDER BY dataset_name)
	FROM geo_dataset_metadata WHERE dataset_name LIKE 'water_surface_polygons:%' AND feature_count > 0)`

func (s store) version(ctx context.Context) (version string, err error) {
	err = s.db.QueryRow(ctx, `SELECT coalesce(`+installed+`, '')`).Scan(&version)
	return version, err
}

// The evidence says for each point whether it is on water. Triggers of gps_points note in boat_water_evidence_changes which
// periods were written, so that nobody has to look at all points to find those without evidence. boat_water_evidence_state
// tells how far the repair has come, which looks at the whole history of a user; only the repair writes it, and only with its
// row locked are changes removed.
//
// Evidence is only saved for the map that is installed in the same statement. Somebody who asked for the version before a new
// import cannot save answers of the new map with the old name.

// classified finds the surface of the points of a relation and saves it.
func classified(points string) string {
	return `INSERT INTO gps_point_environment (gps_point_id, environment_dataset_version, on_water, water_source, classified_at)
		SELECT p.id, @version, w.source IS NOT NULL, w.source, now()
		FROM ` + points + ` p LEFT JOIN LATERAL (
			SELECT source FROM water_surface_polygons WHERE geom && p.coordinates AND st_covers(geom, p.coordinates)
			ORDER BY CASE water_type WHEN 'ocean' THEN 2 ELSE 1 END LIMIT 1) w ON true
		WHERE @version = ` + installed + `
		ON CONFLICT (gps_point_id) DO UPDATE SET environment_dataset_version = excluded.environment_dataset_version, on_water = excluded.on_water,
			water_source = excluded.water_source, classified_at = excluded.classified_at
		RETURNING gps_point_id`
}

// missing is a condition for points p without evidence.
const missing = `p.coordinates IS NOT NULL AND NOT EXISTS (SELECT 1 FROM gps_point_environment e WHERE e.gps_point_id = p.id AND e.environment_dataset_version = @version)`

// classifyPoints is for points this transaction has saved. It also marks their periods as done.
func (s store) classifyPoints(ctx context.Context, userID uuid.UUID, version string, times []time.Time) error {
	args := pg.Args{"user": userID, "version": version, "times": times}
	if _, err := s.db.Exec(ctx, classified(`(SELECT id, coordinates FROM gps_points WHERE user_id = @user AND timestamp = ANY(@times) AND coordinates IS NOT NULL)`), args); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE boat_water_evidence_changes c SET classified_version = @version
		WHERE c.user_id = @user AND c.written_by = pg_current_xact_id_if_assigned() AND c.classified_version IS DISTINCT FROM @version AND @version = `+installed+`
			AND NOT EXISTS (SELECT 1 FROM gps_points p WHERE p.user_id = c.user_id AND p.timestamp BETWEEN c.from_timestamp AND c.through_timestamp AND `+missing+`)`, args)
	return err
}

// ready tells whether all points of a user have evidence.
func (s store) ready(ctx context.Context, userID uuid.UUID, version string) (ready bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boat_water_evidence_state WHERE user_id = @user AND dataset_version = @version AND next_timestamp IS NULL)
		AND NOT EXISTS (SELECT 1 FROM boat_water_evidence_changes WHERE user_id = @user AND classified_version IS DISTINCT FROM @version)`,
		pg.Args{"user": userID, "version": version}).Scan(&ready)
	return ready, err
}

func (s store) started(ctx context.Context, userID uuid.UUID, version string) (started bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM boat_water_evidence_state WHERE user_id = @user AND dataset_version = @version)`,
		pg.Args{"user": userID, "version": version}).Scan(&started)
	return started, err
}

// anyMissing looks at the points themselves. PostgreSQL can do that in parallel, so it is much faster than page by page.
func (s store) anyMissing(ctx context.Context, userID uuid.UUID, version string, from, until time.Time) (found bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM gps_points p WHERE p.user_id = @user AND p.timestamp >= @from AND p.timestamp < @until AND `+missing+`)`,
		pg.Args{"user": userID, "version": version, "from": from, "until": until}).Scan(&found)
	return found, err
}

// period is a time in which points may have no evidence.
type period struct {
	From, Through time.Time
	Inclusive     bool // of Through
}

// pending returns the periods without evidence: what the repair has not reached, and what was written since.
func (s store) pending(ctx context.Context, userID uuid.UUID, version string, from, until time.Time) ([]period, error) {
	return pg.List[period](ctx, s.db, `
		SELECT lower(r) AS "from", upper(r) AS through, upper_inc(r) AS inclusive FROM (
			SELECT unnest(range_agg(r) * tstzmultirange(tstzrange(@from::timestamptz, @until::timestamptz))) AS r FROM (
				SELECT tstzrange(@from::timestamptz, NULL) AS r
				FROM (SELECT 1) one LEFT JOIN boat_water_evidence_state ON user_id = @user WHERE dataset_version IS DISTINCT FROM @version
				UNION ALL
				SELECT tstzrange(next_timestamp, through_timestamp, '[]') FROM boat_water_evidence_state
				WHERE user_id = @user AND dataset_version = @version AND next_timestamp IS NOT NULL AND through_timestamp >= @from
				UNION ALL
				SELECT tstzrange(from_timestamp, through_timestamp, '[]') FROM boat_water_evidence_changes
				WHERE user_id = @user AND through_timestamp >= @from AND classified_version IS DISTINCT FROM @version) ranges) parts
		ORDER BY 1`, pg.Args{"user": userID, "version": version, "from": from, "until": until})
}

// page is what one step through the points has done.
type page struct {
	Last     *time.Time
	LastID   *int64
	Examined int
	Saved    int64
	Replaced bool // there is another map now, and nothing was saved
}

// classifyPage finds the missing evidence among the next points of a period, after a time and ID.
//
// FOR KEY SHARE waits for somebody who is moving a point, and then sees the new place. That works because the coordinates
// are part of a unique index: changing such a column takes a lock that conflicts with it.
func (s store) classifyPage(ctx context.Context, userID uuid.UUID, version string, from time.Time, after int64, p period, size int) (*page, error) {
	end := `timestamp < @through`
	if p.Inclusive {
		end = `timestamp <= @through`
	}
	return pg.One[page](ctx, s.db, `
		WITH candidate AS MATERIALIZED (
			SELECT id, timestamp FROM gps_points WHERE user_id = @user AND (timestamp, id) > (@from, @after) AND timestamp >= @from AND `+end+`
				AND coordinates IS NOT NULL ORDER BY timestamp, id LIMIT @size),
		without AS MATERIALIZED (
			SELECT p.id, p.coordinates FROM candidate c
			LEFT JOIN LATERAL (SELECT gps_point_id FROM gps_point_environment WHERE gps_point_id = c.id AND environment_dataset_version = @version LIMIT 1) e ON true
			JOIN LATERAL (SELECT id, coordinates FROM gps_points WHERE e.gps_point_id IS NULL AND id = c.id AND coordinates IS NOT NULL LIMIT 1 FOR KEY SHARE) p ON true
			WHERE e.gps_point_id IS NULL AND @version = `+installed+`),
		saved AS (`+classified("without")+`)
		SELECT l.timestamp AS last, l.id AS last_id, (SELECT count(*) FROM candidate) AS examined, (SELECT count(*) FROM saved) AS saved,
			`+installed+` IS DISTINCT FROM @version AS replaced
		FROM (SELECT 1) one LEFT JOIN LATERAL (SELECT timestamp, id FROM candidate ORDER BY timestamp DESC, id DESC LIMIT 1) l ON true`,
		pg.Args{"user": userID, "version": version, "from": from, "after": after, "through": p.Through, "size": size})
}

// limitWaiting makes statements of this transaction fail when they wait for a lock too long, see pg.IsLockConflict.
func (s store) limitWaiting(ctx context.Context, most time.Duration) error {
	_, err := s.db.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, most.String())
	return err
}

// state is how far the repair of a user has come. Without Next it is finished.
type state struct {
	Version *string
	Next    *time.Time
	NextID  *int64
	Through *time.Time
}

// lockState returns nil when another repair works on the user.
func (s store) lockState(ctx context.Context, userID uuid.UUID) (*state, error) {
	if err := s.limitWaiting(ctx, repairPatience); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO boat_water_evidence_state (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
		return nil, err
	}
	return pg.One[state](ctx, s.db, `SELECT dataset_version AS version, next_timestamp AS next, next_point_id AS next_id, through_timestamp AS through
		FROM boat_water_evidence_state WHERE user_id = @user FOR UPDATE SKIP LOCKED`, pg.Args{"user": userID})
}

func (s store) saveState(ctx context.Context, userID uuid.UUID, st state) error {
	_, err := s.db.Exec(ctx, `UPDATE boat_water_evidence_state SET dataset_version = @version, next_timestamp = @next, next_point_id = @id, through_timestamp = @through
		WHERE user_id = @user`, pg.Args{"user": userID, "version": st.Version, "next": st.Next, "id": st.NextID, "through": st.Through})
	return err
}

// takeChanges removes the changes of a user and returns the period of those without evidence, or nil.
func (s store) takeChanges(ctx context.Context, userID uuid.UUID, version string) (from, through *time.Time, err error) {
	err = s.db.QueryRow(ctx, `
		WITH taken AS (DELETE FROM boat_water_evidence_changes WHERE user_id = @user RETURNING from_timestamp, through_timestamp, classified_version)
		SELECT min(from_timestamp), max(through_timestamp) FROM taken WHERE classified_version IS DISTINCT FROM @version`,
		pg.Args{"user": userID, "version": version}).Scan(&from, &through)
	return from, through, err
}

func (s store) lastPoint(ctx context.Context, userID uuid.UUID) (last *time.Time, err error) {
	err = s.db.QueryRow(ctx, `SELECT max(timestamp) FROM gps_points WHERE user_id = $1 AND timestamp >= 'epoch'`, userID).Scan(&last)
	return last, err
}

// countPending is only for showing the progress.
func (s store) countPending(ctx context.Context, userID uuid.UUID, version string) (count int64, err error) {
	err = s.db.QueryRow(ctx, `
		SELECT count(*) FROM gps_points p LEFT JOIN boat_water_evidence_state s ON s.user_id = p.user_id AND s.dataset_version = @version
		WHERE p.user_id = @user AND p.coordinates IS NOT NULL AND p.timestamp >= coalesce(s.next_timestamp, 'epoch') AND p.timestamp <= coalesce(s.through_timestamp, 'infinity')`,
		pg.Args{"user": userID, "version": version}).Scan(&count)
	return count, err
}

// hasBoats is a condition for a user u.
const hasBoats = `coalesce((u.timeline_preferences->>'boatEnabled')::boolean, @default)`

// unready returns users with boat trips whose evidence is incomplete. A repair that has begun comes first, so that users
// who record all the time cannot keep it waiting.
func (s store) unready(ctx context.Context, version string, byDefault bool, most int) ([]uuid.UUID, error) {
	return s.users(ctx, `SELECT u.id FROM users u LEFT JOIN boat_water_evidence_state s ON s.user_id = u.id
		WHERE `+hasBoats+` AND (s.dataset_version IS DISTINCT FROM @version OR s.next_timestamp IS NOT NULL
			OR EXISTS (SELECT 1 FROM boat_water_evidence_changes c WHERE c.user_id = u.id AND c.classified_version IS DISTINCT FROM @version))
		ORDER BY (s.dataset_version = @version AND s.next_timestamp IS NOT NULL) IS TRUE DESC, s.next_timestamp NULLS FIRST, u.id LIMIT @most`,
		pg.Args{"version": version, "default": byDefault, "most": most})
}

// withoutBoats returns users whose changes are noted although nobody needs them.
func (s store) withoutBoats(ctx context.Context, byDefault bool, most int) ([]uuid.UUID, error) {
	return s.users(ctx, `SELECT u.id FROM users u WHERE NOT `+hasBoats+` AND EXISTS (SELECT 1 FROM boat_water_evidence_changes c WHERE c.user_id = u.id) LIMIT @most`,
		pg.Args{"default": byDefault, "most": most})
}

func (s store) users(ctx context.Context, sql string, args pg.Args) ([]uuid.UUID, error) {
	rows, err := s.db.Query(ctx, sql, args)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func (s store) usesBoats(ctx context.Context, userID uuid.UUID, byDefault bool) (uses bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users u WHERE id = @user AND `+hasBoats+`)`, pg.Args{"user": userID, "default": byDefault}).Scan(&uses)
	return uses, err
}

func (s store) dropChanges(ctx context.Context, userID uuid.UUID) error {
	_, err := s.db.Exec(ctx, `DELETE FROM boat_water_evidence_changes WHERE user_id = $1`, userID)
	return err
}

// dropClassified removes changes that have evidence, of users whose repair is finished.
func (s store) dropClassified(ctx context.Context, version string) error {
	_, err := s.db.Exec(ctx, `
		WITH finished AS (
			SELECT user_id FROM boat_water_evidence_state s WHERE dataset_version = $1 AND next_timestamp IS NULL
				AND EXISTS (SELECT 1 FROM boat_water_evidence_changes c WHERE c.user_id = s.user_id AND c.classified_version = $1)
			FOR UPDATE SKIP LOCKED)
		DELETE FROM boat_water_evidence_changes c USING finished f WHERE c.user_id = f.user_id AND c.classified_version = $1`, version)
	return err
}

// The map itself

// replaceSurfaces puts the polygons of a file into the database. The file has the binary format of COPY. Large polygons are
// divided, so that looking for a point does not have to read a whole ocean. A prepared file has only valid and small ones and
// goes straight into the table, which takes a third of the time. The indexes are built at the end, which is faster too.
func (s store) replaceSurfaces(ctx context.Context, data io.Reader, prepared bool) (count int, err error) {
	run := func(statements ...string) error {
		for _, sql := range statements {
			if _, err := s.db.Exec(ctx, sql); err != nil {
				return err
			}
		}
		return nil
	}
	if err := run(`TRUNCATE TABLE water_surface_polygons`, `DELETE FROM geo_dataset_metadata WHERE dataset_name LIKE 'water_surface_polygons:%'`); err != nil {
		return 0, err
	}
	indexes, err := pg.List[struct{ Drop, Build string }](ctx, s.db, `
		SELECT 'DROP INDEX ' || indexrelid::regclass AS drop, pg_get_indexdef(indexrelid) AS build FROM pg_index WHERE indrelid = 'water_surface_polygons'::regclass AND NOT indisprimary`, nil)
	if err != nil {
		return 0, err
	}
	for _, index := range indexes {
		if err := run(index.Drop); err != nil {
			return 0, err
		}
	}
	const format = ` FROM STDIN WITH (FORMAT binary)`
	if prepared {
		err = pg.CopyFrom(ctx, s.db, `COPY water_surface_polygons (source, source_id, name, water_type, geom)`+format, data)
	} else if err = run(`CREATE TEMP TABLE incoming_water (source varchar(100) NOT NULL, source_id text, name text, water_type varchar(50), geom_ewkb bytea NOT NULL) ON COMMIT DROP`); err == nil {
		if err = pg.CopyFrom(ctx, s.db, `COPY incoming_water (source, source_id, name, water_type, geom_ewkb)`+format, data); err == nil {
			err = run(`INSERT INTO water_surface_polygons (source, source_id, name, water_type, geom)
				SELECT source, source_id, nullif(name, ''), water_type,
					st_multi((st_dump(st_subdivide(st_makevalid(st_geomfromewkb(geom_ewkb)), 256))).geom)::geometry(MultiPolygon, 4326) FROM incoming_water`)
		}
	}
	if err != nil {
		return 0, err
	}
	for _, index := range indexes {
		if err := run(index.Build); err != nil {
			return 0, err
		}
	}
	if err := run(`ANALYZE water_surface_polygons`); err != nil {
		return 0, err
	}
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM water_surface_polygons`).Scan(&count)
	return count, err
}

// importRuns tells whether some backend imports the map now.
func (s store) importRuns(ctx context.Context) (runs bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE locktype = 'advisory' AND granted AND classid = 0 AND objid = $1::bigint::oid AND objsubid = 1
		AND database = (SELECT oid FROM pg_database WHERE datname = current_database()))`, int64(importLock)).Scan(&runs)
	return runs, err
}

// countBetween is for telling how many points have to be looked at.
func (s store) countBetween(ctx context.Context, userID uuid.UUID, from, through time.Time) (n int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM gps_points WHERE user_id = $1 AND timestamp BETWEEN $2 AND $3`, userID, from, through).Scan(&n)
	return n, err
}

const importLock = 0x600A7 // the same as in Java, so that only one of the backends imports

// lockImport is for a connection, which has to be the same for unlockImport.
func (s store) lockImport(ctx context.Context) (locked bool, err error) {
	err = s.db.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, importLock).Scan(&locked)
	return locked, err
}

func (s store) unlockImport(ctx context.Context) error {
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_unlock($1)`, importLock)
	return err
}

func (s store) describeDataset(ctx context.Context, source string, count int) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO geo_dataset_metadata (dataset_name, source_url, source_version, license, attribution, feature_count, imported_at)
		VALUES ('water_surface_polygons:geopulse_water_surfaces_v1', @source, @version, 'Mixed: HydroLAKES CC-BY 4.0; Natural Earth public domain',
			'HydroLAKES, HydroSHEDS; Natural Earth', @count, clock_timestamp())`, pg.Args{"source": source, "version": datasetKey, "count": count})
	return err
}

// dataset is how the import of the map is going, or how it went.
type dataset struct {
	Status            string
	Version           *string
	Features          int
	Phase             *string
	Percent           int
	Downloaded, Total *int64
	ErrorCode         *string
	Error             *string
	UpdatedAt         *time.Time
}

func (s store) dataset(ctx context.Context) (*dataset, error) {
	return pg.One[dataset](ctx, s.db, `SELECT status, dataset_version AS version, feature_count AS features, phase, progress_percentage AS percent, downloaded_bytes AS downloaded,
			total_bytes AS total, error_code, error_message AS error, updated_at
		FROM water_dataset_state WHERE dataset_key = @key`, pg.Args{"key": datasetKey})
}

func (s store) saveDataset(ctx context.Context, src source, p progress) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO water_dataset_state AS s (dataset_key, status, phase, progress_percentage, downloaded_bytes, total_bytes, artifact_url, local_path, sha256,
			dataset_version, feature_count, started_at, completed_at, updated_at)
		VALUES (@key, @status::text, @phase, @percent, @downloaded, @total, @url, @path, @sha256, @version, @features, now(), CASE WHEN @status::text = 'READY' THEN now() END, now())
		ON CONFLICT (dataset_key) DO UPDATE SET status = excluded.status, phase = excluded.phase, progress_percentage = excluded.progress_percentage,
			downloaded_bytes = coalesce(excluded.downloaded_bytes, s.downloaded_bytes), total_bytes = coalesce(excluded.total_bytes, s.total_bytes),
			artifact_url = excluded.artifact_url, local_path = excluded.local_path, sha256 = excluded.sha256,
			dataset_version = coalesce(excluded.dataset_version, s.dataset_version), feature_count = greatest(excluded.feature_count, s.feature_count),
			error_code = NULL, error_message = NULL, completed_at = coalesce(excluded.completed_at, s.completed_at), updated_at = now()`,
		pg.Args{"key": datasetKey, "status": p.dataset, "phase": p.phase, "percent": p.percent, "downloaded": p.downloaded, "total": p.total,
			"url": src.url, "path": src.path, "sha256": src.sha256, "version": p.version, "features": p.features})
	return err
}

func (s store) failDataset(ctx context.Context, src source, code, message string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO water_dataset_state (dataset_key, status, phase, progress_percentage, artifact_url, local_path, sha256, error_code, error_message, updated_at)
		VALUES (@key, 'FAILED', @phase, 0, @url, @path, @sha256, @code, @message, now())
		ON CONFLICT (dataset_key) DO UPDATE SET status = 'FAILED', phase = excluded.phase, error_code = excluded.error_code, error_message = excluded.error_message, updated_at = now()`,
		pg.Args{"key": datasetKey, "phase": phaseDatasetFailed, "url": src.url, "path": src.path, "sha256": src.sha256, "code": code, "message": message})
	return err
}

// Jobs that prepare everything for a user

type job struct {
	ID              uuid.UUID
	Status          string
	DatasetStatus   string
	EvidenceStatus  string
	Phase           *string
	Percent         int
	Downloaded      *int64
	Total           *int64
	ProcessedPoints *int64
	TotalPoints     *int64
	ErrorCode       *string
	Error           *string
	DocsURL         *string
	UpdatedAt       time.Time
}

const selectJobs = `SELECT job_id AS id, status, dataset_status, user_environment_status AS evidence_status, phase, progress_percentage AS percent, downloaded_bytes AS downloaded,
	total_bytes AS total, processed_gps_points AS processed_points, total_gps_points AS total_points, error_code, error_message AS error, docs_url, updated_at
	FROM boat_environment_jobs WHERE user_id = @user `

func (s store) job(ctx context.Context, userID, id uuid.UUID) (*job, error) {
	return pg.One[job](ctx, s.db, selectJobs+`AND job_id = @id`, pg.Args{"user": userID, "id": id})
}

func (s store) latestJob(ctx context.Context, userID uuid.UUID, active bool) (*job, error) {
	return pg.One[job](ctx, s.db, selectJobs+`AND (NOT @active OR status IN ('QUEUED', 'RUNNING')) ORDER BY updated_at DESC LIMIT 1`, pg.Args{"user": userID, "active": active})
}

func (s store) addJob(ctx context.Context, userID, id uuid.UUID, datasetStatus string) error {
	_, err := s.db.Exec(ctx, `
		INSERT INTO boat_environment_jobs (job_id, user_id, status, dataset_status, user_environment_status, phase, progress_percentage, docs_url)
		VALUES (@id, @user, 'QUEUED', @dataset, 'PENDING', 'Boat setup queued', 0, @docs)`, pg.Args{"id": id, "user": userID, "dataset": datasetStatus, "docs": docsURL})
	return err
}

// updateJob sets what is given. The percentage never goes back.
func (s store) updateJob(ctx context.Context, id uuid.UUID, p progress) error {
	_, err := s.db.Exec(ctx, `
		UPDATE boat_environment_jobs SET status = coalesce(nullif(@status::text, ''), status), dataset_status = coalesce(nullif(@dataset, ''), dataset_status),
			user_environment_status = coalesce(nullif(@evidence, ''), user_environment_status), phase = @phase, progress_percentage = greatest(progress_percentage, @percent),
			downloaded_bytes = coalesce(@downloaded, downloaded_bytes), total_bytes = coalesce(@total, total_bytes),
			processed_gps_points = coalesce(@processed, processed_gps_points), total_gps_points = coalesce(@points, total_gps_points),
			completed_at = CASE WHEN @status::text = 'COMPLETED' THEN now() ELSE completed_at END, updated_at = now()
		WHERE job_id = @id`, pg.Args{"id": id, "status": p.status, "dataset": p.dataset, "evidence": p.evidence, "phase": p.phase, "percent": p.percent,
		"downloaded": p.downloaded, "total": p.total, "processed": p.processed, "points": p.points})
	return err
}

const failed = `UPDATE boat_environment_jobs SET status = 'FAILED', dataset_status = CASE WHEN dataset_status = 'READY' THEN 'READY' ELSE 'FAILED' END,
	user_environment_status = CASE WHEN user_environment_status = 'READY' THEN 'READY' ELSE 'FAILED' END, phase = @phase, error_code = @code,
	error_message = @message, docs_url = @docs, completed_at = now(), updated_at = now() WHERE `

func (s store) failJob(ctx context.Context, id uuid.UUID, code, message string) error {
	_, err := s.db.Exec(ctx, failed+`job_id = @id`, pg.Args{"id": id, "phase": "Boat setup failed", "code": code, "message": message, "docs": docsURL})
	return err
}

// failStale ends jobs that were begun but never did anything, because the server was stopped.
func (s store) failStale(ctx context.Context, userID uuid.UUID, after time.Duration) error {
	_, err := s.db.Exec(ctx, failed+`user_id = @user AND status IN ('QUEUED', 'RUNNING') AND progress_percentage <= 1 AND updated_at < now() - @after::interval`,
		pg.Args{"user": userID, "after": after, "phase": "Boat setup worker did not start", "code": "SETUP_WORKER_STALE", "docs": docsURL,
			"message": "Boat setup did not make progress after starting. Retry setup; if this repeats, check backend logs and offline setup instructions."})
	return err
}
