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
import org.github.tess1o.geopulse.export.dto.ReverseGeocodingDataDto;
import org.github.tess1o.geopulse.export.dto.TimelineDataDto;
import org.github.tess1o.geopulse.importdata.model.ImportJob;
import org.github.tess1o.geopulse.importdata.model.ImportOptions;
import org.github.tess1o.geopulse.importdata.service.ImportDataService;
import org.github.tess1o.geopulse.shared.exportimport.ExportImportConstants;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.time.Instant;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ThreadLocalRandom;
import java.util.zip.ZipEntry;
import java.util.zip.ZipOutputStream;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * A snapshot restore can only change the importing user's own rows. GeoPulse archives carry database ids for timeline
 * and geocoding rows; none of them may let one user rewrite or take over another user's rows, or change the shared
 * geocoding cache (GHSA-f523-6jpf-c2fh).
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class SnapshotRestoreOwnershipIntegrationTest {

    private static final Instant EXPORT_TIME = Instant.parse("2026-01-01T00:00:00Z");
    private static final Instant VICTIM_STAY_TIME = Instant.parse("2026-12-19T09:15:30Z");

    private final ObjectMapper objectMapper = JsonMapper.builder()
            .addModule(new JavaTimeModule())
            .build();

    @Inject
    ImportDataService importDataService;

    @Inject
    TestUserFactory users;

    @Inject
    EntityManager entityManager;

    private TestActor victim;
    private TestActor attacker;

    @BeforeEach
    void setUp() {
        victim = users.createUser("import-victim");
        attacker = users.createUser("import-attacker");
    }

    @Test
    void snapshotRestoreCannotTakeOverAnotherUsersTimelineRows() throws Exception {
        long stayId = uniqueId();
        long tripId = uniqueId();
        long gapId = uniqueId();
        restoreSnapshot(victim, timeline(
                List.of(stay(stayId, VICTIM_STAY_TIME, "Victim home", null)),
                List.of(trip(tripId, VICTIM_STAY_TIME.plusSeconds(3600), "CAR")),
                List.of(gap(gapId, VICTIM_STAY_TIME.plusSeconds(7200)))), null);

        restoreSnapshot(attacker, timeline(
                List.of(stay(stayId, Instant.parse("2000-01-01T00:00:00Z"), "HIJACKED", null)),
                List.of(trip(tripId, Instant.parse("2000-01-01T01:00:00Z"), "WALK")),
                List.of(gap(gapId, Instant.parse("2000-01-01T02:00:00Z")))), null);

        assertThat(row("SELECT user_id, timestamp, location_name FROM timeline_stays WHERE id = ?1", stayId))
                .containsExactly(victim.userId(), VICTIM_STAY_TIME, "Victim home");
        assertThat(row("SELECT user_id, timestamp, movement_type FROM timeline_trips WHERE id = ?1", tripId))
                .containsExactly(victim.userId(), VICTIM_STAY_TIME.plusSeconds(3600), "CAR");
        assertThat(row("SELECT user_id, start_time FROM timeline_data_gaps WHERE id = ?1", gapId))
                .containsExactly(victim.userId(), VICTIM_STAY_TIME.plusSeconds(7200));
        assertThat(count("SELECT count(*) FROM timeline_stays WHERE user_id = ?1", attacker.userId())).isZero();
        assertThat(count("SELECT count(*) FROM timeline_trips WHERE user_id = ?1", attacker.userId())).isZero();
        assertThat(count("SELECT count(*) FROM timeline_data_gaps WHERE user_id = ?1", attacker.userId())).isZero();

        // The owner's own restore still updates the row
        restoreSnapshot(victim, timeline(List.of(stay(stayId, VICTIM_STAY_TIME, "Victim office", null)),
                List.of(), List.of()), null);
        assertThat(row("SELECT user_id, location_name FROM timeline_stays WHERE id = ?1", stayId))
                .containsExactly(victim.userId(), "Victim office");
    }

    @Test
    void snapshotRestoreCannotRewriteSharedOrForeignGeocodingRows() throws Exception {
        long sharedId = uniqueId();
        long victimOwnedId = uniqueId();
        restoreSnapshot(victim, null, geocoding(
                geocodingRow(sharedId, 49.8419, 24.0315, "Ratusha (Rynok Square 1)"),
                geocodingRow(victimOwnedId, 49.8500, 24.0400, "Victim private place")));
        QuarkusTransaction.requiringNew().run(() -> entityManager
                .createNativeQuery("UPDATE reverse_geocoding_location SET user_id = NULL WHERE id = ?1")
                .setParameter(1, sharedId)
                .executeUpdate());

        long attackerStayOnShared = uniqueId();
        long attackerStayOnVictims = uniqueId();
        restoreSnapshot(attacker,
                timeline(List.of(
                                stay(attackerStayOnShared, VICTIM_STAY_TIME, "Attacker stay", sharedId),
                                stay(attackerStayOnVictims, VICTIM_STAY_TIME.plusSeconds(3600), "Attacker stay", victimOwnedId)),
                        List.of(), List.of()),
                geocoding(
                        geocodingRow(sharedId, 0.0, 0.0, "TAMPERED"),
                        geocodingRow(victimOwnedId, 0.0, 0.0, "TAMPERED")));

        assertThat(row("SELECT user_id, display_name FROM reverse_geocoding_location WHERE id = ?1", sharedId))
                .containsExactly(null, "Ratusha (Rynok Square 1)");
        assertThat(row("SELECT user_id, display_name FROM reverse_geocoding_location WHERE id = ?1", victimOwnedId))
                .containsExactly(victim.userId(), "Victim private place");
        assertThat(row("SELECT geocoding_id FROM timeline_stays WHERE id = ?1", attackerStayOnShared))
                .as("a shared geocoding row may still be referenced, as every user's stays do")
                .containsExactly(sharedId);
        assertThat(row("SELECT geocoding_id FROM timeline_stays WHERE id = ?1", attackerStayOnVictims))
                .as("another user's private geocoding row must not be linked to the attacker's stay")
                .containsExactly((Object) null);
    }

    private void restoreSnapshot(TestActor actor, TimelineDataDto timeline,
                                 ReverseGeocodingDataDto geocoding) throws IOException {
        Map<String, byte[]> files = new LinkedHashMap<>();
        if (geocoding != null) {
            files.put(ExportImportConstants.FileNames.REVERSE_GEOCODING, objectMapper.writeValueAsBytes(geocoding));
        }
        if (timeline != null) {
            files.put(ExportImportConstants.FileNames.TIMELINE_DATA, objectMapper.writeValueAsBytes(timeline));
        }
        ImportOptions options = options(ExportImportConstants.DataTypes.TIMELINE,
                ExportImportConstants.DataTypes.REVERSE_GEOCODING_LOCATION);
        options.setSnapshotRestore(true);
        importDataService.processImportData(new ImportJob(actor.userId(), options, "snapshot.zip", archive(actor, options, files)));
    }

    private static TimelineDataDto timeline(List<TimelineDataDto.StayDto> stays, List<TimelineDataDto.TripDto> trips,
                                            List<TimelineDataDto.DataGapDto> gaps) {
        return TimelineDataDto.builder()
                .dataType(ExportImportConstants.DataTypes.TIMELINE)
                .exportDate(EXPORT_TIME)
                .stays(stays)
                .trips(trips)
                .dataGaps(gaps)
                .build();
    }

    private static TimelineDataDto.StayDto stay(long id, Instant timestamp, String address, Long geocodingId) {
        return TimelineDataDto.StayDto.builder()
                .id(id)
                .timestamp(timestamp)
                .latitude(49.84)
                .longitude(24.03)
                .duration(600L)
                .address(address)
                .geocodingId(geocodingId)
                .build();
    }

    private static TimelineDataDto.TripDto trip(long id, Instant timestamp, String transportMode) {
        return TimelineDataDto.TripDto.builder()
                .id(id)
                .timestamp(timestamp)
                .startLatitude(49.84)
                .startLongitude(24.03)
                .endLatitude(49.85)
                .endLongitude(24.04)
                .distance(1500L)
                .duration(600L)
                .transportMode(transportMode)
                .build();
    }

    private static TimelineDataDto.DataGapDto gap(long id, Instant start) {
        return TimelineDataDto.DataGapDto.builder()
                .id(id)
                .startTime(start)
                .endTime(start.plusSeconds(1800))
                .durationSeconds(1800)
                .build();
    }

    private static ReverseGeocodingDataDto geocoding(ReverseGeocodingDataDto.ReverseGeocodingLocationDto... rows) {
        return ReverseGeocodingDataDto.builder()
                .dataType(ExportImportConstants.DataTypes.REVERSE_GEOCODING_LOCATION)
                .exportDate(EXPORT_TIME)
                .locations(List.of(rows))
                .build();
    }

    private static ReverseGeocodingDataDto.ReverseGeocodingLocationDto geocodingRow(long id, double latitude,
                                                                                    double longitude, String name) {
        return ReverseGeocodingDataDto.ReverseGeocodingLocationDto.builder()
                .id(id)
                .requestLatitude(latitude)
                .requestLongitude(longitude)
                .resultLatitude(latitude)
                .resultLongitude(longitude)
                .displayName(name)
                .providerName("nominatim")
                .city("Lviv")
                .country("Ukraine")
                .build();
    }

    private Object[] row(String sql, Object... parameters) {
        return QuarkusTransaction.requiringNew().call(() -> {
            var query = entityManager.createNativeQuery(sql);
            for (int i = 0; i < parameters.length; i++) {
                query.setParameter(i + 1, parameters[i]);
            }
            Object result = query.getSingleResult();
            Object[] values = result instanceof Object[] array ? array : new Object[]{result};
            for (int i = 0; i < values.length; i++) {
                if (values[i] instanceof java.sql.Timestamp timestamp) {
                    values[i] = timestamp.toInstant();
                } else if (values[i] instanceof java.time.OffsetDateTime offsetDateTime) {
                    values[i] = offsetDateTime.toInstant();
                } else if (values[i] instanceof Number number && !(values[i] instanceof Long)) {
                    values[i] = number.longValue();
                }
            }
            return values;
        });
    }

    private long count(String sql, Object... parameters) {
        return (Long) row(sql, parameters)[0];
    }

    private byte[] archive(TestActor actor, ImportOptions options, Map<String, byte[]> files) throws IOException {
        ByteArrayOutputStream output = new ByteArrayOutputStream();
        try (ZipOutputStream zip = new ZipOutputStream(output)) {
            zip.putNextEntry(new ZipEntry(ExportImportConstants.FileNames.METADATA));
            zip.write(objectMapper.writeValueAsBytes(ExportMetadataDto.builder()
                    .exportJobId(UUID.randomUUID())
                    .userId(actor.userId())
                    .exportDate(EXPORT_TIME)
                    .dataTypes(options.getDataTypes())
                    .format(ExportImportConstants.Formats.GEOPULSE)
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

    private static ImportOptions options(String... dataTypes) {
        ImportOptions options = new ImportOptions();
        options.setImportFormat(ExportImportConstants.Formats.GEOPULSE);
        options.setDataTypes(List.of(dataTypes));
        return options;
    }

    /** Far above the sequences, so a restored id never collides with a row another test created. */
    private static long uniqueId() {
        return ThreadLocalRandom.current().nextLong(9_000_000_000L, 9_900_000_000L);
    }
}
