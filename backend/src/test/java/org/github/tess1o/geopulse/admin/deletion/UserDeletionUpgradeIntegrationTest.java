package org.github.tess1o.geopulse.admin.deletion;

import io.agroal.api.AgroalDataSource;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.eclipse.microprofile.config.ConfigProvider;
import org.flywaydb.core.Flyway;
import org.flywaydb.core.api.FlywayException;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.nio.file.Files;
import java.nio.file.Path;
import java.sql.Connection;
import java.sql.DriverManager;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class UserDeletionUpgradeIntegrationTest {
    private static final String CLEANUP = "V36.98.1__Cleanup_orphaned_coverage.sql";
    private static final UUID USER = UUID.fromString("00000000-0000-0000-0000-000000000001");
    private static final UUID ORPHAN = UUID.fromString("00000000-0000-0000-0000-000000000706");

    @Inject AgroalDataSource dataSource;
    @TempDir Path releasedMigrations;

    private String database;
    private String url;
    private String username;
    private String password;

    @BeforeEach
    void createReleasedInstallation() throws Exception {
        database = "gp_deletion_upgrade_" + UUID.randomUUID().toString().replace("-", "");
        try (var connection = dataSource.getConnection(); var sql = connection.createStatement()) {
            connection.setAutoCommit(true);
            sql.execute("CREATE DATABASE " + database);
        }
        var config = ConfigProvider.getConfig();
        url = config.getValue("quarkus.datasource.jdbc.url", String.class)
                .replaceFirst("/[^/?]+(\\?|$)", "/" + database + "$1");
        username = config.getValue("quarkus.datasource.username", String.class);
        password = config.getValue("quarkus.datasource.password", String.class);
        try (var files = Files.list(Path.of(getClass().getResource("/db/migration").toURI()))) {
            for (Path file : files.filter(path -> !path.getFileName().toString().equals(CLEANUP)).toList()) {
                Files.copy(file, releasedMigrations.resolve(file.getFileName()));
            }
        }
    }

    @AfterEach
    void dropDatabase() throws Exception {
        try (var connection = dataSource.getConnection(); var sql = connection.createStatement()) {
            connection.setAutoCommit(true);
            sql.execute("DROP DATABASE IF EXISTS " + database + " WITH (FORCE)");
        }
    }

    @Test
    void repairsFailedUpgradeBeforeAddingCoverageForeignKeys() throws Exception {
        released("36.98.0").migrate();
        try (var connection = connect(); var sql = connection.createStatement()) {
            // Reproduce the inconsistent installation from #706 without assuming how its constraints were bypassed.
            sql.execute("ALTER TABLE coverage_cells DROP CONSTRAINT fk_coverage_cells_user");
            sql.execute("ALTER TABLE coverage_state DROP CONSTRAINT fk_coverage_state_user");
        }
        seedCoverage(true);
        assertThatThrownBy(() -> released("36.99.0").migrate())
                .isInstanceOf(FlywayException.class).hasStackTraceContaining("fk_coverage_cells_user");

        patched().migrate();

        assertCoveragePreserved();
        try (var connection = connect(); var sql = connection.createStatement()) {
            try (var rows = sql.executeQuery("""
                    SELECT (SELECT installed_rank FROM flyway_schema_history WHERE version = '36.98.1')
                         < (SELECT installed_rank FROM flyway_schema_history WHERE version = '36.99.0')
                    """)) {
                rows.next();
                assertThat(rows.getBoolean(1)).as("cleanup runs before the failing migration").isTrue();
            }
            sql.execute("DELETE FROM users WHERE id = '" + USER + "'");
            for (String table : new String[]{"coverage_cells", "coverage_state"}) {
                try (var rows = sql.executeQuery("SELECT count(*) FROM " + table)) {
                    rows.next();
                    assertThat(rows.getInt(1)).as(table + " cascades after upgrade").isZero();
                }
            }
        }
    }

    @Test
    void alreadyUpgradedInstallationsApplyCleanupOutOfOrderWithoutChangingCoverage() throws Exception {
        released("36.100.0").migrate();
        seedCoverage(false);

        assertThat(patched().migrate().migrationsExecuted).isEqualTo(1);
        assertCoveragePreserved();
        patched().validate();
        assertThat(patched().migrate().migrationsExecuted).isZero();
    }

    @Test
    void coverageTilesReplaceTheCellsAndEnabledUsersAreRebuilt() throws Exception {
        released("36.100.0").migrate();
        seedCoverage(false);
        UUID disabled = UUID.fromString("00000000-0000-0000-0000-000000000002");
        try (var connection = connect(); var sql = connection.createStatement()) {
            sql.execute("UPDATE users SET coverage_enabled = true WHERE id = '" + USER + "'");
            sql.execute("UPDATE coverage_state SET last_processed = now(), processing = true, "
                    + "processing_started_at = now() WHERE user_id = '" + USER + "'");
            sql.execute("INSERT INTO users (id, email, emailverified, password_hash, role, is_active) VALUES ('"
                    + disabled + "', 'coverage-off@example.test', true, 'hash', 'USER', true)");
            sql.execute("INSERT INTO coverage_state (user_id, last_processed_point_id) VALUES ('" + disabled + "', 7)");
            sql.execute("INSERT INTO user_deletions (user_id, user_email, status, phase) VALUES ('" + disabled
                    + "', 'coverage-off@example.test', 'RUNNING', 'COVERAGE_CELLS')");
        }

        latest().migrate();

        try (var connection = connect(); var sql = connection.createStatement()) {
            try (var rows = sql.executeQuery("SELECT to_regclass('coverage_cells') IS NULL")) {
                rows.next();
                assertThat(rows.getBoolean(1)).as("the per-cell table is dropped").isTrue();
            }
            try (var rows = sql.executeQuery("""
                    SELECT user_id, last_processed IS NULL AND last_processed_point_id IS NULL, processing,
                           full_build_requested, tracking
                    FROM coverage_state ORDER BY user_id
                    """)) {
                assertThat(rows.next()).isTrue();
                assertThat(rows.getObject(1, UUID.class)).isEqualTo(USER);
                assertThat(rows.getBoolean(2)).as("cursor reset").isTrue();
                assertThat(rows.getBoolean(3)).as("processing cleared").isFalse();
                assertThat(rows.getBoolean(4)).as("enabled users are rebuilt").isTrue();
                assertThat(rows.getBoolean(5)).isFalse();
                assertThat(rows.next()).isTrue();
                assertThat(rows.getObject(1, UUID.class)).isEqualTo(disabled);
                assertThat(rows.getBoolean(4)).as("disabled users are built when they turn coverage on").isFalse();
            }
            try (var rows = sql.executeQuery("SELECT phase FROM user_deletions")) {
                rows.next();
                assertThat(rows.getString(1)).isEqualTo("COVERAGE_TILE_MONTHS");
            }
        }
    }

    private void seedCoverage(boolean includeOrphan) throws Exception {
        try (var connection = connect(); var sql = connection.createStatement()) {
            sql.execute("INSERT INTO users (id, email, emailverified, password_hash, role, is_active) VALUES ('"
                    + USER + "', 'coverage-upgrade@example.test', true, 'hash', 'USER', true)");
            for (UUID id : includeOrphan ? new UUID[]{USER, ORPHAN} : new UUID[]{USER}) {
                sql.execute("INSERT INTO coverage_cells (user_id, grid_m, cell_x, cell_y, first_seen, last_seen, seen_count) "
                        + "VALUES ('" + id + "', 100, 1, 2, '2026-11-01T00:00:00Z', '2026-11-02T00:00:00Z', 7)");
                sql.execute("INSERT INTO coverage_state (user_id, last_processed_point_id) VALUES ('" + id + "', 42)");
            }
        }
    }

    private void assertCoveragePreserved() throws Exception {
        try (var connection = connect(); var sql = connection.createStatement()) {
            try (var rows = sql.executeQuery("SELECT user_id, grid_m, cell_x, cell_y, seen_count FROM coverage_cells")) {
                assertThat(rows.next()).isTrue();
                assertThat(rows.getObject(1, UUID.class)).isEqualTo(USER);
                assertThat(rows.getInt(2)).isEqualTo(100);
                assertThat(rows.getLong(3)).isEqualTo(1);
                assertThat(rows.getLong(4)).isEqualTo(2);
                assertThat(rows.getLong(5)).isEqualTo(7);
                assertThat(rows.next()).isFalse();
            }
            try (var rows = sql.executeQuery("SELECT user_id, last_processed_point_id FROM coverage_state")) {
                assertThat(rows.next()).isTrue();
                assertThat(rows.getObject(1, UUID.class)).isEqualTo(USER);
                assertThat(rows.getLong(2)).isEqualTo(42);
                assertThat(rows.next()).isFalse();
            }
        }
    }

    private Flyway released(String target) {
        return Flyway.configure().dataSource(url, username, password)
                .locations("filesystem:" + releasedMigrations).outOfOrder(true).target(target).load();
    }

    /** The 2.5.1 release that shipped the cleanup; later migrations replace the tables it checks. */
    private Flyway patched() {
        return Flyway.configure().dataSource(url, username, password)
                .locations("classpath:db/migration").outOfOrder(true).target("36.100.0").load();
    }

    private Flyway latest() {
        return Flyway.configure().dataSource(url, username, password)
                .locations("classpath:db/migration").outOfOrder(true).load();
    }

    private Connection connect() throws Exception {
        return DriverManager.getConnection(url, username, password);
    }
}
