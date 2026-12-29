package org.github.tess1o.geopulse.notifications.rest;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import io.restassured.http.ContentType;
import jakarta.inject.Inject;
import jakarta.transaction.Status;
import jakarta.transaction.Transactional;
import jakarta.transaction.UserTransaction;
import org.github.tess1o.geopulse.auth.model.AuthResponse;
import org.github.tess1o.geopulse.auth.service.AuthenticationService;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.geofencing.model.entity.GeofenceDeliveryStatus;
import org.github.tess1o.geopulse.geofencing.model.entity.GeofenceEventEntity;
import org.github.tess1o.geopulse.geofencing.model.entity.GeofenceEventType;
import org.github.tess1o.geopulse.geofencing.model.entity.GeofenceRuleEntity;
import org.github.tess1o.geopulse.geofencing.model.entity.GeofenceRuleStatus;
import org.github.tess1o.geopulse.geofencing.repository.GeofenceEventRepository;
import org.github.tess1o.geopulse.geofencing.repository.GeofenceRuleRepository;
import org.github.tess1o.geopulse.notifications.model.entity.NotificationSource;
import org.github.tess1o.geopulse.notifications.model.entity.NotificationType;
import org.github.tess1o.geopulse.notifications.model.entity.UserNotificationEntity;
import org.github.tess1o.geopulse.notifications.repository.UserNotificationRepository;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;
import org.github.tess1o.geopulse.user.service.UserService;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import java.time.Instant;
import java.util.Map;
import static io.restassured.RestAssured.given;
import static org.assertj.core.api.Assertions.assertThat;
import static org.github.tess1o.geopulse.testsupport.ApiProblemAssertions.assertProblemEnvelope;
import static org.hamcrest.Matchers.*;
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class NotificationResourceIntegrationTest {

    @Inject
    UserService userService;

    @Inject
    AuthenticationService authenticationService;

    @Inject
    UserRepository userRepository;

    @Inject
    UserNotificationRepository notificationRepository;

    @Inject
    GeofenceRuleRepository ruleRepository;

    @Inject
    GeofenceEventRepository eventRepository;

    @Inject
    UserTransaction userTransaction;

    private UserEntity ownerUser;
    private UserEntity otherUser;
    private String ownerToken;

    @BeforeEach
    @Transactional
    void setUp() {
        ownerUser = userService.registerUser(
                "notifications-owner-" + System.nanoTime() + "@example.com",
                "password123",
                "Owner User",
                "UTC"
        );
        otherUser = userService.registerUser(
                "notifications-other-" + System.nanoTime() + "@example.com",
                "password123",
                "Other User",
                "UTC"
        );
        AuthResponse auth = authenticationService.authenticate(ownerUser.getEmail(), "password123");
        ownerToken = auth.getAccessToken();
    }

    @AfterEach
    @Transactional
    void tearDown() {
    }

    @Test
    void shouldRequireAuthentication() {
        given()
                .contentType(ContentType.JSON)
                .when()
                .get("/api/v1/notifications")
                .then()
                .statusCode(401);
    }

    @Test
    void shouldListOnlyOwnerNotifications() {
        createNotification(ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Owner geofence unread",
                null,
                Instant.parse("2026-03-19T10:00:00Z"));
        createNotification(ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_LEAVE,
                "Owner geofence seen",
                Instant.parse("2026-03-19T11:00:00Z"),
                Instant.parse("2026-03-19T09:00:00Z"));
        createNotification(ownerUser,
                NotificationSource.IMPORT,
                NotificationType.IMPORT_COMPLETED,
                "Owner import unread",
                null,
                Instant.parse("2026-03-19T08:00:00Z"));
        createNotification(otherUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Other user geofence",
                null,
                Instant.parse("2026-03-19T12:00:00Z"));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications?page=0&size=50")
                .then()
                .statusCode(200)
                .body("items.size()", equalTo(3))
                .body("items.title", hasItems("Owner geofence unread", "Owner geofence seen", "Owner import unread"))
                .body("items.title", not(hasItem("Other user geofence")));
    }

    @Test
    void shouldPageNotificationsWithFiltersAcrossSources() {
        createNotification(ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Owner geofence unread",
                null,
                Instant.parse("2026-03-19T10:00:00Z"));
        createNotification(ownerUser,
                NotificationSource.TIMELINE,
                NotificationType.TIMELINE_REGENERATION_REQUIRED,
                "Owner timeline unread",
                null,
                Instant.parse("2026-03-19T11:00:00Z"));
        createNotification(ownerUser,
                NotificationSource.IMPORT,
                NotificationType.IMPORT_COMPLETED,
                "Owner import seen",
                Instant.parse("2026-03-19T12:00:00Z"),
                Instant.parse("2026-03-19T09:00:00Z"));
        createNotification(otherUser,
                NotificationSource.TIMELINE,
                NotificationType.TIMELINE_REGENERATION_REQUIRED,
                "Other timeline unread",
                null,
                Instant.parse("2026-03-19T12:00:00Z"));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications?page=0&size=2")
                .then()
                .statusCode(200)
                .body("totalElements", equalTo(3))
                .body("page", equalTo(0))
                .body("size", equalTo(2))
                .body("items.size()", equalTo(2))
                .body("items.title", hasItems("Owner timeline unread", "Owner geofence unread"))
                .body("items.title", not(hasItem("Other timeline unread")));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications?seen=false&size=25")
                .then()
                .statusCode(200)
                .body("totalElements", equalTo(2))
                .body("items.title", hasItems("Owner timeline unread", "Owner geofence unread"))
                .body("items.title", not(hasItem("Owner import seen")));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications?source=TIMELINE")
                .then()
                .statusCode(200)
                .body("totalElements", equalTo(1))
                .body("items[0].source", equalTo("TIMELINE"))
                .body("items[0].type", equalTo("TIMELINE_REGENERATION_REQUIRED"))
                .body("items[0].title", equalTo("Owner timeline unread"));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications?type=TIMELINE_REGENERATION_REQUIRED")
                .then()
                .statusCode(200)
                .body("totalElements", equalTo(1))
                .body("items[0].title", equalTo("Owner timeline unread"));
    }

    @Test
    void shouldReturnUnreadCountAndLatestUnreadId() {
        createNotification(ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Older unread",
                null,
                Instant.parse("2026-03-19T07:00:00Z"));
        createNotification(ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_LEAVE,
                "Seen",
                Instant.parse("2026-03-19T11:00:00Z"),
                Instant.parse("2026-03-19T08:00:00Z"));
        UserNotificationEntity newestUnread = createNotification(ownerUser,
                NotificationSource.IMPORT,
                NotificationType.IMPORT_COMPLETED,
                "Newest unread",
                null,
                Instant.parse("2026-03-19T09:00:00Z"));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications/unread-count")
                .then()
                .statusCode(200)
                .body("count", equalTo(2))
                .body("latestUnreadId", equalTo(newestUnread.getId().intValue()));
    }

    @Test
    void shouldMarkSeenAndEnforceOwnerAccess() {
        GeofenceRuleEntity ownerRule = createRule(ownerUser, "Owner geofence");
        GeofenceEventEntity ownerEvent = createEvent(
                ownerUser,
                ownerUser,
                ownerRule,
                GeofenceEventType.ENTER,
                Instant.parse("2026-03-19T10:00:00Z"),
                null
        );
        GeofenceRuleEntity otherRule = createRule(otherUser, "Other geofence");
        GeofenceEventEntity otherEvent = createEvent(
                otherUser,
                otherUser,
                otherRule,
                GeofenceEventType.ENTER,
                Instant.parse("2026-03-19T10:00:00Z"),
                null
        );
        UserNotificationEntity ownerNotification = createNotification(ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Owner unread",
                null,
                Instant.parse("2026-03-19T10:00:00Z"),
                String.valueOf(ownerEvent.getId()),
                "geofence-event:" + ownerEvent.getId());
        UserNotificationEntity otherNotification = createNotification(otherUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Other unread",
                null,
                Instant.parse("2026-03-19T10:00:00Z"),
                String.valueOf(otherEvent.getId()),
                "geofence-event:" + otherEvent.getId());
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .contentType(ContentType.JSON)
                .when()
                .patch("/api/v1/notifications/" + ownerNotification.getId() + "/read-status")
                .then()
                .statusCode(200)
                .body("id", equalTo(ownerNotification.getId().intValue()))
                .body("seen", equalTo(true))
                .body("seenAt", notNullValue());
        assertGeofenceEventSeen(ownerEvent.getId(), true);
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .contentType(ContentType.JSON)
                .when()
                .patch("/api/v1/notifications/" + otherNotification.getId() + "/read-status")
                .then()
                .statusCode(404);
        assertGeofenceEventSeen(otherEvent.getId(), false);
    }

    @Test
    void shouldMarkAllSeenGlobally() {
        GeofenceRuleEntity ownerRule = createRule(ownerUser, "Owner geofence");
        GeofenceEventEntity ownerEvent = createEvent(
                ownerUser,
                ownerUser,
                ownerRule,
                GeofenceEventType.ENTER,
                Instant.parse("2026-03-19T10:00:00Z"),
                null
        );
        createNotification(ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Geofence unread",
                null,
                Instant.parse("2026-03-19T10:00:00Z"),
                String.valueOf(ownerEvent.getId()),
                "geofence-event:" + ownerEvent.getId());
        createNotification(ownerUser,
                NotificationSource.IMPORT,
                NotificationType.IMPORT_COMPLETED,
                "Import unread",
                null,
                Instant.parse("2026-03-19T09:00:00Z"));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .contentType(ContentType.JSON)
                .when()
                .patch("/api/v1/notifications/read-status")
                .then()
                .statusCode(200)
                .body("updatedCount", equalTo(2));
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications/unread-count")
                .then()
                .statusCode(200)
                .body("count", equalTo(0))
                .body("latestUnreadId", nullValue());
        assertGeofenceEventSeen(ownerEvent.getId(), true);
    }

    @Test
    void shouldRollbackWhenGeofenceMarkSeenSyncFails() {
        UserNotificationEntity brokenGeofenceNotification = createNotification(
                ownerUser,
                NotificationSource.GEOFENCE,
                NotificationType.GEOFENCE_ENTER,
                "Broken geofence notification",
                null,
                Instant.parse("2026-03-19T10:00:00Z"),
                "not-a-number",
                "broken-geofence-notification"
        );
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .contentType(ContentType.JSON)
                .when()
                .patch("/api/v1/notifications/" + brokenGeofenceNotification.getId() + "/read-status")
                .then()
                .statusCode(404);
        assertNotificationSeen(brokenGeofenceNotification.getId(), false);
    }

    UserNotificationEntity createNotification(UserEntity owner,
                                              NotificationSource source,
                                              NotificationType type,
                                              String title,
                                              Instant seenAt,
                                              Instant occurredAt) {
        return createNotification(
                owner,
                source,
                type,
                title,
                seenAt,
                occurredAt,
                "ref-" + System.nanoTime(),
                null
        );
    }

    UserNotificationEntity createNotification(UserEntity owner,
                                              NotificationSource source,
                                              NotificationType type,
                                              String title,
                                              Instant seenAt,
                                              Instant occurredAt,
                                              String objectRef,
                                              String dedupeKey) {
        try {
            if (userTransaction.getStatus() == Status.STATUS_ACTIVE) {
                userTransaction.rollback();
            }
            userTransaction.begin();
            UserEntity managedOwner = userRepository.findById(owner.getId());
            UserNotificationEntity entity = UserNotificationEntity.builder()
                    .ownerUser(managedOwner)
                    .source(source)
                    .type(type)
                    .title(title)
                    .message("Message for " + title)
                    .occurredAt(occurredAt)
                    .seenAt(seenAt)
                    .deliveryStatus(GeofenceDeliveryStatus.PENDING)
                    .objectRef(objectRef)
                    .metadata(Map.of("example", "value"))
                    .dedupeKey(dedupeKey)
                    .build();
            notificationRepository.persist(entity);
            notificationRepository.flush();
            userTransaction.commit();
            return entity;
        } catch (Exception e) {
            try {
                if (userTransaction.getStatus() == Status.STATUS_ACTIVE) {
                    userTransaction.rollback();
                }
            } catch (Exception ignored) {
                // no-op
            }
            throw new RuntimeException(e);
        }
    }

    @Test
    void shouldReadAndUpdatePreferences() {
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications/preferences")
                .then()
                .statusCode(200)
                .body("gpsSilenceMinutes", notNullValue())
                .body("gpsHealth", notNullValue());

        given()
                .header("Authorization", "Bearer " + ownerToken)
                .contentType(ContentType.JSON)
                .body(Map.of(
                        "gpsHealthEnabled", true,
                        "gpsSilenceMinutes", 120,
                        "rewindEnabled", false,
                        "whatsNewEnabled", true))
                .when()
                .put("/api/v1/notifications/preferences")
                .then()
                .statusCode(200)
                .body("gpsHealthEnabled", equalTo(true))
                .body("gpsSilenceMinutes", equalTo(120));

        // Round-trips: the change is persisted, not just echoed.
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications/preferences")
                .then()
                .statusCode(200)
                .body("gpsSilenceMinutes", equalTo(120));
    }

    @Test
    void shouldRoundTripMemoriesPreferencesOffByDefault() {
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications/preferences")
                .then()
                .statusCode(200)
                .body("memoriesEnabled", equalTo(false))
                .body("memories.inAppEnabled", equalTo(true));

        given()
                .header("Authorization", "Bearer " + ownerToken)
                .contentType(ContentType.JSON)
                .body(Map.of(
                        "gpsHealthEnabled", false,
                        "gpsSilenceMinutes", 60,
                        "rewindEnabled", false,
                        "memoriesEnabled", true,
                        "memories", Map.of("inAppEnabled", true, "appriseEnabled", true,
                                "destination", "tgram://bot/chat"),
                        "whatsNewEnabled", true))
                .when()
                .put("/api/v1/notifications/preferences")
                .then()
                .statusCode(200);

        given()
                .header("Authorization", "Bearer " + ownerToken)
                .when()
                .get("/api/v1/notifications/preferences")
                .then()
                .statusCode(200)
                .body("memoriesEnabled", equalTo(true))
                .body("memories.appriseEnabled", equalTo(true))
                .body("memories.destination", equalTo("tgram://bot/chat"));

        assertProblemEnvelope(given()
                        .header("Authorization", "Bearer " + ownerToken)
                        .contentType(ContentType.JSON)
                        .body(Map.of("gpsHealthEnabled", false, "gpsSilenceMinutes", 60, "rewindEnabled", false,
                                "memoriesEnabled", true, "memories", Map.of("appriseEnabled", true),
                                "whatsNewEnabled", true))
                        .when().put("/api/v1/notifications/preferences"),
                400, "INVALID_NOTIFICATION_PREFERENCES");
    }

    @Test
    void shouldRejectOutOfRangeSilenceThreshold() {
        // Bounds are 1..10080 minutes.
        assertProblemEnvelope(given()
                        .header("Authorization", "Bearer " + ownerToken)
                        .contentType(ContentType.JSON)
                        .body(Map.of("gpsSilenceMinutes", 0, "gpsHealthEnabled", false,
                                "rewindEnabled", false, "whatsNewEnabled", true))
                        .when().put("/api/v1/notifications/preferences"),
                400, "INVALID_NOTIFICATION_PREFERENCES");

        assertProblemEnvelope(given()
                        .header("Authorization", "Bearer " + ownerToken)
                        .contentType(ContentType.JSON)
                        .body(Map.of("gpsSilenceMinutes", 10081, "gpsHealthEnabled", false,
                                "rewindEnabled", false, "whatsNewEnabled", true))
                        .when().put("/api/v1/notifications/preferences"),
                400, "INVALID_NOTIFICATION_PREFERENCES");
    }

    @Test
    void shouldRequireAnAppriseDestinationWhenExternalDeliveryIsEnabled() {
        assertProblemEnvelope(given()
                        .header("Authorization", "Bearer " + ownerToken)
                        .contentType(ContentType.JSON)
                        .body(Map.of(
                                "gpsHealthEnabled", true,
                                "gpsSilenceMinutes", 60,
                                "gpsHealth", Map.of("appriseEnabled", true),
                                "rewindEnabled", false,
                                "whatsNewEnabled", true))
                        .when().put("/api/v1/notifications/preferences"),
                400, "INVALID_NOTIFICATION_PREFERENCES");
    }

    @Test
    void shouldRejectOutOfRangePagingParameters() {
        assertProblemEnvelope(given()
                        .header("Authorization", "Bearer " + ownerToken)
                        .when().get("/api/v1/notifications?page=-1"),
                400, "VALIDATION_FAILED");
        assertProblemEnvelope(given()
                        .header("Authorization", "Bearer " + ownerToken)
                        .when().get("/api/v1/notifications?size=0"),
                400, "VALIDATION_FAILED");
        assertProblemEnvelope(given()
                        .header("Authorization", "Bearer " + ownerToken)
                        .when().get("/api/v1/notifications?size=101"),
                400, "VALIDATION_FAILED");
    }

    @Test
    void shouldServeTheCurrentReleaseAnnouncement() {
        // The resource is @Consumes(APPLICATION_JSON), so even a bodyless POST needs the header —
        // omitting it is a 415, not a 200.
        given()
                .header("Authorization", "Bearer " + ownerToken)
                .contentType(ContentType.JSON)
                .when()
                .post("/api/v1/notifications/release/current")
                .then()
                .statusCode(200)
                .body("show", notNullValue());
    }

    private GeofenceRuleEntity createRule(UserEntity owner, String name) {
        try {
            if (userTransaction.getStatus() == Status.STATUS_ACTIVE) {
                userTransaction.rollback();
            }
            userTransaction.begin();
            UserEntity managedOwner = userRepository.findById(owner.getId());
            GeofenceRuleEntity rule = GeofenceRuleEntity.builder()
                    .ownerUser(managedOwner)
                    .name(name)
                    .northEastLat(50.0)
                    .northEastLon(30.0)
                    .southWestLat(49.0)
                    .southWestLon(29.0)
                    .monitorEnter(true)
                    .monitorLeave(true)
                    .cooldownSeconds(120)
                    .status(GeofenceRuleStatus.ACTIVE)
                    .build();
            ruleRepository.persist(rule);
            ruleRepository.flush();
            userTransaction.commit();
            return rule;
        } catch (Exception e) {
            rollbackQuietly();
            throw new RuntimeException(e);
        }
    }

    private GeofenceEventEntity createEvent(UserEntity owner,
                                            UserEntity subject,
                                            GeofenceRuleEntity rule,
                                            GeofenceEventType eventType,
                                            Instant occurredAt,
                                            Instant seenAt) {
        try {
            if (userTransaction.getStatus() == Status.STATUS_ACTIVE) {
                userTransaction.rollback();
            }
            userTransaction.begin();
            UserEntity managedOwner = userRepository.findById(owner.getId());
            UserEntity managedSubject = userRepository.findById(subject.getId());
            GeofenceRuleEntity managedRule = ruleRepository.findById(rule.getId());
            GeofenceEventEntity event = GeofenceEventEntity.builder()
                    .ownerUser(managedOwner)
                    .subjectUser(managedSubject)
                    .subjectDisplayName(
                            managedSubject.getFullName() != null && !managedSubject.getFullName().isBlank()
                                    ? managedSubject.getFullName()
                                    : managedSubject.getEmail()
                    )
                    .rule(managedRule)
                    .eventType(eventType)
                    .occurredAt(occurredAt)
                    .title("Event for " + managedRule.getName())
                    .message("Event message")
                    .deliveryStatus(GeofenceDeliveryStatus.PENDING)
                    .deliveryAttempts(0)
                    .seenAt(seenAt)
                    .createdAt(occurredAt)
                    .build();
            eventRepository.persist(event);
            eventRepository.flush();
            userTransaction.commit();
            return event;
        } catch (Exception e) {
            rollbackQuietly();
            throw new RuntimeException(e);
        }
    }

    private void assertGeofenceEventSeen(Long eventId, boolean expectedSeen) {
        try {
            if (userTransaction.getStatus() == Status.STATUS_ACTIVE) {
                userTransaction.rollback();
            }
            userTransaction.begin();
            GeofenceEventEntity event = eventRepository.findById(eventId);
            assertThat(event).isNotNull();
            assertThat(event.getSeenAt() != null).isEqualTo(expectedSeen);
            userTransaction.commit();
        } catch (Exception e) {
            rollbackQuietly();
            throw new RuntimeException(e);
        }
    }

    private void assertNotificationSeen(Long notificationId, boolean expectedSeen) {
        try {
            if (userTransaction.getStatus() == Status.STATUS_ACTIVE) {
                userTransaction.rollback();
            }
            userTransaction.begin();
            UserNotificationEntity notification = notificationRepository.findById(notificationId);
            assertThat(notification).isNotNull();
            assertThat(notification.getSeenAt() != null).isEqualTo(expectedSeen);
            userTransaction.commit();
        } catch (Exception e) {
            rollbackQuietly();
            throw new RuntimeException(e);
        }
    }

    private void rollbackQuietly() {
        try {
            if (userTransaction.getStatus() == Status.STATUS_ACTIVE) {
                userTransaction.rollback();
            }
        } catch (Exception ignored) {
            // no-op
        }
    }
}
