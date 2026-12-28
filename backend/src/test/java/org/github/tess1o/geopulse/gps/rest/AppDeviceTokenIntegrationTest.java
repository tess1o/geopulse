package org.github.tess1o.geopulse.gps.rest;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.path.json.JsonPath;
import jakarta.inject.Inject;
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

/** The web UI finds a connected iPhone by the token its app uses, whatever that token is called. */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class AppDeviceTokenIntegrationTest {

    private static final String PHONE = "ios-0f8fad5b-d9cb-469f-a165-70867728950e";

    @Inject
    TestUserFactory testUserFactory;

    private String session;

    @BeforeEach
    void setUp() {
        TestActor actor = QuarkusTransaction.requiringNew().call(() -> testUserFactory.createUser("app-device"));
        session = given().contentType(ContentType.JSON)
                .body(Map.of("email", actor.email(), "password", actor.password()))
                .post("/api/v1/auth/api-sessions")
                .then().statusCode(200).extract().jsonPath().getString("accessToken");
    }

    @Test
    void aTokenWithAnyNameAndScopeIsKnownAsThePhonesAfterItsUpload() {
        String pasted = createToken("my old token", "all");
        assertThat(appDevice("my old token")).isNull();

        upload(pasted, PHONE);

        assertThat(appDevice("my old token")).isEqualTo(PHONE);
    }

    /** The app asks for its token's details when it connects, before it records anything. */
    @Test
    void connectingIsEnough() {
        String token = createToken("fresh", "gps:ingest");

        given().header("Authorization", "Bearer " + token).header("X-Device-Id", PHONE)
                .get("/api/v1/api-tokens/current").then().statusCode(200);

        assertThat(appDevice("fresh")).isEqualTo(PHONE);
    }

    @Test
    void aRequestWithoutTheDeviceKeepsIt() {
        String token = createToken("phone", "gps:ingest");
        upload(token, PHONE);

        upload(token, null);

        assertThat(appDevice("phone")).isEqualTo(PHONE);
    }

    @Test
    void aReinstalledAppReplacesTheDevice() {
        String token = createToken("GeoPulse iPhone app", "gps:ingest");
        String reinstalled = "ios-7c9e6679-7425-40de-944b-e07fc1f90ae7";

        upload(token, PHONE);
        upload(token, reinstalled);

        assertThat(appDevice("GeoPulse iPhone app")).isEqualTo(reinstalled);
    }

    @Test
    void otherClientsAreNotTakenForAnIphone() {
        String token = createToken("script", "gps:ingest");

        upload(token, "pixel-8");
        upload(token, "ios-" + "x".repeat(200));
        upload(token, null);

        assertThat(appDevice("script")).isNull();
    }

    private String createToken(String name, String scope) {
        return given().header("Authorization", "Bearer " + session).contentType(ContentType.JSON)
                .body(Map.of("name", name, "scopes", List.of(scope)))
                .post("/api/v1/api-tokens")
                .then().extract().jsonPath().getString("token");
    }

    private void upload(String token, String deviceId) {
        var request = given().header("Authorization", "Bearer " + token).contentType(ContentType.JSON)
                .body("""
                        {"points":[{"timestamp":"2026-12-22T09:15:30.123Z",
                          "coordinates":{"lat":49.8419,"lng":24.0315},"accuracy":8.5}]}
                        """);
        if (deviceId != null) {
            request.header("X-Device-Id", deviceId);
        }
        request.post("/api/v1/gps/points").then().statusCode(200);
    }

    private String appDevice(String tokenName) {
        JsonPath tokens = given().header("Authorization", "Bearer " + session)
                .get("/api/v1/api-tokens").then().statusCode(200).extract().jsonPath();
        return tokens.getString("find { it.name == '" + tokenName + "' }.appDeviceId");
    }
}
