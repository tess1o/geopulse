package org.github.tess1o.geopulse.auth.appconnection;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.auth.appconnection.model.AppConnectionRequestEntity;
import org.github.tess1o.geopulse.auth.appconnection.repository.AppConnectionRequestRepository;
import org.github.tess1o.geopulse.auth.appconnection.service.AppConnectionAttemptLimiter;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.shared.security.CryptoUtils;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.time.Instant;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.Callable;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.stream.IntStream;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;

/** Connecting the phone app from the web UI: docs/design/ios-connect-from-web.md. */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class AppConnectionIntegrationTest {

    private static final String SESSION_COOKIE = "gp_session";
    private static final String BASE = "/api/v1/auth/app-connections";

    @Inject
    TestUserFactory testUserFactory;

    @Inject
    AppConnectionRequestRepository repository;

    @Inject
    AppConnectionAttemptLimiter attemptLimiter;

    private TestActor actor;
    private String browser;

    @BeforeEach
    void setUp() {
        actor = QuarkusTransaction.requiringNew().call(() -> testUserFactory.createUser("app-connection"));
        browser = browserSignIn(actor);
        attemptLimiter.reset();
    }

    @AfterEach
    void tearDown() {
        attemptLimiter.reset();
    }

    @Test
    void aScannedCodeSignsThePhoneInOnceTheBrowserAllowsIt() {
        Phone phone = new Phone();
        Response created = create(browser);
        String id = created.jsonPath().getString("id");
        String code = created.jsonPath().getString("code");
        assertThat(status(browser, id).getString("status")).isEqualTo("WAITING");

        String number = phone.claim(code).then().statusCode(200).extract().jsonPath().getString("confirmationNumber");

        assertThat(number).matches("\\d{6}");
        assertThat(status(browser, id).getString("status")).isEqualTo("CLAIMED");
        assertThat(status(browser, id).getString("confirmationNumber")).isEqualTo(number);
        phone.redeem(code).then().statusCode(202);

        approve(browser, id).then().statusCode(204);
        Response session = phone.redeem(code);

        assertThat(session.statusCode()).isEqualTo(200);
        assertThat(session.getHeader("Cache-Control")).contains("no-store");
        assertThat(session.jsonPath().getString("email")).isEqualTo(actor.email());
        assertThat(session.jsonPath().getString("refreshToken")).startsWith("gp_rt_");
        bearer(session.jsonPath().getString("accessToken")).get("/api/v1/users/me").then().statusCode(200);
        assertThat(status(browser, id).getString("status")).isEqualTo("COMPLETED");
        assertThat(phone.redeem(code).statusCode()).as("redeemed once").isEqualTo(410);
        given().cookie(SESSION_COOKIE, browser).when().get("/api/v1/users/me").then().statusCode(200);
    }

    @Test
    void theCodeAloneGivesNothing() {
        String code = create(browser).jsonPath().getString("code");

        assertThat(new Phone().redeem(code).statusCode()).as("not claimed").isEqualTo(410);
        new Phone().claim(code).then().statusCode(200);
        assertThat(new Phone().claim(code).statusCode()).as("claimed by another app").isEqualTo(410);
    }

    @Test
    void onlyTheClaimerCanRedeemAnAllowedRequest() {
        Phone phone = new Phone();
        Response created = create(browser);
        String code = created.jsonPath().getString("code");
        phone.claim(code);
        approve(browser, created.jsonPath().getString("id")).then().statusCode(204);

        assertThat(new Phone().redeem(code).statusCode()).isEqualTo(410);
        assertThat(phone.redeem(code).statusCode()).as("the wrong attempt changed nothing").isEqualTo(200);
    }

    @Test
    void repeatingAClaimWhoseAnswerWasLostGivesTheSameNumber() {
        Phone phone = new Phone();
        String code = create(browser).jsonPath().getString("code");

        String first = phone.claim(code).jsonPath().getString("confirmationNumber");

        assertThat(phone.claim(code).jsonPath().getString("confirmationNumber")).isEqualTo(first);
    }

    @Test
    void ofTwoPhonesClaimingAtOnceOneWins() throws Exception {
        String code = create(browser).jsonPath().getString("code");
        List<Callable<Integer>> claims = IntStream.range(0, 6)
                .<Callable<Integer>>mapToObj(i -> () -> new Phone().claim(code).statusCode())
                .toList();

        try (ExecutorService pool = Executors.newFixedThreadPool(6)) {
            List<Integer> statuses = pool.invokeAll(claims).stream().map(result -> {
                try {
                    return result.get();
                } catch (Exception e) {
                    throw new IllegalStateException(e);
                }
            }).toList();
            assertThat(statuses).containsOnly(200, 410).containsOnlyOnce(200);
        }
    }

    @Test
    void denyingEndsTheRequest() {
        Phone phone = new Phone();
        Response created = create(browser);
        String id = created.jsonPath().getString("id");
        String code = created.jsonPath().getString("code");
        phone.claim(code);

        given().cookie(SESSION_COOKIE, browser).when().delete(BASE + "/" + id).then().statusCode(204);

        Response redeemed = phone.redeem(code);
        assertThat(redeemed.statusCode()).isEqualTo(403);
        assertThat(redeemed.jsonPath().getString("code")).isEqualTo("APP_CONNECTION_DENIED");
        assertThat(approve(browser, id).statusCode()).isEqualTo(410);
    }

    @Test
    void aNewCodeCancelsTheBrowsersPreviousOne() {
        String first = create(browser).jsonPath().getString("code");
        String second = create(browser).jsonPath().getString("code");

        assertThat(new Phone().claim(first).statusCode()).isEqualTo(410);
        assertThat(new Phone().claim(second).statusCode()).isEqualTo(200);
    }

    @Test
    void onlyTheBrowserThatMadeTheRequestSeesOrAllowsIt() {
        String id = create(browser).jsonPath().getString("id");
        String otherBrowser = browserSignIn(actor);

        given().cookie(SESSION_COOKIE, otherBrowser).when().get(BASE + "/" + id).then().statusCode(404);
        assertThat(approve(otherBrowser, id).statusCode()).isEqualTo(404);
        given().cookie(SESSION_COOKIE, otherBrowser).when().delete(BASE + "/" + id).then().statusCode(404);
    }

    @Test
    void anUnclaimedRequestCannotBeAllowed() {
        String id = create(browser).jsonPath().getString("id");

        assertThat(approve(browser, id).statusCode()).isEqualTo(410);
    }

    @Test
    void anExpiredCodeIsRefusedAtEveryStep() {
        Phone phone = new Phone();
        Response created = create(browser);
        String id = created.jsonPath().getString("id");
        String code = created.jsonPath().getString("code");
        phone.claim(code);
        expire(id);

        assertThat(status(browser, id).getString("status")).isEqualTo("EXPIRED");
        assertThat(approve(browser, id).statusCode()).isEqualTo(410);
        assertThat(phone.redeem(code).statusCode()).isEqualTo(410);
        assertThat(phone.claim(code).statusCode()).isEqualTo(410);
    }

    @Test
    void signingTheBrowserOutEndsWhatItAllowed() {
        Phone phone = new Phone();
        Response created = create(browser);
        String code = created.jsonPath().getString("code");
        phone.claim(code);
        approve(browser, created.jsonPath().getString("id")).then().statusCode(204);

        given().cookie(SESSION_COOKIE, browser).when().delete("/api/v1/auth/sessions/current").then().statusCode(200);

        assertThat(phone.redeem(code).statusCode()).isEqualTo(410);
    }

    @Test
    void thePhonesOwnBrowserHandsACodeToTheAppThatAskedForIt() {
        Phone phone = new Phone();
        String code = authorize(browser, phone.challenge()).then().statusCode(201).extract().jsonPath().getString("code");

        assertThat(new Phone().redeem(code).statusCode()).as("another app").isEqualTo(410);
        Response session = phone.redeem(code);

        assertThat(session.statusCode()).isEqualTo(200);
        bearer(session.jsonPath().getString("accessToken")).get("/api/v1/users/me").then().statusCode(200);
        assertThat(phone.redeem(code).statusCode()).isEqualTo(410);
    }

    @Test
    void aBrowserCodeCannotBeClaimed() {
        Phone phone = new Phone();
        String code = authorize(browser, phone.challenge()).jsonPath().getString("code");

        assertThat(new Phone().claim(code).statusCode()).isEqualTo(410);
    }

    @Test
    void theBrowserStepsNeedABrowserSession() {
        given().contentType(ContentType.JSON).when().post(BASE).then().statusCode(401);
        given().contentType(ContentType.JSON).body(Map.of("codeChallenge", new Phone().challenge()))
                .when().post(BASE + "/authorizations").then().statusCode(401);

        String apiSession = given().contentType(ContentType.JSON)
                .body(Map.of("email", actor.email(), "password", actor.password()))
                .when().post("/api/v1/auth/api-sessions").jsonPath().getString("accessToken");
        String token = bearer(apiSession).contentType(ContentType.JSON)
                .body(Map.of("name", "full", "scopes", List.of("all")))
                .post("/api/v1/api-tokens").jsonPath().getString("token");
        assertThat(token).isNotBlank();
        bearer(token).post(BASE).then().statusCode(403);
    }

    @Test
    void theCodeIsStoredHashed() {
        Response created = create(browser);

        String stored = QuarkusTransaction.requiringNew().call(() -> repository
                .findById(UUID.fromString(created.jsonPath().getString("id"))).getCodeHash());

        assertThat(stored).isEqualTo(CryptoUtils.sha256Hex(created.jsonPath().getString("code")));
    }

    @Test
    void malformedChallengesAndVerifiersAreRefused() {
        String code = create(browser).jsonPath().getString("code");

        given().contentType(ContentType.JSON).body(Map.of("code", code, "codeChallenge", "short"))
                .when().post(BASE + "/claims").then().statusCode(400);
        given().contentType(ContentType.JSON).body(Map.of("code", code))
                .when().post(BASE + "/sessions").then().statusCode(400);
    }

    @Test
    void guessingCodesIsLimitedWithoutStoppingAPhoneThatWaits() {
        Phone phone = new Phone();
        String code = create(browser).jsonPath().getString("code");
        phone.claim(code);
        for (int i = 0; i < AppConnectionAttemptLimiter.MAX_FAILURES + 5; i++) {
            assertThat(phone.redeem(code).statusCode()).as("waiting is not a failure").isEqualTo(202);
        }
        for (int i = 0; i < AppConnectionAttemptLimiter.MAX_FAILURES; i++) {
            assertThat(phone.claim("guess-" + i).statusCode()).isEqualTo(410);
        }

        assertThat(phone.claim("one-too-many").statusCode()).isEqualTo(429);
    }

    /** An installed app: its secret and what it derives from it. */
    private static final class Phone {
        private final String verifier = CryptoUtils.randomUrlSafeToken(32);

        String challenge() {
            try {
                return CryptoUtils.toUrlSafe(MessageDigest.getInstance("SHA-256")
                        .digest(verifier.getBytes(StandardCharsets.US_ASCII)));
            } catch (java.security.NoSuchAlgorithmException e) {
                throw new IllegalStateException(e);
            }
        }

        Response claim(String code) {
            return given().contentType(ContentType.JSON).body(Map.of("code", code, "codeChallenge", challenge()))
                    .when().post(BASE + "/claims");
        }

        Response redeem(String code) {
            return given().contentType(ContentType.JSON).body(Map.of("code", code, "codeVerifier", verifier))
                    .when().post(BASE + "/sessions");
        }
    }

    private void expire(String id) {
        QuarkusTransaction.requiringNew().run(() -> {
            AppConnectionRequestEntity request = repository.findById(UUID.fromString(id));
            request.setExpiresAt(Instant.now().minusSeconds(1));
        });
    }

    private Response create(String session) {
        Response response = given().cookie(SESSION_COOKIE, session).contentType(ContentType.JSON).when().post(BASE);
        assertThat(response.statusCode()).isEqualTo(201);
        return response;
    }

    private Response authorize(String session, String challenge) {
        return given().cookie(SESSION_COOKIE, session).contentType(ContentType.JSON)
                .body(Map.of("codeChallenge", challenge))
                .when().post(BASE + "/authorizations");
    }

    private io.restassured.path.json.JsonPath status(String session, String id) {
        return given().cookie(SESSION_COOKIE, session).when().get(BASE + "/" + id)
                .then().statusCode(200).extract().jsonPath();
    }

    private Response approve(String session, String id) {
        return given().cookie(SESSION_COOKIE, session).contentType(ContentType.JSON)
                .when().post(BASE + "/" + id + "/approval");
    }

    private static io.restassured.specification.RequestSpecification bearer(String token) {
        return given().header("Authorization", "Bearer " + token).when();
    }

    private static String browserSignIn(TestActor user) {
        return given().contentType(ContentType.JSON)
                .body(Map.of("email", user.email(), "password", user.password()))
                .when().post("/api/v1/auth/sessions")
                .then().statusCode(200)
                .extract().cookie(SESSION_COOKIE);
    }
}
