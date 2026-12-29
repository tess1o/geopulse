package org.github.tess1o.geopulse.memories.rest;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import io.restassured.response.Response;
import io.restassured.specification.RequestSpecification;
import jakarta.inject.Inject;
import jakarta.transaction.Transactional;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestIds;
import org.github.tess1o.geopulse.user.service.UserService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.util.HashMap;
import java.util.Map;

import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;

@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class HiddenMemoriesResourceContractTest {

    private static final String HIDDEN = "/api/v1/memories/hidden";
    private static final String PASSWORD = "password123";

    @Inject
    UserService userService;

    @Inject
    AuthenticationService authenticationService;

    private String token;
    private String otherToken;

    @BeforeEach
    @Transactional
    void setUp() {
        token = registerAndSignIn("memories-owner");
        otherToken = registerAndSignIn("memories-other");
    }

    @Test
    void hidesListsAndUnhidesAMemory() {
        Response hidden = as(token).body(hide("MEMORY", "note:55", "Lisbon note", null, null)).when().post(HIDDEN);

        assertThat(hidden.statusCode()).isEqualTo(201);
        long id = hidden.jsonPath().getLong("id");
        assertThat(hidden.jsonPath().getString("kind")).isEqualTo("MEMORY");
        assertThat(hidden.jsonPath().getString("subjectKey")).isEqualTo("note:55");
        assertThat(hidden.jsonPath().getString("label")).isEqualTo("Lisbon note");
        assertThat(hidden.jsonPath().getString("createdAt")).isNotBlank();

        Response list = as(token).when().get(HIDDEN);
        assertThat(list.statusCode()).isEqualTo(200);
        assertThat(list.jsonPath().getList("id", Long.class)).containsExactly(id);

        assertThat(as(token).when().delete(HIDDEN + "/" + id).statusCode()).isEqualTo(204);
        assertThat(as(token).when().get(HIDDEN).jsonPath().getList("id")).isEmpty();
    }

    @Test
    void hidingTheSameSubjectAgainReturnsTheExistingRule() {
        long first = as(token).body(hide("CITY", "city:Portugal:Lisbon", "Lisbon", null, null))
                .when().post(HIDDEN).jsonPath().getLong("id");

        Response again = as(token).body(hide("CITY", "city:Portugal:Lisbon", "Lisbon again", null, null))
                .when().post(HIDDEN);

        assertThat(again.statusCode()).isEqualTo(200);
        assertThat(again.jsonPath().getLong("id")).isEqualTo(first);
        assertThat(again.jsonPath().getString("label")).isEqualTo("Lisbon");
        assertThat(as(token).when().get(HIDDEN).jsonPath().getList("id")).hasSize(1);
    }

    @Test
    void storesTheDatesOfEventAndDateRules() {
        Response event = as(token).body(hide("EVENT", "city:Portugal:Lisbon@2023-12-14/2023-12-17", "Lisbon, Dec 2023",
                "2023-12-14", "2023-12-17")).when().post(HIDDEN);
        Response dates = as(token).body(hide("DATES", "dates:2020-03-01/2020-03-31", "March 2020",
                "2020-03-01", "2020-03-31")).when().post(HIDDEN);

        assertThat(event.statusCode()).isEqualTo(201);
        assertThat(event.jsonPath().getString("dateFrom")).isEqualTo("2023-12-14");
        assertThat(event.jsonPath().getString("dateTo")).isEqualTo("2023-12-17");
        assertThat(dates.statusCode()).isEqualTo(201);
        assertThat(dates.jsonPath().getString("subjectKey")).isEqualTo("dates:2020-03-01/2020-03-31");
    }

    @Test
    void acceptsLongCityNamesInKeys() {
        String key = "city:" + "c".repeat(100) + ":" + "x".repeat(200) + "@2023-12-14/2023-12-17";

        Response response = as(token).body(hide("EVENT", key, "Long city", "2023-12-14", "2023-12-17"))
                .when().post(HIDDEN);

        assertThat(response.statusCode()).isEqualTo(201);
        assertThat(response.jsonPath().getString("subjectKey")).isEqualTo(key);
    }

    @Test
    void rejectsRulesWhoseDatesDoNotMatchTheirKind() {
        assertProblemEnvelope(as(token).body(hide("MEMORY", "note:1", "Note", "2023-12-14", "2023-12-17"))
                .when().post(HIDDEN), 400, "INVALID_HIDDEN_MEMORY");
        assertProblemEnvelope(as(token).body(hide("DATES", "dates:2023-12-14/2023-12-17", "Dates", null, null))
                .when().post(HIDDEN), 400, "INVALID_HIDDEN_MEMORY");
        assertProblemEnvelope(as(token).body(hide("DATES", "dates:2023-12-17/2023-12-14", "Backwards",
                "2023-12-17", "2023-12-14")).when().post(HIDDEN), 400, "INVALID_HIDDEN_MEMORY");
        assertProblemEnvelope(as(token).body(hide("DATES", "dates:2020-01-01/2020-01-31", "Wrong key",
                "2023-12-14", "2023-12-17")).when().post(HIDDEN), 400, "INVALID_HIDDEN_MEMORY");
        assertProblemEnvelope(as(token).body(hide("EVENT", "city:Portugal:Lisbon", "No dates in key",
                "2023-12-14", "2023-12-17")).when().post(HIDDEN), 400, "INVALID_HIDDEN_MEMORY");
    }

    @Test
    void rejectsAnUnknownKindOrABlankKeyOrLabel() {
        assertThat(as(token).body(hide("SOMETHING", "note:1", "Note", null, null)).when().post(HIDDEN).statusCode())
                .isEqualTo(400);
        assertProblemEnvelope(as(token).body(hide("MEMORY", " ", "Note", null, null)).when().post(HIDDEN),
                400, "INVALID_HIDDEN_MEMORY");
        assertProblemEnvelope(as(token).body(hide("MEMORY", "note:1", "", null, null)).when().post(HIDDEN),
                400, "INVALID_HIDDEN_MEMORY");
    }

    @Test
    void usersOnlySeeAndUnhideTheirOwnRules() {
        long id = as(token).body(hide("COUNTRY", "country:Japan", "Japan", null, null))
                .when().post(HIDDEN).jsonPath().getLong("id");

        assertThat(as(otherToken).when().get(HIDDEN).jsonPath().getList("id")).isEmpty();
        assertProblemEnvelope(as(otherToken).when().delete(HIDDEN + "/" + id), 404, "HIDDEN_MEMORY_NOT_FOUND");
        assertThat(as(token).when().get(HIDDEN).jsonPath().getList("id", Long.class)).containsExactly(id);
    }

    @Test
    void requiresSignIn() {
        assertThat(given().when().get(HIDDEN).statusCode()).isEqualTo(401);
    }

    private String registerAndSignIn(String prefix) {
        String email = TestIds.uniqueEmail(prefix);
        userService.registerUser(email, PASSWORD, "Memories user", "UTC");
        return authenticationService.authenticate(email, PASSWORD).getAccessToken();
    }

    private static Map<String, Object> hide(String kind, String subjectKey, String label, String dateFrom, String dateTo) {
        Map<String, Object> body = new HashMap<>();
        body.put("kind", kind);
        body.put("subjectKey", subjectKey);
        body.put("label", label);
        body.put("dateFrom", dateFrom);
        body.put("dateTo", dateTo);
        return body;
    }

    private static RequestSpecification as(String token) {
        return given().contentType(ContentType.JSON).header("Authorization", "Bearer " + token);
    }
}
