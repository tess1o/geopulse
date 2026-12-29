package org.github.tess1o.geopulse.streaming.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.*;
import org.github.tess1o.geopulse.gps.mapper.GpsPointMapper;
import org.github.tess1o.geopulse.gps.model.GpsPointEntity;
import org.github.tess1o.geopulse.gps.repository.GpsPointRepository;
import org.github.tess1o.geopulse.shared.gps.GpsSourceType;
import org.github.tess1o.geopulse.streaming.edits.payload.SetLabelPayload;
import org.github.tess1o.geopulse.streaming.model.dto.*;
import org.github.tess1o.geopulse.streaming.model.entity.*;
import org.github.tess1o.geopulse.streaming.repository.*;
import org.github.tess1o.geopulse.streaming.service.converters.StreamingTimelineConverter;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.hibernate.Session;
import org.junit.jupiter.api.Test;
import org.locationtech.jts.geom.Coordinate;
import org.locationtech.jts.geom.GeometryFactory;

import java.time.Instant;
import java.time.temporal.ChronoUnit;
import java.util.*;

import static org.assertj.core.api.Assertions.assertThat;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class TimelineReadProjectionTest {
    @Inject EntityManager em;
    @Inject TimelineReadRepository reads;
    @Inject TimelineStayRepository stays;
    @Inject TimelineTripRepository trips;
    @Inject TimelineDataGapRepository gaps;
    @Inject GpsPointRepository gps;
    @Inject StreamingTimelineConverter converter;
    @Inject GpsPointMapper mapper;
    @Inject StreamingTimelineAggregator aggregator;
    private static final Instant START = Instant.parse("2026-11-02T00:00:00Z");
    private static final Instant END = START.plusSeconds(86400);
    private final GeometryFactory geometry = new GeometryFactory();

    @Test
    @Transactional
    void timelineProjectionsMatchEntityConversionsWithoutManagingEntities() {
        UserEntity user = user();
        var favorite = FavoritesEntity.builder().user(user).name("Home").city("Kyiv").country("Ukraine")
                .type(FavoriteLocationType.POINT).geometry(point()).build();
        em.persist(favorite);
        var explanation = new LinkedHashMap<String, Object>();
        explanation.put("start", Map.of("code", "FIRST_POINT", "params", Map.of()));
        for (Instant time : List.of(START.minusSeconds(600), START, END, END.plusSeconds(1))) {
            em.persist(TimelineStayEntity.builder().user(user).timestamp(time).stayDuration(1200)
                    .location(point()).locationName("Home").visitName("Visit").favoriteLocation(favorite)
                    .explanation(explanation).build());
            em.persist(TimelineTripEntity.builder().user(user).timestamp(time).tripDuration(1200)
                    .startPoint(point()).endPoint(point()).distanceMeters(1234).movementType("WALK")
                    .explanation(explanation).build());
            em.persist(TimelineDataGapEntity.builder().user(user).startTime(time).endTime(time.plusSeconds(1200))
                    .explanation(explanation).build());
        }
        var geocoding = new org.github.tess1o.geopulse.geocoding.model.ReverseGeocodingLocationEntity();
        geocoding.setUser(user);
        geocoding.setRequestCoordinates(point());
        geocoding.setDisplayName("Geocoded place");
        geocoding.setProviderName("test");
        geocoding.setCity("Other city");
        geocoding.setCountry("Other country");
        em.persist(geocoding);
        em.persist(TimelineStayEntity.builder().user(user).timestamp(START.plusSeconds(1)).stayDuration(60)
                .location(point()).locationName("Geocoded place").geocodingLocation(geocoding).build());
        // A favorite with no city must not fall back to geocoding city when both references are present.
        favorite.setCity(null);
        em.persist(TimelineStayEntity.builder().user(user).timestamp(START.plusSeconds(2)).stayDuration(60)
                .location(point()).locationName("Favorite").favoriteLocation(favorite).geocodingLocation(geocoding).build());
        em.flush();
        var expectedStays = stays.findByUserIdAndTimeRangeWithExpansion(user.getId(), START, END).stream()
                .map(converter::convertStayEntityToDto).toList();
        var expectedTrips = trips.findByUserIdAndTimeRangeWithExpansion(user.getId(), START, END).stream()
                .map(converter::convertTripEntityToDto).toList();
        var expectedGapIds = gaps.findByUserIdAndTimeRangeWithExpansion(user.getId(), START, END).stream()
                .map(TimelineDataGapEntity::getId).toList();
        UUID id = user.getId();
        em.clear();
        assertThat(reads.findStays(id, START, END)).isEqualTo(expectedStays);
        assertThat(reads.findTrips(id, START, END)).isEqualTo(expectedTrips);
        var projectedGaps = reads.findGaps(id, START, END, START);
        assertThat(projectedGaps).extracting(TimelineDataGapDTO::getId).containsExactlyElementsOf(expectedGapIds);
        assertThat(projectedGaps).filteredOn(TimelineDataGapDTO::isOngoing)
                .extracting(TimelineDataGapDTO::getStartTime).containsExactly(START);
        assertThat(reads.findStays(id, START, END, 1)).hasSize(1);
        assertThat(reads.findTrips(id, START, END, 0)).isEmpty();
        assertThat(reads.findStays(UUID.randomUUID(), START, END)).isEmpty();
        assertThat(em.unwrap(Session.class).getStatistics().getEntityCount()).isZero();
        assertThat(aggregator.getTimelineFromDb(id, START, END).getStays()).hasSize(expectedStays.size());
    }

    @Test
    @Transactional
    void ongoingGapAfterAStayNamesTheLikelyPlaceForTheOwnerOnly() {
        // The stay ended yesterday evening: the open day only overlaps the gap, not the stay
        Instant lastPoint = Instant.now().minusSeconds(5 * 3600).truncatedTo(ChronoUnit.SECONDS);
        UUID id = userWithOngoingGap(lastPoint, false);
        Instant rangeStart = lastPoint.plusSeconds(3600);

        var timeline = aggregator.getTimelineFromDb(id, rangeStart, Instant.now());
        assertThat(timeline.getStays()).isEmpty();
        assertThat(timeline.getDataGaps()).singleElement().satisfies(gap -> {
            assertThat(gap.isOngoing()).isTrue();
            assertThat(gap.getLikelyPlaceName()).isEqualTo("Home");
        });

        // A share link or a friend must not learn about a stay outside the range they may see
        var shared = aggregator.getTimelineFromDbForViewer(id, rangeStart, Instant.now(), false);
        assertThat(shared.getDataGaps()).singleElement()
                .satisfies(gap -> assertThat(gap.getLikelyPlaceName()).isNull());
    }

    @Test
    @Transactional
    void ongoingGapAfterATripHasNoLikelyPlace() {
        Instant lastPoint = Instant.now().minusSeconds(5 * 3600).truncatedTo(ChronoUnit.SECONDS);
        UUID id = userWithOngoingGap(lastPoint, true);

        assertThat(aggregator.getTimelineFromDb(id, lastPoint, Instant.now()).getDataGaps()).singleElement()
                .satisfies(gap -> assertThat(gap.getLikelyPlaceName()).isNull());
    }

    @Test
    @Transactional
    void anOldOngoingGapHasNoLikelyPlace() {
        Instant lastPoint = Instant.now().minusSeconds(13 * 3600).truncatedTo(ChronoUnit.SECONDS);
        UUID id = userWithOngoingGap(lastPoint, false);

        assertThat(aggregator.getTimelineFromDb(id, lastPoint, Instant.now()).getDataGaps()).singleElement()
                .satisfies(gap -> assertThat(gap.getLikelyPlaceName()).isNull());
    }

    /** An hour at Home, optionally a ten-minute trip after it, then no points since {@code lastPoint}. */
    private UUID userWithOngoingGap(Instant lastPoint, boolean tripBeforeTheGap) {
        UserEntity user = user();
        Instant stayEnd = tripBeforeTheGap ? lastPoint.minusSeconds(600) : lastPoint;
        em.persist(TimelineStayEntity.builder().user(user).timestamp(stayEnd.minusSeconds(3600)).stayDuration(3600)
                .location(point()).locationName("Home").build());
        if (tripBeforeTheGap) {
            em.persist(TimelineTripEntity.builder().user(user).timestamp(stayEnd).tripDuration(600)
                    .startPoint(point()).endPoint(point()).distanceMeters(1234).movementType("WALK").build());
        }
        em.persist(TimelineDataGapEntity.builder().user(user).startTime(lastPoint).endTime(Instant.now()).build());
        var gpsPoint = new GpsPointEntity();
        gpsPoint.setUser(user);
        gpsPoint.setCoordinates(point());
        gpsPoint.setTimestamp(lastPoint);
        gpsPoint.setSourceType(GpsSourceType.MOBILE_APP);
        em.persist(gpsPoint);
        em.flush();
        UUID id = user.getId();
        em.clear();
        return id;
    }

    @Test
    @Transactional
    void denseGpsProjectionPreservesScalarsAndTelemetryWithoutEntitySnapshots() {
        UserEntity user = user();
        for (int i = 0; i < 1000; i++) {
            var point = new GpsPointEntity();
            point.setUser(user);
            point.setCoordinates(point());
            point.setTimestamp(START.plusSeconds(i));
            point.setAccuracy(i % 2 == 0 ? null : 100.0);
            point.setSourceType(GpsSourceType.OWNTRACKS);
            point.setTelemetry(new LinkedHashMap<>(Map.of("nested", Map.of("value", 12))));
            em.persist(point);
        }
        em.flush();
        var entities = gps.findEligibleByUserIdAndTimePeriod(user.getId(), START, END, 50.0);
        var expected = mapper.toPathPoints(entities);
        var allEntities = gps.findByUserIdAndTimePeriod(user.getId(), START, END);
        var expectedPath = mapper.toPathPoints(allEntities);
        var expectedRaw = mapper.toRawGpsPointMapPointDTOs(entities.subList(0, 123));
        UUID id = user.getId();
        em.clear();
        assertThat(gps.findPathPoints(id, START, END)).isEqualTo(expectedPath);
        assertThat(gps.findRawMapPoints(id, START, END, 123, 50.0)).isEqualTo(expectedRaw);
        var matching = gps.findMapMatchingPoints(id, START, END, 50.0);
        assertThat(matching).hasSize(expected.size());
        for (int i = 0; i < matching.size(); i++) {
            assertThat(matching.get(i).getLatitude()).isEqualTo(expected.get(i).getLatitude());
            assertThat(matching.get(i).getLongitude()).isEqualTo(expected.get(i).getLongitude());
            assertThat(matching.get(i).getTimestamp()).isEqualTo(expected.get(i).getTimestamp());
            assertThat(matching.get(i).getAccuracy()).isEqualTo(expected.get(i).getAccuracy());
        }
        var history = gps.findLocationHistory(id, START, END);
        assertThat(history).hasSize(1000);
        assertThat(history.getFirst().getLatitude()).isEqualTo(expectedPath.getFirst().getLatitude());
        assertThat(gps.findLatestLocation(id).getTimestamp()).isEqualTo(START.plusSeconds(999));
        var rows = gps.findPathRows(id, START, END, 50.0);
        assertThat(rows).hasSize(500);
        for (int i = 0; i < rows.size(); i++) {
            var row = rows.get(i);
            var old = expected.get(i);
            assertThat(row.id()).isEqualTo(old.getId());
            assertThat(row.longitude()).isEqualTo(old.getLongitude());
            assertThat(row.latitude()).isEqualTo(old.getLatitude());
            assertThat(row.timestamp()).isEqualTo(old.getTimestamp());
            assertThat(row.accuracy()).isEqualTo(old.getAccuracy());
            assertThat(row.altitude()).isNull();
            assertThat(row.velocity()).isNull();
            assertThat(row.telemetry()).containsEntry("nested", Map.of("value", 12));
        }
        assertThat(gps.findPathRows(id, START, END, null)).hasSize(1000);
        assertThat(gps.findPathRows(UUID.randomUUID(), START, END, null)).isEmpty();
        assertThat(gps.findLatestTimestamp(id)).isEqualTo(START.plusSeconds(999));
        assertThat(em.unwrap(Session.class).getStatistics().getEntityCount()).isZero();
    }

    @Test
    @Transactional
    void correctionMetadataUsesEffectCounts() {
        var user = user();
        var stay = TimelineStayEntity.builder().user(user).timestamp(START).stayDuration(1200)
                .location(point()).locationName("Home").build();
        em.persist(stay);
        for (int i = 0; i < 2; i++) {
            var edit = TimelineEditEntity.builder().user(user).groupId(java.util.UUID.randomUUID()).seq(i + 1)
                    .kind(org.github.tess1o.geopulse.streaming.edits.TimelineEditKind.SET_VISIT_NAME)
                    .payload(new SetLabelPayload("Label " + i))
                    .anchorStart(START).anchorEnd(END).affectedFrom(START).affectedTo(END).build();
            em.persist(edit);
            em.persist(TimelineCorrectionEffectEntity.builder().correction(edit).targetType("STAY")
                    .targetId(stay.getId()).build());
        }
        em.flush();
        UUID userId = user.getId();
        em.clear();
        var timeline = aggregator.getTimelineFromDb(userId, START, END);
        assertThat(timeline.getStays()).hasSize(1);
        assertThat(timeline.getStays().getFirst().getActiveEditCount()).isEqualTo(2);
        assertThat(em.unwrap(Session.class).getStatistics().getEntityCount()).isZero();
    }

    private UserEntity user() {
        var user = new UserEntity();
        user.setEmail(TestIds.uniqueEmail("read-projection"));
        user.setFullName("Projection Test");
        user.setPasswordHash("test");
        em.persist(user);
        return user;
    }

    private org.locationtech.jts.geom.Point point() {
        var point = geometry.createPoint(new Coordinate(30.52, 50.45));
        point.setSRID(4326);
        return point;
    }
}
