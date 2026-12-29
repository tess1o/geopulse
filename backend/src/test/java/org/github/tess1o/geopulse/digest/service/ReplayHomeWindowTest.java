package org.github.tess1o.geopulse.digest.service;

import org.github.tess1o.geopulse.digest.service.ReplayJourneys.Place;
import org.github.tess1o.geopulse.streaming.repository.TimelineStayRepository.StayPlace;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;

import java.time.Duration;
import java.time.Instant;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Random;

import static org.junit.jupiter.api.Assertions.assertEquals;

@Tag("unit")
class ReplayHomeWindowTest {

    private static final ZoneId KYIV = ZoneId.of("Europe/Kyiv");

    @Test
    void findsTheSameHomeAsAFullScanForWindowsThatMoveForward() {
        for (int seed = 0; seed < 200; seed++) {
            Random random = new Random(seed);
            List<StayPlace> stays = randomStays(random);
            int[] nights = stays.stream()
                    .mapToInt(stay -> ReplayJourneys.nights(stay.start(), stay.end(), KYIV)).toArray();
            boolean[] away = new boolean[stays.size()];
            ReplayJourneys.HomeWindow window = new ReplayJourneys.HomeWindow(stays, nights, away, KYIV);
            Instant at = stays.getFirst().start().minus(Duration.ofDays(random.nextInt(120)));
            Instant last = stays.getLast().end().plus(Duration.ofDays(120));
            while (at.isBefore(last)) {
                assertEquals(scan(stays, nights, away, at), window.at(at), "seed " + seed + " at " + at);
                if (random.nextInt(4) == 0) {
                    int index = random.nextInt(stays.size());
                    int end = Math.min(stays.size(), index + 1 + random.nextInt(4));
                    for (int i = index; i < end; i++) {
                        away[i] = true;
                        window.markAway(i);
                    }
                }
                at = at.plus(Duration.ofMinutes(random.nextInt(4) == 0 ? 0 : random.nextInt(4 * 24 * 60)));
            }
        }
    }

    /** Overlapping, long, zero-length and back-to-back stays at a handful of places, oldest first. */
    private static List<StayPlace> randomStays(Random random) {
        List<StayPlace> stays = new ArrayList<>();
        Instant start = Instant.parse("2025-01-01T00:00:00Z").plus(Duration.ofMinutes(random.nextInt(100_000)));
        int count = 20 + random.nextInt(200);
        for (int i = 0; i < count; i++) {
            long seconds = switch (random.nextInt(5)) {
                case 0 -> 0;
                case 1 -> random.nextInt(4 * 3600);
                case 2 -> random.nextInt(3 * 86_400);
                case 3 -> random.nextInt(40 * 86_400);
                default -> 8 * 3600 + random.nextInt(8 * 3600);
            };
            int place = random.nextInt(6);
            Long favoriteId = place < 3 ? (long) place : null;
            Long geocodingId = place == 3 || place == 4 ? (long) place : null;
            stays.add(new StayPlace(start, seconds, 50 + place + random.nextDouble() * 0.001, 30 + place,
                    "Place " + place + " #" + i, favoriteId, geocodingId, "City " + place));
            // Mostly after the previous stay ends, sometimes inside it.
            long step = random.nextInt(6) == 0 ? random.nextInt((int) Math.max(1, seconds)) : seconds + random.nextInt(86_400);
            start = start.plusSeconds(step);
        }
        stays.sort(Comparator.comparing(StayPlace::start));
        return stays;
    }

    /** The full scan {@code ReplayJourneys.homeAround} did before the window: the reference result. */
    private static Place scan(List<StayPlace> stays, int[] nights, boolean[] awayStays, Instant at) {
        Instant from = at.minus(ReplayJourneys.HOME_WINDOW);
        Instant to = at.plus(ReplayJourneys.HOME_WINDOW);
        Map<String, Integer> nightsByPlace = new LinkedHashMap<>();
        Map<String, StayPlace> latestByPlace = new LinkedHashMap<>();
        for (int i = 0; i < stays.size(); i++) {
            StayPlace stay = stays.get(i);
            if (!stay.start().isBefore(to)) {
                break;
            }
            if (awayStays[i] || stay.end().isBefore(from)) {
                continue;
            }
            int stayNights = stay.end().isAfter(to) || stay.start().isBefore(from)
                    ? ReplayJourneys.nights(max(stay.start(), from), min(stay.end(), to), KYIV)
                    : nights[i];
            String key = ReplayJourneys.placeKey(stay);
            nightsByPlace.merge(key, stayNights, Integer::sum);
            latestByPlace.put(key, stay);
        }
        return nightsByPlace.entrySet().stream()
                .filter(entry -> entry.getValue() > 0)
                .max(Map.Entry.comparingByValue())
                .map(entry -> {
                    StayPlace stay = latestByPlace.get(entry.getKey());
                    return new Place(entry.getKey(), stay.name(), stay.latitude(), stay.longitude());
                })
                .orElse(null);
    }

    private static Instant min(Instant first, Instant second) {
        return first.isBefore(second) ? first : second;
    }

    private static Instant max(Instant first, Instant second) {
        return first.isAfter(second) ? first : second;
    }
}
