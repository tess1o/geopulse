package org.github.tess1o.geopulse.geocoding.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.AdminTestUsers;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestActor;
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
 * Shared provider results are cached for everyone, but a user may only see the ones their own stays or corrections
 * point at: the request coordinates of any other shared row are where some other user stayed.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class GeocodingCrossUserAccessIntegrationTest {
    private static final String GEOCODING = "/api/v1/geocoding/";

    @Inject EntityManager em;
    @Inject UserService users;
    @Inject AuthenticationService authentication;

    private TestActor owner;
    private TestActor stranger;
    private String token;
    private long place;

    @BeforeEach
    void setUp() {
        owner = QuarkusTransaction.requiringNew().call(() ->
                AdminTestUsers.createRegularUser(users, authentication, "geocoding-owner"));
        stranger = QuarkusTransaction.requiringNew().call(() ->
                AdminTestUsers.createRegularUser(users, authentication, "geocoding-stranger"));
        token = UUID.randomUUID().toString();
        place = QuarkusTransaction.requiringNew().call(() -> {
            long id = location(null, "Hidden street " + token);
            stay(owner.userId(), id);
            return id;
        });
    }

    @Test
    void ownerSeesTheSharedRowItsStayUses() {
        authenticated(owner).get(GEOCODING + place).then().statusCode(200);
        authenticated(owner).get("/api/v1/places/geocoding/" + place).then().statusCode(200);
        assertThat(searchedGeocodingIds(owner)).contains(place);
    }

    @Test
    void strangerCannotReadAnotherUsersSharedRow() {
        assertProblemEnvelope(authenticated(stranger).get(GEOCODING + place), 404, "GEOCODING_RESULT_NOT_FOUND");
        assertProblemEnvelope(authenticated(stranger).get("/api/v1/places/geocoding/" + place), 404, "PLACE_NOT_FOUND");
    }

    @Test
    void strangerDoesNotFindAnotherUsersSharedRowInSearch() {
        assertThat(searchedGeocodingIds(stranger)).doesNotContain(place);
    }

    @Test
    void strangerCannotCopyAnotherUsersSharedRowByEditingIt() {
        assertProblemEnvelope(authenticated(stranger).body(Map.of("displayName", "Mine")).put(GEOCODING + place),
                404, "GEOCODING_RESULT_NOT_FOUND");
        assertProblemEnvelope(authenticated(stranger)
                        .body(Map.of("geocodingIds", List.of(place), "updateCity", true, "city", "Mine"))
                        .patch(GEOCODING + "bulk-update"),
                400, "INVALID_GEOCODING_REQUEST");
        assertThat(copiesOwnedBy(stranger.userId())).isZero();
    }

    @Test
    void strangerCannotReconcileAnotherUsersSharedRow() {
        assertProblemEnvelope(authenticated(stranger).body(Map.of("providerName", "Nominatim"))
                .post(GEOCODING + place + "/reconciliation-candidates"), 404, "GEOCODING_RESULT_NOT_FOUND");
        assertProblemEnvelope(authenticated(stranger)
                        .body(Map.of("previewId", UUID.randomUUID().toString(), "candidateId", 0))
                        .post(GEOCODING + place + "/reconciliation-selection"),
                404, "GEOCODING_RESULT_NOT_FOUND");
        var result = authenticated(stranger)
                .body(Map.of("providerName", "NoSuchProvider", "geocodingIds", List.of(place)))
                .post(GEOCODING + "reconcile/single").then().statusCode(200).extract().jsonPath();
        assertThat(result.getInt("failedUpdates")).isEqualTo(1);
        assertThat(result.getString("errors[0].errorMessage")).isEqualTo("Geocoding result not found");
        assertThat(copiesOwnedBy(stranger.userId())).isZero();
    }

    @Test
    void anotherUsersCopyIsNotFoundRatherThanForbidden() {
        long copy = QuarkusTransaction.requiringNew().call(() -> location(owner.userId(), "Owner copy " + token));
        assertProblemEnvelope(authenticated(stranger).get(GEOCODING + copy), 404, "GEOCODING_RESULT_NOT_FOUND");
    }

    @Test
    void sharedRowIsVisibleToEveryUserWhoseCorrectionPointsAtIt() {
        long corrected = QuarkusTransaction.requiringNew().call(() -> {
            long id = location(null, "Corrected place " + token);
            correction(stranger.userId(), "{\"startGeocodingId\":" + id + "}");
            return id;
        });
        authenticated(stranger).get(GEOCODING + corrected).then().statusCode(200);
        authenticated(owner).get(GEOCODING + corrected).then().statusCode(404);
    }

    private List<Long> searchedGeocodingIds(TestActor actor) {
        return authenticated(actor).queryParam("q", token).get("/api/v1/location-analytics/search")
                .then().statusCode(200).extract().jsonPath()
                .getList("findAll { it.category == 'geocoding' }.id", Long.class);
    }

    private long location(UUID owner, String name) {
        long id = ((Number) em.createNativeQuery("SELECT nextval('reverse_geocoding_location_seq')").getSingleResult()).longValue();
        em.createNativeQuery("""
                INSERT INTO reverse_geocoding_location
                  (id,user_id,request_coordinates,display_name,provider_name,created_at,last_accessed_at)
                VALUES (:id,:owner,ST_SetSRID(ST_MakePoint(:lon,40),4326),:name,'Test',now(),now())
                """).setParameter("id", id).setParameter("owner", owner).setParameter("name", name)
                .setParameter("lon", id / 1000000.0).executeUpdate();
        return id;
    }

    private void stay(UUID user, long geocodingId) {
        em.createNativeQuery("""
                INSERT INTO timeline_stays (user_id,timestamp,stay_duration,location,location_name,
                    geocoding_id,created_at,last_updated,location_source)
                VALUES (:user,now() - interval '1 day',3600,ST_SetSRID(ST_MakePoint(20,40),4326),'Stay',:place,
                    now(),now(),'GEOCODING')
                """).setParameter("user", user).setParameter("place", geocodingId).executeUpdate();
    }

    private void correction(UUID user, String payload) {
        em.createNativeQuery("""
                INSERT INTO timeline_edits (user_id,group_id,seq,kind,anchor_start,anchor_end,affected_from,affected_to,
                    payload,status)
                VALUES (:user,:group,1,'FORCE_TRIP',now(),now()+interval '1 hour',now(),now()+interval '1 hour',
                    CAST(:payload AS jsonb),'REVERTED')
                """).setParameter("user", user).setParameter("group", UUID.randomUUID())
                .setParameter("payload", payload).executeUpdate();
    }

    private long copiesOwnedBy(UUID user) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) em.createNativeQuery(
                        "SELECT count(*) FROM reverse_geocoding_location WHERE user_id = :user")
                .setParameter("user", user).getSingleResult()).longValue());
    }

    private static RequestSpecification authenticated(TestActor actor) {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + actor.accessToken());
    }
}
