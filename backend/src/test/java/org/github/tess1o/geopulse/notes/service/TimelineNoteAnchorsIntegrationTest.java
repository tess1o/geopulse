package org.github.tess1o.geopulse.notes.service;

import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.junit.jupiter.api.Test;
import io.quarkus.test.junit.TestProfile;
import jakarta.persistence.EntityManagerFactory;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.notes.model.NoteAnchorType;
import org.github.tess1o.geopulse.notes.model.NoteDto;
import org.github.tess1o.geopulse.notes.model.TimelineNoteEntity;
import org.github.tess1o.geopulse.testsupport.HibernateStatisticsTestProfile;
import org.github.tess1o.geopulse.testsupport.TimelineSeeder;
import org.github.tess1o.geopulse.user.model.UserEntity;
import io.quarkus.narayana.jta.QuarkusTransaction;
import jakarta.persistence.EntityManager;
import org.hibernate.SessionFactory;

import java.time.Duration;
import java.time.Instant;
import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;

/** Finding the stay or trip a note belongs to. */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@TestProfile(HibernateStatisticsTestProfile.class)
@SerializedDatabaseTest
class TimelineNoteAnchorsIntegrationTest {

    private static final Instant MORNING = Instant.parse("2026-03-01T08:00:00Z");

    @Inject TimelineNoteService notes;
    @Inject TimelineNoteAnchorReattachmentService reattachment;
    @Inject TimelineSeeder seed;
    @Inject EntityManager em;
    @Inject EntityManagerFactory factory;

    /** A search without dates covers years, so it must not load the whole timeline to place a few notes. */
    @Test
    void aSearchLoadsOnlyWhatIsAroundTheNotesWithoutALocation() throws Exception {
        UserEntity user = seed.user("note-history", "UTC");
        FavoritesEntity home = seed.favorite(user, "Home", null, null, 50.45, 30.52);
        QuarkusTransaction.requiringNew().run(() -> {
            for (int day = 0; day < 400; day++) {
                seed.stay(user, home, MORNING.minus(Duration.ofDays(day)), 7200);
                seed.trip(user, MORNING.minus(Duration.ofDays(day)).plusSeconds(7300), 1000, 600, "WALK");
            }
        });
        seed.note(user, "First", MORNING.minus(Duration.ofDays(399)).plusSeconds(60), null, null);
        seed.note(user, "During the trip", MORNING.minus(Duration.ofDays(200)).plusSeconds(7600), null, null);
        seed.note(user, "Afterwards", MORNING.plusSeconds(9000), null, null);
        var statistics = factory.unwrap(SessionFactory.class).getStatistics();
        statistics.clear();

        List<NoteDto> found = QuarkusTransaction.requiringNew().call(() ->
                notes.searchNotes(user.getId(), Instant.EPOCH, Instant.now(), false, 50, null, null, null).join().getNotes());

        assertThat(found).extracting(NoteDto::getTitle).containsExactly("First", "During the trip", "Afterwards");
        assertThat(found).extracting(NoteDto::getAnchorType).containsExactly(NoteAnchorType.STAY, NoteAnchorType.TRIP, NoteAnchorType.TIMESTAMP);
        assertThat(found).allSatisfy(note -> assertThat(note.getLatitude()).isNotNull());
        assertThat(statistics.getEntityLoadCount()).isLessThan(60);
    }

    /** A rebuild makes new rows of all stays and trips. Every note finds its own again, also when it is not the only one. */
    @Test
    void allNotesOfAStayOrTripFindItAgain() {
        UserEntity user = seed.user("note-anchors", "UTC");
        FavoritesEntity home = seed.favorite(user, "Home", null, null, 50.45, 30.52);
        long stay = seed.stay(user, home, MORNING, 7200).getId();
        seed.stay(user, home, MORNING.plusSeconds(10_000), 7200); // the same place, two hours later
        long trip = seed.trip(user, MORNING.plusSeconds(7300), 1000, 600, "WALK").getId();
        for (String title : List.of("one", "two")) {
            unmatched(user, title, NoteAnchorType.STAY, MORNING, 7200);
            unmatched(user, title, NoteAnchorType.TRIP, MORNING.plusSeconds(7300), 600);
        }

        QuarkusTransaction.requiringNew().run(() -> reattachment.reattachAnchoredNotes(user.getId()));

        assertThat(anchors(user, "stay_id")).containsExactly(stay, stay);
        assertThat(anchors(user, "trip_id")).containsExactly(trip, trip);
    }

    private void unmatched(UserEntity user, String title, NoteAnchorType type, Instant start, long seconds) {
        QuarkusTransaction.requiringNew().run(() -> {
            TimelineNoteEntity note = em.find(TimelineNoteEntity.class, seed.note(user, title, start, null, null).getId());
            note.setAnchorType(type);
            note.setSourceItemStartTime(start);
            note.setSourceItemDurationSeconds(seconds);
            note.setSourceDistanceMeters(1000L);
            note.setSourceStartLatitude(type == NoteAnchorType.STAY ? 50.45 : 50.4501);
            note.setSourceStartLongitude(type == NoteAnchorType.STAY ? 30.52 : 30.5234);
            note.setSourceEndLatitude(50.4550);
            note.setSourceEndLongitude(30.5300);
        });
    }

    @SuppressWarnings("unchecked")
    private List<Long> anchors(UserEntity user, String column) {
        return QuarkusTransaction.requiringNew().call(() -> em.createNativeQuery("SELECT " + column + " FROM timeline_notes WHERE user_id = ?1 AND "
                + column + " IS NOT NULL ORDER BY id", Long.class).setParameter(1, user.getId()).getResultList());
    }
}
