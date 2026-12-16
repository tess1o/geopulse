package org.github.tess1o.geopulse.favorites.service;

import io.agroal.api.AgroalDataSource;
import io.quarkus.narayana.jta.QuarkusTransaction;
import io.quarkus.test.common.QuarkusTestResource;
import io.quarkus.test.junit.QuarkusTest;
import jakarta.inject.Inject;
import org.github.tess1o.geopulse.db.PostgisTestResource;
import org.github.tess1o.geopulse.favorites.model.AddPointToFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.BulkApplyFavoritesDto;
import org.github.tess1o.geopulse.favorites.model.EditFavoriteDto;
import org.github.tess1o.geopulse.favorites.model.FavoritePointDto;
import org.github.tess1o.geopulse.favorites.model.FavoritesEntity;
import org.github.tess1o.geopulse.favorites.repository.FavoritesRepository;
import org.github.tess1o.geopulse.testsupport.GeocodingTestMocks;
import org.github.tess1o.geopulse.testsupport.SerializedDatabaseTest;
import org.github.tess1o.geopulse.testsupport.TestUserFactory;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

import java.sql.Connection;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Timestamp;
import java.time.Duration;
import java.time.Instant;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * Issue #663: an edit of a place's history and a read of it never see half of another edit. Each edit is made on the
 * versions as they are once the history is locked, and a version is listed with the revision of the very state it
 * shows, so an edit checked against that revision cannot overwrite a change its client never saw.
 */
@QuarkusTest
@QuarkusTestResource(PostgisTestResource.class)
@SerializedDatabaseTest
class FavoriteHistoryConcurrencyIntegrationTest {

    private static final Instant END = Instant.parse("2026-09-08T12:00:00Z");

    @Inject FavoriteLocationService favorites;
    @Inject FavoritesRepository favoritesRepository;
    @Inject TestUserFactory testUserFactory;
    @Inject AgroalDataSource dataSource;

    @BeforeEach
    void setUp() {
        GeocodingTestMocks.install();
    }

    @Test
    void aBatchEditWaitingForTheHistoryKeepsTheDatesAnotherEditSetMeanwhile() throws Exception {
        UUID userId = testUserFactory.createUser("history-race-batch").userId();
        long cafe = favorites.addFavorite(userId, new AddPointToFavoritesDto("Dark Horse Coffee", 49.835, 24.075))
                .favoriteId();
        UUID historyId = favorite(cafe).getHistoryId();

        ExecutorService executor = Executors.newSingleThreadExecutor();
        try (Connection other = dataSource.getConnection()) {
            other.setAutoCommit(false);
            // Another edit ends the place at noon, holding the history as every edit does
            execute(other, "SELECT id FROM favorite_history WHERE id = ? FOR UPDATE", historyId);
            execute(other, "UPDATE favorite_locations SET valid_until = ? WHERE id = ?", Timestamp.from(END), cafe);
            execute(other, "UPDATE favorite_history SET revision = revision + 1 WHERE id = ?", historyId);

            // Meanwhile a batch corrects the city, with no revision of its own to check
            Future<?> batch = executor.submit(() -> favorites.applyBulkChanges(userId, cityChange(cafe, "Lviv")));
            awaitBlockedBy(pid(other), batch);
            other.commit();
            batch.get(15, TimeUnit.SECONDS);
        } finally {
            executor.shutdownNow();
        }

        assertThat(favorite(cafe).getCity()).isEqualTo("Lviv");
        assertThat(favorite(cafe).getValidUntil()).as("the end set meanwhile is kept").isEqualTo(END);
    }

    @Test
    void theFavoritesListShowsEachVersionWithTheRevisionOfWhatItShows() throws Exception {
        UUID userId = testUserFactory.createUser("history-race-list").userId();
        long cafe = favorites.addFavorite(userId, new AddPointToFavoritesDto("Dark Horse Coffee", 49.835, 24.075))
                .favoriteId();
        UUID historyId = favorite(cafe).getHistoryId();
        long before = point(favorites.getFavorites(userId).getPoints(), cafe).getHistoryRevision();

        ExecutorService executor = Executors.newSingleThreadExecutor();
        FavoritePointDto listed;
        try (Connection other = dataSource.getConnection()) {
            other.setAutoCommit(false);
            // Holds the revisions back until the rename below commits
            execute(other, "LOCK TABLE favorite_history IN ACCESS EXCLUSIVE MODE");
            Future<List<FavoritePointDto>> list = executor.submit(
                    () -> QuarkusTransaction.requiringNew().call(() -> favorites.getFavorites(userId).getPoints()));
            awaitBlockedBy(pid(other), list);
            execute(other, "UPDATE favorite_locations SET name = 'Vanilla Hair & Beauty' WHERE id = ?", cafe);
            execute(other, "UPDATE favorite_history SET revision = revision + 1 WHERE id = ?", historyId);
            other.commit();
            listed = point(list.get(15, TimeUnit.SECONDS), cafe);
        } finally {
            executor.shutdownNow();
        }

        if (listed.getHistoryRevision() == before) {
            assertThat(listed.getName()).isEqualTo("Dark Horse Coffee");
        } else {
            assertThat(listed.getName()).as("the revision after the rename comes with the new name")
                    .isEqualTo("Vanilla Hair & Beauty");
        }
    }

    private static BulkApplyFavoritesDto cityChange(long favoriteId, String city) {
        EditFavoriteDto changes = new EditFavoriteDto();
        changes.setName("Dark Horse Coffee");
        changes.setCity(city);
        BulkApplyFavoritesDto.Update update = new BulkApplyFavoritesDto.Update();
        update.setFavoriteId(favoriteId);
        update.setChanges(changes);
        BulkApplyFavoritesDto batch = new BulkApplyFavoritesDto();
        batch.setUpdates(List.of(update));
        return batch;
    }

    private static FavoritePointDto point(List<FavoritePointDto> points, long id) {
        return points.stream().filter(point -> point.getId() == id).findFirst().orElseThrow();
    }

    private FavoritesEntity favorite(long id) {
        return QuarkusTransaction.requiringNew().call(() -> favoritesRepository.findById(id));
    }

    private void awaitBlockedBy(int pid, Future<?> blocked) throws Exception {
        Instant deadline = Instant.now().plus(Duration.ofSeconds(15));
        while (Instant.now().isBefore(deadline)) {
            try (Connection connection = dataSource.getConnection();
                 PreparedStatement statement = prepare(connection,
                         "SELECT count(*) FROM pg_stat_activity WHERE ?::int = ANY(pg_blocking_pids(pid))", pid);
                 ResultSet rows = statement.executeQuery()) {
                rows.next();
                if (rows.getLong(1) > 0) {
                    return;
                }
            }
            if (blocked.isDone()) {
                blocked.get();
                throw new AssertionError("The operation finished without waiting for the lock");
            }
            Thread.sleep(50);
        }
        throw new AssertionError("The operation never waited for the lock");
    }

    private static int pid(Connection connection) throws SQLException {
        try (PreparedStatement statement = connection.prepareStatement("SELECT pg_backend_pid()");
             ResultSet rows = statement.executeQuery()) {
            rows.next();
            return rows.getInt(1);
        }
    }

    private static void execute(Connection connection, String sql, Object... parameters) throws SQLException {
        try (PreparedStatement statement = prepare(connection, sql, parameters)) {
            statement.execute();
        }
    }

    private static PreparedStatement prepare(Connection connection, String sql, Object... parameters)
            throws SQLException {
        PreparedStatement statement = connection.prepareStatement(sql);
        for (int i = 0; i < parameters.length; i++) {
            statement.setObject(i + 1, parameters[i]);
        }
        return statement;
    }
}
