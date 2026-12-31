package org.github.tess1o.geopulse.admin.rest;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.restassured.http.ContentType;
import io.restassured.specification.RequestSpecification;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.testsupport.AdminTestUsers;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.user.service.UserService;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;

@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class AdminRequestValidationIntegrationTest {

    @Inject UserService users;
    @Inject AuthenticationService authentication;
    @Inject EntityManager em;

    private TestActor admin;
    private TestActor user;

    @BeforeEach
    void setUp() {
        QuarkusTransaction.requiringNew().run(() -> {
            admin = AdminTestUsers.createAdmin(users, authentication, "validation-admin");
            user = AdminTestUsers.createRegularUser(users, authentication, "validation-user");
        });
    }

    /** Without a role a user is locked out of everything. */
    @Test
    void aRoleIsRequired() {
        assertThat(asAdmin().body("{}").put("/api/v1/admin/users/" + user.userId() + "/role").statusCode()).isEqualTo(400);

        assertThat(QuarkusTransaction.requiringNew().call(() -> em.createNativeQuery("SELECT role FROM users WHERE id = ?1")
                .setParameter(1, user.userId()).getSingleResult())).isEqualTo("USER");
    }

    @Test
    void deletingAnUnknownOidcProviderIsNotFound() {
        assertProblemEnvelope(asAdmin().delete("/api/v1/admin/oidc-providers/never-configured"), 404, "OIDC_PROVIDER_NOT_FOUND");
    }

    private RequestSpecification asAdmin() {
        return given().header("Authorization", "Bearer " + admin.accessToken()).contentType(ContentType.JSON);
    }
}
