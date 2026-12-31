package org.github.tess1o.geopulse.memories.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import jakarta.persistence.EntityManager;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.notifications.model.NotificationPreferences;
import org.github.tess1o.geopulse.notifications.model.entity.NotificationType;
import org.github.tess1o.geopulse.notifications.model.entity.UserNotificationEntity;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * The weekly Memories notification: Sunday 09:00 in the profile timezone, caught up until Monday 09:00, once per
 * edition, only with something to show, and only for users who turned it on. The clock is passed in.
 */
@QuarkusTest
@QuarkusTestResource(value = PostgisTestResource.class)
@SerializedDatabaseTest
class MemoriesNotificationServiceTest {

    private static final ZoneId KYIV = ZoneId.of("Europe/Kyiv");

    @Inject MemoriesNotificationService notifier;
    @Inject TimelineSeeder seed;
    @Inject EntityManager entityManager;

    @Test
    void notifiesOnceOnSundayMorningWithAGenericMessage() {
        UserEntity user = userWithMemories(true);
        seed.note(user, "Lisbon custard tart", kyiv("2022-12-16T10:00"), 38.7223, -9.1393);

        notifier.checkAll(kyiv("2025-12-14T08:45"));
        assertThat(notifications(user)).isEmpty();

        notifier.checkAll(kyiv("2025-12-14T09:00"));
        notifier.checkAll(kyiv("2025-12-14T09:15"));

        List<UserNotificationEntity> sent = notifications(user);
        assertThat(sent).hasSize(1);
        UserNotificationEntity notification = sent.getFirst();
        assertThat(notification.getType()).isEqualTo(NotificationType.MEMORIES_READY);
        assertThat(notification.getTitle()).isEqualTo("You have 1 memory this week");
        assertThat(notification.getTitle() + notification.getMessage()).doesNotContain("Lisbon", "custard");
        assertThat(notification.getMetadata()).containsEntry("editionDate", "2025-12-14")
                .containsEntry("count", 1).containsEntry("targetRoute", "/app/memories?edition=2025-12-14");
    }

    @Test
    void catchesUpUntilMondayMorningButNotLater() {
        UserEntity late = userWithMemories(true);
        seed.note(late, "Old note", kyiv("2022-12-16T10:00"), null, null);
        UserEntity missed = userWithMemories(true);
        seed.note(missed, "Old note", kyiv("2022-12-16T10:00"), null, null);

        notifier.checkAll(kyiv("2025-12-15T08:00"));
        assertThat(notifications(late)).hasSize(1);
        assertThat(notifications(missed)).hasSize(1);

        UserEntity tooLate = userWithMemories(true);
        seed.note(tooLate, "Old note", kyiv("2022-12-16T10:00"), null, null);
        notifier.checkAll(kyiv("2025-12-15T09:00"));
        assertThat(notifications(tooLate)).isEmpty();
    }

    @Test
    void anEmptyWeekSendsNothingAndIsCheckedAgainAfterAnHour() {
        UserEntity user = userWithMemories(true);
        seed.note(user, "Spring note", kyiv("2022-04-01T10:00"), null, null);

        notifier.checkAll(kyiv("2025-12-14T09:00"));
        assertThat(notifications(user)).isEmpty();

        seed.note(user, "Winter note", kyiv("2022-12-17T10:00"), null, null);
        notifier.checkAll(kyiv("2025-12-14T09:30"));
        assertThat(notifications(user)).as("an empty week is not checked again within the hour").isEmpty();

        notifier.checkAll(kyiv("2025-12-14T10:15"));
        assertThat(notifications(user)).hasSize(1);
    }

    @Test
    void aWeekWithoutAMemoryOfItsOwnIsShownButNotAnnounced() {
        UserEntity user = userWithMemories(true);
        QuarkusTransaction.requiringNew().run(() -> {
            var home = seed.favorite(user, "Home", "Kyiv", "Ukraine", 50.4501, 30.5234);
            for (int day = 1; day <= 28; day++) {
                seed.stay(user, home, kyiv("2022-12-%02dT19:00".formatted(day)), Duration.ofHours(13).toSeconds());
            }
        });

        notifier.checkAll(kyiv("2025-12-14T09:00"));

        assertThat(notifications(user)).isEmpty();
    }

    @Test
    void sendsNothingToUsersWhoDidNotTurnItOn() {
        UserEntity user = userWithMemories(false);
        seed.note(user, "Old note", kyiv("2022-12-16T10:00"), null, null);

        notifier.checkAll(kyiv("2025-12-14T09:00"));

        assertThat(notifications(user)).isEmpty();
    }

    private UserEntity userWithMemories(boolean enabled) {
        UserEntity user = seed.user("memories-notify", KYIV.getId());
        QuarkusTransaction.requiringNew().run(() -> {
            UserEntity stored = entityManager.find(UserEntity.class, user.getId());
            stored.setNotificationPreferences(NotificationPreferences.builder().memoriesEnabled(enabled).build());
        });
        return user;
    }

    private List<UserNotificationEntity> notifications(UserEntity user) {
        return QuarkusTransaction.requiringNew().call(() -> entityManager.createQuery("""
                        SELECT n FROM UserNotificationEntity n WHERE n.ownerUser.id = :user AND n.type = :type""",
                        UserNotificationEntity.class)
                .setParameter("user", user.getId())
                .setParameter("type", NotificationType.MEMORIES_READY)
                .getResultList());
    }

    private static Instant kyiv(String localDateTime) {
        return LocalDateTime.parse(localDateTime).atZone(KYIV).toInstant();
    }
}
