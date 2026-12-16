package org.github.tess1o.geopulse.user.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.admin.model.Role;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.io.IOException;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.Map;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;

/**
 * An email identifies one account whatever its letter case. The regression this guards: the duplicate check
 * compared emails exactly while the configured admin email matched without case, so a case variant of the
 * admin email registered as a second ADMIN.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class UserEmailCaseInsensitivityIntegrationTest {

    private static final String PASSWORD = "password123";
    private static final String MIGRATION = "/db/migration/V36.101.0__Unique_user_email_ignoring_case.sql";

    @Inject UserService userService;
    @Inject UserRepository userRepository;
    @Inject AuthenticationService authenticationService;
    @Inject EntityManager entityManager;

    String existingEmail;
    UserEntity existingUser;

    @BeforeEach
    void setUp() {
        existingEmail = TestIds.uniqueEmail("email-case-existing");
        existingUser = userService.registerUser(existingEmail, PASSWORD, "Existing User", "UTC");
    }

    @Test
    void caseVariantOfARegisteredEmailIsAConflict() {
        Response response = given()
                .contentType(ContentType.JSON)
                .body(Map.of("email", existingEmail.toUpperCase(Locale.ROOT), "password", PASSWORD,
                        "fullName", "Case Variant", "timezone", "UTC"))
                .when().post("/api/v1/registrations");

        assertProblemEnvelope(response, 409, "USER_REGISTRATION_CONFLICT");
        assertThat(userRepository.count("LOWER(email) = ?1", existingEmail)).isEqualTo(1L);
    }

    @Test
    void signInMatchesTheEmailWhateverItsCase() {
        UserEntity signedIn = authenticationService.verifyCredentials(existingEmail.toUpperCase(Locale.ROOT), PASSWORD);

        assertThat(signedIn.getId()).isEqualTo(existingUser.getId());
    }

    @Test
    void lookupPrefersTheExactEmailWhereLegacyCaseVariantsExist() {
        String upperCaseEmail = existingEmail.toUpperCase(Locale.ROOT);

        // A database that held case variants before the unique index has none: drop it for this transaction only.
        inRolledBackTransaction(() -> {
            entityManager.createNativeQuery("DROP INDEX uq_users_email_lower").executeUpdate();
            UserEntity variant = UserEntity.builder()
                    .email(upperCaseEmail)
                    .fullName("Legacy Variant")
                    .role(Role.USER)
                    .isActive(true)
                    .timezone("UTC")
                    .build();
            userRepository.persistAndFlush(variant);

            assertThat(userRepository.findByEmail(existingEmail).orElseThrow().getId()).isEqualTo(existingUser.getId());
            assertThat(userRepository.findByEmail(upperCaseEmail).orElseThrow().getId()).isEqualTo(variant.getId());
            // No exact match: the oldest account wins.
            assertThat(userRepository.findByEmail("EMAIL" + existingEmail.substring(5)).orElseThrow().getId())
                    .isEqualTo(existingUser.getId());
        });
    }

    @Test
    void migrationSkipsTheIndexWhereLegacyCaseVariantsExist() throws IOException {
        String migration = readMigration();

        inRolledBackTransaction(() -> {
            entityManager.createNativeQuery("DROP INDEX uq_users_email_lower").executeUpdate();
            userRepository.persistAndFlush(UserEntity.builder()
                    .email(existingEmail.toUpperCase(Locale.ROOT))
                    .fullName("Legacy Variant")
                    .role(Role.USER)
                    .isActive(true)
                    .timezone("UTC")
                    .build());

            // The upgrade must not fail on such a database.
            entityManager.createNativeQuery(migration).executeUpdate();

            assertThat(lowerEmailIndexCount()).isZero();
        });
    }

    @Test
    void migrationCreatesTheIndexWhereEmailsAreDistinct() throws IOException {
        String migration = readMigration();

        inRolledBackTransaction(() -> {
            entityManager.createNativeQuery("DROP INDEX uq_users_email_lower").executeUpdate();

            entityManager.createNativeQuery(migration).executeUpdate();

            assertThat(lowerEmailIndexCount()).isEqualTo(1L);
        });
    }

    @Test
    void databaseRejectsACaseVariantOfAnExistingEmail() {
        assertThatThrownBy(() -> QuarkusTransaction.requiringNew().run(() ->
                userRepository.persistAndFlush(UserEntity.builder()
                        .email(existingEmail.toUpperCase(Locale.ROOT))
                        .fullName("Direct Insert")
                        .role(Role.USER)
                        .isActive(true)
                        .timezone("UTC")
                        .build())))
                .hasStackTraceContaining("uq_users_email_lower");
    }

    /** Runs the action in a transaction that always rolls back, so a dropped index or a legacy row never stays. */
    private static void inRolledBackTransaction(Runnable action) {
        QuarkusTransaction.begin();
        try {
            action.run();
        } finally {
            QuarkusTransaction.rollback();
        }
    }

    private long lowerEmailIndexCount() {
        return ((Number) entityManager.createNativeQuery(
                        "SELECT COUNT(*) FROM pg_indexes WHERE tablename = 'users' AND indexname = 'uq_users_email_lower'")
                .getSingleResult()).longValue();
    }

    private static String readMigration() throws IOException {
        try (InputStream in = UserEmailCaseInsensitivityIntegrationTest.class.getResourceAsStream(MIGRATION)) {
            return new String(in.readAllBytes(), StandardCharsets.UTF_8);
        }
    }
}
