package org.github.tess1o.geopulse.user;

import io.agroal.api.AgroalDataSource;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.eclipse.microprofile.config.ConfigProvider;
import org.flywaydb.core.Flyway;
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

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class CustomAvatarPathUpgradeIntegrationTest {
    private static final String MIGRATION = "V36.102.0__Migrate_custom_avatar_paths_to_api_v1.sql";
    private static final UUID UPLOADED = UUID.fromString("00000000-0000-0000-0000-000000000716");
    private static final UUID NO_IMAGE = UUID.fromString("00000000-0000-0000-0000-000000000717");
    private static final UUID PRESET = UUID.fromString("00000000-0000-0000-0000-000000000718");
    private static final UUID FOREIGN = UUID.fromString("00000000-0000-0000-0000-000000000719");

    @Inject AgroalDataSource dataSource;
    @TempDir Path releasedMigrations;

    private String database;
    private String url;
    private String username;
    private String password;

    @BeforeEach
    void createReleasedInstallation() throws Exception {
        database = "gp_avatar_upgrade_" + UUID.randomUUID().toString().replace("-", "");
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
            for (Path file : files.filter(path -> !path.getFileName().toString().equals(MIGRATION)).toList()) {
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
    void rewritesUploadedAvatarPathsStoredBy1x() throws Exception {
        released().migrate();
        // 1.x stored uploaded avatars as /api/users/{id}/avatar (#716).
        seedUser(UPLOADED, "/api/users/" + UPLOADED + "/avatar", true);
        seedUser(NO_IMAGE, "/api/users/" + NO_IMAGE + "/avatar", false);
        seedUser(PRESET, "/avatars/avatar3.png", false);
        seedUser(FOREIGN, "/api/users/" + UPLOADED + "/avatar", false);

        patched().migrate();

        assertAvatar(UPLOADED, "/api/v1/users/" + UPLOADED + "/avatar");
        assertAvatar(NO_IMAGE, "/api/users/" + NO_IMAGE + "/avatar");
        assertAvatar(PRESET, "/avatars/avatar3.png");
        assertAvatar(FOREIGN, "/api/users/" + UPLOADED + "/avatar");
        patched().validate();
        assertThat(patched().migrate().migrationsExecuted).isZero();
    }

    private void seedUser(UUID id, String avatar, boolean uploadedImage) throws Exception {
        try (var connection = connect(); var sql = connection.createStatement()) {
            sql.execute("INSERT INTO users (id, email, emailverified, password_hash, role, is_active, avatar) VALUES ('"
                    + id + "', '" + id + "@example.test', true, 'hash', 'USER', true, '" + avatar + "')");
            if (uploadedImage) {
                sql.execute("INSERT INTO user_avatars (user_id, content_type, size_bytes, image_data) VALUES ('"
                        + id + "', 'image/png', 3, '\\x010203'::bytea)");
            }
        }
    }

    private void assertAvatar(UUID id, String expected) throws Exception {
        try (var connection = connect(); var sql = connection.createStatement();
             var rows = sql.executeQuery("SELECT avatar FROM users WHERE id = '" + id + "'")) {
            assertThat(rows.next()).isTrue();
            assertThat(rows.getString(1)).as("avatar of " + id).isEqualTo(expected);
        }
    }

    private Flyway released() {
        return Flyway.configure().dataSource(url, username, password)
                .locations("filesystem:" + releasedMigrations).load();
    }

    private Flyway patched() {
        return Flyway.configure().dataSource(url, username, password)
                .locations("classpath:db/migration").outOfOrder(true).load();
    }

    private Connection connect() throws Exception {
        return DriverManager.getConnection(url, username, password);
    }
}
