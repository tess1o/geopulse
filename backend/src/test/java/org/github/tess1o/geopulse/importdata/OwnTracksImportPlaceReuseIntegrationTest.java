package org.github.tess1o.geopulse.importdata;

import com.fasterxml.jackson.databind.ObjectMapper;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.TestProfile;
import io.restassured.http.ContentType;
import io.smallrye.mutiny.Uni;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.geocoding.model.common.SimpleFormattableResult;
import org.github.tess1o.geopulse.importdata.service.ImportJobService;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.ImportSchedulerEnabledTestProfile;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestCoordinates;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.Test;
import org.locationtech.jts.geom.Point;

import java.time.Duration;
import java.time.Instant;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.UUID;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.hamcrest.Matchers.equalTo;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.argThat;
import static org.mockito.Mockito.clearInvocations;
import static org.mockito.Mockito.doAnswer;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.verifyNoInteractions;

@QuarkusTest
@TestProfile(ImportSchedulerEnabledTestProfile.class)
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class OwnTracksImportPlaceReuseIntegrationTest {
    private static final String IMPORTS = "/api/v1/imports";
    private static final String TIMELINE_JOBS = "/api/v1/timeline/jobs";
    private static final String HOME = "OwnTracks import place reuse home";
    private static final String OFFICE = "OwnTracks import place reuse office";

    @Inject TestUserFactory users;
    @Inject ImportJobService importJobs;
    @Inject ObjectMapper mapper;
    @Inject EntityManager entityManager;

    @Test
    void repeatedHomeVisitsShareOnePlaceAsSoonAsImportCompletes() throws Exception {
        var user = users.createAuthenticatedUser("owntracks-place-reuse");
        var coordinates = TestCoordinates.newScope();
        Point home = coordinates.point(77.45, 12.91);
        Point office = coordinates.point(77.47, 12.91);
        double midpoint = (home.getX() + office.getX()) / 2;
        var provider = GeocodingTestMocks.install();
        doAnswer(call -> {
            Point request = call.getArgument(0);
            boolean atHome = request.getX() < midpoint;
            return Uni.createFrom().item(SimpleFormattableResult.builder()
                    .requestCoordinates(request).resultCoordinates(atHome ? home : office)
                    .formattedDisplayName(atHome ? HOME : OFFICE).providerName("test-provider").build());
        }).when(provider).reverseGeocode(any(Point.class));

        List<Point> visits = List.of(home, office, coordinates.point(77.45004, 12.91), office,
                coordinates.point(77.44996, 12.91), office);
        String importId = given().auth().oauth2(user.accessToken())
                .multiPart("file", "visits.json", ownTracksHistory(visits), "application/json")
                .multiPart("format", "owntracks")
                .when().post(IMPORTS)
                .then().statusCode(200).extract().path("importJobId");
        importJobs.processImportJobs();
        given().auth().oauth2(user.accessToken()).when().get(IMPORTS + "/" + importId)
                .then().statusCode(200).body("status", equalTo("completed"));

        List<Long> importedIds = homeVisitIds(user.userId());
        assertThat(importedIds).as("imported home stays").hasSize(3).doesNotContainNull();
        assertThat(importedIds).as("imported home stay IDs").containsOnly(importedIds.getFirst());
        assertThat(homeOriginalCount()).isEqualTo(1);
        verify(provider).reverseGeocode(argThat(point -> point.getX() < midpoint));
        clearInvocations(provider);

        String rebuildId = given().auth().oauth2(user.accessToken()).contentType(ContentType.JSON).when().post(TIMELINE_JOBS)
                .then().statusCode(200).extract().path("jobId");
        assertThat(awaitRebuildStatus(user.accessToken(), rebuildId)).isEqualTo("COMPLETED");
        assertThat(homeVisitIds(user.userId())).containsExactlyElementsOf(importedIds);
        assertThat(homeOriginalCount()).isEqualTo(1);
        verifyNoInteractions(provider);
    }

    private String awaitRebuildStatus(String token, String jobId) throws InterruptedException {
        Instant deadline = Instant.now().plusSeconds(30);
        String status;
        do {
            status = given().auth().oauth2(token).when().get(TIMELINE_JOBS + "/" + jobId)
                    .then().statusCode(200).extract().path("status");
            if ("COMPLETED".equals(status) || "FAILED".equals(status)) {
                return status;
            }
            Thread.sleep(50);
        } while (Instant.now().isBefore(deadline));
        return status;
    }

    private byte[] ownTracksHistory(List<Point> visits) throws Exception {
        List<Map<String, Object>> points = new ArrayList<>();
        Instant start = Instant.parse("2026-01-05T00:00:00Z");
        for (Point visit : visits) {
            for (int minutes = 0; minutes < 120; minutes += 5) {
                points.add(Map.of("_type", "location", "lon", visit.getX(), "lat", visit.getY(), "acc", 5,
                        "tst", start.plusSeconds(minutes * 60L).getEpochSecond()));
            }
            start = start.plus(Duration.ofHours(2));
        }
        return mapper.writeValueAsBytes(points);
    }

    private List<Long> homeVisitIds(UUID userId) {
        return QuarkusTransaction.requiringNew().call(() -> entityManager.createQuery("""
                SELECT s.geocodingLocation.id FROM TimelineStayEntity s
                WHERE s.user.id = :user AND s.locationName = :name ORDER BY s.timestamp
                """, Long.class).setParameter("user", userId).setParameter("name", HOME).getResultList());
    }

    private long homeOriginalCount() {
        return QuarkusTransaction.requiringNew().call(() -> entityManager.createQuery("""
                SELECT COUNT(g) FROM ReverseGeocodingLocationEntity g
                WHERE g.user IS NULL AND g.displayName = :name
                """, Long.class).setParameter("name", HOME).getSingleResult());
    }
}
