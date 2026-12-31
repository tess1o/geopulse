package org.github.tess1o.geopulse.streaming.rebuild;

import io.micrometer.core.instrument.MeterRegistry;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.TestProfile;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.streaming.edits.ActivityCorrectionService;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditKind;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditService;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineEditDTO;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineEditRequest;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineDataGapEntity;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineStayEntity;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineTripEntity;
import org.github.tess1o.geopulse.streaming.repository.TimelineDataGapRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository;
import org.github.tess1o.geopulse.streaming.repository.TimelineTripRepository;
import org.github.tess1o.geopulse.streaming.service.StreamingTimelineGenerationService;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.WorkloadMetricsTestProfile;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.CorrectionTestPayloads.set;

/**
 * Phones record milliseconds, corrections are made on whole seconds. A fill to the end of an event then leaves a
 * fraction of a second of it. Less than a second of a data gap cannot be stored (its duration must be positive), and
 * the correction is folded again by every rebuild, so writing it would make each of them fail.
 */
@QuarkusTest
@TestProfile(WorkloadMetricsTestProfile.class)
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class SubSecondRemainderIntegrationTest {

    @Inject TimelineReplayHarness harness;
    @Inject ActivityCorrectionService corrections;
    @Inject TimelineEditService edits;
    @Inject StreamingTimelineGenerationService generation;
    @Inject TimelineStayRepository stays;
    @Inject TimelineTripRepository trips;
    @Inject TimelineDataGapRepository gaps;
    @Inject EntityManager entityManager;
    @Inject MeterRegistry meters;

    private double[] meeting;

    @BeforeEach
    void setUp() {
        GeocodingTestMocks.install();
    }

    @Test
    void aFillLeavingAFractionOfADataGapSurvivesAFullRebuild() {
        UUID user = record("subsecond-full");
        TimelineDataGapEntity gap = middayGap(user);
        fill(user, gap.getStartTime(), wholeSecond(gap.getEndTime()));

        harness.fullRebuild(user);

        assertFilled(user, gap);
    }

    @Test
    void aFillLeavingAFractionOfADataGapIsRebuiltAsAWindow() {
        UUID user = record("subsecond-window");
        TimelineDataGapEntity gap = middayGap(user);
        fill(user, gap.getStartTime(), wholeSecond(gap.getEndTime()));

        double windows = windowRuns();
        generation.regeneratePending(user, null, "test");

        assertThat(windowRuns() - windows).as("rebuilt as a window").isEqualTo(1);
        assertFilled(user, gap);
        harness.assertMatchesFullRebuild(user, "fill leaving a fraction of a gap");
    }

    /** The review folds over the stored timeline, which has no such remainder; a rebuild must see the same neighbours. */
    @Test
    void aLaterCorrectionNextToTheDroppedRemainderIsRebuiltAsItWasPreviewed() {
        UUID user = record("subsecond-chain");
        TimelineDataGapEntity gap = middayGap(user);
        Instant fillEnd = wholeSecond(gap.getEndTime());
        fill(user, gap.getStartTime(), fillEnd);
        harness.fullRebuild(user);

        TimelineStayEntity filled = stays(user).stream()
                .filter(stay -> "Meeting".equals(stay.getLocationName())).findFirst().orElseThrow();
        Instant shorterEnd = fillEnd.minusSeconds(3600);
        var resize = new TimelineEditRequest();
        resize.setKind(TimelineEditKind.SET_TIMES);
        resize.setAnchorStart(gap.getStartTime());
        resize.setAnchorEnd(filled.getTimestamp().plusSeconds(filled.getStayDuration()));
        set(resize, Map.of("start", gap.getStartTime().toString(), "end", shorterEnd.toString()));
        var preview = edits.preview(user, resize);
        assertThat(preview.events()).anySatisfy(event -> {
            assertThat(event.type()).isEqualTo("STAY");
            assertThat(event.start()).isEqualTo(shorterEnd);
        });
        edits.saveGrouped(user, resize);
        harness.fullRebuild(user);

        assertThat(edits.list(user)).allMatch(TimelineEditDTO::applied);
        assertThat(stays(user)).anyMatch(stay -> stay.getTimestamp().equals(shorterEnd));
        assertThat(gapsStartingIn(user, gap)).isEmpty();
    }

    /** Stays and trips have no such constraint: the same remainder of them is stored with zero seconds. */
    @Test
    void aFillLeavingAFractionOfAStayOrATripIsStored() {
        UUID user = record("subsecond-others");
        TimelineStayEntity stay = stays(user).stream().filter(s -> s.getStayDuration() > 1800).findFirst().orElseThrow();
        TimelineTripEntity trip = QuarkusTransaction.requiringNew().call(() ->
                trips.find("user.id = ?1 and tripDuration > 600 order by timestamp desc", user).firstResult());
        Instant stayEnd = wholeSecond(stay.getTimestamp().plusSeconds(stay.getStayDuration()));
        Instant tripEnd = wholeSecond(trip.getTimestamp().plusSeconds(trip.getTripDuration()));
        fill(user, stayEnd.minusSeconds(600), stayEnd);
        fill(user, tripEnd.minusSeconds(300), tripEnd);

        harness.fullRebuild(user);

        assertThat(edits.list(user)).hasSize(2).allMatch(TimelineEditDTO::applied);
        assertThat(stays(user)).filteredOn(s -> "Meeting".equals(s.getLocationName())).hasSize(2);
        assertThat(stays(user)).anyMatch(s -> s.getTimestamp().equals(stayEnd) && s.getStayDuration() == 0);
        assertThat(QuarkusTransaction.requiringNew().<List<TimelineTripEntity>>call(() ->
                trips.find("user.id = ?1", user).list()))
                .anyMatch(t -> t.getTimestamp().equals(tripEnd) && t.getTripDuration() == 0);
    }

    /** Two days between home and office, every point 357 ms after the second, without a signal at midday. */
    private UUID record(String prefix) {
        UUID user = harness.createUser(prefix);
        Track track = new Track();
        double[] home = track.place(49.8420, 24.0310);
        double[] office = track.place(49.8350, 24.0750);
        double[] client = track.place(49.8505, 24.0205);
        meeting = track.place(49.8200, 24.0100);
        for (String day : List.of("2026-09-10", "2026-09-11", "2026-09-12", "2026-09-13", "2026-09-14")) {
            track.stay(home, at(day, "06:00"), at(day, "08:00"), 5)
                    .drive(home, office, at(day, "08:01"), at(day, "08:20"))
                    .stay(office, at(day, "08:21"), at(day, "10:00"), 5)
                    .stay(client, at(day, "14:00"), at(day, "16:00"), 5)
                    .drive(client, home, at(day, "16:01"), at(day, "16:20"))
                    .stay(home, at(day, "16:21"), at(day, "23:00"), 5);
        }
        harness.seedRecording(user, track.messages());
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "UPDATE gps_points SET timestamp = timestamp + INTERVAL '357 milliseconds' WHERE user_id = ?1")
                .setParameter(1, user).executeUpdate());
        harness.fullRebuild(user);
        return user;
    }

    private void fill(UUID user, Instant start, Instant end) {
        var stay = new ActivityCorrectionService.Activity();
        stay.setSegmentType("STAY");
        stay.setStartTime(start);
        stay.setEndTime(end);
        stay.setLatitude(meeting[0]);
        stay.setLongitude(meeting[1]);
        stay.setLocationName("Meeting");
        corrections.save(user, new ActivityCorrectionService.Request(null, List.of(stay), null, null));
    }

    private void assertFilled(UUID user, TimelineDataGapEntity gap) {
        assertThat(edits.list(user)).singleElement().matches(TimelineEditDTO::applied);
        assertThat(stays(user)).filteredOn(stay -> "Meeting".equals(stay.getLocationName())).singleElement()
                .satisfies(stay -> assertThat(stay.getTimestamp()).isEqualTo(gap.getStartTime()));
        assertThat(gapsStartingIn(user, gap)).isEmpty();
    }

    /** The gap of the third day, so there are stays to restart before and to stop after. */
    private TimelineDataGapEntity middayGap(UUID user) {
        TimelineDataGapEntity gap = QuarkusTransaction.requiringNew().call(() ->
                gaps.findStartingBetween(user, at("2026-09-12", "09:00"), at("2026-09-12", "13:00")).getFirst());
        assertThat(gap.getEndTime()).isEqualTo(at("2026-09-12", "14:00").plusMillis(357));
        return gap;
    }

    private List<TimelineDataGapEntity> gapsStartingIn(UUID user, TimelineDataGapEntity gap) {
        return QuarkusTransaction.requiringNew().call(() ->
                gaps.findStartingBetween(user, gap.getStartTime(), gap.getEndTime()));
    }

    private List<TimelineStayEntity> stays(UUID user) {
        return QuarkusTransaction.requiringNew().call(() -> stays.find("user.id = ?1 order by timestamp", user).list());
    }

    private double windowRuns() {
        var counter = meters.find(StreamingTimelineGenerationService.CORRECTION_WINDOW_RUNS).tag("result", "window").counter();
        return counter == null ? 0 : counter.count();
    }

    private static Instant wholeSecond(Instant time) {
        return Instant.ofEpochSecond(time.getEpochSecond());
    }

    private static Instant at(String day, String time) {
        return Instant.parse(day + "T" + time + ":00Z");
    }
}
