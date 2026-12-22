package org.github.tess1o.geopulse.importdata;

import com.fasterxml.jackson.databind.ObjectMapper;
import com.fasterxml.jackson.databind.json.JsonMapper;
import com.fasterxml.jackson.datatype.jsr310.JavaTimeModule;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.export.dto.ExportMetadataDto;
import org.github.tess1o.geopulse.export.dto.NotificationTemplatesDataDto;
import org.github.tess1o.geopulse.export.model.ExportDateRange;
import org.github.tess1o.geopulse.export.model.ExportFormat;
import org.github.tess1o.geopulse.export.model.ExportJob;
import org.github.tess1o.geopulse.export.service.ExportDataGenerator;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.importdata.model.ImportOptions;
import org.github.tess1o.geopulse.importdata.service.ImportDataService;
import org.github.tess1o.geopulse.shared.exportimport.ExportImportConstants;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Instant;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.zip.ZipEntry;
import java.util.zip.ZipInputStream;
import java.util.zip.ZipOutputStream;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * Friendships and sharing permissions are not part of a user's GeoPulse archive: they involve a second user, who has
 * to agree to them. An archive names both users, so importing it could create a friendship or a sharing grant on the
 * other user's behalf (GHSA-v5vv-cqxv-w988). Archives from older versions still carry these files; they are skipped.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class FriendImportRemovalIntegrationTest {

    private static final String LEGACY_FRIENDS_FILE = ExportImportConstants.FileNames.LEGACY_FRIENDS;
    private static final String LEGACY_FRIEND_PERMISSIONS_FILE = ExportImportConstants.FileNames.LEGACY_FRIEND_PERMISSIONS;
    private static final Instant EXPORT_TIME = Instant.parse("2026-01-01T00:00:00Z");

    private final ObjectMapper objectMapper = JsonMapper.builder()
            .addModule(new JavaTimeModule())
            .build();

    @Inject
    ImportDataService importDataService;

    @Inject
    ExportDataGenerator exportDataGenerator;

    @Inject
    TestUserFactory users;

    @Inject
    EntityManager entityManager;

    private TestActor victim;
    private TestActor attacker;

    @BeforeEach
    void setUp() {
        victim = users.createUser("friend-import-victim");
        attacker = users.createUser("friend-import-attacker");
    }

    @Test
    void archiveCannotCreateFriendshipsOrGrantAccessToAnotherUsersData() throws Exception {
        Map<String, byte[]> files = forgedFriendFiles();
        files.put(ExportImportConstants.FileNames.NOTIFICATION_TEMPLATES, notificationTemplate("Imported template"));
        ImportJob job = importJob(attacker, files);

        assertThat(importDataService.validateAndDetectDataTypes(job))
                .containsExactly(ExportImportConstants.DataTypes.NOTIFICATION_TEMPLATES);
        importDataService.processImportData(job);

        assertThat(count("SELECT count(*) FROM user_friend_permissions WHERE user_id = ?1", victim.userId()))
                .as("the victim never granted the attacker anything")
                .isZero();
        assertThat(count("""
                SELECT count(*) FROM user_friends
                WHERE (user_id = ?1 AND friend_id = ?2) OR (user_id = ?2 AND friend_id = ?1)
                """, victim.userId(), attacker.userId()))
                .as("a friendship needs both users; an archive cannot create one")
                .isZero();
        assertThat(count("SELECT count(*) FROM notification_templates WHERE user_id = ?1 AND name = ?2",
                attacker.userId(), "Imported template"))
                .as("the rest of an older archive still imports")
                .isEqualTo(1);
    }

    @Test
    void archiveWithOnlyFriendFilesHasNothingToImport() throws Exception {
        ImportJob job = importJob(attacker, forgedFriendFiles());

        assertThatThrownBy(() -> importDataService.validateAndDetectDataTypes(job))
                .isInstanceOf(IllegalArgumentException.class)
                .hasMessageContaining("no data files found");
    }

    @Test
    void exportDoesNotIncludeFriendsOrSharingPermissions() throws Exception {
        TestActor friend = users.createUser("friend-export-friend");
        QuarkusTransaction.requiringNew().run(() -> {
            insert("INSERT INTO user_friends (user_id, friend_id, created_at) VALUES (?1, ?2, now())",
                    victim.userId(), friend.userId());
            insert("INSERT INTO user_friends (user_id, friend_id, created_at) VALUES (?1, ?2, now())",
                    friend.userId(), victim.userId());
            insert("""
                    INSERT INTO user_friend_permissions (user_id, friend_id, share_timeline, share_live_location,
                                                         created_at, updated_at)
                    VALUES (?1, ?2, true, true, now(), now())
                    """, victim.userId(), friend.userId());
        });

        ExportDateRange range = new ExportDateRange();
        range.setStartDate(EXPORT_TIME.minusSeconds(86_400));
        range.setEndDate(EXPORT_TIME);
        ExportJob job = new ExportJob(victim.userId(), new ArrayList<>(ExportImportConstants.DataTypes.ALL), range,
                ExportFormat.GEOPULSE);
        QuarkusTransaction.requiringNew().run(() -> {
            try {
                exportDataGenerator.generateGeoPulseNativeExport(job);
            } catch (IOException e) {
                throw new IllegalStateException(e);
            }
        });

        assertThat(zipEntryNames(Files.readAllBytes(Path.of(job.getTempFilePath()))))
                .contains(ExportImportConstants.FileNames.METADATA)
                .doesNotContain(LEGACY_FRIENDS_FILE, LEGACY_FRIEND_PERMISSIONS_FILE);
    }

    /** The archive from the advisory: the victim befriends the attacker and shares timeline and live location. */
    private Map<String, byte[]> forgedFriendFiles() {
        Map<String, byte[]> files = new LinkedHashMap<>();
        files.put(LEGACY_FRIENDS_FILE, """
                {"dataType":"friends","friends":[
                  {"userId":"%1$s","userEmail":"%2$s","friendId":"%3$s","friendEmail":"%4$s"},
                  {"userId":"%3$s","userEmail":"%4$s","friendId":"%1$s","friendEmail":"%2$s"}]}
                """.formatted(victim.userId(), victim.email(), attacker.userId(), attacker.email()).getBytes());
        files.put(LEGACY_FRIEND_PERMISSIONS_FILE, """
                {"dataType":"friendpermissions","permissions":[
                  {"userId":"%s","userEmail":"%s","friendId":"%s","friendEmail":"%s",
                   "shareTimeline":true,"shareLiveLocation":true}]}
                """.formatted(victim.userId(), victim.email(), attacker.userId(), attacker.email()).getBytes());
        return files;
    }

    private byte[] notificationTemplate(String name) throws IOException {
        return objectMapper.writeValueAsBytes(NotificationTemplatesDataDto.builder()
                .dataType(ExportImportConstants.DataTypes.NOTIFICATION_TEMPLATES)
                .exportDate(EXPORT_TIME)
                .templates(List.of(NotificationTemplatesDataDto.NotificationTemplateDto.builder()
                        .name(name)
                        .destination("")
                        .titleTemplate("Title")
                        .bodyTemplate("Body")
                        .build()))
                .build());
    }

    /** No data types selected, as in the advisory: everything found in the archive is imported. */
    private ImportJob importJob(TestActor actor, Map<String, byte[]> files) throws IOException {
        ImportOptions options = new ImportOptions();
        options.setImportFormat(ExportImportConstants.Formats.GEOPULSE);
        return new ImportJob(actor.userId(), options, "export.zip", archive(actor, files));
    }

    private byte[] archive(TestActor actor, Map<String, byte[]> files) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        try (ZipOutputStream zip = new ZipOutputStream(output)) {
            zip.putNextEntry(new ZipEntry(ExportImportConstants.FileNames.METADATA));
            zip.write(objectMapper.writeValueAsBytes(ExportMetadataDto.builder()
                    .exportJobId(UUID.randomUUID())
                    .userId(actor.userId())
                    .exportDate(EXPORT_TIME)
                    .format(ExportImportConstants.Formats.JSON)
                    .version(ExportImportConstants.Versions.CURRENT)
                    .build()));
            zip.closeEntry();
            for (Map.Entry<String, byte[]> file : files.entrySet()) {
                zip.putNextEntry(new ZipEntry(file.getKey()));
                zip.write(file.getValue());
                zip.closeEntry();
            }
        }
        return output.toByteArray();
    }

    private static List<String> zipEntryNames(byte[] archive) throws IOException {
        List<String> names = new ArrayList<>();
        try (ZipInputStream zip = new ZipInputStream(new ByteArrayInputStream(archive))) {
            ZipEntry entry;
            while ((entry = zip.getNextEntry()) != null) {
                names.add(entry.getName());
            }
        }
        return names;
    }

    private void insert(String sql, Object... parameters) {
        var query = entityManager.createNativeQuery(sql);
        for (int i = 0; i < parameters.length; i++) {
            query.setParameter(i + 1, parameters[i]);
        }
        query.executeUpdate();
    }

    private long count(String sql, Object... parameters) {
        return QuarkusTransaction.requiringNew().call(() -> {
            var query = entityManager.createNativeQuery(sql);
            for (int i = 0; i < parameters.length; i++) {
                query.setParameter(i + 1, parameters[i]);
            }
            return ((Number) query.getSingleResult()).longValue();
        });
    }
}
