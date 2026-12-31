package org.github.tess1o.geopulse.testsupport;

import java.sql.Connection;
import java.sql.PreparedStatement;
import java.sql.SQLException;
import java.util.concurrent.TimeUnit;
import javax.sql.DataSource;

/** A second database session that holds locks while a test lets something else run into them. */
public final class OtherSession implements AutoCloseable {

    private final DataSource dataSource;
    private final Connection connection;

    public OtherSession(DataSource dataSource) throws SQLException {
        this.dataSource = dataSource;
        connection = dataSource.getConnection();
        connection.setAutoCommit(false);
    }

    public int execute(String sql, Object... parameters) throws SQLException {
        try (PreparedStatement statement = connection.prepareStatement(sql)) {
            for (int i = 0; i < parameters.length; i++) {
                statement.setObject(i + 1, parameters[i]);
            }
            return statement.executeUpdate();
        }
    }

    public void lock(String sql, Object... parameters) throws SQLException {
        try (PreparedStatement statement = connection.prepareStatement(sql)) {
            for (int i = 0; i < parameters.length; i++) {
                statement.setObject(i + 1, parameters[i]);
            }
            statement.executeQuery().close();
        }
    }

    /** Waits until this many sessions wait for a lock this one holds. */
    public void awaitBlocked(int sessions) throws Exception {
        int pid;
        try (var statement = connection.createStatement(); var row = statement.executeQuery("SELECT pg_backend_pid()")) {
            row.next();
            pid = row.getInt(1);
        }
        long deadline = System.nanoTime() + TimeUnit.SECONDS.toNanos(15);
        try (Connection watcher = dataSource.getConnection();
             PreparedStatement blocked = watcher.prepareStatement("""
                     WITH RECURSIVE waiting AS (
                         SELECT pid FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))
                         UNION SELECT a.pid FROM pg_stat_activity a JOIN waiting w ON w.pid = ANY(pg_blocking_pids(a.pid)))
                     SELECT count(*) FROM waiting""")) {
            blocked.setInt(1, pid);
            while (System.nanoTime() < deadline) {
                try (var row = blocked.executeQuery()) {
                    row.next();
                    if (row.getInt(1) >= sessions) {
                        return;
                    }
                }
                Thread.sleep(20);
            }
        }
        throw new AssertionError("Nothing waited for the lock");
    }

    public void commit() throws SQLException {
        connection.commit();
    }

    @Override
    public void close() throws SQLException {
        try (connection) {
            connection.rollback();
            connection.setAutoCommit(true);
        }
    }
}
