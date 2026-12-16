package org.github.tess1o.geopulse.streaming.rebuild;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.AddPointToFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.BulkApplyFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.favorites.model.SplitFavoriteDto;
import org.github.tess1o.geopulse.favorites.repository.FavoritesRepository;
import org.github.tess1o.geopulse.favorites.service.FavoriteHistoryService;
import org.github.tess1o.geopulse.favorites.service.FavoriteLocationService;
import org.github.tess1o.geopulse.shared.api.ApiErrorCode;
import org.github.tess1o.geopulse.shared.api.GeoPulseException;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditKind;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditService;
import org.github.tess1o.geopulse.streaming.edits.payload.SetPlacePayload;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineEditRequest;
import org.github.tess1o.geopulse.streaming.model.entity.TimelineStayEntity;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.UUID;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * Issue #663: the history of a place, its favorite versions over time, edited as a whole. Each change locks the
 * history and checks the caller's revision; the periods of one history never overlap, even when written directly; a
 * name given to one visit survives renames of its place; and removing a version regenerates the timeline from the
 * earliest stay or correction that refers to it, wherever that is.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class FavoriteHistoryIntegrationTest {

    private static final Instant NOON = at("12:00");

    @Inject TimelineReplayHarness harness;
    @Inject FavoriteLocationService favorites;
    @Inject FavoriteHistoryService history;
    @Inject FavoritesRepository favoritesRepository;
    @Inject TimelineEditService edits;
    @Inject TimelineStayRepository stays;
    @Inject EntityManager entityManager;

    private double[] cafe;
    private Track track;

    @BeforeEach
    void setUp() {
        GeocodingTestMocks.install();
        track = new Track();
        cafe = track.place(49.8350, 24.0750);
        double[] home = track.place(49.8420, 24.0310);
        track.stay(cafe, at("08:00"), at("09:00"), 5)
                .drive(cafe, home, at("09:01"), at("09:20"))
                .stay(home, at("09:21"), at("13:00"), 5)
                .drive(home, cafe, at("13:01"), at("13:20"))
                .stay(cafe, at("13:21"), at("14:30"), 5)
                .drive(cafe, home, at("14:31"), at("14:50"))
                .stay(home, at("14:51"), at("16:00"), 5);
    }

    @Test
    void aNameForOneVisitSurvivesRenamesOfItsPlaceAndUndoingItRestoresThePlaceName() {
        UUID userId = userWithCafe("history-visit-name");
        long darkHorse = onlyPoint(userId);

        // The timeline's Location action on the morning visit, anchored on the visit as shown
        TimelineStayEntity morning = stay(userId, at("08:00"));
        TimelineEditRequest request = new TimelineEditRequest();
        request.setKind(TimelineEditKind.SET_PLACE);
        request.setAnchorStart(morning.getTimestamp());
        request.setAnchorEnd(morning.getTimestamp().plusSeconds(morning.getStayDuration()));
        request.setPayload(SetPlacePayload.builder().favoriteId(darkHorse)
                .locationName("Birthday at Dark Horse").locationNameCustom(true).build());
        Long editId = edits.create(userId, request).id();
        harness.process(userId);
        assertThat(stay(userId, at("08:00")).getLocationName()).isEqualTo("Birthday at Dark Horse");
        assertThat(stay(userId, at("08:00")).getFavoriteLocation().getId()).isEqualTo(darkHorse);

        // Renaming the place renames its other visits only
        favorites.renameFavorite(userId, darkHorse, "Dark Horse Café", null);
        assertThat(stay(userId, at("08:00")).getLocationName()).isEqualTo("Birthday at Dark Horse");
        assertThat(stay(userId, at("13:21")).getLocationName()).isEqualTo("Dark Horse Café");
        harness.assertMatchesFullRebuild(userId, "visit name after a rename of its place");

        edits.revert(userId, editId);
        harness.process(userId);
        assertThat(stay(userId, at("08:00")).getLocationName()).isEqualTo("Dark Horse Café");
    }

    @Test
    void renamingOneVersionLeavesTheVisitsOfTheOtherVersionsUntouched() {
        UUID userId = userWithCafe("history-rename-one-version");
        long darkHorse = onlyPoint(userId);
        long vanilla = history.split(userId, darkHorse,
                new SplitFavoriteDto(NOON, "Vanilla Hair & Beauty", null, null, null, null, null,
                        revision(userId, darkHorse))).favoriteId();
        harness.process(userId);
        long morning = stay(userId, at("08:00")).getId();
        long morningRow = rowVersion(morning);

        favorites.renameFavorite(userId, vanilla, "Vanilla Beauty", null);

        assertThat(stay(userId, at("13:21")).getLocationName()).isEqualTo("Vanilla Beauty");
        assertThat(stay(userId, at("08:00")).getLocationName()).isEqualTo("Dark Horse Coffee");
        assertThat(rowVersion(morning)).as("the café's visit is not rewritten").isEqualTo(morningRow);
    }

    @Test
    void removingAVersionThatACorrectionChoseOutsideItsPeriodRebuildsFromThatCorrection() {
        UUID userId = userWithCafe("history-remove-chosen");
        long darkHorse = onlyPoint(userId);
        long vanilla = history.split(userId, darkHorse,
                new SplitFavoriteDto(NOON, "Vanilla Hair & Beauty", null, null, null, null, null,
                        revision(userId, darkHorse))).favoriteId();
        harness.process(userId);

        // The morning visit is deliberately named after the salon, before the salon applies
        TimelineStayEntity morning = stay(userId, at("08:00"));
        TimelineEditRequest request = new TimelineEditRequest();
        request.setKind(TimelineEditKind.SET_PLACE);
        request.setAnchorStart(morning.getTimestamp());
        request.setAnchorEnd(morning.getTimestamp().plusSeconds(morning.getStayDuration()));
        request.setPayload(SetPlacePayload.builder().favoriteId(vanilla).build());
        edits.create(userId, request);
        harness.process(userId);
        assertThat(stay(userId, at("08:00")).getFavoriteLocation().getId()).isEqualTo(vanilla);

        history.delete(userId, vanilla, revision(userId, vanilla));

        // The salon applied from noon, but the morning visit referred to it: the rebuild starts there
        assertThat(harness.pendingRebuild(userId)).hasValueSatisfying(pending ->
                assertThat(pending.rebuildFrom()).isBeforeOrEqualTo(at("08:00")));
        harness.process(userId);
        assertThat(stays(userId)).containsKeys(at("08:00"), at("13:21"));
        harness.assertMatchesFullRebuild(userId, "chosen version removed");
    }

    @Test
    void aBatchOfHistoryChangesAppliesWhollyOrNotAtAll() {
        UUID userId = userWithCafe("history-batch");
        long darkHorse = onlyPoint(userId);
        FavoritesEntity original = favorite(darkHorse);
        long revision = revision(userId, darkHorse);

        // The second split is outside the period left by the first: the whole batch is refused
        BulkApplyFavoritesDto refused = batch(original.getHistoryId(), revision,
                operation(BulkApplyFavoritesDto.OperationType.SPLIT, darkHorse, NOON, "Vanilla Hair & Beauty"),
                operation(BulkApplyFavoritesDto.OperationType.SPLIT, darkHorse, at("13:00"), "Too late"));
        assertThatThrownBy(() -> favorites.applyBulkChanges(userId, refused))
                .isInstanceOfSatisfying(GeoPulseException.class, e -> {
                    assertThat(e.code()).isEqualTo(ApiErrorCode.FAVORITE_PERIOD_INVALID);
                    assertThat(e.parameters()).containsEntry("operationIndex", 1);
                });
        assertThat(favorites.getFavorites(userId).getPoints()).hasSize(1);
        assertThat(favorite(darkHorse).getValidUntil()).isNull();
        assertThat(revision(userId, darkHorse)).isEqualTo(revision);

        // Two changes of one history in one batch: checked against the revision once, recorded once
        var change = favorites.applyBulkChanges(userId, batch(original.getHistoryId(), revision,
                operation(BulkApplyFavoritesDto.OperationType.SPLIT, darkHorse, NOON, "Vanilla Hair & Beauty"),
                operation(BulkApplyFavoritesDto.OperationType.SPLIT, darkHorse, at("10:00"), "Dark Horse Roastery")));
        assertThat(change.rebuildFrom()).isEqualTo(at("10:00"));
        assertThat(revision(userId, darkHorse)).isEqualTo(revision + 1);
        assertThat(QuarkusTransaction.requiringNew().call(() -> history.history(userId, original.getHistoryId())).versions())
                .extracting(version -> version.name() + " " + version.validFrom() + ".." + version.validUntil())
                .containsExactly("Dark Horse Coffee null.." + at("10:00"),
                        "Dark Horse Roastery " + at("10:00") + ".." + NOON,
                        "Vanilla Hair & Beauty " + NOON + "..null");
    }

    @Test
    void periodsOfOneHistoryNeverOverlapEvenWrittenDirectly() {
        UUID userId = userWithCafe("history-overlap");
        long darkHorse = onlyPoint(userId);
        history.split(userId, darkHorse, new SplitFavoriteDto(NOON, "Vanilla Hair & Beauty", null, null, null, null,
                null, revision(userId, darkHorse)));

        assertThatThrownBy(() -> QuarkusTransaction.requiringNew().run(() ->
                favoritesRepository.findById(darkHorse).setValidUntil(null)))
                .hasStackTraceContaining("excl_favorite_locations_history_periods");
        assertThat(favorite(darkHorse).getValidUntil()).isEqualTo(NOON);
    }

    @Test
    void aFavoriteSavedWithoutAHistoryStartsItsOwnAndItGoesWithItsLastVersion() {
        UUID userId = harness.createUser("history-trigger");
        Object[] saved = QuarkusTransaction.requiringNew().call(() -> (Object[]) entityManager.createNativeQuery("""
                        INSERT INTO favorite_locations (user_id, name, type, geometry)
                        VALUES (:userId, 'Raw', 'POINT', ST_SetSRID(ST_MakePoint(24.0, 49.0), 4326))
                        RETURNING id, history_id
                        """)
                .setParameter("userId", userId)
                .getSingleResult());
        UUID historyId = (UUID) saved[1];
        assertThat(historyId).isNotNull();
        assertThat(QuarkusTransaction.requiringNew().call(() -> history.history(userId, historyId)).versions()).hasSize(1);

        favorites.deleteFavorite(userId, ((Number) saved[0]).longValue());
        assertThat(QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT count(*) FROM favorite_history WHERE id = :id")
                .setParameter("id", historyId).getSingleResult()).longValue())).isZero();
    }

    @Test
    void resumeAtASuccessorRejectsAndResumingInAGapStopsAtTheNextVersion() {
        UUID userId = userWithCafe("history-resume-gap");
        long first = onlyPoint(userId);
        long next = history.split(userId, first, new SplitFavoriteDto(NOON, "Next", null, null, null, null,
                null, revision(userId, first))).favoriteId();
        long before = revision(userId, first);
        assertThatThrownBy(() -> history.resume(userId, first, NOON, before))
                .isInstanceOfSatisfying(GeoPulseException.class, error ->
                        assertThat(error.code()).isEqualTo(ApiErrorCode.FAVORITE_PERIOD_CONFLICT));
        assertThat(revision(userId, first)).isEqualTo(before);
        assertThat(favorite(first).getValidUntil()).isEqualTo(NOON);
        history.setPeriod(userId, next, at("14:00"), null, before);
        long resumed = history.resume(userId, first, at("13:00"), revision(userId, first)).favoriteId();
        assertThat(favorite(resumed).getValidFrom()).isEqualTo(at("13:00"));
        assertThat(favorite(resumed).getValidUntil()).isEqualTo(at("14:00"));
        assertThat(favorite(next).getValidFrom()).isEqualTo(at("14:00"));
        harness.process(userId);
        harness.assertMatchesFullRebuild(userId, "resume inside a bounded gap");
    }

    @Test
    void undoingMiddleAndLatestChangesPreservesLaterPeriods() {
        UUID userId = userWithCafe("history-middle-undo");
        long first = onlyPoint(userId);
        long middle = history.split(userId, first, new SplitFavoriteDto(at("10:00"), "Middle", null, null,
                null, null, null, revision(userId, first))).favoriteId();
        long last = history.split(userId, middle, new SplitFavoriteDto(NOON, "Last", null, null,
                null, null, null, revision(userId, first))).favoriteId();
        history.undoChange(userId, middle, revision(userId, first));
        assertThat(favorite(first).getValidUntil()).isEqualTo(NOON);
        assertThat(favorite(last).getValidFrom()).isEqualTo(NOON);
        history.undoChange(userId, last, revision(userId, first));
        assertThat(favorite(first).getValidUntil()).isNull();
        assertThat(favorites.getFavorites(userId).getPoints()).hasSize(1);
        harness.process(userId);
        harness.assertMatchesFullRebuild(userId, "middle and latest undo");
    }

    @Test
    void deletingFirstMiddleOrLastNeverReopensAnotherVersion() {
        for (int removed = 0; removed < 3; removed++) {
            UUID userId = userWithCafe("history-remove-position-" + removed);
            long first = onlyPoint(userId);
            long middle = history.split(userId, first, new SplitFavoriteDto(at("10:00"), "Middle", null, null,
                    null, null, null, revision(userId, first))).favoriteId();
            long last = history.split(userId, middle, new SplitFavoriteDto(NOON, "Last", null, null,
                    null, null, null, revision(userId, first))).favoriteId();
            long id = List.of(first, middle, last).get(removed);
            history.delete(userId, id, revision(userId, first));
            assertThat(favorites.getFavorites(userId).getPoints()).hasSize(2);
            if (removed != 0) assertThat(favorite(first).getValidUntil()).isEqualTo(at("10:00"));
            if (removed != 1) assertThat(favorite(middle).getValidUntil()).isEqualTo(NOON);
            if (removed != 2) assertThat(favorite(last).getValidFrom()).isEqualTo(NOON);
        }
    }

    @Test
    void boundedSplitCarriesTheOriginalEndAndNewPointPosition() {
        UUID userId = userWithCafe("history-bounded-position");
        long first = onlyPoint(userId);
        history.setPeriod(userId, first, at("08:00"), at("16:00"), revision(userId, first));
        long next = history.split(userId, first, new SplitFavoriteDto(NOON, "Moved", "City", "Country",
                49.842, 24.031, null, revision(userId, first))).favoriteId();
        assertThat(favorite(first).getGeometry().getCoordinate().x).isEqualTo(cafe[1]);
        assertThat(favorite(next).getGeometry().getCoordinate().x).isEqualTo(24.031);
        assertThat(favorite(next).getValidUntil()).isEqualTo(at("16:00"));
        harness.process(userId);
        harness.assertMatchesFullRebuild(userId, "bounded position split");
    }

    @Test
    void aFinalStateBatchCanMoveBothSidesThroughATemporaryOverlap() {
        UUID userId = userWithCafe("history-bulk-boundary");
        long first = onlyPoint(userId);
        long next = history.split(userId, first, new SplitFavoriteDto(NOON, "Next", null, null, null, null,
                null, revision(userId, first))).favoriteId();
        var periodFirst = operation(BulkApplyFavoritesDto.OperationType.PERIOD, first, null, null);
        periodFirst.setValidFrom(null);
        periodFirst.setValidUntil(at("13:00"));
        var periodNext = operation(BulkApplyFavoritesDto.OperationType.PERIOD, next, null, null);
        periodNext.setValidFrom(at("13:00"));
        periodNext.setValidUntil(null);
        long before = revision(userId, first);
        UUID historyId = favorite(first).getHistoryId();
        favorites.applyBulkChanges(userId, batch(historyId, before, periodFirst, periodNext));
        assertThat(favorite(first).getValidUntil()).isEqualTo(at("13:00"));
        assertThat(favorite(next).getValidFrom()).isEqualTo(at("13:00"));
        assertThat(revision(userId, first)).isEqualTo(before + 1);

        periodFirst.setValidUntil(at("14:00"));
        assertThatThrownBy(() -> favorites.applyBulkChanges(userId,
                batch(historyId, before + 1, periodFirst)))
                .isInstanceOfSatisfying(GeoPulseException.class, error -> {
                    assertThat(error.code()).isEqualTo(ApiErrorCode.FAVORITE_PERIOD_CONFLICT);
                    assertThat(error.parameters()).containsEntry("operationIndex", 0);
                });
        assertThat(favorite(first).getValidUntil()).isEqualTo(at("13:00"));
        assertThat(revision(userId, first)).isEqualTo(before + 1);
    }

    @Test
    void aRenameDuringGenerationRefreshesDurablyWithoutGpsReplay() throws Exception {
        UUID userId = userWithCafe("history-rename-busy");
        long favoriteId = onlyPoint(userId);
        var locked = new java.util.concurrent.CountDownLatch(1);
        var release = new java.util.concurrent.CountDownLatch(1);
        var generation = java.util.concurrent.CompletableFuture.runAsync(() ->
                QuarkusTransaction.requiringNew().run(() -> {
                    entityManager.createNativeQuery("SELECT id FROM users WHERE id = :id FOR NO KEY UPDATE")
                            .setParameter("id", userId).getSingleResult();
                    locked.countDown();
                    try {
                        if (!release.await(10, java.util.concurrent.TimeUnit.SECONDS)) {
                            throw new IllegalStateException("Test did not release the generation lock");
                        }
                    } catch (InterruptedException interrupted) {
                        Thread.currentThread().interrupt();
                        throw new IllegalStateException(interrupted);
                    }
                }));
        try {
            assertThat(locked.await(5, java.util.concurrent.TimeUnit.SECONDS)).isTrue();
            favorites.renameFavorite(userId, favoriteId, "Saved while busy", revision(userId, favoriteId));
            assertThat(stay(userId, at("08:00")).getLocationName()).isEqualTo("Dark Horse Coffee");
            assertThat(harness.pendingRebuild(userId)).isEmpty();
        } finally {
            release.countDown();
            generation.get(5, java.util.concurrent.TimeUnit.SECONDS);
        }
        assertThat(harness.process(userId)).isEqualTo(
                org.github.tess1o.geopulse.streaming.service.RealtimeTimelineProcessor.Outcome.GAP_ONLY);
        assertThat(stay(userId, at("08:00")).getLocationName()).isEqualTo("Saved while busy");
        assertThat(harness.pendingRebuild(userId)).isEmpty();
    }

    @Test
    void legacyBulkMetadataWritersInvalidateAStaleHistoryRevision() {
        UUID userId = userWithCafe("history-legacy-bulk");
        long first = onlyPoint(userId);
        long next = history.split(userId, first, new SplitFavoriteDto(NOON, "Next", null, null, null, null,
                null, revision(userId, first))).favoriteId();
        long before = revision(userId, first);
        favorites.bulkUpdateFavorites(userId, new org.github.tess1o.geopulse.favorites.model.BulkUpdateFavoritesDto(
                List.of(first, next), true, "City", false, null));
        assertThat(revision(userId, first)).isEqualTo(before + 1);
        assertThatThrownBy(() -> history.setPeriod(userId, next, NOON, at("16:00"), before))
                .isInstanceOfSatisfying(GeoPulseException.class, error ->
                        assertThat(error.code()).isEqualTo(ApiErrorCode.FAVORITE_HISTORY_CHANGED));
        assertThat(favorite(next).getValidUntil()).isNull();
    }

    @Test
    void nameSearchRanksBeforeLimitingEvenWhenManyOldVersionsHaveTheSameName() {
        UUID userId = userWithCafe("history-search-rank");
        long first = onlyPoint(userId);
        long next = history.split(userId, first, new SplitFavoriteDto(NOON, "Dark Horse Coffee", null, null,
                null, null, null, revision(userId, first))).favoriteId();
        var result = QuarkusTransaction.requiringNew().call(() -> favoritesRepository
                .findByUserIdAndNameContaining(userId, "Dark Horse", 1, at("13:00")));
        assertThat(result).extracting(FavoritesEntity::getId).containsExactly(next);
    }


    @Test
    void disjointMovesOfBothBoundsApplyAsThreeFinalPeriodsInEitherDirection() {
        for (boolean right : List.of(true, false)) {
            UUID userId = userWithCafe("history-disjoint-" + right);
            long first = onlyPoint(userId);
            long middle = history.split(userId, first, new SplitFavoriteDto(at("10:00"), "Middle", null, null,
                    null, null, null, revision(userId, first))).favoriteId();
            long last = history.split(userId, middle, new SplitFavoriteDto(NOON, "Last", null, null,
                    null, null, null, revision(userId, first))).favoriteId();
            Instant from = at(right ? "13:00" : "08:00");
            Instant until = at(right ? "14:00" : "09:00");
            var selected = period(middle, from, until);
            var previous = period(first, null, from);
            var next = period(last, until, null);
            long before = revision(userId, first);
            favorites.applyBulkChanges(userId, batch(favorite(first).getHistoryId(), before, selected, previous, next));
            assertThat(favorite(first).getValidUntil()).isEqualTo(from);
            assertThat(favorite(middle).getValidFrom()).isEqualTo(from);
            assertThat(favorite(middle).getValidUntil()).isEqualTo(until);
            assertThat(favorite(last).getValidFrom()).isEqualTo(until);
            assertThat(revision(userId, first)).isEqualTo(before + 1);
            harness.process(userId);
            harness.assertMatchesFullRebuild(userId, "disjoint final-state move " + right);
        }
    }

    @Test
    void resumingAtTheExactEndCreatesANewPeriodAndKeepsTheOriginalIdAndDates() {
        UUID userId = userWithCafe("history-resume-exact-end");
        long first = onlyPoint(userId);
        history.setPeriod(userId, first, null, NOON, revision(userId, first));
        long resumed = history.resume(userId, first, NOON, revision(userId, first)).favoriteId();
        assertThat(resumed).isNotEqualTo(first);
        assertThat(favorite(first).getValidUntil()).isEqualTo(NOON);
        assertThat(favorite(resumed).getValidFrom()).isEqualTo(NOON);
        assertThat(favorite(resumed).getValidUntil()).isNull();
        assertThat(favorite(resumed).getHistoryId()).isEqualTo(favorite(first).getHistoryId());
    }

    @Test
    void aBatchCannotUpdateAndRemoveTheSamePeriodThroughPredecessorExtension() {
        UUID userId = userWithCafe("history-update-removal");
        long first = onlyPoint(userId);
        long next = history.split(userId, first, new SplitFavoriteDto(NOON, "Next", null, null,
                null, null, null, revision(userId, first))).favoriteId();
        var request = batch(favorite(first).getHistoryId(), revision(userId, first),
                operation(BulkApplyFavoritesDto.OperationType.UNDO_CHANGE, next, null, null));
        var update = new BulkApplyFavoritesDto.Update();
        update.setFavoriteId(next);
        var changes = new org.github.tess1o.geopulse.favorites.model.EditFavoriteDto();
        changes.setName("Cannot coexist");
        update.setChanges(changes);
        request.setUpdates(List.of(update));
        assertThatThrownBy(() -> favorites.applyBulkChanges(userId, request)).isInstanceOf(IllegalArgumentException.class);
        assertThat(favorite(next).getName()).isEqualTo("Next");
        assertThat(favorite(first).getValidUntil()).isEqualTo(NOON);
    }

    private static BulkApplyFavoritesDto.Operation period(long id, Instant from, Instant until) {
        var operation = operation(BulkApplyFavoritesDto.OperationType.PERIOD, id, null, null);
        operation.setValidFrom(from);
        operation.setValidUntil(until);
        return operation;
    }

    private UUID userWithCafe(String prefix) {
        UUID userId = harness.createUser(prefix);
        harness.ingest(userId, track.messages());
        favorites.addFavorite(userId, new AddPointToFavoritesDto("Dark Horse Coffee", cafe[0], cafe[1]));
        harness.fullRebuild(userId);
        return userId;
    }

    private long onlyPoint(UUID userId) {
        return favorites.getFavorites(userId).getPoints().getFirst().getId();
    }

    private long revision(UUID userId, long favoriteId) {
        return favorites.getFavorites(userId).getPoints().stream()
                .filter(point -> point.getId() == favoriteId)
                .findFirst().orElseThrow().getHistoryRevision();
    }

    private FavoritesEntity favorite(long id) {
        return QuarkusTransaction.requiringNew().call(() -> favoritesRepository.findById(id));
    }

    private TimelineStayEntity stay(UUID userId, Instant start) {
        return QuarkusTransaction.requiringNew().call(() -> {
            TimelineStayEntity stay = stays.find("user.id = ?1 and timestamp = ?2", userId, start).firstResult();
            if (stay != null && stay.getFavoriteLocation() != null) {
                stay.getFavoriteLocation().getId();
            }
            return stay;
        });
    }

    /** Changes whenever the row is written, even with the same values. */
    private long rowVersion(long stayId) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager
                .createNativeQuery("SELECT xmin::text::bigint FROM timeline_stays WHERE id = ?1")
                .setParameter(1, stayId).getSingleResult()).longValue());
    }

    private Map<Instant, String> stays(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> {
            Map<Instant, String> names = new java.util.TreeMap<>();
            stays.find("user.id = ?1", userId).stream()
                    .forEach(stay -> names.put(stay.getTimestamp(), stay.getLocationName()));
            return names;
        });
    }

    private static BulkApplyFavoritesDto batch(UUID historyId, long revision,
                                               BulkApplyFavoritesDto.Operation... operations) {
        BulkApplyFavoritesDto batch = new BulkApplyFavoritesDto();
        batch.setOperations(List.of(operations));
        batch.setHistoryRevisions(Map.of(historyId, revision));
        return batch;
    }

    private static BulkApplyFavoritesDto.Operation operation(BulkApplyFavoritesDto.OperationType type, long favoriteId,
                                                             Instant at, String name) {
        BulkApplyFavoritesDto.Operation operation = new BulkApplyFavoritesDto.Operation();
        operation.setType(type);
        operation.setFavoriteId(favoriteId);
        operation.setAt(at);
        operation.setName(name);
        return operation;
    }

    private static Instant at(String time) {
        return Instant.parse("2026-09-08T" + time + ":00Z");
    }
}
