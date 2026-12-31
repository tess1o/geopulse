package org.github.tess1o.geopulse.geocoding.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.quarkus.test.junit.QuarkusMock;
import io.restassured.http.ContentType;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.auth.service.DemoModeService;
import io.quarkus.security.identity.SecurityIdentity;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.AdminTestUsers;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.user.service.UserService;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditKind;
import org.github.tess1o.geopulse.streaming.edits.TimelineEditService;
import org.github.tess1o.geopulse.streaming.edits.payload.SetPlacePayload;
import org.github.tess1o.geopulse.streaming.model.dto.TimelineEditRequest;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.ArrayList;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;
import static org.mockito.Mockito.*;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class AdminGeocodingCacheResourceIntegrationTest {
    private static final String UNUSED = "/api/v1/admin/geocoding/cache/unused";

    @Inject EntityManager em;
    @Inject UserService users;
    @Inject AuthenticationService authentication;
    @Inject TimelineEditService corrections;
    private TestActor admin;

    @BeforeEach
    void setUp() {
        admin = QuarkusTransaction.requiringNew().call(() ->
                AdminTestUsers.createAdmin(users, authentication, "cache-purge-admin"));
    }

    /** A rebuild may have looked it up and be about to save the stay that refers to it. */
    @Test
    void keepsAddressesThatWereJustLookedUp() {
        long fresh = QuarkusTransaction.requiringNew().call(() -> {
            long id = location(null);
            em.createNativeQuery("UPDATE reverse_geocoding_location SET last_accessed_at = now() WHERE id = :id").setParameter("id", id).executeUpdate();
            return id;
        });

        authenticated(admin).delete(UNUSED).then().statusCode(200);

        assertThat(QuarkusTransaction.requiringNew().call(() -> exists(fresh))).isTrue();
    }

    @Test
    void purgesOnlySharedRowsWithoutAnyStayOrCorrectionReference() {
        long baseline = authenticated(admin).get(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count");
        List<Long> protectedIds = new ArrayList<>();
        long unused = QuarkusTransaction.requiringNew().call(() -> {
            protectedIds.add(location(admin.userId()));
            long stayPlace = location(null);
            protectedIds.add(stayPlace);
            em.createNativeQuery("""
                    INSERT INTO timeline_stays (user_id,timestamp,stay_duration,location,location_name,
                        geocoding_id,created_at,last_updated,location_source)
                    VALUES (:user,now(),3600,ST_SetSRID(ST_MakePoint(20,40),4326),'Stay',:place,now(),now(),'GEOCODING')
                    """).setParameter("user", admin.userId()).setParameter("place", stayPlace).executeUpdate();
            long columnPlace = location(null);
            protectedIds.add(columnPlace);
            correction(columnPlace, "{}", null, 1);
            int seq = 2;
            for (String key : List.of("geocodingId", "startGeocodingId", "endGeocodingId", "rightGeocodingId")) {
                long place = location(null);
                protectedIds.add(place);
                correction(null, "{\"" + key + "\":" + place + "}", null, seq++);
            }
            long beforePlace = location(null);
            protectedIds.add(beforePlace);
            correction(null, "{}", "{\"geocodingId\":" + beforePlace + "}", seq);
            return location(null);
        });

        long count = authenticated(admin).get(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count");
        assertThat(count).isEqualTo(baseline + 1);
        assertThat(authenticated(admin).delete(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count"))
                .isEqualTo(count);
        QuarkusTransaction.requiringNew().run(() -> {
            assertThat(exists(unused)).isFalse();
            protectedIds.forEach(id -> assertThat(exists(id)).as("protected row %s", id).isTrue());
            assertThat(((Number) em.createNativeQuery("SELECT count(*) FROM timeline_edits WHERE user_id = :user AND place_geocoding_id IS NOT NULL")
                    .setParameter("user", admin.userId()).getSingleResult()).longValue()).isEqualTo(1);
            assertThat(((Number) em.createNativeQuery("SELECT count(*) FROM audit_log WHERE action_type = 'GEOCODING_CACHE_PURGED' AND admin_user_id = :user")
                    .setParameter("user", admin.userId()).getSingleResult()).longValue()).isEqualTo(1);
        });
        assertThat(authenticated(admin).get(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count")).isZero();
    }

    @Test
    void plainUserCannotCountOrPurge() {
        TestActor user = QuarkusTransaction.requiringNew().call(() ->
                AdminTestUsers.createRegularUser(users, authentication, "cache-purge-user"));
        assertProblemEnvelope(authenticated(user).get(UNUSED), 403, "ACCESS_DENIED");
        assertProblemEnvelope(authenticated(user).delete(UNUSED), 403, "ACCESS_DENIED");
    }

    @Test
    void purgesMoreThanOneBatchAndReportsTheTotal() {
        long baseline = authenticated(admin).get(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count");
        QuarkusTransaction.requiringNew().run(() -> em.createNativeQuery("""
                WITH ids AS (SELECT nextval('reverse_geocoding_location_seq') AS id FROM generate_series(1,1005))
                INSERT INTO reverse_geocoding_location
                    (id,request_coordinates,display_name,provider_name,created_at,last_accessed_at)
                SELECT id,ST_SetSRID(ST_MakePoint(id / 1000000.0,40),4326),'Unused','Test',now(),now() - interval '2 days' FROM ids
                """).executeUpdate());
        assertThat(authenticated(admin).delete(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count"))
                .isEqualTo(baseline + 1005);
        assertThat(authenticated(admin).get(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count")).isZero();
        assertThat(authenticated(admin).delete(UNUSED).then().statusCode(200).extract().jsonPath().getLong("count")).isZero();
    }

    @Test
    void readOnlyDemoAdminCanCountButCannotPurge() {
        TestActor user = QuarkusTransaction.requiringNew().call(() ->
                AdminTestUsers.createRegularUser(users, authentication, "cache-purge-demo"));
        DemoModeService demo = mock(DemoModeService.class);
        when(demo.isDemoRestricted(any(SecurityIdentity.class))).thenReturn(true);
        when(demo.isAdminReadOnlyEnabled()).thenReturn(true);
        QuarkusMock.installMockForType(demo, DemoModeService.class);
        authenticated(user).get(UNUSED).then().statusCode(200);
        assertProblemEnvelope(authenticated(user).delete(UNUSED), 403, "ACCESS_DENIED");
    }

    @Test
    void purgeWaitsForCorrectionResolutionAndKeepsItsCommittedJsonReference() throws Exception {
        long place = QuarkusTransaction.requiringNew().call(() -> location(null));
        CountDownLatch resolved = new CountDownLatch(1);
        CountDownLatch commit = new CountDownLatch(1);
        AtomicInteger holderPid = new AtomicInteger();
        CompletableFuture<Void> writer = CompletableFuture.runAsync(() -> QuarkusTransaction.requiringNew().run(() -> {
            holderPid.set(((Number) em.createNativeQuery("SELECT pg_backend_pid()").getSingleResult()).intValue());
            var request = new TimelineEditRequest();
            request.setKind(TimelineEditKind.SET_PLACE);
            request.setPayload(SetPlacePayload.builder().geocodingId(place).build());
            corrections.resolvePayload(admin.userId(), request);
            resolved.countDown();
            await(commit);
            correction(null, "{\"geocodingId\":" + place + "}", null, 1);
        }));
        CompletableFuture<Long> purge = null;
        try {
            assertThat(resolved.await(15, TimeUnit.SECONDS)).isTrue();
            purge = CompletableFuture.supplyAsync(() -> authenticated(admin).delete(UNUSED)
                    .then().statusCode(200).extract().jsonPath().getLong("count"));
            long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(15);
            boolean blocked = false;
            while (!purge.isDone() && System.nanoTime() < deadline) {
                blocked = QuarkusTransaction.requiringNew().call(() -> ((Number) em.createNativeQuery("""
                        SELECT count(*) FROM pg_locks waiting JOIN pg_locks held
                          USING (locktype, database, classid, objid, objsubid)
                        WHERE held.locktype = 'advisory' AND held.pid = :pid AND held.granted AND NOT waiting.granted
                        """).setParameter("pid", holderPid.get()).getSingleResult()).longValue() > 0);
                if (blocked) break;
                Thread.onSpinWait();
            }
            assertThat(blocked).as("purge must wait on the correction transaction's shared advisory lock").isTrue();
            assertThat(purge.isDone()).isFalse();
        } finally {
            commit.countDown();
            writer.get(20, TimeUnit.SECONDS);
            if (purge != null) purge.get(20, TimeUnit.SECONDS);
        }
        QuarkusTransaction.requiringNew().run(() -> {
            assertThat(exists(place)).isTrue();
            assertThat(em.createNativeQuery("SELECT payload ->> 'geocodingId' FROM timeline_edits WHERE user_id = :user")
                    .setParameter("user", admin.userId()).getSingleResult()).isEqualTo(Long.toString(place));
        });
    }

    private static void await(CountDownLatch latch) {
        try {
            if (!latch.await(30, TimeUnit.SECONDS)) throw new IllegalStateException("Timed out waiting to commit correction");
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new IllegalStateException(e);
        }
    }

    private long location(UUID owner) {
        long id = ((Number) em.createNativeQuery("SELECT nextval('reverse_geocoding_location_seq')").getSingleResult()).longValue();
        em.createNativeQuery("""
                INSERT INTO reverse_geocoding_location
                  (id,user_id,request_coordinates,display_name,provider_name,created_at,last_accessed_at)
                VALUES (:id,:owner,ST_SetSRID(ST_MakePoint(:lon,40),4326),'Test place','Test',now(),now() - interval '2 days')
                """).setParameter("id", id).setParameter("owner", owner).setParameter("lon", id / 1000000.0).executeUpdate();
        return id;
    }

    private void correction(Long place, String payload, String before, int seq) {
        em.createNativeQuery("""
                INSERT INTO timeline_edits (user_id,group_id,seq,kind,anchor_start,anchor_end,affected_from,affected_to,
                    payload,before_values,place_geocoding_id,status)
                VALUES (:user,:group,:seq,'SET_PLACE',now(),now()+interval '1 hour',now(),now()+interval '1 hour',
                    CAST(:payload AS jsonb),CAST(:before AS jsonb),:place,'REVERTED')
                """).setParameter("user", admin.userId()).setParameter("group", UUID.randomUUID()).setParameter("seq", seq)
                .setParameter("payload", payload).setParameter("before", before).setParameter("place", place).executeUpdate();
    }

    private boolean exists(long id) {
        return ((Number) em.createNativeQuery("SELECT count(*) FROM reverse_geocoding_location WHERE id = :id")
                .setParameter("id", id).getSingleResult()).longValue() == 1;
    }

    private static RequestSpecification authenticated(TestActor actor) {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + actor.accessToken());
    }
}
