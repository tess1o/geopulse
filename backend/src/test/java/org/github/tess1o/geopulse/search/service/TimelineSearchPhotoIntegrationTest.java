package org.github.tess1o.geopulse.search.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusMock;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.immich.client.ImmichApiException;
import org.github.tess1o.geopulse.immich.client.ImmichClient;
import org.github.tess1o.geopulse.immich.model.ImmichAsset;
import org.github.tess1o.geopulse.immich.model.ImmichSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSearchResponse;
import org.github.tess1o.geopulse.immich.model.ImmichSmartSearchRequest;
import org.github.tess1o.geopulse.immich.model.ImmichSmartSearchResponse;
import org.github.tess1o.geopulse.immich.model.UpdateImmichConfigRequest;
import org.github.tess1o.geopulse.immich.service.ImmichService;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;

import java.net.ConnectException;
import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.OffsetDateTime;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicLong;
import java.util.stream.IntStream;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.hamcrest.Matchers.equalTo;
import static org.hamcrest.Matchers.nullValue;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.never;
import static org.mockito.Mockito.times;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class TimelineSearchPhotoIntegrationTest {
    private static final String PATH = "/api/v1/timeline/search";
    private static final String OWNER = "my-immich-user";
    private static final String PARTNER = "partner";
    private static final Map<String, Object> HAS_PHOTOS = Map.of("photos", Map.of("hasPhotos", true));
    private static final Map<String, Object> NO_PHOTOS = Map.of("photos", Map.of("hasPhotos", false));
    private static final Map<String, Object> SMART = Map.of("photos", Map.of("text", "mountains"));

    @Inject TestUserFactory users;
    @Inject UserRepository userRepository;
    @Inject TimelineSeeder seed;
    @Inject ImmichService immich;

    private final AtomicLong time = new AtomicLong();
    private ImmichClient client;
    private UserEntity user;
    private String token;

    @BeforeEach
    void setUp() {
        client = mock(ImmichClient.class);
        QuarkusMock.installMockForType(client, ImmichClient.class);
        QuarkusMock.installMockForType(new TimelineSearchPhotoCache(time::get), TimelineSearchPhotoCache.class);
        var account = users.createAuthenticatedUser("photo-search");
        QuarkusTransaction.requiringNew().run(() ->
                userRepository.findById(account.userId()).setTimezone("America/New_York"));
        user = userRepository.findById(account.userId());
        token = account.accessToken();
        configure();
        when(client.getCurrentUserId(anyString(), anyString())).thenReturn(done(OWNER));
    }

    @Test
    void smartSearchIntersectsBaseDaysAndOtherFiltersUsingLocalHalfOpenBounds() {
        notes("2025-03-10", 3);
        var filters = Map.of("photos", Map.of("text", "  mountains  "), "text", "2025-03-09",
                "fromDate", "2025-03-07", "toDate", "2025-03-10");
        when(client.smartSearch(anyString(), anyString(), any())).thenReturn(done(smart(null,
                asset("inside", OWNER, "2025-03-10T03:59:59Z"),
                asset("exclusive-end", OWNER, "2025-03-11T04:00:00Z"),
                asset("photo-only-day", OWNER, "2025-03-07T12:00:00Z"),
                asset("partner", PARTNER, "2025-03-10T12:00:00Z"))));
        var result = search(filters, 10, null);
        dates(result, "2025-03-09");
        result.then().body("approximate", equalTo(true)).body("query.photos.hasPhotos", equalTo(true))
                .body("sourceStatus.photos", equalTo("OK")).body("days[0].counts.photos", equalTo(1))
                .body("days[0].evidence.find { it.kind == 'PHOTO' }.assetId", equalTo("inside"));
        verify(client).smartSearch("http://immich.test", "photo-key",
                new ImmichSmartSearchRequest("mountains", "2025-03-07T05:00:00Z", "2025-03-11T04:00:00Z",
                        "IMAGE", true, 200, 1));
        dates(search(Map.of("photos", Map.of("text", "mountains"), "fromDate", "2025-03-07", "toDate", "2025-03-10"),
                10, null), "2025-03-09");
        verify(client, never()).searchAssetsAllPages(anyString(), anyString(), any(), anyLong());
    }

    @Test
    void emptySmartResultIsSuccessful() {
        notes("2025-03-10", 1);
        when(client.smartSearch(anyString(), anyString(), any())).thenReturn(done(smart(null)));
        var result = search(SMART, 10, null);
        dates(result);
        result.then().body("sourceStatus.photos", equalTo("OK")).body("approximate", equalTo(true));
    }

    @Test
    void bucketsPhotosLikeTheTimelineWhenClocksMoveBackAcrossMidnight() {
        QuarkusTransaction.requiringNew().run(() ->
                userRepository.findById(user.getId()).setTimezone("America/St_Johns"));
        notes("2009-11-01", 2);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(done(metadata(false,
                asset("before-midnight", OWNER, "2009-11-01T02:29:59Z"),
                asset("after-midnight", OWNER, "2009-11-01T02:31:01Z"))));
        var result = search(HAS_PHOTOS, 10, null);
        dates(result, "2009-11-01", "2009-10-31");
        result.then().body("days[0].evidence.find { it.kind == 'PHOTO' }.assetId", equalTo("after-midnight"))
                .body("days[1].evidence.find { it.kind == 'PHOTO' }.assetId", equalTo("before-midnight"));
    }

    @Test
    void followsPartnerOnlyPagesAndStopsAtTwoHundredOwnedMatches() {
        notes("2025-03-10", 2);
        var partnerOnly = IntStream.range(0, 200)
                .mapToObj(i -> asset("partner-" + i, PARTNER, "2025-03-10T12:00:00Z")).toArray(ImmichAsset[]::new);
        var own = IntStream.range(0, 200)
                .mapToObj(i -> asset("own-" + i, OWNER, "2025-03-09T12:00:00Z")).toArray(ImmichAsset[]::new);
        when(client.smartSearch(anyString(), anyString(), any())).thenReturn(
                done(smart("2", partnerOnly)), done(smart("3", own)));
        var result = search(SMART, 10, null);
        dates(result, "2025-03-09");
        result.then().body("days[0].counts.photos", equalTo(200)).body("days[0].hasMore.PHOTO", equalTo(true))
                .body("days[0].evidence.findAll { it.kind == 'PHOTO' }.size()", equalTo(6));
        verify(client, times(2)).smartSearch(anyString(), anyString(), any());
    }

    @Test
    void neverFetchesMoreThanThreeRankedPages() {
        notes("2025-03-10", 1);
        var partner = asset("partner", PARTNER, "2025-03-10T12:00:00Z");
        when(client.smartSearch(anyString(), anyString(), any())).thenReturn(
                done(smart("2", partner)), done(smart("3", partner)), done(smart("4", partner)));
        dates(search(SMART, 10, null));
        verify(client, times(3)).smartSearch(anyString(), anyString(), any());
    }

    @Test
    void recomputesAnExpiredSmartDaySetAndPreservesTheCursorRange() {
        notes("2025-03-10", 3);
        var newest = asset("new", OWNER, "2025-03-10T12:00:00Z");
        var middle = asset("mid", OWNER, "2025-03-09T12:00:00Z");
        var oldest = asset("old", OWNER, "2025-03-08T12:00:00Z");
        when(client.smartSearch(anyString(), anyString(), any())).thenReturn(
                done(smart(null, newest, middle)), done(smart(null, newest, oldest)));
        var first = search(SMART, 1, null);
        dates(first, "2025-03-10");
        String cursor = cursor(first, "nextCursor");
        time.set(Duration.ofSeconds(299).toNanos());
        dates(search(SMART, 1, cursor), "2025-03-09");
        time.set(Duration.ofSeconds(301).toNanos());
        dates(search(SMART, 1, cursor), "2025-03-08");
        verify(client, times(2)).smartSearch(anyString(), anyString(), any());
    }

    @Test
    void probesAvailableOnAnEmptySuccessAndInvalidatesAllPhotoCachesOnSettingsChanges() {
        notes("2025-03-10", 1);
        when(client.smartSearch(anyString(), anyString(), any())).thenReturn(done(smart(null)));
        capabilities().then().body("photos", equalTo(true)).body("photoTextSearch", equalTo(true));
        capabilities().then().body("photoTextSearch", equalTo(true));
        dates(search(SMART, 10, null));
        dates(search(SMART, 10, null));
        verify(client).smartSearch("http://immich.test", "photo-key",
                new ImmichSmartSearchRequest("photo", null, null, "IMAGE", true, 1, 1));
        verify(client, times(2)).smartSearch(anyString(), anyString(), any());
        verify(client).getCurrentUserId(anyString(), anyString());

        configure();
        capabilities().then().body("photoTextSearch", equalTo(true));
        dates(search(SMART, 10, null));
        verify(client, times(4)).smartSearch(anyString(), anyString(), any());
        verify(client, times(2)).getCurrentUserId(anyString(), anyString());
    }

    @Test
    void movesPastOneHundredRejectedCandidatesAndHonorsTheMetadataSpan() {
        notes("2025-04-11", 101);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenAnswer(call -> {
            ImmichSearchRequest request = call.getArgument(2);
            assertThat(Duration.between(Instant.parse(request.getTakenAfter()), Instant.parse(request.getTakenBefore())))
                    .isLessThanOrEqualTo(Duration.ofDays(31));
            return done(metadata(false));
        });
        var first = search(HAS_PHOTOS, 10, null);
        dates(first);
        dates(search(HAS_PHOTOS, 10, cursor(first, "nextCursor")));
        verify(client, times(5)).searchAssetsAllPages(anyString(), anyString(), any(), anyLong());
    }

    @Test
    void refindsSurplusMatchesWithoutDuplicatingDaysAndIgnoresPartnerPhotos() {
        notes("2025-03-10", 4);
        var photos = metadata(false, asset("one", OWNER, "2025-03-10T12:00:00Z"),
                asset("two", OWNER, "2025-03-09T12:00:00Z"), asset("three", OWNER, "2025-03-08T12:00:00Z"),
                asset("partner", PARTNER, "2025-03-07T12:00:00Z"));
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(done(photos));
        var first = search(HAS_PHOTOS, 2, null);
        dates(first, "2025-03-10", "2025-03-09");
        var second = search(HAS_PHOTOS, 2, cursor(first, "nextCursor"));
        dates(second, "2025-03-08");
        second.then().body("nextCursor", nullValue());
    }

    @Test
    void findsDaysWithoutOwnPhotosAcrossPages() {
        notes("2025-03-10", 5);
        var photos = metadata(false, asset("one", OWNER, "2025-03-10T12:00:00Z"),
                asset("two", OWNER, "2025-03-08T12:00:00Z"), asset("partner", PARTNER, "2025-03-07T12:00:00Z"));
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(done(photos));
        var first = search(NO_PHOTOS, 2, null);
        dates(first, "2025-03-09", "2025-03-07");
        first.then().body("query.photos.hasPhotos", equalTo(false)).body("days[0].counts.photos", equalTo(0))
                .body("days[0].evidence.find { it.kind == 'PHOTO' }", nullValue());
        var second = search(NO_PHOTOS, 2, cursor(first, "nextCursor"));
        dates(second, "2025-03-06");
        second.then().body("nextCursor", nullValue());
    }

    @Test
    void neverCallsADayPhotoFreeWhenImmichDidNotAnswerForIt() {
        notes("2025-03-10", 1);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(
                CompletableFuture.failedFuture(new ConnectException("Connection refused")), done(metadata(true)));
        var down = search(NO_PHOTOS, 10, null);
        dates(down);
        down.then().body("sourceStatus.photos", equalTo("UNAVAILABLE"));
        var truncated = search(NO_PHOTOS, 10, null);
        dates(truncated);
        truncated.then().body("sourceLimitDay", equalTo("2025-03-10"));
    }

    @Test
    void splitsATruncatedBatchAndRetriesItsHalves() {
        notes("2025-03-10", 2);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(done(metadata(true)),
                done(metadata(false, asset("new", OWNER, "2025-03-10T12:00:00Z"))),
                done(metadata(false, asset("old", OWNER, "2025-03-09T12:00:00Z"))));
        dates(search(HAS_PHOTOS, 10, null), "2025-03-10", "2025-03-09");
        verify(client, times(3)).searchAssetsAllPages(anyString(), anyString(), any(), anyLong());
    }

    @Test
    void aTruncatedDayStopsPaginationAndManualRetryChecksItAgain() {
        notes("2025-03-10", 2);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(done(metadata(true)),
                done(metadata(false)), done(metadata(true)),
                done(metadata(false, asset("recover", OWNER, "2025-03-09T12:00:00Z"))));
        var stopped = search(HAS_PHOTOS, 10, null);
        dates(stopped);
        stopped.then().body("sourceStatus.photos", equalTo("SOURCE_LIMIT"))
                .body("sourceLimitDay", equalTo("2025-03-09")).body("nextCursor", nullValue());
        dates(search(HAS_PHOTOS, 10, cursor(stopped, "retryCursor")), "2025-03-09");
    }

    @Test
    void aFirstCandidateCanBeRetriedWithoutSkippingIt() {
        notes("2025-03-10", 1);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(done(metadata(true)),
                done(metadata(false, asset("recover", OWNER, "2025-03-10T12:00:00Z"))));
        var stopped = search(HAS_PHOTOS, 10, null);
        stopped.then().body("sourceLimitDay", equalTo("2025-03-10")).body("nextCursor", nullValue());
        dates(search(HAS_PHOTOS, 10, cursor(stopped, "retryCursor")), "2025-03-10");
    }

    @Test
    void keepsMatchesBeforeAPermanentlyTruncatedDayAndDoesNotRepeatThemOnRetry() {
        notes("2025-03-10", 3);
        var newest = asset("newest", OWNER, "2025-03-10T12:00:00Z");
        var middle = asset("middle", OWNER, "2025-03-09T12:00:00Z");
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenAnswer(call -> {
            ImmichSearchRequest request = call.getArgument(2);
            boolean includesBlockedDay = request.getTakenAfter().equals("2025-03-08T05:00:00Z");
            return done(includesBlockedDay ? metadata(true) : metadata(false, newest, middle));
        });
        var stopped = search(HAS_PHOTOS, 10, null);
        dates(stopped, "2025-03-10", "2025-03-09");
        stopped.then().body("sourceStatus.photos", equalTo("SOURCE_LIMIT")).body("sourceLimitDay", equalTo("2025-03-08"))
                .body("nextCursor", nullValue()).body("days.counts.photos", equalTo(List.of(1, 1)))
                .body("days[0].evidence.find { it.kind == 'PHOTO' }.assetId", equalTo("newest"))
                .body("days[1].evidence.find { it.kind == 'PHOTO' }.assetId", equalTo("middle"));
        var retry = search(HAS_PHOTOS, 10, cursor(stopped, "retryCursor"));
        dates(retry);
        retry.then().body("sourceStatus.photos", equalTo("SOURCE_LIMIT")).body("sourceLimitDay", equalTo("2025-03-08"))
                .body("nextCursor", nullValue());
        assertThat(cursor(retry, "retryCursor")).isEqualTo(cursor(stopped, "retryCursor"));
    }

    @Test
    void stopsAtTheBudgetBetweenMetadataBatches() {
        notes("2025-03-10", 32);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenAnswer(ignored -> {
            time.addAndGet(Duration.ofSeconds(11).toNanos());
            return done(metadata(false, asset("one", OWNER, "2025-03-10T12:00:00Z")));
        });
        var partial = search(HAS_PHOTOS, 10, null);
        dates(partial, "2025-03-10");
        partial.then().body("complete", equalTo(false)).body("sourceStatus.photos", equalTo("OK"));
        assertThat(cursor(partial, "nextCursor")).isNotBlank();
        verify(client).searchAssetsAllPages(anyString(), anyString(), any(), anyLong());
    }

    @Test
    void stopsAtTheBudgetBeforeTheFirstDayIsCheckedInsteadOfSplittingOn() {
        notes("2025-03-10", 32);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenAnswer(ignored -> {
            time.addAndGet(Duration.ofSeconds(11).toNanos());
            return done(metadata(true));
        });
        var slow = search(HAS_PHOTOS, 10, null);
        dates(slow);
        slow.then().body("sourceStatus.photos", equalTo("UNAVAILABLE"));
        assertThat(slow.jsonPath().getString("nextCursor")).isNull();
        verify(client, times(1)).searchAssetsAllPages(anyString(), anyString(), any(), anyLong());
    }

    @Test
    void aBrokenMetadataReplyIsUnavailableSkipsNoDayAndIsNotCachedAsNoPhotos() {
        notes("2025-03-10", 1);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(
                CompletableFuture.failedFuture(new IllegalStateException("Immich metadata search response has no assets")),
                done(metadata(false, asset("one", OWNER, "2025-03-10T12:00:00Z"))));
        var broken = search(HAS_PHOTOS, 10, null);
        dates(broken);
        broken.then().body("sourceStatus.photos", equalTo("UNAVAILABLE"));
        assertThat(broken.jsonPath().getString("nextCursor")).isNull();
        var retried = search(HAS_PHOTOS, 10, null);
        dates(retried, "2025-03-10");
        retried.then().body("sourceStatus.photos", equalTo("OK"));
    }

    /** The first clock read starts the page; every later read is 9.95 s on, so about 50 ms of budget remains. */
    private void almostOutOfBudgetAfterTheFirstRead() {
        var started = new java.util.concurrent.atomic.AtomicBoolean();
        QuarkusMock.installMockForType(new TimelineSearchPhotoCache(
                () -> started.getAndSet(true) ? Duration.ofMillis(9_950).toNanos() : 0L), TimelineSearchPhotoCache.class);
        when(client.getCurrentUserId(anyString(), anyString())).thenReturn(new CompletableFuture<>());
    }

    @Test
    void aSlowOwnerLookupCountsAgainstTheBudgetOfAFilteredPage() {
        notes("2025-03-10", 1);
        almostOutOfBudgetAfterTheFirstRead();
        var slow = search(HAS_PHOTOS, 10, null);
        dates(slow);
        slow.then().body("sourceStatus.photos", equalTo("UNAVAILABLE"));
        verify(client, never()).searchAssetsAllPages(anyString(), anyString(), any(), anyLong());
    }

    @Test
    void aSlowOwnerLookupOnlyDropsOptionalPhotosFromAnUnfilteredPage() {
        notes("2025-03-10", 1);
        almostOutOfBudgetAfterTheFirstRead();
        var page = search(Map.of(), 10, null);
        dates(page, "2025-03-10");
        page.then().body("sourceStatus.photos", equalTo("UNAVAILABLE"));
    }

    @Test
    void reportsNoBestMatchesWhenSmartSearchNeverRan() {
        var noHistory = search(SMART, 10, null);
        dates(noHistory);
        noHistory.then().body("approximate", equalTo(false));
    }

    @Test
    void reportsConnectionAndAuthFailuresWithoutLeakingUnfilteredDays() {
        notes("2025-03-10", 1);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(
                CompletableFuture.failedFuture(new ConnectException("Connection refused")),
                CompletableFuture.failedFuture(new ImmichApiException(401)));
        var down = search(HAS_PHOTOS, 10, null);
        dates(down);
        down.then().body("sourceStatus.photos", equalTo("UNAVAILABLE"));
        var unauthorized = search(HAS_PHOTOS, 10, null);
        dates(unauthorized);
        unauthorized.then().body("sourceStatus.photos", equalTo("AUTH_FAILED"));
    }

    @Test
    void reportsSmartSearchErrorsWithoutDisablingTheMetadataCapability() {
        notes("2025-03-10", 1);
        when(client.smartSearch(anyString(), anyString(), any()))
                .thenReturn(CompletableFuture.failedFuture(new ImmichApiException(503)));
        var result = search(SMART, 10, null);
        dates(result);
        result.then().body("sourceStatus.photos", equalTo("SMART_SEARCH_UNAVAILABLE"));
        capabilities().then().body("photos", equalTo(true)).body("photoTextSearch", equalTo(false));
    }

    @Test
    void addsOwnedPhotoEvidenceButKeepsUnfilteredDaysIfImmichFails() {
        notes("2025-03-10", 2);
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenReturn(done(metadata(false,
                asset("owned", OWNER, "2025-03-10T12:00:00Z"), asset("partner", PARTNER, "2025-03-09T12:00:00Z"),
                asset("boundary", OWNER, "2025-03-11T04:00:00Z"))));
        var result = search(Map.of(), 10, null);
        dates(result, "2025-03-10", "2025-03-09");
        result.then().body("days.counts.photos", equalTo(List.of(1, 0)))
                .body("days[0].evidence.find { it.kind == 'PHOTO' }.assetId", equalTo("owned"));
        configure();
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong()))
                .thenReturn(CompletableFuture.failedFuture(new ConnectException("Connection refused")));
        var failed = search(Map.of(), 10, null);
        dates(failed, "2025-03-10", "2025-03-09");
        failed.then().body("sourceStatus.photos", equalTo("UNAVAILABLE")).body("days[0].counts.photos", nullValue());
    }

    @Test
    void sparsePhotoEvidenceReadsOnlyNearbyDaysWithFourRequestsInFlight() throws Exception {
        noteDates("2025-03-19", "2025-02-17", "2024-01-01", "2023-01-01", "2022-01-01", "2021-01-01");
        var pending = new LinkedBlockingQueue<CompletableFuture<ImmichSearchResponse>>();
        var started = new ArrayList<CompletableFuture<ImmichSearchResponse>>();
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenAnswer(call -> {
            var future = new CompletableFuture<ImmichSearchResponse>().completeOnTimeout(metadata(false), 10, TimeUnit.SECONDS);
            pending.add(future);
            return future;
        });

        var search = CompletableFuture.supplyAsync(() -> search(Map.of(), 10, null));
        try {
            for (int i = 0; i < 4; i++) {
                var request = pending.poll(3, TimeUnit.SECONDS);
                assertThat(request).as("concurrent Immich cluster search %s", i + 1).isNotNull();
                started.add(request);
            }
            assertThat(pending.poll(200, TimeUnit.MILLISECONDS)).as("a fifth concurrent Immich request").isNull();
            started.forEach(request -> request.complete(metadata(false)));
            var fifth = pending.poll(3, TimeUnit.SECONDS);
            assertThat(fifth).isNotNull();
            fifth.complete(metadata(false));
            var page = search.get(5, TimeUnit.SECONDS);
            dates(page, "2025-03-19", "2025-02-17", "2024-01-01", "2023-01-01", "2022-01-01", "2021-01-01");
            page.then().body("days.counts.photos", equalTo(List.of(0, 0, 0, 0, 0, 0)));
        } finally {
            started.forEach(request -> request.complete(metadata(false)));
            pending.forEach(request -> request.complete(metadata(false)));
        }

        var requests = ArgumentCaptor.forClass(ImmichSearchRequest.class);
        verify(client, times(5)).searchAssetsAllPages(anyString(), anyString(), requests.capture(), anyLong());
        assertThat(requests.getAllValues())
                .extracting(request -> request.getTakenAfter() + "/" + request.getTakenBefore())
                .containsExactlyInAnyOrder(
                        "2025-02-17T05:00:00Z/2025-03-20T04:00:00Z",
                        "2024-01-01T05:00:00Z/2024-01-02T05:00:00Z",
                        "2023-01-01T05:00:00Z/2023-01-02T05:00:00Z",
                        "2022-01-01T05:00:00Z/2022-01-02T05:00:00Z",
                        "2021-01-01T05:00:00Z/2021-01-02T05:00:00Z");
    }

    @Test
    void aTruncatedEvidenceClusterLeavesOnlyItsOwnPhotoCountsUnknown() {
        noteDates("2025-08-01", "2025-07-25", "2024-02-01", "2021-01-01");
        when(client.searchAssetsAllPages(anyString(), anyString(), any(), anyLong())).thenAnswer(call -> {
            ImmichSearchRequest request = call.getArgument(2);
            return done(switch (request.getTakenAfter()) {
                case "2025-07-25T04:00:00Z" -> metadata(false);
                case "2024-02-01T05:00:00Z" -> metadata(true, asset("partial", OWNER, "2024-02-01T15:00:00Z"));
                case "2021-01-01T05:00:00Z" -> metadata(false, asset("known", OWNER, "2021-01-01T15:00:00Z"));
                default -> throw new AssertionError("Unexpected cluster span " + request.getTakenAfter());
            });
        });

        var page = search(Map.of(), 10, null);
        dates(page, "2025-08-01", "2025-07-25", "2024-02-01", "2021-01-01");
        page.then().body("sourceStatus.photos", equalTo("SOURCE_LIMIT")).body("retryCursor", nullValue())
                .body("days[0].counts.photos", equalTo(0)).body("days[1].counts.photos", equalTo(0))
                .body("days[2].counts.photos", nullValue()).body("days[3].counts.photos", equalTo(1))
                .body("days[2].evidence.find { it.kind == 'PHOTO' }", nullValue())
                .body("days[3].evidence.find { it.kind == 'PHOTO' }.assetId", equalTo("known"));
    }

    private void noteDates(String... dates) {
        QuarkusTransaction.joiningExisting().run(() -> {
            for (String date : dates) {
                seed.note(user, "Photo diary " + date, Instant.parse(date + "T15:00:00Z"), null, null);
            }
        });
    }

    private void configure() {
        var config = new UpdateImmichConfigRequest();
        config.setEnabled(true);
        config.setServerUrl("http://immich.test");
        config.setApiKey("photo-key");
        immich.updateUserImmichConfig(user.getId(), config);
    }

    private void notes(String newest, int number) {
        QuarkusTransaction.joiningExisting().run(() -> {
            for (int i = 0; i < number; i++) {
                var date = LocalDate.parse(newest).minusDays(i);
                seed.note(user, "Photo diary " + date, Instant.parse(date + "T15:00:00Z"), null, null);
            }
        });
    }

    private Response capabilities() {
        return given().auth().oauth2(token).get(PATH + "/capabilities").then().statusCode(200).extract().response();
    }

    private Response search(Map<String, ?> filters, int limit, String cursor) {
        var body = new HashMap<String, Object>(Map.of("query", filters, "limit", limit));
        if (cursor != null) {
            body.put("cursor", cursor);
        }
        return given().auth().oauth2(token).contentType(ContentType.JSON).body(body).post(PATH)
                .then().statusCode(200).extract().response();
    }

    private static void dates(Response response, String... dates) {
        assertThat(response.jsonPath().getList("days.date", String.class)).containsExactly(dates);
    }

    private static String cursor(Response response, String field) {
        String cursor = response.jsonPath().getString(field);
        assertThat(cursor).isNotBlank();
        return cursor;
    }

    private static ImmichAsset asset(String id, String owner, String date) {
        var asset = new ImmichAsset();
        asset.setId(id);
        asset.setOwnerId(owner);
        asset.setTakenAt(OffsetDateTime.parse(date));
        return asset;
    }

    private static ImmichSearchResponse metadata(boolean truncated, ImmichAsset... items) {
        var assets = new ImmichSearchResponse.ImmichSearchAssets();
        assets.setItems(List.of(items));
        var response = new ImmichSearchResponse();
        response.setAssets(assets);
        response.setTruncated(truncated);
        return response;
    }

    private static ImmichSmartSearchResponse smart(String nextPage, ImmichAsset... items) {
        return new ImmichSmartSearchResponse(new ImmichSmartSearchResponse.Assets(List.of(items), nextPage));
    }

    private static <T> CompletableFuture<T> done(T value) {
        return CompletableFuture.completedFuture(value);
    }
}
