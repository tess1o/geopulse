package org.github.tess1o.geopulse.gps.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.coverage.CoverageTestSupport;
import org.github.tess1o.geopulse.coverage.model.CoverageStatus;
import org.github.tess1o.geopulse.coverage.service.CoverageProcessingService;
import org.github.tess1o.geopulse.coverage.service.CoverageService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.user.service.UserService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;
import java.util.UUID;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.FEBRUARY;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.JANUARY;
import static org.github.tess1o.geopulse.coverage.CoverageTestSupport.MARCH;

/**
 * GPS point edits and deletions through the API with coverage on: the triggers mark the months the change affects,
 * the endpoint starts a run, and the run leaves coverage equal to a computation from the remaining points.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class GpsPointCoverageIntegrationTest {

    private static final String POINTS = "/api/v1/gps/points";
    private static final String PASSWORD = "password123";

    @Inject
    UserService userService;

    @Inject
    AuthenticationService authenticationService;

    @Inject
    CoverageService coverageService;

    @Inject
    CoverageProcessingService coverageProcessingService;

    @Inject
    EntityManager entityManager;

    @Inject
    CoverageTestSupport support;

    private UUID userId;
    private String token;

    @BeforeEach
    void setUp() {
        String email = TestIds.uniqueEmail("gps-coverage");
        userId = QuarkusTransaction.requiringNew().call(() ->
                userService.registerUser(email, PASSWORD, "GPS Coverage", "UTC").getId());
        token = authenticationService.authenticate(email, PASSWORD).getAccessToken();
        support.addWalks(userId);
        coverageService.setUserCoverageEnabled(userId, true);
        coverageProcessingService.processUserCoverage(userId);
        support.awaitDone(userId);
    }

    @Test
    void movingAPointRebuildsItsMonths() {
        Response response = authenticated()
                .body(Map.of("coordinates", Map.of("lat", 50.4612, "lng", 30.5301), "velocity", 0.0, "accuracy", 5.0))
                .when().put(POINTS + "/" + pointAt("2026-02-10T10:02:00Z"));

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getBoolean("coverageRebuildScheduled")).isTrue();
        support.awaitDone(userId);
        assertThat(support.dirtyMonths(userId)).isEmpty();
        support.assertMatchesReference(userId);
    }

    @Test
    void changingOnlyTheSpeedLeavesCoverageAsItIs() {
        long revision = coverageService.getCoverageStatus(userId).revision();

        Response response = authenticated()
                .body(Map.of("coordinates", Map.of("lat", CoverageTestSupport.START_LAT + 0.01,
                                "lng", CoverageTestSupport.START_LON), "velocity", 3.0, "accuracy", 5.0))
                .when().put(POINTS + "/" + pointAt("2026-02-10T10:00:00Z"));

        assertThat(response.statusCode()).isEqualTo(200);
        CoverageStatus status = support.awaitDone(userId);
        assertThat(status.revision()).as("nothing was rebuilt").isEqualTo(revision);
        support.assertMatchesReference(userId);
    }

    @Test
    void bulkEditsAndBulkDeletesRebuildTheirMonths() {
        Response edited = authenticated()
                .body(Map.of("edits", List.of(
                        Map.of("id", pointAt("2026-01-10T10:01:00Z"),
                                "coordinates", Map.of("lat", 50.4401, "lng", 30.5250)),
                        Map.of("id", pointAt("2026-01-10T10:01:20Z"),
                                "coordinates", Map.of("lat", 50.4402, "lng", 30.5252)))))
                .when().put(POINTS + "/bulk");
        assertThat(edited.statusCode()).isEqualTo(200);

        Response deleted = authenticated()
                .body(Map.of("gpsPointIds", List.of(pointAt("2026-03-10T10:00:00Z"), pointAt("2026-03-10T10:00:20Z"))))
                .when().post(POINTS + "/bulk");
        assertThat(deleted.statusCode()).isEqualTo(200);
        assertThat(deleted.jsonPath().getBoolean("coverageRebuildScheduled")).isTrue();

        support.awaitDone(userId);
        assertThat(support.dirtyMonths(userId)).isEmpty();
        support.assertMatchesReference(userId);
    }

    @Test
    void deletingAllGpsDataEmptiesCoverage() {
        assertThat(authenticated().when().delete(POINTS).statusCode()).isEqualTo(204);

        CoverageStatus status = support.awaitDone(userId);
        assertThat(status.hasCells()).isFalse();
        assertThat(support.monthsWithTiles(userId)).isEmpty();
        assertThat(coverageService.getCoverageSummary(userId, 20).totalCells()).isZero();
    }

    @Test
    void deletingAPointWhileCoverageIsOffIsRebuiltWhenItIsTurnedOn() {
        coverageService.setUserCoverageEnabled(userId, false);

        Response response = authenticated().when().delete(POINTS + "/" + pointAt("2026-01-10T10:00:00Z"));

        assertThat(response.statusCode()).isEqualTo(200);
        assertThat(response.jsonPath().getBoolean("coverageRebuildScheduled")).isFalse();
        assertThat(support.dirtyMonths(userId)).containsExactly(JANUARY, FEBRUARY);
        assertThat(support.dirtyMonths(userId)).doesNotContain(MARCH);

        Response enabled = authenticated().body(Map.of("enabled", true)).when().put("/api/v1/coverage/settings");
        assertThat(enabled.statusCode()).isEqualTo(200);
        support.awaitDone(userId);
        support.assertMatchesReference(userId);
    }

    private long pointAt(String timestamp) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery(
                        "SELECT id FROM gps_points WHERE user_id = :userId AND timestamp = CAST(:ts AS timestamptz)")
                .setParameter("userId", userId)
                .setParameter("ts", timestamp)
                .getSingleResult()).longValue());
    }

    private RequestSpecification authenticated() {
        return given()
                .contentType(ContentType.JSON)
                .header("Authorization", "Bearer " + token);
    }
}
