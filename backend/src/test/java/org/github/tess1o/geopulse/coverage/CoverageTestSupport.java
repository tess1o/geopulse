package org.github.tess1o.geopulse.coverage;

import io.agroal.api.AgroalDataSource;
import io.quarkus.narayana.jta.QuarkusTransaction;
import jakarta.enterprise.context.ApplicationScoped;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.repository.CoverageReference;
import org.github.tess1o.geopulse.coverage.service.CoverageService;
import org.github.tess1o.geopulse.gps.model.GpsPointEntity;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;

import java.sql.Connection;
import java.sql.SQLException;
import java.sql.Statement;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.ThreadLocalRandom;
import java.util.function.Predicate;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Helpers for tests that run coverage the way the application does: seeded walks, waiting for background runs,
 * comparison with the per-cell reference, and faults or pauses placed inside a run's own transactions with triggers.
 */
@ApplicationScoped
public class CoverageTestSupport {

    public static final double START_LAT = 50.4501;
    public static final double START_LON = 30.5234;
    /** About 20 m of longitude at this latitude. */
    public static final double LON_STEP = 0.000282;
    public static final int POINTS_PER_WALK = 21;
    /** A walk a month, each about 1 km further north. */
    public static final List<Instant> WALKS = List.of(
            Instant.parse("2026-01-10T10:00:00Z"),
            Instant.parse("2026-02-10T10:00:00Z"),
            Instant.parse("2026-03-10T10:00:00Z"));
    public static final LocalDate JANUARY = LocalDate.parse("2026-01-01");
    public static final LocalDate FEBRUARY = LocalDate.parse("2026-02-01");
    public static final LocalDate MARCH = LocalDate.parse("2026-03-01");

    private static final Duration TIMEOUT = Duration.ofSeconds(60);

    @Inject
    EntityManager entityManager;

    @Inject
    CoverageService coverageService;

    @Inject
    TimelineSeeder seed;

    @Inject
    AgroalDataSource dataSource;

    /** A user with one walk in each of {@link #WALKS}. */
    public UUID userWithWalks(String prefix) {
        UUID userId = QuarkusTransaction.requiringNew().call(() -> seed.user(prefix, "UTC").getId());
        addWalks(userId);
        return userId;
    }

    /** One walk in each of {@link #WALKS} for an existing user. */
    public void addWalks(UUID userId) {
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity user = entityManager.find(UserEntity.class, userId);
            for (int w = 0; w < WALKS.size(); w++) {
                for (int i = 0; i < POINTS_PER_WALK; i++) {
                    seed.gpsPoint(user, WALKS.get(w).plusSeconds(i * 20L), START_LAT + w * 0.01,
                            START_LON + i * LON_STEP, 5.0);
                }
            }
        });
    }

    /** A point {@code stepsFurther} steps east of the last walk's end, at {@code timestamp}. */
    public GpsPointEntity addPoint(UUID userId, Instant timestamp, int stepsFurther) {
        return QuarkusTransaction.requiringNew().call(() -> seed.gpsPoint(entityManager.find(UserEntity.class, userId),
                timestamp, START_LAT + (WALKS.size() - 1) * 0.01,
                START_LON + (POINTS_PER_WALK + stepsFurther) * LON_STEP, 5.0));
    }

    /** The newest seeded point, which is where a finished build leaves the cursor. */
    public GpsPointEntity lastPoint(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> entityManager.createQuery(
                        "FROM GpsPointEntity WHERE user.id = :userId ORDER BY timestamp DESC, id DESC",
                        GpsPointEntity.class)
                .setParameter("userId", userId)
                .setMaxResults(1)
                .getSingleResult());
    }

    /** Waits until the status satisfies {@code condition}, failing the test after a minute. */
    public CoverageStatus awaitStatus(UUID userId, String description, Predicate<CoverageStatus> condition) {
        Instant deadline = Instant.now().plus(TIMEOUT);
        CoverageStatus status = coverageService.getCoverageStatus(userId);
        while (!condition.test(status)) {
            if (Instant.now().isAfter(deadline)) {
                throw new AssertionError("Timed out waiting for coverage status: " + description + "; last: " + status);
            }
            sleep(50);
            status = coverageService.getCoverageStatus(userId);
        }
        return status;
    }

    /** Waits until no run holds the flag and nothing is left to do or the last run failed. */
    public CoverageStatus awaitSettled(UUID userId) {
        return awaitStatus(userId, "settled",
                status -> !status.processing() && (status.progress() == null || status.lastFailure() != null));
    }

    /** Waits for a background run to finish everything, and checks it did not fail. */
    public CoverageStatus awaitDone(UUID userId) {
        CoverageStatus status = awaitSettled(userId);
        assertThat(status.lastFailure()).as("the run did not fail").isNull();
        assertThat(status.progress()).as("nothing left to do").isNull();
        assertThat(status.rebuilding()).isFalse();
        return status;
    }

    /** The lifetime tiles hold exactly the cells and counts the per-cell implementation computes from the points. */
    public void assertMatchesReference(UUID userId) {
        assertThat(CoverageReference.lifetimeCells(entityManager, userId))
                .as("lifetime coverage equals a computation from all points")
                .containsExactlyElementsOf(CoverageReference.expectedCells(entityManager, userId));
    }

    @SuppressWarnings("unchecked")
    public List<LocalDate> monthsWithTiles(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object>) entityManager.createNativeQuery(
                        "SELECT DISTINCT month FROM coverage_tile_months WHERE user_id = :userId ORDER BY month")
                .setParameter("userId", userId)
                .getResultList())
                .stream()
                .map(CoverageTestSupport::toLocalDate)
                .toList());
    }

    @SuppressWarnings("unchecked")
    public List<LocalDate> dirtyMonths(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object>) entityManager.createNativeQuery(
                        "SELECT month FROM coverage_dirty_months WHERE user_id = :userId ORDER BY month")
                .setParameter("userId", userId)
                .getResultList())
                .stream()
                .map(CoverageTestSupport::toLocalDate)
                .toList());
    }

    /** The user's month tiles as {@code "month,grid,x,y,idx,count"} rows, to compare before and after. */
    @SuppressWarnings("unchecked")
    public List<String> monthTileRows(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> ((List<Object[]>) entityManager.createNativeQuery("""
                        SELECT month, grid_m, tile_x, tile_y, array_to_string(cell_idx, ' '),
                               array_to_string(cell_count, ' ')
                        FROM coverage_tile_months WHERE user_id = :userId
                        ORDER BY 1, 2, 3, 4
                        """)
                .setParameter("userId", userId)
                .getResultList())
                .stream()
                .map(row -> row[0] + "," + row[1] + "," + row[2] + "," + row[3] + "," + row[4] + "," + row[5])
                .toList());
    }

    /** Runs {@code sql} in its own transaction, outside Hibernate, as another session would. */
    public void execute(String sql) {
        try (Connection connection = dataSource.getConnection(); Statement statement = connection.createStatement()) {
            statement.execute(sql);
        } catch (SQLException e) {
            throw new IllegalStateException(sql, e);
        }
    }

    /**
     * Makes every insert into {@code table} for the user that matches {@code condition} (on {@code NEW}) fail, inside
     * the transaction that makes it, until closed.
     */
    public Fault failInserts(String table, UUID userId, String condition) {
        String name = "coverage_test_fault_" + Long.toHexString(ThreadLocalRandom.current().nextLong() & Long.MAX_VALUE);
        execute("CREATE FUNCTION " + name + "() RETURNS trigger LANGUAGE plpgsql AS "
                + "'BEGIN RAISE EXCEPTION ''injected coverage fault''; END'");
        execute("CREATE TRIGGER " + name + " BEFORE INSERT ON " + table + " FOR EACH ROW WHEN (NEW.user_id = '"
                + userId + "' AND " + condition + ") EXECUTE FUNCTION " + name + "()");
        return new Fault(this, table, name);
    }

    /**
     * Pauses the first insert into {@code table} for the user that matches {@code condition}, inside the transaction
     * that makes it, until {@link Pause#release()}: the transaction has done its work up to there and waits.
     */
    public Pause pauseInserts(String table, UUID userId, String condition) {
        String name = "coverage_test_pause_" + Long.toHexString(ThreadLocalRandom.current().nextLong() & Long.MAX_VALUE);
        int key = ThreadLocalRandom.current().nextInt(1, Integer.MAX_VALUE);
        execute("CREATE FUNCTION " + name + "() RETURNS trigger LANGUAGE plpgsql AS "
                + "'BEGIN PERFORM pg_advisory_xact_lock_shared(" + key + "); RETURN NEW; END'");
        execute("CREATE TRIGGER " + name + " BEFORE INSERT ON " + table + " FOR EACH ROW WHEN (NEW.user_id = '"
                + userId + "' AND " + condition + ") EXECUTE FUNCTION " + name + "()");
        try {
            Connection holder = dataSource.getConnection();
            try (Statement statement = holder.createStatement()) {
                statement.execute("SELECT pg_advisory_lock(" + key + ")");
            }
            return new Pause(this, table, name, key, holder);
        } catch (SQLException e) {
            throw new IllegalStateException(e);
        }
    }

    private void dropTrigger(String table, String name) {
        execute("DROP TRIGGER IF EXISTS " + name + " ON " + table);
        execute("DROP FUNCTION IF EXISTS " + name + "()");
    }

    private boolean waitingFor(int key) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted AND objid = :key")
                .setParameter("key", key)
                .getSingleResult()).longValue() > 0);
    }

    private static LocalDate toLocalDate(Object value) {
        return value instanceof LocalDate date ? date : ((java.sql.Date) value).toLocalDate();
    }

    private static void sleep(long millis) {
        try {
            Thread.sleep(millis);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new IllegalStateException(e);
        }
    }

    public record Fault(CoverageTestSupport support, String table, String name) implements AutoCloseable {
        @Override
        public void close() {
            support.dropTrigger(table, name);
        }
    }

    /** An insert held inside its transaction. Close it after the paused transaction has ended. */
    public static final class Pause implements AutoCloseable {
        private final CoverageTestSupport support;
        private final String table;
        private final String name;
        private final int key;
        private final Connection holder;
        private boolean released;

        private Pause(CoverageTestSupport support, String table, String name, int key, Connection holder) {
            this.support = support;
            this.table = table;
            this.name = name;
            this.key = key;
            this.holder = holder;
        }

        /** Waits until a transaction is held at the insert, failing the test after a minute. */
        public void awaitReached() {
            Instant deadline = Instant.now().plus(TIMEOUT);
            while (!support.waitingFor(key)) {
                if (Instant.now().isAfter(deadline)) {
                    throw new AssertionError("No transaction reached the paused insert into " + table);
                }
                sleep(20);
            }
        }

        /** Lets the held transaction, and every later one, go on. */
        public void release() {
            if (released) {
                return;
            }
            released = true;
            try (Statement statement = holder.createStatement()) {
                statement.execute("SELECT pg_advisory_unlock(" + key + ")");
            } catch (SQLException e) {
                throw new IllegalStateException(e);
            } finally {
                try {
                    holder.close();
                } catch (SQLException ignored) {
                    // The connection only held the lock.
                }
            }
        }

        @Override
        public void close() {
            release();
            support.dropTrigger(table, name);
        }
    }
}
