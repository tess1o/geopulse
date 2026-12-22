package org.github.tess1o.geopulse.auth.oidc;

import com.nimbusds.jose.JOSEException;
import com.nimbusds.jose.JWSAlgorithm;
import com.nimbusds.jose.JWSHeader;
import com.nimbusds.jose.crypto.RSASSASigner;
import com.nimbusds.jose.jwk.JWKSet;
import com.nimbusds.jose.jwk.RSAKey;
import com.nimbusds.jose.jwk.gen.RSAKeyGenerator;
import com.nimbusds.jwt.JWTClaimsSet;
import com.nimbusds.jwt.SignedJWT;
import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.admin.service.OidcProviderConfigurationService;
import org.github.tess1o.geopulse.admin.service.SystemSettingsService;
import org.github.tess1o.geopulse.auth.oidc.model.OidcProviderConfiguration;
import org.github.tess1o.geopulse.auth.oidc.model.UserOidcConnectionEntity;
import org.github.tess1o.geopulse.auth.oidc.repository.UserOidcConnectionRepository;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestActor;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

import java.io.IOException;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.URI;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.time.Instant;
import java.util.Arrays;
import java.util.Date;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.stream.Collectors;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;

/**
 * Account linking when an OIDC sign-in matches an existing account by email and auto-link is off: the new identity
 * is linked only after the user proves they own the account, by password or by signing in with an identity already
 * linked to it. Drives the real REST flow against an in-process identity provider that issues signed ID tokens.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class OidcAccountLinkingIntegrationTest {

    private static final String SESSION_COOKIE = "gp_session";
    private static final String CLIENT_ID = "geopulse-client";
    private static final List<String> SETTINGS = List.of(
            "auth.oidc.auto-link-accounts", "auth.oidc.login.enabled", "auth.oidc.registration.enabled");

    @Inject
    TestUserFactory testUserFactory;

    @Inject
    OidcProviderConfigurationService providerConfigurationService;

    @Inject
    SystemSettingsService settingsService;

    @Inject
    UserOidcConnectionRepository connectionRepository;

    private FakeIdentityProvider idp;
    private String corp;
    private String other;
    private TestActor victim;
    private String victimCorpSubject;

    @BeforeEach
    void setUp() throws Exception {
        idp = new FakeIdentityProvider();
        corp = saveProvider("corp");
        other = saveProvider("other");
        settingsService.setValue("auth.oidc.auto-link-accounts", "false", null);
        settingsService.setValue("auth.oidc.login.enabled", "true", null);
        settingsService.setValue("auth.oidc.registration.enabled", "true", null);

        victim = QuarkusTransaction.requiringNew().call(() -> testUserFactory.createUser("oidc-link-victim"));
        victimCorpSubject = TestIds.uniqueValue("victim-corp");
        linkConnection(victim, corp, victimCorpSubject);
    }

    @AfterEach
    void tearDown() {
        QuarkusTransaction.requiringNew().run(() -> {
            connectionRepository.delete("providerName in ?1", List.of(corp, other));
            providerConfigurationService.deleteProvider(corp);
            providerConfigurationService.deleteProvider(other);
        });
        SETTINGS.forEach(settingsService::resetToDefault);
        idp.stop();
    }

    @Test
    void verificationBySomeoneElsesAccountAtTheLinkedProviderIsRejected() {
        String linkingToken = linkingRequired(other, TestIds.uniqueValue("attacker-other"), victim.email());

        Response verification = verifyWith(corp, other, linkingToken,
                TestIds.uniqueValue("attacker-corp"), TestIds.uniqueEmail("attacker"));

        assertLinkingFailed(verification);
        assertThat(connections(victim)).containsExactlyInAnyOrder(corp + ":" + victimCorpSubject);
    }

    @Test
    void verificationBySomeoneElseCannotReplaceTheLinkedSubjectAtTheSameProvider() {
        String attackerSubject = TestIds.uniqueValue("attacker-corp-victim-email");
        String linkingToken = linkingRequired(corp, attackerSubject, victim.email());

        Response verification = verifyWith(corp, corp, linkingToken,
                TestIds.uniqueValue("attacker-corp"), TestIds.uniqueEmail("attacker"));

        assertLinkingFailed(verification);
        assertThat(connections(victim)).containsExactlyInAnyOrder(corp + ":" + victimCorpSubject);
    }

    @Test
    void verificationWithAnIdentityLinkedToAnotherAccountIsRejected() {
        TestActor attacker = QuarkusTransaction.requiringNew().call(() -> testUserFactory.createUser("oidc-link-attacker"));
        String attackerCorpSubject = TestIds.uniqueValue("attacker-corp-linked");
        linkConnection(attacker, corp, attackerCorpSubject);
        String linkingToken = linkingRequired(other, TestIds.uniqueValue("attacker-other"), victim.email());

        Response verification = verifyWith(corp, other, linkingToken, attackerCorpSubject, attacker.email());

        assertLinkingFailed(verification);
        assertThat(connections(victim)).containsExactlyInAnyOrder(corp + ":" + victimCorpSubject);
        assertThat(connections(attacker)).containsExactlyInAnyOrder(corp + ":" + attackerCorpSubject);
    }

    @Test
    void ownerVerifyingWithTheLinkedIdentityLinksTheNewProviderAndSignsIn() {
        String newSubject = TestIds.uniqueValue("victim-other");
        String linkingToken = linkingRequired(other, newSubject, victim.email());

        Response verification = verifyWith(corp, other, linkingToken, victimCorpSubject, victim.email());

        assertSignedInAs(verification, victim);
        assertThat(verification.jsonPath().getString("redirectUri")).isNull();
        assertThat(connections(victim)).containsExactlyInAnyOrder(
                corp + ":" + victimCorpSubject, other + ":" + newSubject);
        assertSignedInAs(signIn(other, newSubject, victim.email()), victim);
    }

    @Test
    void ownerCanRetryWithTheLinkedIdentityAfterARejectedVerification() {
        String newSubject = TestIds.uniqueValue("victim-other");
        String rejectedToken = linkingRequired(other, newSubject, victim.email());
        assertLinkingFailed(verifyWith(corp, other, rejectedToken,
                TestIds.uniqueValue("wrong-corp"), TestIds.uniqueEmail("wrong")));

        String linkingToken = linkingRequired(other, newSubject, victim.email());
        Response verification = verifyWith(corp, other, linkingToken, victimCorpSubject, victim.email());

        assertSignedInAs(verification, victim);
        assertThat(connections(victim)).containsExactlyInAnyOrder(
                corp + ":" + victimCorpSubject, other + ":" + newSubject);
    }

    @Test
    void ownerProvingTheOldSubjectCanMoveToANewSubjectAtTheSameProvider() {
        String newSubject = TestIds.uniqueValue("victim-corp-new");
        String linkingToken = linkingRequired(corp, newSubject, victim.email());

        Response verification = verifyWith(corp, corp, linkingToken, victimCorpSubject, victim.email());

        assertSignedInAs(verification, victim);
        assertThat(connections(victim)).containsExactlyInAnyOrder(corp + ":" + newSubject);
    }

    @Test
    void ownerLinksWithPasswordAndTheLinkingTokenCannotBeReplayed() {
        String newSubject = TestIds.uniqueValue("victim-other");
        String linkingToken = linkingRequired(other, newSubject, victim.email());
        Map<String, String> body = Map.of("email", victim.email(), "password", victim.password(),
                "provider", other, "linkingToken", linkingToken);

        Response linked = given().contentType(ContentType.JSON).body(body)
                .when().post("/api/v1/auth/oidc/account-links/password");

        assertSignedInAs(linked, victim);
        assertThat(connections(victim)).containsExactlyInAnyOrder(
                corp + ":" + victimCorpSubject, other + ":" + newSubject);

        Response replay = given().contentType(ContentType.JSON).body(body)
                .when().post("/api/v1/auth/oidc/account-links/password");
        assertLinkingFailed(replay);
    }

    @Test
    void verificationWithoutASubjectIsRejected() {
        String linkingToken = linkingRequired(other, TestIds.uniqueValue("attacker-other"), victim.email());

        Response verification = verifyWith(corp, other, linkingToken, null, victim.email());

        assertLinkingFailed(verification);
        assertThat(connections(victim)).containsExactlyInAnyOrder(corp + ":" + victimCorpSubject);
    }

    @Test
    void aLinkingTokenStartsOnlyOneVerification() {
        String linkingToken = linkingRequired(other, TestIds.uniqueValue("victim-other"), victim.email());
        assertThat(startVerification(corp, other, linkingToken).statusCode()).isEqualTo(200);

        Response second = startVerification(corp, other, linkingToken);

        assertLinkingFailed(second);
    }

    @Test
    void signedInUserCanStillLinkAnotherProviderFromTheProfile() {
        Response signedIn = signIn(corp, victimCorpSubject, victim.email());
        assertSignedInAs(signedIn, victim);
        String newSubject = TestIds.uniqueValue("victim-other-profile");

        Response initiated = given().contentType(ContentType.JSON).cookie(SESSION_COOKIE, signedIn.getCookie(SESSION_COOKIE))
                .when().post("/api/v1/auth/oidc/connections/" + other + "/authorizations");
        assertThat(initiated.statusCode()).as(initiated.asString()).isEqualTo(200);
        Response linked = completeAtProvider(initiated.jsonPath().getString("authorizationUrl"), newSubject,
                TestIds.uniqueEmail("victim-other-email"), true);

        assertSignedInAs(linked, victim);
        assertThat(connections(victim)).containsExactlyInAnyOrder(
                corp + ":" + victimCorpSubject, other + ":" + newSubject);
    }

    /**
     * The email_verified claim does not change what an email match does: auto-link off still asks for proof, and
     * auto-link on still links, as before. Users already linked by subject never reach the email match.
     */
    @ParameterizedTest
    @ValueSource(strings = {"true", "false", "missing"})
    void emailVerifiedClaimKeepsTodaysBehaviour(String emailVerified) {
        Boolean claim = "missing".equals(emailVerified) ? null : Boolean.valueOf(emailVerified);

        Response linkingRequired = signIn(other, TestIds.uniqueValue("victim-other"), victim.email(), claim);
        assertThat(linkingRequired.statusCode()).isEqualTo(409);
        assertThat(linkingRequired.jsonPath().getString("code")).isEqualTo("OIDC_ACCOUNT_LINKING_REQUIRED");

        assertSignedInAs(signIn(corp, victimCorpSubject, victim.email(), claim), victim);

        settingsService.setValue("auth.oidc.auto-link-accounts", "true", null);
        String autoLinkedSubject = TestIds.uniqueValue("victim-other-auto");
        assertSignedInAs(signIn(other, autoLinkedSubject, victim.email(), claim), victim);
        assertThat(connections(victim)).containsExactlyInAnyOrder(
                corp + ":" + victimCorpSubject, other + ":" + autoLinkedSubject);
    }

    /** Signs in at {@code provider} as a new identity with the victim's email and returns the linking token. */
    private String linkingRequired(String provider, String subject, String email) {
        Response response = signIn(provider, subject, email);
        assertThat(response.statusCode()).as(response.asString()).isEqualTo(409);
        assertThat(response.jsonPath().getString("code")).isEqualTo("OIDC_ACCOUNT_LINKING_REQUIRED");
        assertThat(response.jsonPath().getList("parameters.linking.verificationMethods.oidcProviders"))
                .contains(corp);
        return response.jsonPath().getString("parameters.linking.linkingToken");
    }

    /** Starts verification at {@code verificationProvider} and completes it as the given identity. */
    private Response verifyWith(String verificationProvider, String newProvider, String linkingToken,
                                String subject, String email) {
        Response initiated = startVerification(verificationProvider, newProvider, linkingToken);
        assertThat(initiated.statusCode()).as(initiated.asString()).isEqualTo(200);
        return completeAtProvider(initiated.jsonPath().getString("authorizationUrl"), subject, email, true);
    }

    private Response startVerification(String verificationProvider, String newProvider, String linkingToken) {
        return given().contentType(ContentType.JSON)
                .body(Map.of("verificationProvider", verificationProvider, "newProvider", newProvider,
                        "linkingToken", linkingToken))
                .when().post("/api/v1/auth/oidc/account-links/oidc");
    }

    private Response signIn(String provider, String subject, String email) {
        return signIn(provider, subject, email, true);
    }

    private Response signIn(String provider, String subject, String email, Boolean emailVerified) {
        Response initiated = given().contentType(ContentType.JSON)
                .when().post("/api/v1/auth/oidc/login-authorizations/" + provider);
        assertThat(initiated.statusCode()).as(initiated.asString()).isEqualTo(200);
        return completeAtProvider(initiated.jsonPath().getString("authorizationUrl"), subject, email, emailVerified);
    }

    /** Plays the provider's part: the user signs in there, and the browser posts the code back to GeoPulse. */
    private Response completeAtProvider(String authorizationUrl, String subject, String email, Boolean emailVerified) {
        Map<String, String> query = queryParameters(authorizationUrl);
        String code = idp.issueCode(issuerOf(authorizationUrl), subject, email, emailVerified, query.get("nonce"));
        return given().contentType(ContentType.JSON)
                .body(Map.of("code", code, "state", query.get("state")))
                .when().post("/api/v1/auth/oidc/callbacks");
    }

    private void assertLinkingFailed(Response response) {
        assertThat(response.statusCode()).as(response.asString()).isEqualTo(400);
        assertThat(response.jsonPath().getString("code")).isEqualTo("OIDC_ACCOUNT_LINKING_FAILED");
        assertThat(response.getCookie(SESSION_COOKIE)).isNull();
    }

    private void assertSignedInAs(Response response, TestActor actor) {
        assertThat(response.statusCode()).as(response.asString()).isEqualTo(200);
        String session = response.getCookie(SESSION_COOKIE);
        assertThat(session).isNotBlank();
        Response me = given().cookie(SESSION_COOKIE, session).when().get("/api/v1/users/me");
        assertThat(me.statusCode()).isEqualTo(200);
        assertThat(me.jsonPath().getString("userId")).isEqualTo(actor.userId().toString());
    }

    private Set<String> connections(TestActor actor) {
        return QuarkusTransaction.requiringNew().call(() -> connectionRepository.findByUserId(actor.userId()).stream()
                .map(connection -> connection.getProviderName() + ":" + connection.getExternalUserId())
                .collect(Collectors.toSet()));
    }

    private void linkConnection(TestActor actor, String provider, String subject) {
        QuarkusTransaction.requiringNew().run(() -> connectionRepository.persist(UserOidcConnectionEntity.builder()
                .userId(actor.userId())
                .providerName(provider)
                .externalUserId(subject)
                .displayName(actor.email())
                .lastLoginAt(Instant.now())
                .build()));
    }

    private String saveProvider(String prefix) {
        String name = prefix + UUID.randomUUID().toString().replace("-", "").substring(0, 12);
        String issuer = idp.issuer(name);
        OidcProviderConfiguration configuration = OidcProviderConfiguration.builder()
                .name(name)
                .displayName(prefix)
                .enabled(true)
                .clientId(CLIENT_ID)
                .clientSecret("secret")
                .discoveryUrl(issuer + "/.well-known/openid-configuration")
                .authorizationEndpoint(issuer + "/authorize")
                .tokenEndpoint(issuer + "/token")
                .jwksUri(issuer + "/jwks")
                .issuer(issuer)
                .metadataCachedAt(Instant.now())
                .metadataValid(true)
                .build();
        QuarkusTransaction.requiringNew().run(() -> providerConfigurationService.saveProvider(configuration, null));
        return name;
    }

    private static String issuerOf(String authorizationUrl) {
        return authorizationUrl.substring(0, authorizationUrl.indexOf("/authorize?"));
    }

    private static Map<String, String> queryParameters(String url) {
        return Arrays.stream(URI.create(url).getRawQuery().split("&"))
                .map(pair -> pair.split("=", 2))
                .collect(Collectors.toMap(pair -> pair[0],
                        pair -> URLDecoder.decode(pair.length > 1 ? pair[1] : "", StandardCharsets.UTF_8)));
    }

    /**
     * Token and JWKS endpoints for any number of providers, one issuer path per provider. The test decides who signs
     * in by registering the claims behind each authorization code.
     */
    private static final class FakeIdentityProvider {
        private final RSAKey signingKey;
        private final HttpServer server;
        private final String baseUrl;
        private final Map<String, String> idTokensByCode = new ConcurrentHashMap<>();

        FakeIdentityProvider() throws JOSEException, IOException {
            signingKey = new RSAKeyGenerator(2048).keyID(UUID.randomUUID().toString()).generate();
            server = HttpServer.create(new InetSocketAddress(InetAddress.getLoopbackAddress(), 0), 0);
            // A unique root per test: the token verifier caches key sets by URI and the port may be reused.
            String root = "/idp-" + UUID.randomUUID();
            server.createContext(root, this::handle);
            server.start();
            baseUrl = "http://127.0.0.1:" + server.getAddress().getPort() + root;
        }

        String issuer(String provider) {
            return baseUrl + "/" + provider;
        }

        String issueCode(String issuer, String subject, String email, Boolean emailVerified, String nonce) {
            JWTClaimsSet.Builder claims = new JWTClaimsSet.Builder()
                    .issuer(issuer)
                    .audience(CLIENT_ID)
                    .subject(subject)
                    .issueTime(new Date())
                    .expirationTime(Date.from(Instant.now().plusSeconds(300)))
                    .claim("nonce", nonce)
                    .claim("email", email)
                    .claim("name", email)
                    .claim("sid", UUID.randomUUID().toString());
            if (emailVerified != null) {
                claims.claim("email_verified", emailVerified);
            }
            String code = UUID.randomUUID().toString();
            idTokensByCode.put(code, sign(claims.build()));
            return code;
        }

        private void handle(HttpExchange exchange) throws IOException {
            String path = exchange.getRequestURI().getPath();
            if (path.endsWith("/jwks")) {
                respond(exchange, 200, new JWKSet(signingKey.toPublicJWK()).toString());
            } else if (path.endsWith("/token")) {
                String form = new String(exchange.getRequestBody().readAllBytes(), StandardCharsets.UTF_8);
                String idToken = idTokensByCode.remove(queryParameters("http://x/?" + form).get("code"));
                if (idToken == null) {
                    respond(exchange, 400, "{\"error\":\"invalid_grant\"}");
                } else {
                    respond(exchange, 200, "{\"access_token\":\"access\",\"token_type\":\"Bearer\",\"id_token\":\""
                            + idToken + "\"}");
                }
            } else {
                respond(exchange, 404, "{}");
            }
        }

        private static void respond(HttpExchange exchange, int status, String json) throws IOException {
            byte[] body = json.getBytes(StandardCharsets.UTF_8);
            exchange.getResponseHeaders().add("Content-Type", "application/json");
            exchange.sendResponseHeaders(status, body.length);
            exchange.getResponseBody().write(body);
            exchange.close();
        }

        private String sign(JWTClaimsSet claims) {
            try {
                SignedJWT jwt = new SignedJWT(
                        new JWSHeader.Builder(JWSAlgorithm.RS256).keyID(signingKey.getKeyID()).build(), claims);
                jwt.sign(new RSASSASigner(signingKey));
                return jwt.serialize();
            } catch (JOSEException e) {
                throw new IllegalStateException(e);
            }
        }

        void stop() {
            server.stop(0);
        }
    }
}
