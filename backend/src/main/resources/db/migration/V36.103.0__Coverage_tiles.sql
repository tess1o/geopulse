-- Coverage is stored as tiles of 64 x 64 cells: per UTC calendar month (coverage_tile_months), and summed over all
-- months into lifetime tiles (coverage_tiles) that serve the map and the area totals. Triggers on gps_points mark the
-- months a change before the processing cursor affects, so only those months are rebuilt.
-- See docs/design/coverage-tiles-redesign.md. Every user's coverage is rebuilt once after this migration.

DROP TABLE IF EXISTS coverage_cells;

-- A user deletion that was emptying coverage_cells goes on with the tables that replace it.
UPDATE user_deletions SET phase = 'COVERAGE_TILE_MONTHS' WHERE phase = 'COVERAGE_CELLS';

-- A tile holds the cells (tile_x * 64 + idx / 64, tile_y * 64 + idx % 64) of one grid; cell_idx is sorted and unique.
CREATE TABLE coverage_tile_months
(
    user_id    UUID       NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    month      DATE       NOT NULL,
    grid_m     INTEGER    NOT NULL,
    tile_x     BIGINT     NOT NULL,
    tile_y     BIGINT     NOT NULL,
    cell_idx   SMALLINT[] NOT NULL,
    cell_count INTEGER[]  NOT NULL,
    CONSTRAINT pk_coverage_tile_months PRIMARY KEY (user_id, month, grid_m, tile_x, tile_y),
    CONSTRAINT chk_coverage_tile_months_cells CHECK (
        array_ndims(cell_idx) = 1 AND array_ndims(cell_count) = 1
            AND cardinality(cell_idx) >= 1 AND cardinality(cell_idx) = cardinality(cell_count)
            AND 0 <= ALL (cell_idx) AND 4095 >= ALL (cell_idx) AND 0 < ALL (cell_count))
);

-- Recomputing one lifetime tile reads its rows across months.
CREATE INDEX idx_coverage_tile_months_tile ON coverage_tile_months (user_id, grid_m, tile_x, tile_y);

CREATE TABLE coverage_tiles
(
    user_id    UUID       NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    grid_m     INTEGER    NOT NULL,
    tile_x     BIGINT     NOT NULL,
    tile_y     BIGINT     NOT NULL,
    cell_idx   SMALLINT[] NOT NULL,
    cell_count BIGINT[]   NOT NULL,
    CONSTRAINT pk_coverage_tiles PRIMARY KEY (user_id, grid_m, tile_x, tile_y),
    CONSTRAINT chk_coverage_tiles_cells CHECK (
        array_ndims(cell_idx) = 1 AND array_ndims(cell_count) = 1
            AND cardinality(cell_idx) >= 1 AND cardinality(cell_idx) = cardinality(cell_count)
            AND 0 <= ALL (cell_idx) AND 4095 >= ALL (cell_idx) AND 0 < ALL (cell_count))
);

-- Months to rebuild. Every mark takes a new version, so a rebuild only unmarks the version it read.
CREATE SEQUENCE coverage_dirty_seq;

CREATE TABLE coverage_dirty_months
(
    user_id UUID   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    month   DATE   NOT NULL,
    version BIGINT NOT NULL,
    CONSTRAINT pk_coverage_dirty_months PRIMARY KEY (user_id, month)
);

-- The #709 development branch added point-based progress, a heartbeat and a rebuild request; months replace them.
ALTER TABLE coverage_state
    DROP COLUMN IF EXISTS processing_heartbeat_at,
    DROP COLUMN IF EXISTS progress_phase,
    DROP COLUMN IF EXISTS progress_target_timestamp,
    DROP COLUMN IF EXISTS progress_target_point_id,
    DROP COLUMN IF EXISTS progress_total_points,
    DROP COLUMN IF EXISTS progress_processed_points,
    DROP COLUMN IF EXISTS rebuild_requested,
    ADD COLUMN IF NOT EXISTS processing_token UUID,
    ADD COLUMN tracking              BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN full_build_requested  BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN rollup_rebuild_needed BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN progress_month        DATE,
    ADD COLUMN revision              BIGINT  NOT NULL DEFAULT 0;

-- What the run holding the flag is doing, and how the last run failed, for the status the Coverage page shows.
ALTER TABLE coverage_state
    ADD COLUMN progress_phase     TEXT,
    ADD COLUMN last_failure_at    TIMESTAMPTZ,
    ADD COLUMN last_failure_phase TEXT,
    ADD COLUMN last_failure_month DATE,
    ADD CONSTRAINT chk_coverage_state_progress_phase CHECK (progress_phase IN
        ('WAITING', 'PLANNING', 'REBUILDING', 'APPENDING', 'UPDATING_MAP')),
    ADD CONSTRAINT chk_coverage_state_last_failure_phase CHECK (last_failure_phase IN
        ('WAITING', 'PLANNING', 'REBUILDING', 'APPENDING', 'UPDATING_MAP'));

UPDATE coverage_state
SET last_processed          = NULL,
    last_processed_point_id = NULL,
    processing              = FALSE,
    processing_started_at   = NULL,
    processing_token        = NULL,
    updated_at              = NOW();

INSERT INTO coverage_state (user_id, full_build_requested, updated_at)
SELECT u.id, TRUE, NOW()
FROM users u
WHERE u.coverage_enabled = TRUE
ON CONFLICT (user_id) DO UPDATE SET full_build_requested = TRUE;

-- Adds two month tiles cell by cell. Counts are summed as bigint and cast back, so a month count past the integer
-- range fails the transaction instead of wrapping.
CREATE FUNCTION coverage_merge_cells(a_idx SMALLINT[], a_cnt INTEGER[], b_idx SMALLINT[], b_cnt INTEGER[])
    RETURNS TABLE
            (
                cell_idx   SMALLINT[],
                cell_count INTEGER[]
            )
    LANGUAGE sql
    IMMUTABLE
    PARALLEL SAFE
AS
$$
SELECT array_agg(s.idx ORDER BY s.idx), array_agg(s.cnt::INTEGER ORDER BY s.idx)
FROM (SELECT u.idx, sum(u.cnt::BIGINT) AS cnt
      FROM (SELECT * FROM unnest(a_idx, a_cnt)
            UNION ALL
            SELECT * FROM unnest(b_idx, b_cnt)) AS u(idx, cnt)
      GROUP BY u.idx) s
$$;

-- Marks months for rebuilding, each with a new version. A segment belongs to the month of its later point and spans
-- at most 300 s, so a changed point affects only its own month and the next one; both are marked.
CREATE FUNCTION coverage_mark_months(user_ids UUID[], months DATE[])
    RETURNS VOID
    LANGUAGE sql
AS
$$
INSERT INTO coverage_dirty_months (user_id, month, version)
SELECT d.user_id, d.month, nextval('coverage_dirty_seq')
FROM (SELECT DISTINCT p.user_id, m.month
      FROM unnest(user_ids, months) AS p(user_id, month)
               CROSS JOIN LATERAL (VALUES (p.month), ((p.month + INTERVAL '1 month')::DATE)) AS m(month)) d
ORDER BY d.user_id, d.month
ON CONFLICT (user_id, month) DO UPDATE SET version = EXCLUDED.version
$$;

-- The triggers mark the months of changed points, for users whose coverage is tracked, and only for points at or
-- before the user's cursor: later points are appended when processing reaches them. Only usable points count (with
-- a time and coordinates, accuracy null or at most 50 m, as in CoverageDefaults). Months are UTC.
CREATE FUNCTION coverage_mark_inserted() RETURNS TRIGGER
    LANGUAGE plpgsql
AS
$$
BEGIN
    PERFORM coverage_mark_months(array_agg(d.user_id), array_agg(d.month))
    FROM (SELECT DISTINCT n.user_id, date_trunc('month', n.timestamp AT TIME ZONE 'UTC')::DATE AS month
          FROM new_rows n
                   JOIN coverage_state cs ON cs.user_id = n.user_id AND cs.tracking
          WHERE n.coordinates IS NOT NULL
            AND (n.accuracy IS NULL OR n.accuracy <= 50)
            AND (n.timestamp, n.id) <= (cs.last_processed,
                                        COALESCE(cs.last_processed_point_id, 9223372036854775807))) d
    HAVING count(*) > 0;
    RETURN NULL;
END;
$$;

CREATE FUNCTION coverage_mark_deleted() RETURNS TRIGGER
    LANGUAGE plpgsql
AS
$$
BEGIN
    PERFORM coverage_mark_months(array_agg(d.user_id), array_agg(d.month))
    FROM (SELECT DISTINCT o.user_id, date_trunc('month', o.timestamp AT TIME ZONE 'UTC')::DATE AS month
          FROM old_rows o
                   JOIN coverage_state cs ON cs.user_id = o.user_id AND cs.tracking
          WHERE o.coordinates IS NOT NULL
            AND (o.accuracy IS NULL OR o.accuracy <= 50)
            AND (o.timestamp, o.id) <= (cs.last_processed,
                                        COALESCE(cs.last_processed_point_id, 9223372036854775807))) d
    HAVING count(*) > 0;
    RETURN NULL;
END;
$$;

-- Only changes to what coverage reads count: the owner, the time, the position and the accuracy. The point before the
-- change and the point after it are both checked, so a point moved across months or across the cursor is covered.
CREATE FUNCTION coverage_mark_updated() RETURNS TRIGGER
    LANGUAGE plpgsql
AS
$$
BEGIN
    PERFORM coverage_mark_months(array_agg(d.user_id), array_agg(d.month))
    FROM (SELECT DISTINCT p.user_id, date_trunc('month', p.timestamp AT TIME ZONE 'UTC')::DATE AS month
          FROM old_rows o
                   JOIN new_rows n ON n.id = o.id
                   CROSS JOIN LATERAL (VALUES (o.user_id, o.timestamp, o.id, o.coordinates, o.accuracy),
                                              (n.user_id, n.timestamp, n.id, n.coordinates, n.accuracy))
              AS p(user_id, timestamp, id, coordinates, accuracy)
                   JOIN coverage_state cs ON cs.user_id = p.user_id AND cs.tracking
          WHERE (o.user_id, o.timestamp, o.coordinates, o.accuracy)
                    IS DISTINCT FROM (n.user_id, n.timestamp, n.coordinates, n.accuracy)
            AND p.coordinates IS NOT NULL
            AND (p.accuracy IS NULL OR p.accuracy <= 50)
            AND (p.timestamp, p.id) <= (cs.last_processed,
                                        COALESCE(cs.last_processed_point_id, 9223372036854775807))) d
    HAVING count(*) > 0;
    RETURN NULL;
END;
$$;

CREATE TRIGGER gps_points_coverage_insert
    AFTER INSERT
    ON gps_points
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT
EXECUTE FUNCTION coverage_mark_inserted();

CREATE TRIGGER gps_points_coverage_delete
    AFTER DELETE
    ON gps_points
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT
EXECUTE FUNCTION coverage_mark_deleted();

CREATE TRIGGER gps_points_coverage_update
    AFTER UPDATE
    ON gps_points
    REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows
    FOR EACH STATEMENT
EXECUTE FUNCTION coverage_mark_updated();
