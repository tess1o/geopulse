package org.github.tess1o.geopulse.user.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.admin.deletion.UserDeletionService;
import org.github.tess1o.geopulse.admin.deletion.UserDeletionStatus;
import org.github.tess1o.geopulse.admin.deletion.UserDeletionWorker;
import org.github.tess1o.geopulse.auth.model.ApiTokenScope;
import org.github.tess1o.geopulse.auth.service.ApiTokenService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;

/** A user deletes their own account: {@code POST /api/v1/users/me/deletion}. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class AccountDeletionIntegrationTest {

    @Inject
    TestUserFactory testUserFactory;

    @Inject
    UserDeletionService deletionService;

    @Inject
    UserDeletionWorker worker;

    @Inject
    ApiTokenService apiTokenService;

    @Inject
    EntityManager entityManager;

    private TestActor user;

    @BeforeEach
    void setUp() {
        user = testUserFactory.createAuthenticatedUser("self-deletion");
    }

    @Test
    void theRightPasswordLocksTheUserOutAndDeletesTheAccount() {
        assertThat(delete(user.accessToken(), Map.of("password", user.password())).statusCode()).isEqualTo(202);

        given().header("Authorization", "Bearer " + user.accessToken()).get("/api/v1/users/me").then().statusCode(401);
        assertThat(signIn().statusCode()).isNotEqualTo(200);

        worker.drain();
        assertThat(deletionService.find(user.userId()).orElseThrow().getStatus()).isEqualTo(UserDeletionStatus.COMPLETED);
        assertThat(count("SELECT count(*) FROM users WHERE id = ?1")).isZero();
        assertThat(count("SELECT count(*) FROM audit_log WHERE action_type = 'USER_DELETION_REQUESTED' "
                + "AND target_id = CAST(?1 AS text)")).isEqualTo(1);
    }

    @Test
    void withoutTheRightPasswordNothingHappens() {
        for (Map<String, String> body : List.of(
                Map.<String, String>of(), Map.of("password", "wrong"), Map.of("email", user.email()))) {
            Response refused = delete(user.accessToken(), body);
            assertThat(refused.statusCode()).as("%s", body).isEqualTo(400);
            assertThat(refused.jsonPath().getString("code")).isEqualTo("INVALID_PASSWORD");
        }
        assertThat(deletionService.isPending(user.userId())).isFalse();
        assertThat(signIn().statusCode()).isEqualTo(200);
    }

    @Test
    void anAccountWithoutAPasswordConfirmsWithItsEmail() {
        QuarkusTransaction.requiringNew().run(() -> entityManager
                .createNativeQuery("UPDATE users SET password_hash = NULL WHERE id = ?1")
                .setParameter(1, user.userId()).executeUpdate());

        assertThat(delete(user.accessToken(), Map.of("email", "someone@example.com")).statusCode()).isEqualTo(400);
        assertThat(deletionService.isPending(user.userId())).isFalse();
        assertThat(delete(user.accessToken(), Map.of("email", " " + user.email().toUpperCase() + " ")).statusCode())
                .isEqualTo(202);
        assertThat(deletionService.isPending(user.userId())).isTrue();
        worker.drain();
    }

    @Test
    void aLimitedApiTokenCannotDeleteTheAccount() {
        String token = apiTokenService.createToken(user.userId(), "writer", null, List.of(ApiTokenScope.WRITE.value()), null)
                .getToken();

        assertThat(delete(token, Map.of("password", user.password())).statusCode()).isEqualTo(403);
        assertThat(deletionService.isPending(user.userId())).isFalse();
    }

    private Response delete(String token, Map<String, String> body) {
        return given().header("Authorization", "Bearer " + token).contentType(ContentType.JSON).body(body)
                .when().post("/api/v1/users/me/deletion");
    }

    private Response signIn() {
        return given().contentType(ContentType.JSON).body(Map.of("email", user.email(), "password", user.password()))
                .when().post("/api/v1/auth/api-sessions");
    }

    private long count(String sql) {
        return QuarkusTransaction.requiringNew().call(() -> ((Number) entityManager.createNativeQuery(sql)
                .setParameter(1, user.userId()).getSingleResult()).longValue());
    }
}
