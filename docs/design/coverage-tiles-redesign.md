# Coverage storage redesign: monthly tiles and a lifetime roll-up

Status: agreed design (Claude and Codex, revision 4, simplified for single-instance self-hosting)
Issue: [#709](https://github.com/tess1o/geopulse/issues/709)
Date: 2026-12-11

## 1. Summary

Coverage stores one row per explored cell per grid, for the whole history, and maintains it by upserting time-ordered
batches of points into that lifetime table. Rows are written in random key order into a table and index far larger
than PostgreSQL's cache, so a full build reads and writes many times the size of its result, and every GPS import or
point edit throws everything away and builds again. One reporter's container recorded about 2 TB of writes over the
16 days that included building a 2.6 GB table for 7.7M points.

This proposal keeps the coverage semantics exactly (same sampling, same cells, same counts) and changes how they are
stored and maintained:

- cells are packed into tiles of 64 x 64 cells per row instead of one row per cell;
- the history is built per UTC calendar month, each month written once in key order;
- a lifetime roll-up tile table, recomputed only for tiles a changed month touched, serves the map and the area total;
- live tracking appends new points from a cursor, as today, with no extra bookkeeping;
- small triggers on `gps_points` mark the months of back-dated, edited or deleted points, for users whose coverage has
  been built, so an import, edit or delete rebuilds only those months (each in one transaction), and users who never
  turn coverage on cause no coverage writes.

The design targets a single-instance self-hosted deployment: one worker per user, one transaction per month, a
version number on each marked month, and one flag for "the roll-up needs a full rebuild"; no queues, claims, cohorts
or timers. Rare timing windows are accepted where handling them would add machinery (section 5.4).

In a benchmark with the production SQL, building the monthly tiles for a 1.15M-point history cost 53 MB of WAL and
44 MB of relation writes, against 12 GB and 15 GB for today's build of the same history; storage was 48 MB of monthly
tiles plus a 15 MB roll-up against 835 MB; rebuilding one month took 5 s; and every cell and count matched today's
implementation. The I/O of building the roll-up was not measured separately (section 2.3).

## 2. Problem

### 2.1 What users report

From #709 (huntfx):

- On 2.3.0, building coverage for about 7.7M points (history since 2012) took days. The PostgreSQL container showed
  5.35 TB read and 1.98 TB written over the 16 days since installation, then about 350 GB more writes while coverage
  finished. These are cumulative container totals including imports and everything else, not a coverage-only
  measurement. The final `coverage_cells` table was about 2.6 GB.
- Re-importing a single day wiped coverage, because every GPS import triggers a full rebuild, and the rebuild was on
  course for another ~600 GB of writes, so the user disabled coverage with SQL.
- They replace data routinely (Home Assistant points replaced by phone GPS), so imports and deletes are normal for them.

### 2.2 How coverage works today

- `coverage_cells (user_id, grid_m, cell_x, cell_y, first_seen, last_seen, seen_count)`, primary key
  `(user_id, grid_m, cell_x, cell_y)`, one row per cell for seven grids: 20, 50, 250, 1000, 5000, 20000, 40000 m.
- A point is usable when its timestamp and coordinates are not null and its accuracy is null or at most 50 m. Points
  are processed in `(timestamp, id)` order in batches of 50,000. Each segment between consecutive usable points with
  `0 < dt <= 300 s` and speed at most 60 m/s is sampled every 10 m in EPSG:3857, and every sample and every point marks
  the cells within 20 m. Each batch aggregates its samples and runs `INSERT ... ON CONFLICT DO UPDATE`
  (`seen_count += n`, `first_seen = LEAST`, `last_seen = GREATEST`). A cursor `(timestamp, id)` records progress.
- A full rebuild deletes every cell of the user and reprocesses the whole history. It runs after every GPS import
  (`ImportJobService`), every GPS point edit or delete (`GpsPointResource`) and the Recalculate button.
- Reads: `GET /coverage/cells` selects the cells of one grid inside a bounding box (at most 12,000); the frontend
  draws them with opacity `log1p(count) / log1p(max in view)`. `GET /coverage/summary` and the AI/MCP tool
  `getCoverageSummary` count the cells of one grid; the page shows the 20 m count as km².
- `first_seen` and `last_seen` are written on every revisit and read nowhere.
- Coverage is off by default (`users.coverage_enabled = false`).

### 2.3 Root cause, measured

Benchmark: `postgis/postgis:18-3.6`, the exact production SQL (dumped from `CoverageRepository.upsertCellsSql` and
`BATCH_UPPER_BOUND_SQL`), a synthetic 1,146,000-point history over 600 days: a weekday commute along one wavy 10 km
route with 2 s fixes and about 5 m noise, night stay points every 5 minutes, and a 30-minute excursion every day in a
different direction. To reproduce the reporter's situation of a table much larger than the cache, PostgreSQL ran with
`shared_buffers=16MB`, `checkpoint_timeout=30s`, `max_wal_size=64MB` (production compose defaults are 256 MB, 8 MB
`work_mem` and 512 MB), so absolute ratios are a stress case, not a prediction. Each run: `CHECKPOINT`, reset
`pg_stat_io` and `pg_stat_wal`, WAL from the LSN difference, relation reads and writes from `pg_stat_io` (relation
extension bytes excluded), temp from `pg_stat_database`. The container ran under amd64 emulation: times are
pessimistic, and slower runs cross more timed checkpoints, which can raise WAL and write bytes too. No final
checkpoint was drained after each run, so background writes still pending at the end are not counted.

| Build | WAL | Relation writes | Relation reads | Temp | Result size |
|---|---|---|---|---|---|
| Production: 115 time batches of 10k points, upsert | 12 GB | 15 GB | 18 GB | 0 | 835 MB, 1.95M dead tuples |
| Whole history in one statement, insert into empty table, random key order | 14 GB | 23 GB | 23 GB | 3.2 GB | 655 MB |
| Time batches, each `INSERT ... ORDER BY` key | 10 GB | 12 GB | 13 GB | 2.6 GB | 852 MB |
| Whole history in one statement, `INSERT ... ORDER BY` key | 1.0 GB | 0.57 GB | 0.22 GB | 3.5 GB | 585 MB |
| Monthly 64 x 64 tiles, default `work_mem` (4 MB) | 54 MB | 44 MB | 201 MB | 2.2 GB | 48 MB month tiles |
| Monthly tiles, `work_mem` 64 MB local to the transaction | 53 MB | 44 MB | 205 MB | 0 | 48 MB month tiles |
| Rebuild one month | 5.8 MB | 2.3 MB | 23 MB | 0 | |
| Lifetime roll-up from the month tiles (I/O not measured) | | | | | 15 MB, 5,928 rows, 14 s |

The result has 4,032,836 cells, 82% of them in the 20 m grid. Client backends wrote 13 GB of the production run's
15 GB themselves, by evicting dirty pages.

Conclusions:

1. The I/O comes from writing rows in random key order into a lifetime per-cell B-tree (heap plus primary key) much
   larger than the cache: almost every write dirties a cold page, which is evicted and written, and the first change to
   each page after a checkpoint logs a full-page image. Upserting revisits is not the cause: inserting every row
   exactly once in random order was worse.
2. Writing in key order removes most of it only when the whole build is ordered, which needs one global sort and
   gigabytes of temp for a large history. Ordering inside each time batch helps modestly but does not remove the
   amplification, because every batch still spans the whole table.
3. Compact tiles written per month in key order greatly reduce the active write footprint (13 to 18 times less data)
   and keep every aggregation bounded. Unordered tile writes were not compared.
4. The full rebuild on every import or edit multiplies all of the above; the fix must make invalidation scoped.

Parity: the month tiles and the roll-up reproduce the production table exactly: the same 4,032,836 cells in all seven
grids, each with the same count (a full outer join on `(grid_m, cell_x, cell_y)` found 0 missing, 0 extra and 0 count
mismatches; total hits 132,872,220 in both). The benchmark history has only positive coordinates.

## 3. Goals and non-goals

Goals:

- Coverage write I/O for a full build within a fixed multiple of the coverage storage it produces (budgets in section
  11), instead of growing with history length times table size.
- Storage at most a quarter of today's for the same history.
- An import, edit or delete costs work proportional to the months it touches.
- Live tracking costs work proportional to the new points.
- No cost for users who never enable coverage.
- Unchanged map rendering and summary response shape; exact parity of cells and counts with today's algorithm.
- Stopping, progress and resumability, building on the stop and lease work already done for #709.

Non-goals:

- Changing what a cell means (grid sizes, 20 m radius, 10 m sampling, gap, speed and accuracy filters).
- `first_seen` / `last_seen` (unused, dropped).
- Computing coverage on the fly from raw points (rejected, section 9).
- Physical SSD wear guarantees: `pg_stat_io` measures PostgreSQL-to-OS I/O.

## 4. Data model

### 4.1 Tiles

A tile is a 64 x 64 block of cells of one grid. For cell `(cell_x, cell_y)`:

- `tile_x = cell_x >> 6`, `tile_y = cell_y >> 6` (arithmetic shift on bigint, so floor division also for negative
  cells);
- local index `idx = ((cell_x & 63) << 6) | (cell_y & 63)`, in `0..4095`;
- `cell_x = (tile_x << 6) | (idx >> 6)`, `cell_y = (tile_y << 6) | (idx & 63)`.

A tile row stores two parallel arrays: `cell_idx smallint[]` (sorted, unique, `0..4095`) and the counts. Invariants:
equal one-dimensional lengths, at least one cell, sorted unique indexes in range, positive counts; length and range
checks as CHECK constraints, ordering by tests. A tile spans 1.28 km at 20 m and 2,560 km at 40 km.

Counts are not saturated: a stationary 1 Hz tracker adds about three contributions per fix to the cells around it, so a
16-bit counter would fill within hours and flatten home and work in the opacity scale. Month counts are `integer`;
sums are computed in `bigint` and cast back, so a month count above 2^31 - 1 fails the transaction with PostgreSQL's
"integer out of range" error (visible, retried, never wrapped). That needs about 700M contributions to one cell in one
month, far beyond a 1 Hz tracker. Roll-up counts are `bigint`.

### 4.2 Tables

```sql
-- Coverage contributed by the points of one UTC calendar month.
CREATE TABLE coverage_tile_months (
    user_id    uuid       NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    month      date       NOT NULL,          -- first day of the UTC month
    grid_m     integer    NOT NULL,
    tile_x     bigint     NOT NULL,
    tile_y     bigint     NOT NULL,
    cell_idx   smallint[] NOT NULL,
    cell_count integer[]  NOT NULL,          -- sample hits in this month
    PRIMARY KEY (user_id, month, grid_m, tile_x, tile_y)
);
-- Recomputing one roll-up tile reads its rows across months.
CREATE INDEX idx_coverage_tile_months_tile ON coverage_tile_months (user_id, grid_m, tile_x, tile_y);

-- Lifetime coverage: per tile, the sum of its month rows. Serves the map and the area totals.
CREATE TABLE coverage_tiles (
    user_id    uuid       NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    grid_m     integer    NOT NULL,
    tile_x     bigint     NOT NULL,
    tile_y     bigint     NOT NULL,
    cell_idx   smallint[] NOT NULL,
    cell_count bigint[]   NOT NULL,
    PRIMARY KEY (user_id, grid_m, tile_x, tile_y)
);

-- Months that must be rebuilt. Written by triggers on gps_points (section 5) and by full-build planning.
CREATE SEQUENCE coverage_dirty_seq;
CREATE TABLE coverage_dirty_months (
    user_id uuid   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    month   date   NOT NULL,
    version bigint NOT NULL,                 -- nextval('coverage_dirty_seq') on every mark
    PRIMARY KEY (user_id, month)
);
```

`coverage_state` keeps the processing flag and token from the #709 stop work (`processing`, `processing_token`,
`processing_started_at`; the heartbeat and age-based takeover are removed, section 6.5) and the cursor
(`last_processed`, `last_processed_point_id`, section 6.1), and gains:

| Column | Meaning |
|---|---|
| `tracking boolean NOT NULL DEFAULT false` | Triggers mark months for this user. Set when coverage is first turned on; stays set while tiles exist, including while coverage is off. |
| `full_build_requested boolean NOT NULL DEFAULT false` | Plan a build of every month (first time coverage is turned on, Recalculate, upgrade). |
| `rollup_rebuild_needed boolean NOT NULL DEFAULT false` | The roll-up is out of date and will be rebuilt as a whole once no months are dirty (section 6.4). Also means "rebuilding" for the API. |
| `progress_month date` | The month being rebuilt, for progress; written just before that month's transaction. |
| `revision bigint NOT NULL DEFAULT 0` | Incremented whenever the roll-up changes; the frontend refreshes map and area when it changes. |

`coverage_cells` and the unreleased point-based `progress_*` and `rebuild_requested` columns from the #709 branch are
dropped (section 8).

### 4.3 Size

Per tile row: about 24 bytes of tuple header, two array headers of about 24 bytes each, the key and a B-tree entry;
per cell 2 bytes of index plus 4 (month) or 8 (roll-up) bytes of count. Dense tiles exceed 2 KB but are compressed
before being moved out of line (TOAST). Measured on the benchmark history: 48 MB for 38,328 month rows and 15 MB for
5,928 roll-up rows, against 835 MB for the current table (585 MB if it were built without dead tuples). Real histories
with sparser tiles carry more per-row overhead per cell; the gate in section 11 checks the ratio on production-shaped
data.

Monthly contributions store a cell once per month it was visited: on the benchmark history 5.50M month cells against
3.30M lifetime cells at 20 m (+66%); by year it would be +7%. Months are chosen because they bound rebuild work (one
day's replacement rebuilds two months, about 1/84 of a 14-year history), and the roll-up makes read cost independent
of the number of months.

### 4.4 Why both month tiles and lifetime tiles

- Lifetime tiles alone cannot be corrected after an edit or delete. A cell's count is a sum over the whole history;
  removing one day needs that day's contribution, which the lifetime row does not keep and which cannot be recomputed
  after the points are gone. The only correct fallback is today's full rebuild.
- Recomputing affected lifetime tiles from `gps_points` is not bounded: points are indexed by time while tiles are
  areas, so a home or commute tile collects points from every year, and segments crossing a tile can start up to
  18 km away (300 s at 60 m/s).
- Month tiles alone are too slow to read: a view merges every month of every tile in it (229 ms for 20 months in the
  benchmark, about 168 months for the reporter), and the area total becomes a full distinct count (4 s).
- Month tiles keep each month's contribution, so a change rebuilds a month from its current points and the lifetime
  tile is recomputed as the sum of its months.

## 5. Change tracking

### 5.1 Two kinds of change

- New points after the cursor are appended (section 6.3), exactly as today. They never mark a month, so live tracking
  adds no bookkeeping.
- Any other change marks months for rebuilding: a point inserted at or before the cursor (a back-dated or imported
  point), a deleted point at or before the cursor, and an update that moves a point at or before the cursor or changes
  its coordinates or accuracy. Changes to points after the cursor need nothing: they have not been processed yet.

### 5.2 Triggers

Marking is done in the same transaction as the GPS change by statement-level triggers with transition tables, so no
write path can be missed. GPS rows are written by `GpsPointService` (twice), the native import SQL in
`NativeSqlImportTemplates` (twice) and `DebugImportService`, and edited or deleted by `GpsPointResource` /
`GpsPointService` (including the delete-all before an import that replaces data). PostgreSQL allows transition tables
only on triggers with a single event, so there are three:

```sql
CREATE TRIGGER gps_points_coverage_insert AFTER INSERT ON gps_points
    REFERENCING NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION coverage_mark_inserted();
CREATE TRIGGER gps_points_coverage_delete AFTER DELETE ON gps_points
    REFERENCING OLD TABLE AS old_rows FOR EACH STATEMENT EXECUTE FUNCTION coverage_mark_deleted();
CREATE TRIGGER gps_points_coverage_update AFTER UPDATE ON gps_points
    REFERENCING OLD TABLE AS old_rows NEW TABLE AS new_rows FOR EACH STATEMENT EXECUTE FUNCTION coverage_mark_updated();
```

All three do the same thing: join the affected rows to `coverage_state` with `tracking = true`, keep rows with
`(timestamp, id) <= cursor` (for updates: the old or the new row, and only if `user_id`, `timestamp`, `coordinates` or
`accuracy` changed), and upsert their month and the following month into `coverage_dirty_months` with a new
`version`. For users who never turned coverage on the cost is one indexed lookup per statement and no writes; for
ordinary live tracking it is the same, because new points are after the cursor. Months are UTC
(`date_trunc('month', timestamp AT TIME ZONE 'UTC')::date`); multi-month upserts are done in `(user_id, month)` order.

Why the following month: a segment belongs to the month of its later endpoint, so a changed point in month M affects
the segment ending at it (M) and the one starting at it, which ends in M or M + 1. A valid segment spans at most
300 s and cannot skip a month, so M and M + 1 cover every effect, and rebuilding a month never marks further months. A
regression test pins this to the gap limit.

TRUNCATE of `gps_points` is not supported by the application and has no trigger; the Recalculate button rebuilds
everything if it ever happens.

### 5.3 Coverage off, and users who never turn it on

- A user who never turned coverage on has `tracking = false`: no marks, no tiles, no coverage writes (the triggers
  still run their lookup per statement; section 11 measures it). Turning coverage on requests a full build from the
  points already stored.
- A user who turns coverage off keeps `tracking = true` and their tiles, so turning it back on rebuilds only what
  changed meanwhile.

### 5.4 Accepted timing window

A trigger compares changed points with the cursor it can see when the statement runs. If an append (6.3) moves the
cursor past those points before their transaction commits, the change is neither appended nor marked: a back-dated
insert stays missing, and an update or delete of a point that the append still saw in its old form leaves obsolete
coverage. For example, with B = 100, an uncommitted delete of point 150 sees B = 100 and marks nothing; an append still
sees point 150, processes it and commits B = 200; the delete then commits. The window lasts from the trigger until the
GPS transaction commits, so it is milliseconds for live ingestion and can be longer for a large import or edit that
overlaps an append. The effect stays until the month is rebuilt for another reason or Recalculate runs. The same window
exists when coverage is first turned on.

This is accepted (maintainer decision): coverage is a visual summary, and closing the window would need either a
notification for every insert with a claim protocol, or a lock that blocks ingestion (section 9).

## 6. Processing

### 6.1 Cursor and invariant

`coverage_state.last_processed` / `last_processed_point_id` form a lexicographic boundary B on `(timestamp, id)`, not
a reference to a row: the point it names may have been deleted or moved since.

Invariant: month tiles reflect exactly the usable points with `(timestamp, id) <= B`, except months listed in
`coverage_dirty_months` and changes caught in the timing window of 5.4; the roll-up equals the sum of the month tiles
unless `rollup_rebuild_needed` is set.

- Only appends move B forward; full-build planning sets it.
- An append is anchored on the last current usable point `<= B`; if there is none there is no bridging segment.
- A month rebuild reads the month's usable points `<= B`, anchored on the last current usable point before the month
  that is also `<= B`.
- Segment filters are unchanged: `0 < dt <= 300 s`, speed at most 60 m/s.

### 6.2 Rebuilding a month: one transaction

```
BEGIN
  read the month's version v from coverage_dirty_months
  remember the month's existing tile keys; DELETE its rows from coverage_tile_months
  process its points <= B in chunks of at most month-chunk-points (default 100,000), each anchored on the
    previous chunk's last point, merging into the month's tiles (6.3's merge)
  unless rollup_rebuild_needed: recompute the roll-up tiles for the old and new keys (6.4)
  DELETE FROM coverage_dirty_months WHERE user_id = :u AND month = :m AND version = v
  fence: UPDATE coverage_state ... WHERE processing_token = :token   -- last statement; 0 rows means the token was cleared
COMMIT
```

A crash, a cleared token (account deletion) or an error rolls everything back and leaves the month marked. A change to the month while the
transaction runs gives it a new version, so the final delete removes nothing and the month is rebuilt again next time;
only edits and back-dated inserts do that, never live tracking. The transaction sets `work_mem` locally
(`geopulse.coverage.processing.work-mem`, default 64 MB) and `jit = off`. A typical month takes seconds; a 1 Hz month
(about 2.6M points) takes minutes. The month being rebuilt is written to `progress_month` in a separate short
transaction just before, so the long transaction never holds the `coverage_state` row lock.

### 6.3 Appending

An append pass first fixes a local upper bound H, the newest usable point at that moment (kept in memory only), then
processes the points in `(B, H]` in chunks of at most 50,000, one transaction per chunk, exactly as today (anchor per
6.1). Points arriving during the pass wait for the next pass, so a pass always ends even when points arrive faster
than chunks commit; after a crash the committed B is the restart point. Each chunk is handled as today except that samples are grouped by `(month of the sample's later endpoint, grid, cell)` and merged into
`coverage_tile_months`. The same transaction recomputes the touched roll-up tiles (unless `rollup_rebuild_needed`),
advances B, and ends with the token fence.

The merge:

```sql
-- aggregated: (month, grid_m, cell_x, cell_y, hits) for the chunk
INSERT INTO coverage_tile_months AS t (user_id, month, grid_m, tile_x, tile_y, cell_idx, cell_count)
SELECT :userId, month, grid_m, cell_x >> 6, cell_y >> 6,
       array_agg((((cell_x & 63) << 6) | (cell_y & 63))::smallint ORDER BY cell_x, cell_y),
       array_agg(hits::integer ORDER BY cell_x, cell_y)
FROM aggregated
GROUP BY month, grid_m, cell_x >> 6, cell_y >> 6
ORDER BY 2, 3, 4, 5
ON CONFLICT (user_id, month, grid_m, tile_x, tile_y) DO UPDATE
SET (cell_idx, cell_count) = (SELECT m.cell_idx, m.cell_count
                              FROM coverage_merge_cells(t.cell_idx, t.cell_count,
                                                        EXCLUDED.cell_idx, EXCLUDED.cell_count) AS m);
```

`coverage_merge_cells(a_idx smallint[], a_cnt integer[], b_idx smallint[], b_cnt integer[]) RETURNS TABLE (cell_idx
smallint[], cell_count integer[])` is an immutable SQL function that unnests both pairs, sums counts per index in
`bigint`, casts back to `integer` (raising on overflow, 4.1) and re-aggregates in index order.

### 6.4 The roll-up

A roll-up tile is always recomputed from all its month rows, never adjusted by differences, so it is idempotent and
repairs any drift. Two modes:

- Few changed months (the usual case: live tracking, a one-day import, an edit): each month or append transaction
  recomputes the roll-up tiles it touched (old and new keys), deleting a tile with no month rows left:

  ```sql
  WITH merged AS (
      SELECT m.grid_m, m.tile_x, m.tile_y, u.idx, sum(u.cnt) AS cnt
      FROM coverage_tile_months m
      CROSS JOIN LATERAL unnest(m.cell_idx, m.cell_count) AS u(idx, cnt)
      WHERE m.user_id = :userId AND (m.grid_m, m.tile_x, m.tile_y) IN (SELECT * FROM unnest(:grids, :xs, :ys))
      GROUP BY 1, 2, 3, 4
  ),
  gone AS (
      DELETE FROM coverage_tiles c
      WHERE c.user_id = :userId AND (c.grid_m, c.tile_x, c.tile_y) IN (SELECT * FROM unnest(:grids, :xs, :ys))
        AND NOT EXISTS (SELECT 1 FROM merged g WHERE (g.grid_m, g.tile_x, g.tile_y) = (c.grid_m, c.tile_x, c.tile_y))
  )
  INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count)
  SELECT :userId, grid_m, tile_x, tile_y, array_agg(idx ORDER BY idx), array_agg(cnt ORDER BY idx)
  FROM merged GROUP BY 1, 2, 3, 4 ORDER BY 1, 2, 3, 4
  ON CONFLICT (user_id, grid_m, tile_x, tile_y) DO UPDATE
  SET cell_idx = EXCLUDED.cell_idx, cell_count = EXCLUDED.cell_count;
  ```

- Many changed months (a full build, or more than 12 months marked, a constant): the run sets `rollup_rebuild_needed`, month and append transactions skip the
  roll-up, and once no months are dirty one transaction rebuilds the user's whole roll-up from the month tiles
  (delete, then one aggregate insert in key order) and clears the flag. Recomputing per month would re-read a busy
  tile's rows once per month (quadratic); rebuilding once reads each month row once. Measured on the benchmark: 14 s
  for 5,928 roll-up tiles from 38,328 month rows under emulation.

Every transaction that changes the roll-up increments `revision`.

### 6.5 A run

Per user, holding the processing flag: `tryStartProcessing` sets `processing` and a new token only if `processing` is
false, every write transaction ends with a statement fenced by that token, and the run releases the flag in a
`finally`. There is no age-based takeover: in the supported single-instance deployment a run either finishes, fails
and releases, or dies with the process, and startup clears every processing flag (as today). This lets a 1 Hz month
transaction run as long as it needs without another run taking over and forcing a rollback. The token stays as a
fence for account deletion and restore (section 8).

1. If a full build is requested, plan it in one transaction: set B to the newest usable point (null if none); mark
   every month from the first usable point's month to B's month, and every month that still has month tiles (so tiles
   of months whose points are all gone are removed); set `rollup_rebuild_needed` and `tracking`; clear the request.
2. Before each month, if more than 12 months are marked, set `rollup_rebuild_needed` (so a large import that lands
   during a run switches to the cheaper mode too).
3. Rebuild marked months in ascending order (6.2), until none is marked, including months marked during the run.
4. One append pass, bounded by the H it fixes when it starts (6.3).
5. If `rollup_rebuild_needed`: rebuild the roll-up (6.4) and clear the flag. With no history this deletes an empty
   roll-up and clears the flag.

Before every transaction the run checks `coverage_enabled` and stops if it is off. Everything committed is kept and
everything left is still marked, so the next run continues where this one stopped. After step 5 the run releases the
flag; if months were marked meanwhile, or a caller (an import, a GPS edit, the settings) tried to start a run while
this one held the flag, it starts the next run (the existing follow-up hand-off; the caller's request is an in-memory
flag, since the scheduler finds the same work after a restart). New points alone wait for the scheduler, so a live
tracker does not keep runs going back to back. A failed run starts nothing and leaves it to the scheduler. The
scheduler starts runs for enabled users that are not processing and have a marked month, `rollup_rebuild_needed`, a
pending full-build request, `tracking` still false, or a usable point after B (the existing lateral probe, without its
stale-lease condition).

A full-build request is the `coverage_state` flag `full_build_requested` (set by turning coverage on for the first
time, by Recalculate and by the upgrade), cleared by step 1.

### 6.6 Callers

- Turning coverage on: if `tracking` is false (never built, or reset by the upgrade), request a full build; then start
  a run. Otherwise start a run for whatever was marked while it was off.
- GPS import (`ImportJobService`): no longer requests a full recalculation and no longer waits for coverage. Its inserts
  at or before the cursor, and the deletes of a replace import, have marked their months; points after the cursor will
  be appended. When the import's data and timeline steps are done it starts a run (if a run already holds the flag, its
  follow-up hand-off picks the work up) and completes, reporting "Coverage is updating in the background" (or "Coverage
  is off"). The Coverage page shows the progress. This removes the import's coverage phase and its completion rules.
- GPS point edit or delete (`GpsPointResource`): no longer calls `requestFullRecalculationAsync`; the triggers mark
  the months and the endpoint starts a run.
- Recalculate button: requests a full build and starts a run.
- The persisted `rebuild_requested` flag and in-memory queue from the #709 branch are replaced by the marked months.

### 6.7 Progress

- Waiting: "Waiting to start" while the run holds the flag but waits for a `max-concurrent-tasks` permit.
- Rebuilding months: "Building March 2016 · 122 months remaining" (`progress_month` and the count of marked months;
  new marks can raise the count, so it is not promised to fall monotonically).
- Then "Updating the map" while a whole roll-up is rebuilt.
- Appending: "Adding new points", as today.

While a run holds the flag, it records what it does in `progress_phase` (and `progress_month` for a month) in a short
fenced transaction before each step: `WAITING` when it takes the flag, then `PLANNING`, `REBUILDING`, `APPENDING`,
`UPDATING_MAP`. Deriving the phase from the state alone is not enough: points that arrive during a full build are
appended while `rollup_rebuild_needed` is still set, which would read as "Updating the map". Releasing the flag clears
both columns. Without a run, progress is derived from what is left (a full-build request, marked months, a pending
roll-up), so nothing has to be counted or repaired after a restart.

### 6.8 Failures

A run that fails releases the flag and records `last_failure_at` with the phase and month it was in (copied from
`progress_phase` and `progress_month`), in the same statement. The next run that ends without failing, completed or
stopped, clears them. A failed run starts no follow-up, so a persistent error is not retried in a loop: the scheduler
tries again on its next tick, or the user does from the Coverage page, which turns coverage on and so starts a run for
what is left. What the failed transaction wrote is rolled back; earlier transactions are kept. A run interrupted by
shutdown is not a failure; startup clears its flag and the scheduler continues it.

## 7. Reads and API

### 7.1 Cells

`GET /coverage/cells` keeps its request and response. The query reads the roll-up tiles of the requested grid that
intersect the bounding box (`tile_x BETWEEN min_cell_x >> 6 AND max_cell_x >> 6`, same for y, a primary-key range),
unnests them, keeps the cells inside the box, orders by `(cell_x, cell_y)` and applies the 12,000 limit and the
`truncated` flag as today. Measured: a 2 km x 1.2 km 20 m view on the busiest route read in 130 ms under emulation,
independent of how many months contributed. While `rollup_rebuild_needed` is set the endpoint returns the last
roll-up; the page shows the rebuilding state over it.

### 7.2 Summary and the AI/MCP tool

`GET /coverage/summary?grid=` returns `sum(cardinality(cell_idx))` over the user's roll-up tiles of that grid; area
stays `cells x grid^2`, and the response keeps its three fields. Measured: 6 ms for the 20 m grid (1.33 s today with
`COUNT(*)`). While `rollup_rebuild_needed` is set the roll-up is incomplete, so the endpoint returns the new error code
`COVERAGE_REBUILDING` (HTTP 409, next to `COVERAGE_DISABLED`), and `getCoverageSummary` throws
`AIToolException("COVERAGE_REBUILDING", ...)` telling the assistant that coverage is being rebuilt.

### 7.3 Status

`GET /coverage/status` keeps `userEnabled`, `processing`, `hasCells` (any roll-up tile), `lastProcessed`,
`processingStartedAt`, and changes `progress` to:

```json
{ "phase": "WAITING | PLANNING | REBUILDING | APPENDING | UPDATING_MAP",
  "monthsRemaining": 122, "month": "2016-03-01" }
```

It adds `revision`, `rebuilding` (`rollup_rebuild_needed` or a pending full build) and `lastFailure`
(`{ "failedAt", "phase", "month" }`, 6.8; null when the last run did not fail). `progress` is present while a run holds
the flag, months are marked or the roll-up is being rebuilt, including while stopped; null otherwise.

## 8. Upgrade and rollout

Supported upgrade precondition: every old backend instance is stopped before the new version's migration runs (the
standard Compose and Helm upgrade does this; running two versions against one database is unsupported). One Flyway
migration then:

1. Creates the new tables, sequence, merge function and triggers, and adds the `coverage_state` columns.
2. Drops `coverage_cells`. This returns its disk space immediately (a `DELETE` would not). GPS data is untouched.
3. Drops the unreleased point-based progress and `rebuild_requested` columns of the #709 branch if a dev database has
   them.
4. Resets every user's cursor, clears processing flags and tokens, drops the heartbeat column, and requests a full build
   (with `tracking`) for users with coverage on. Users with coverage off are built when they turn it on.

The scheduler builds users with a bounded concurrency (`geopulse.coverage.processing.max-concurrent-tasks`, default 2).
The release notes announce a one-time coverage rebuild that frees the old table's space, and the Coverage page shows
"Rebuilding coverage after the update" with month progress.

Account deletion: `UserDeletionPhase` / `UserDeletionSteps` replace `coverage_cells` with the new tables, deleted in
the location-data stage after `gps_points`, with the foreign keys cascading as a backstop. When a deletion is claimed
it also sets `coverage_enabled` and `tracking` to false and clears the user's `processing_token`: a run in progress
fails its next fence and stops, nothing starts a new one, and deleting the user's GPS rows writes no marks.

Backups: `pg_dump` places triggers in post-data, so `pg_restore` loads `gps_points` without firing them, and the
restored tiles, marked months and flags are consistent with the dump. Startup recovery clears restored processing
flags and tokens as it does today, and marked months and `rollup_rebuild_needed` resume. The coverage tables stay in
backups (tens of MB instead of GB).

## 9. Alternatives considered

| Alternative | Why not |
|---|---|
| PostgreSQL tuning (larger `shared_buffers`, `max_wal_size`, `wal_compression`) | Shifts the threshold, keeps the growth; users run small containers. |
| `UNLOGGED` coverage table | Removes WAL only; heap and index I/O remain; truncated after any crash, needing recovery logic. |
| Whole-history build in key order into a new table | 1 GB WAL in the benchmark, but needs a global sort (3.5 GB temp here, more for large histories) and still rebuilds everything on every import. |
| Sorting each time batch | Measured: helps modestly (10 GB WAL instead of 12 GB). |
| Computing coverage on the fly from raw points (Kepler.gl-style) | Cost per view is proportional to points in the area; home areas hold millions of stay points; segments crossing the view need neighbours up to 18 km away; the lifetime area total still needs a global pass. Kepler draws points, not the connected 10 m path coverage. |
| Lifetime tiles only | Cannot subtract a changed day's contribution (4.4). |
| Dropping the 20 m grid | Saves about 80% of rows but removes street-level detail and changes the area figure; unnecessary once storage is tiled. |
| Yearly partitions | +7% duplication instead of +66%, but a one-day change rebuilds a whole year; with the roll-up, months cost nothing at read time. |
| Monthly tiles without a roll-up | Reads merge every month of every tile in view (229 ms for 20 months in the benchmark); area needs a 4 s distinct count. |
| Maintaining the roll-up by subtracting old and adding new month counts | Cheaper per change but a second algorithm, fragile under partial failure and deletion; recomputing touched tiles is idempotent and self-healing. |
| Presence-only cells (no counts) | Makes additions unions, but loses opacity and still cannot remove cells on delete. |
| Saturating 16-bit counts | Fill within hours for a stationary 1 Hz tracker. |
| Tracking changes for every user | Costs every GPS write of users who never enable coverage (most users) for nothing; a full build on enable covers them. |
| A notification for every insert, with claims, append targets, cohorts and a request watermark (revision 2 of this document) | Closes the race in 5.4, but adds about ten interacting states to a single-instance app for a millisecond window whose worst effect is one point's cells. |
| Age-based lease takeover with a heartbeat (the #709 branch) | Needed only for several instances or hung workers; with a single instance, startup recovery covers crashes, and a timer shorter than a long month transaction would roll that month back repeatedly. |
| Locking out ingestion while an append runs, to close 5.4 | Blocks GPS writes; not worth it for the effect described in 5.4. |
| Imports waiting for coverage to finish | Ties import completion to unrelated live tracking and to coverage failures; the Coverage page shows progress instead. |
| Rebuilding the current month instead of appending | Simpler still, but a 1 Hz tracker's month grows to millions of points and would be rebuilt on every scheduled run. |

## 10. Frontend

- Progress (6.7): "Building March 2016 · 122 months remaining", "Updating the map" while the roll-up is rebuilt,
  "Adding new points" while appending. The stop
  button, confirmation, stopping and stopped states from the #709 branch stay; stopping waits for the current
  transaction (one month, or one append chunk) instead of a 50,000-point batch.
- "Rebuilding coverage after the update" while `rebuilding` is true; the area shows "Rebuilding" instead of a number
  (the summary returns `COVERAGE_REBUILDING`).
- Map and area refresh when `revision` changes and when `processing` or `rebuilding` becomes false, since a historical
  rebuild may not move the cursor and fetches are suppressed while processing.
- The disk-space warning before enabling stays, reworded to the new magnitude once measured (section 11).
- The import page no longer has a coverage step; a completed import says "Coverage is updating in the background"
  (or "Coverage is off") with a link to the Coverage page. An import that failed after it saved or deleted GPS points
  still starts the update and says so.
- A failed run (6.8) shows an error above the map: where it failed ("Coverage update failed while building March
  2016"), when, that earlier work is kept, how many months are left, that it is retried at the next scheduled update,
  and a "Retry now" button. Work left without a failure ("Paused with 3 months left", after a restart) shows the same
  message as information with "Continue now".
- Status polling: 5 s while processing, 15 s while work is left, 60 s otherwise, 10 s until a first status arrives; a
  failed background refresh says the status could not be refreshed instead of silently showing the last one, and a
  failed first load shows an error with a retry instead of "Coverage is off".

## 11. Verification and acceptance gates

Correctness (integration tests against PostgreSQL):

- Exact parity with the current algorithm (cells and counts, all grids) on the existing parity datasets and on
  generated histories, including negative coordinates (west of Greenwich, south of the equator), equal timestamps,
  points filtered by accuracy or missing coordinates, and the chunk boundary cases already covered by
  `CoverageUpsertParityIntegrationTest`.
- Month boundaries: insert, edit and delete of the first and last point of a month, and of a point whose successor is
  in the next month; deleting every point of a month (its tiles must disappear); an empty history; the following-month
  rule at the 300 s gap limit.
- Cursor: deleting the point named by B; moving a point across B in both directions; a back-dated insert behind B.
- Marking: every write path above marks the right months for tracked users and nothing for untracked users or for
  points after B; telemetry-only updates mark nothing; `ON CONFLICT` imports; tracking while coverage is off; a change
  to a month while it is being rebuilt leaves it marked and it is rebuilt again.
- Transactions and processing flag: a crash or a cleared token inside a month transaction rolls it back and leaves
  the month marked; a month transaction longer than 30 minutes is not displaced by edits, imports or the scheduler;
  stop between transactions; resume after restart (startup clears the flag); re-enable while stopping (reusing the
  #709 tests); a full build of an empty history clears `rollup_rebuild_needed`.
- Appending: a pass ends at its H while points keep arriving faster than chunks commit, and the roll-up of a full
  build is then rebuilt.
- Imports: an import completes without waiting and leaves its months marked; the run it starts (or the hand-off of a
  run already holding the flag) processes them.
- Account deletion while a build runs; backup and restore round trips, including a backup taken mid-build.
- Roll-up: both modes equal a full recomputation from month rows; tiles with no contributions are removed.
- API: `COVERAGE_REBUILDING` for REST and the AI/MCP tool while the roll-up is being rebuilt; summary shape unchanged
  otherwise.

Performance budgets, measured on named fixtures and hardware recorded with the results (at least: a production-shaped
history of 7.7M points over about 168 months, mostly stationary; the same size with mostly new routes; a sparse
high-speed history with long densified segments; and an active month of 2.6M points at 1 Hz), with real GPS row width
and indexes, compose defaults (256 MB `shared_buffers`, 8 MB `work_mem`, 512 MB `max_wal_size`), a drained checkpoint
after each run, relation extension I/O included, and coverage I/O separated from the GPS writes of the same workload:

| Budget | Target |
|---|---|
| Full build: WAL + relation writes + extension | at most 5x the final coverage storage, and under 2 GB on the 7.7M fixtures |
| Full build: temp | no spill beyond one chunk with the configured `work_mem` |
| 1 Hz month rebuild (2.6M points) | completes in one transaction within the default 60 min transaction timeout, with bounded memory |
| Storage | at most 25% of `coverage_cells` on the same data |
| Range-scoped replacement of one day (delete and re-import of that day only) | at most 3 months rebuilt, under 50 MB written, under 1 minute |
| Live append, 1 Hz tracker, 2 h of points | under 10 MB written |
| Peak backend memory | within `work_mem` limits at the configured concurrency |
| `GET /coverage/cells`, dense 20 m view | p95 under 300 ms |
| `GET /coverage/summary` | p95 under 200 ms |
| Trigger overhead | under 10% of time for a 1M-point import into a tracked user; reported (no budget) for an untracked user and for single-point live ingestion |

These budgets hold for the named fixtures; they are not guarantees for every valid history. A delete-all replace
import is expected to rebuild every month it touches.

## 12. Implementation plan

1. Schema, tile helpers and the merge function; the month rebuild and append SQL with parity tests against the
   current algorithm. No behaviour change yet.
2. Marking triggers and the worker (plan, rebuild months, append, roll-up) reusing the processing flag, token fence,
   stop and scheduling code from the #709 branch, minus its heartbeat and stale takeover (and the
   `geopulse.coverage.processing.stale-timeout-seconds` setting); month progress.
3. Read path (cells, summary, status with `revision`, `rebuilding` and `COVERAGE_REBUILDING`) and frontend.
4. Migration (drop `coverage_cells`, request full builds), account deletion, backup and restore, release notes.
5. Benchmarks against the budgets; tune chunk sizes and `work_mem`.

The uncommitted #709 branch (stop by turning off, token fencing, progress UI) is the base for steps 2 and 3. Its
point-based progress columns and per-cell code are replaced, and its migration `V36.101.0` is folded into the new
migration rather than shipped separately. If the redesign slips, the stop button can ship on its own without the
migration.

## 13. Decisions and open questions

Decided:

- Months are UTC calendar months. They are only a maintenance unit and invisible to users.

Open:

- Should a "clear coverage data" action exist, to delete tiles and stop tracking for users who turn coverage off
  permanently?
- Tile size: 64 x 64 is the starting point; 32 or 128 only if the budgets show row overhead or TOAST churn matter.

## Appendix A. Prototype month build (benchmark)

The production SQL up to its `aggregated` step, with the cursor bounds replaced by the month bounds, followed by:

```sql
aggregated AS (
    SELECT {gridKey}cell_x, cell_y, COUNT(*) AS seen_count FROM expanded GROUP BY {gridKey}cell_x, cell_y
)
INSERT INTO coverage_tiles_by_month (user_id, period, grid_m, tile_x, tile_y, cell_idx, cell_count)
SELECT :userId, CAST(:period AS date), {gridValue}, cell_x >> 6, cell_y >> 6,
       array_agg((((cell_x & 63) << 6) | (cell_y & 63))::smallint ORDER BY cell_x, cell_y),
       array_agg(LEAST(seen_count, 2147483647)::int ORDER BY cell_x, cell_y)
FROM aggregated
GROUP BY {gridKey}cell_x >> 6, cell_y >> 6
ORDER BY 3, 4, 5
```

run once for the 20 m grid and once for the other six, one transaction per month, anchor being the last point before
the month and the upper bound the last point of the month. Two differences from the design: the `LEAST(...)` clamp is a
benchmark shortcut that must not be copied (counts are checked, 4.1), and the prototype enumerated months from the
remaining points only, so it left the tiles of a month whose points were all deleted; the design rebuilds the marked
months instead (sections 5 and 6).
