package org.github.tess1o.geopulse.memories.service;

import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.scheduler.Scheduled;
import jakarta.enterprise.context.ApplicationScoped;
import lombok.extern.slf4j.Slf4j;
import org.github.tess1o.geopulse.memories.model.dto.MemoryCardDto.MemorySubject;
import org.github.tess1o.geopulse.memories.model.dto.MemoryEditionDto;
import org.github.tess1o.geopulse.notifications.model.NotificationPreferences;
import org.github.tess1o.geopulse.notifications.model.entity.NotificationSource;
import org.github.tess1o.geopulse.notifications.model.entity.NotificationType;
import org.github.tess1o.geopulse.notifications.repository.UserNotificationRepository;
import org.github.tess1o.geopulse.notifications.service.NotificationPreferencesService;
import org.github.tess1o.geopulse.notifications.service.NotificationPublisherService;
import org.github.tess1o.geopulse.user.model.UserEntity;
import org.github.tess1o.geopulse.user.repository.UserRepository;

import java.time.Duration;
import java.time.Instant;
import java.time.LocalDate;
import java.time.LocalTime;
import java.time.ZoneId;
import java.time.ZonedDateTime;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;

/**
 * The weekly Memories notification, for users who turned it on: Sunday at {@link #DELIVERY} in the profile timezone,
 * caught up until the same time on Monday after downtime, once per edition and only when the edition has something
 * to show. Editions are built from GeoPulse data only, never Immich or Memos, and the message names no places.
 * Delivery is best effort, as for every notification: a failed external send is recorded and not retried.
 */
@ApplicationScoped
@Slf4j
public class MemoriesNotificationService {

    static final LocalTime DELIVERY = LocalTime.of(9, 0);
    /** An edition found empty is checked again after this long while it is due, so new notes still count. */
    static final Duration EMPTY_RECHECK = Duration.ofHours(1);

    private final UserRepository userRepository;
    private final UserNotificationRepository notificationRepository;
    private final NotificationPreferencesService preferencesService;
    private final NotificationPublisherService publisher;
    private final MemoriesService memoriesService;
    /** Users whose due edition had nothing to show, and when that was found. */
    private final Map<UUID, Checked> emptyEditions = new ConcurrentHashMap<>();

    private record Checked(LocalDate edition, Instant at) {
    }

    private record Candidate(UUID userId, ZoneId zone, LocalDate edition) {
    }

    public MemoriesNotificationService(UserRepository userRepository, UserNotificationRepository notificationRepository,
                                       NotificationPreferencesService preferencesService,
                                       NotificationPublisherService publisher, MemoriesService memoriesService) {
        this.userRepository = userRepository;
        this.notificationRepository = notificationRepository;
        this.preferencesService = preferencesService;
        this.publisher = publisher;
        this.memoriesService = memoriesService;
    }

    @Scheduled(every = "15m", concurrentExecution = Scheduled.ConcurrentExecution.SKIP, identity = "memories-notification")
    void notifyReady() {
        checkAll(Instant.now());
    }

    /** Notifies every user whose edition is due at {@code now}; each user in their own transaction. */
    void checkAll(Instant now) {
        List<Candidate> due = QuarkusTransaction.requiringNew().call(() -> userRepository.findActiveUsers().stream()
                .filter(user -> preferencesService.getEntityPreferences(user).isMemoriesEnabled())
                .map(user -> dueEdition(user, now))
                .filter(java.util.Objects::nonNull)
                .toList());
        emptyEditions.entrySet().removeIf(entry -> due.stream().noneMatch(candidate ->
                candidate.userId().equals(entry.getKey()) && candidate.edition().equals(entry.getValue().edition())));
        for (Candidate candidate : due) {
            try {
                QuarkusTransaction.requiringNew().run(() -> check(candidate, now));
            } catch (Exception exception) {
                log.warn("Memories notification check failed for user {}: {}", candidate.userId(),
                        exception.getMessage(), exception);
            }
        }
    }

    /** The edition due at {@code now}: from its Sunday at {@link #DELIVERY} until Monday at the same time. */
    private static Candidate dueEdition(UserEntity user, Instant now) {
        ZoneId zone = ZoneId.of(user.getTimezone());
        ZonedDateTime local = now.atZone(zone);
        MemoryEdition edition = MemoryEdition.current(local.toLocalDate());
        ZonedDateTime from = edition.date().atTime(DELIVERY).atZone(zone);
        ZonedDateTime until = from.plusDays(1);
        boolean due = !local.isBefore(from) && local.isBefore(until);
        return due ? new Candidate(user.getId(), zone, edition.date()) : null;
    }

    private void check(Candidate candidate, Instant now) {
        String dedupeKey = "memories:" + candidate.userId() + ":" + candidate.edition();
        Checked empty = emptyEditions.get(candidate.userId());
        if (notificationRepository.findByDedupeKey(dedupeKey).isPresent()
                || (empty != null && empty.edition().equals(candidate.edition())
                && Duration.between(empty.at(), now).compareTo(EMPTY_RECHECK) < 0)) {
            return;
        }
        MemoryEditionDto edition = memoriesService.build(candidate.userId(), candidate.zone(),
                new MemoryEdition(candidate.edition()), true, now);
        // The week itself, shown when nothing stands out, is no reason to notify every Sunday.
        int count = (int) edition.cards().stream().filter(card -> card.subject() != MemorySubject.WEEK).count();
        if (count == 0) {
            emptyEditions.put(candidate.userId(), new Checked(candidate.edition(), now));
            return;
        }
        emptyEditions.remove(candidate.userId());
        UserEntity user = userRepository.findById(candidate.userId());
        NotificationPreferences preferences = preferencesService.getEntityPreferences(user);
        Map<String, Object> metadata = new LinkedHashMap<>();
        metadata.put("editionDate", candidate.edition().toString());
        metadata.put("count", count);
        metadata.put("targetRoute", "/app/memories?edition=" + candidate.edition());
        log.info("Publishing Memories notification for user {} and edition {}", candidate.userId(), candidate.edition());
        publisher.publish(user, NotificationSource.MEMORIES, NotificationType.MEMORIES_READY,
                count == 1 ? "You have 1 memory this week" : "You have " + count + " memories this week",
                "Open GeoPulse to see them.", metadata, dedupeKey, preferences.getMemories());
    }
}
