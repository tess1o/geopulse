package org.github.tess1o.geopulse.coverage.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.coverage.CoverageTestSupport;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.github.tess1o.geopulse.user.service.UserService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;
import java.util.UUID;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;

/**
 * HTTP contract for {@code /api/v1/coverage}.
 *
 * <p>Ordering matters and is asserted as such: {@code COVERAGE_DISABLED} is checked <em>before</em>
 * bounding-box and grid validation, so the 403 hides the 400s until coverage is switched on. The
 * user flag is flipped directly through the repository — going via
 * {@code PUT /coverage/settings {"enabled": true}} would kick off an asynchronous full
 * recalculculation that outlives the request.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class CoverageContractTest {

    private static final String COVERAGE = "/api/v1/coverage";
    private static final String PASSWORD = "password123";
    private static final String VALID_BBOX = "-74.1,40.6,-73.9,40.8";

    @Inject UserService userService;
    @Inject AuthenticationService authenticationService;
    @Inject UserRepository userRepository;
    @Inject EntityManager entityManager;
    @Inject CoverageTestSupport support;

    private UUID ownerId;
    private String ownerToken;

    @BeforeEach
    @Transactional
    void setUp() {
        String email = TestIds.uniqueEmail("coverage-owner");
        UserEntity owner = userService.registerUser(email, PASSWORD, "Coverage Owner", "UTC");
        ownerId = owner.getId();
        ownerToken = authenticationService.authenticate(email, PASSWORD).getAccessToken();
    }

    @Test
    void statusIsReadableWhileDisabledAndSettingsTogglesIt() {
        Response status = authenticated(ownerToken).when().get(COVERAGE + "/status");
        assertThat(status.statusCode()).isEqualTo(200);
        assertThat(status.jsonPath().getBoolean("userEnabled")).isFalse();

        // enabled=false performs no background processing, unlike enabling.
        Response toggled = authenticated(ownerToken)
                .body(Map.of("enabled", false))
                .when().put(COVERAGE + "/settings");
        assertThat(toggled.statusCode()).isEqualTo(200);
        assertThat(toggled.jsonPath().getBoolean("userEnabled")).isFalse();
    }

    @Test
    void settingsRequiresAnExplicitEnabledFlag() {
        assertProblemEnvelope(authenticated(ownerToken)
                        .body(Map.of())
                        .when().put(COVERAGE + "/settings"),
                400, "COVERAGE_ENABLED_REQUIRED");
        // A value Jackson cannot coerce to Boolean fails during deserialization, i.e. before bean
        // validation, so it carries the generic framework code rather than VALIDATION_FAILED.
        assertProblemEnvelope(authenticated(ownerToken)
                        .body(Map.of("enabled", "not-a-boolean"))
                        .when().put(COVERAGE + "/settings"),
                400, "BAD_REQUEST");
    }

    @Test
    void everythingIsForbiddenWhileCoverageIsDisabled() {
        assertProblemEnvelope(authenticated(ownerToken).when().post(COVERAGE + "/recalculations"),
                403, "COVERAGE_DISABLED");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("bbox", VALID_BBOX)
                        .when().get(COVERAGE + "/cells"),
                403, "COVERAGE_DISABLED");
        assertProblemEnvelope(authenticated(ownerToken).when().get(COVERAGE + "/summary"),
                403, "COVERAGE_DISABLED");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("grid", 1000)
                        .when().get(COVERAGE + "/tiles/12/1206/1540"),
                403, "COVERAGE_DISABLED");
    }

    /** Tile 12/1206/1540 holds cells x -8239..-8229 and y 4960..4970 of the 1000 m grid around (-74.0, 40.7). */
    @Test
    void tilesHoldEveryCellThatIntersectsThem() {
        enableCoverage();
        // Tiles of 64 x 64 cells, as in cellsAreIndexTriplesInIndexOrderAndReportTruncation. Cell (-8229, 4968),
        // index 27 * 64 + 40, crosses into the tile to the east; (-8219, 4968), index 37 * 64 + 40, is in that tile only.
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count) " +
                                "VALUES (:userId, 1000, -129, 77, '{1192,1193,1256,1768,2408}', '{3,1,7,2,5}'), " +
                                "       (:userId, 1000, 0, 0, '{0}', '{9}'), " +
                                "       (:userId, 50, -2575, 1552, '{3043}', '{2}')")
                .setParameter("userId", ownerId)
                .executeUpdate());

        Response tile = authenticated(ownerToken).queryParam("grid", 1000)
                .when().get(COVERAGE + "/tiles/12/1206/1540");
        assertThat(tile.statusCode()).isEqualTo(200);
        assertThat(tile.jsonPath().getInt("gridMeters")).isEqualTo(1000);
        assertThat(tile.jsonPath().getList("cells")).containsExactly(
                List.of(-8238, 4968, 3), List.of(-8238, 4969, 1), List.of(-8237, 4968, 7),
                List.of(-8229, 4968, 2));

        Response east = authenticated(ownerToken).queryParam("grid", 1000)
                .when().get(COVERAGE + "/tiles/12/1207/1540");
        assertThat(east.jsonPath().getList("cells")).containsExactly(
                List.of(-8229, 4968, 2), List.of(-8219, 4968, 5));
    }

    @Test
    void tilesRejectUnknownTilesAndGridsTooFineForTheZoom() {
        enableCoverage();

        assertProblemEnvelope(authenticated(ownerToken).when().get(COVERAGE + "/tiles/12/1206/1540"),
                400, "UNSUPPORTED_COVERAGE_GRID");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("grid", 30)
                        .when().get(COVERAGE + "/tiles/12/1206/1540"),
                400, "UNSUPPORTED_COVERAGE_GRID");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("grid", 20)
                        .when().get(COVERAGE + "/tiles/11/603/770"),
                400, "INVALID_COVERAGE_TILE");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("grid", 1000)
                        .when().get(COVERAGE + "/tiles/12/4096/0"),
                400, "INVALID_COVERAGE_TILE");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("grid", 1000)
                        .when().get(COVERAGE + "/tiles/25/0/0"),
                400, "INVALID_COVERAGE_TILE");
        assertThat(authenticated(ownerToken).queryParam("grid", 40000)
                .when().get(COVERAGE + "/tiles/0/0/0").statusCode())
                .as("the coarsest grid fits the whole world")
                .isEqualTo(200);
    }

    @Test
    void enabledCoverageServesCellsAndSummary() {
        enableCoverage();

        Response cells = authenticated(ownerToken).queryParam("bbox", VALID_BBOX).when().get(COVERAGE + "/cells");
        assertThat(cells.statusCode()).isEqualTo(200);
        assertThat(cells.jsonPath().getInt("gridMeters")).isEqualTo(50);
        assertThat(cells.jsonPath().getBoolean("truncated")).isFalse();
        assertThat(cells.jsonPath().getList("cells")).isEmpty();

        Response summary = authenticated(ownerToken).when().get(COVERAGE + "/summary");
        assertThat(summary.statusCode()).isEqualTo(200);

        // parseBbox normalises swapped corners with min/max, so an inverted box is legal.
        Response swapped = authenticated(ownerToken)
                .queryParam("bbox", "-73.9,40.8,-74.1,40.6")
                .when().get(COVERAGE + "/cells");
        assertThat(swapped.statusCode())
                .as("swapped corners are normalised, not rejected")
                .isEqualTo(200);
    }

    /** Cells are Web Mercator cell indexes; (-74.0, 40.7) is x -8237.6 km, y 4968.2 km. */
    @Test
    void cellsAreIndexTriplesInIndexOrderAndReportTruncation() {
        enableCoverage();
        // Tiles of 64 x 64 cells: cell (-8237, 4968) is tile (-129, 77), index 19 * 64 + 40.
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "INSERT INTO coverage_tiles (user_id, grid_m, tile_x, tile_y, cell_idx, cell_count) " +
                                "VALUES (:userId, 1000, -129, 77, '{1192,1193,1256}', '{3,1,7}'), " +
                                "       (:userId, 1000, 0, 0, '{0}', '{9}'), " +
                                "       (:userId, 50, -2575, 1552, '{3043}', '{2}')")
                .setParameter("userId", ownerId)
                .executeUpdate());

        Response all = authenticated(ownerToken)
                .queryParam("bbox", VALID_BBOX).queryParam("grid", 1000)
                .when().get(COVERAGE + "/cells");
        assertThat(all.statusCode()).isEqualTo(200);
        assertThat(all.jsonPath().getInt("gridMeters")).isEqualTo(1000);
        assertThat(all.jsonPath().getBoolean("truncated")).isFalse();
        assertThat(all.jsonPath().getList("cells")).containsExactly(
                List.of(-8238, 4968, 3), List.of(-8238, 4969, 1), List.of(-8237, 4968, 7));

        Response limited = authenticated(ownerToken)
                .queryParam("bbox", VALID_BBOX).queryParam("grid", 1000).queryParam("limit", 2)
                .when().get(COVERAGE + "/cells");
        assertThat(limited.jsonPath().getBoolean("truncated")).isTrue();
        assertThat(limited.jsonPath().getList("cells")).containsExactly(
                List.of(-8238, 4968, 3), List.of(-8238, 4969, 1));

        Response exact = authenticated(ownerToken)
                .queryParam("bbox", VALID_BBOX).queryParam("grid", 1000).queryParam("limit", 3)
                .when().get(COVERAGE + "/cells");
        assertThat(exact.jsonPath().getBoolean("truncated")).isFalse();
        assertThat(exact.jsonPath().getList("cells")).hasSize(3);
    }

    @Test
    void summaryIsUnavailableWhileCoverageIsRebuilt() {
        enableCoverage();
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "INSERT INTO coverage_state (user_id, tracking, rollup_rebuild_needed, revision) " +
                                "VALUES (:userId, true, true, 3)")
                .setParameter("userId", ownerId)
                .executeUpdate());

        assertProblemEnvelope(authenticated(ownerToken).when().get(COVERAGE + "/summary"),
                409, "COVERAGE_REBUILDING");
        Response status = authenticated(ownerToken).when().get(COVERAGE + "/status");
        assertThat(status.jsonPath().getBoolean("rebuilding")).isTrue();
        assertThat(status.jsonPath().getLong("revision")).isEqualTo(3);
        assertThat(status.jsonPath().getString("progress.phase")).isEqualTo("UPDATING_MAP");
        assertThat(authenticated(ownerToken).queryParam("bbox", VALID_BBOX).when().get(COVERAGE + "/cells")
                .statusCode()).as("the map keeps showing the previous coverage").isEqualTo(200);
    }

    @Test
    void summaryIsUnavailableWhileARequestedFullBuildWaitsToStart() {
        enableCoverage();
        QuarkusTransaction.requiringNew().run(() -> entityManager.createNativeQuery(
                        "INSERT INTO coverage_state (user_id, tracking, full_build_requested) VALUES (:userId, true, true)")
                .setParameter("userId", ownerId)
                .executeUpdate());

        assertProblemEnvelope(authenticated(ownerToken).when().get(COVERAGE + "/summary"),
                409, "COVERAGE_REBUILDING");
        Response status = authenticated(ownerToken).when().get(COVERAGE + "/status");
        assertThat(status.jsonPath().getString("progress.phase")).isEqualTo("PLANNING");
        assertThat(status.jsonPath().getBoolean("processing")).isFalse();
    }

    /** The whole flow the Coverage page drives: turn on, follow the status until done, recalculate, read the area. */
    @Test
    void enablingAndRecalculatingRunInTheBackgroundUntilTheStatusIsIdle() {
        support.addWalks(ownerId);

        Response enabled = authenticated(ownerToken).body(Map.of("enabled", true)).when().put(COVERAGE + "/settings");
        assertThat(enabled.statusCode()).isEqualTo(200);
        assertThat(enabled.jsonPath().getBoolean("userEnabled")).isTrue();
        support.awaitDone(ownerId);

        Response done = authenticated(ownerToken).when().get(COVERAGE + "/status");
        assertThat(done.jsonPath().getBoolean("processing")).isFalse();
        assertThat(done.jsonPath().getBoolean("rebuilding")).isFalse();
        assertThat(done.jsonPath().getBoolean("hasCells")).isTrue();
        assertThat((Object) done.jsonPath().get("progress")).isNull();
        assertThat((Object) done.jsonPath().get("lastFailure")).isNull();
        assertThat((Object) done.jsonPath().get("processingStartedAt")).isNull();
        Response summary = authenticated(ownerToken).queryParam("grid", 20).when().get(COVERAGE + "/summary");
        assertThat(summary.statusCode()).isEqualTo(200);
        long cells = summary.jsonPath().getLong("totalCells");
        assertThat(cells).isPositive();

        Response recalculation = authenticated(ownerToken).body("{}").when().post(COVERAGE + "/recalculations");
        assertThat(recalculation.statusCode()).isEqualTo(200);
        support.awaitDone(ownerId);
        assertThat(authenticated(ownerToken).queryParam("grid", 20).when().get(COVERAGE + "/summary")
                .jsonPath().getLong("totalCells")).isEqualTo(cells);
        support.assertMatchesReference(ownerId);
    }

    @Test
    void aFailedBuildIsReportedInTheStatusAndTurningCoverageOnAgainRetriesIt() {
        support.addWalks(ownerId);
        try (CoverageTestSupport.Fault ignored = support.failInserts("coverage_tile_months", ownerId,
                "NEW.month = DATE '2026-02-01'")) {
            assertThat(authenticated(ownerToken).body(Map.of("enabled", true)).when().put(COVERAGE + "/settings")
                    .statusCode()).isEqualTo(200);
            support.awaitSettled(ownerId);
        }

        Response failed = authenticated(ownerToken).when().get(COVERAGE + "/status");
        assertThat(failed.jsonPath().getBoolean("processing")).isFalse();
        assertThat(failed.jsonPath().getString("lastFailure.phase")).isEqualTo("REBUILDING");
        assertThat(failed.jsonPath().getString("lastFailure.month")).isEqualTo("2026-02-01");
        assertThat(failed.jsonPath().getString("lastFailure.failedAt")).isNotBlank();
        assertThat(failed.jsonPath().getString("progress.phase")).isEqualTo("REBUILDING");
        assertThat(failed.jsonPath().getInt("progress.monthsRemaining")).isEqualTo(2);

        Response retried = authenticated(ownerToken).body(Map.of("enabled", true)).when().put(COVERAGE + "/settings");
        assertThat(retried.statusCode()).isEqualTo(200);
        support.awaitDone(ownerId);
        assertThat((Object) authenticated(ownerToken).when().get(COVERAGE + "/status").jsonPath().get("lastFailure"))
                .isNull();
        support.assertMatchesReference(ownerId);
    }

    @Test
    void boundingBoxAndGridValidationUseExactCodes() {
        enableCoverage();

        assertProblemEnvelope(authenticated(ownerToken).when().get(COVERAGE + "/cells"),
                400, "INVALID_BOUNDING_BOX");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("bbox", "-74.1,40.6,-73.9")
                        .when().get(COVERAGE + "/cells"),
                400, "INVALID_BOUNDING_BOX");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("bbox", "-74.1,40.6,-73.9,nope")
                        .when().get(COVERAGE + "/cells"),
                400, "INVALID_BOUNDING_BOX");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("bbox", "-181,40.6,-73.9,40.8")
                        .when().get(COVERAGE + "/cells"),
                400, "INVALID_BOUNDING_BOX");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("bbox", VALID_BBOX).queryParam("grid", 999)
                        .when().get(COVERAGE + "/cells"),
                400, "UNSUPPORTED_COVERAGE_GRID");
        assertProblemEnvelope(authenticated(ownerToken).queryParam("grid", 999)
                        .when().get(COVERAGE + "/summary"),
                400, "UNSUPPORTED_COVERAGE_GRID");
    }

    /**
     * {@code limit} carries {@code @Min(1)}, so bean validation rejects {@code 0} before the method
     * body runs. The resource's own {@code INVALID_LIMIT} branch is therefore unreachable over HTTP —
     * this pins the code a client actually receives.
     */
    @Test
    void nonPositiveLimitIsAValidationFailureNotTheDomainCode() {
        enableCoverage();

        assertProblemEnvelope(authenticated(ownerToken)
                        .queryParam("bbox", VALID_BBOX)
                        .queryParam("limit", 0)
                        .when().get(COVERAGE + "/cells"),
                400, "VALIDATION_FAILED");
    }

    /** Flipped directly to avoid the asynchronous full recalculation the settings endpoint triggers. */
    private void enableCoverage() {
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity user = userRepository.findById(ownerId);
            user.setCoverageEnabled(true);
        });
    }

    private static RequestSpecification authenticated(String token) {
        return given()
                .contentType(ContentType.JSON)
                .header("Authorization", "Bearer " + token);
    }
}
