import Foundation
import SQLite3

private let sqliteTransient = unsafeBitCast(-1, to: sqlite3_destructor_type.self)

/// A batch of points taken from the queue for one upload request.
public struct UploadBatch: Sendable {
    public var id: Int64
    public var points: [StoredPoint]
    /// How often this point already failed on its own; 0 for a batch of new points.
    public var attempts = 0
    /// The database could not mark the points (e.g. the phone's storage is full): empty, but not because nothing waits.
    public var claimFailed = false
}

/// The local point queue: an append-only SQLite table plus a small key-value table and the event log.
///
/// Every fix is committed before any network work. Before the first unlock after a reboot the database
/// file can't be opened (file protection), so inserts go to an in-memory buffer and are written once the
/// file opens. All methods are synchronous and thread-safe.
///
/// Each point belongs to the connection (server + token) it was recorded for, and is only ever uploaded
/// with that connection. Points recorded while no connection was known (before the first unlock) are
/// only given to a connection with `adoptUnassigned`, which the app calls for the connection that was
/// already set before, never for a newly entered one.
///
/// A point that failed on its own (`setAside`) goes behind the others, and may wait until a time of its own, so
/// it can't block the queue. Only `rejected` points are no longer sent, until the user asks for it.
public final class PointStore: @unchecked Sendable {
    public static let memoryBufferLimit = 500

    private struct Buffered {
        var fix: Fix
        var trigger: PointTrigger
        var battery: Double?
        /// The connection when the fix was recorded, not when it is written.
        var connection: String?
    }

    private let url: URL
    private let lock = NSLock()
    private var db: OpaquePointer?
    private var buffer: [Buffered] = []
    private var dropped = 0
    private var currentConnection: String?

    public init(url: URL) {
        self.url = url
        lock.lock()
        _ = openIfNeeded()
        lock.unlock()
    }

    deinit {
        if let db { sqlite3_close(db) }
    }

    public var isOpen: Bool {
        lock.lock()
        defer { lock.unlock() }
        return openIfNeeded()
    }

    /// The connection new points are recorded for.
    public var connectionId: String? {
        get {
            lock.lock()
            defer { lock.unlock() }
            return currentConnection
        }
        set {
            lock.lock()
            currentConnection = newValue
            lock.unlock()
        }
    }

    /// Gives points recorded without a known connection to this one. Only for the connection that was
    /// active while they were recorded (e.g. after the first unlock); a new connection leaves them parked.
    public func adoptUnassigned(connection: String) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run("UPDATE point SET conn = ? WHERE conn IS NULL AND uploaded_at IS NULL", [.text(connection)])
        for index in buffer.indices where buffer[index].connection == nil {
            buffer[index].connection = connection
        }
    }

    // MARK: - Points

    /// Stores the fix, or keeps it in memory when the database can't be written. Returns false when it
    /// had to be kept in memory.
    @discardableResult
    public func insert(_ fix: Fix, trigger: PointTrigger, battery: Double?) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        if openIfNeeded() {
            flushBufferLocked()
            if buffer.isEmpty,
                insertLocked(
                    Buffered(
                        fix: fix, trigger: trigger, battery: battery,
                        connection: currentConnection))
            {
                return true
            }
        }
        if buffer.count >= Self.memoryBufferLimit {
            buffer.removeFirst()
            dropped += 1
        }
        buffer.append(Buffered(fix: fix, trigger: trigger, battery: battery, connection: currentConnection))
        return false
    }

    /// Writes buffered points once the database can be opened, all or nothing. Returns how many were written.
    @discardableResult
    public func flushBuffer() -> Int {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return 0 }
        return flushBufferLocked()
    }

    public var bufferedCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return buffer.count
    }

    /// Points lost since launch because the memory buffer was full while the database could not be written.
    public var droppedFromBuffer: Int {
        lock.lock()
        defer { lock.unlock() }
        return dropped
    }

    /// Points waiting for this connection (including points still in memory).
    public func pendingCount(connection: String?) -> Int {
        lock.lock()
        defer { lock.unlock() }
        let buffered = buffer.filter { $0.connection == connection }.count
        guard let connection else { return buffered }
        let stored =
            openIfNeeded()
            ? Int(
                scalarInt(
                    "SELECT COUNT(*) FROM point WHERE uploaded_at IS NULL AND rejected = 0 AND conn = ?",
                    [.text(connection)]) ?? 0)
            : 0
        return stored + buffered
    }

    /// Points recorded for a different server or token, which this connection must not send.
    public func parkedCount(connection: String?) -> Int {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return 0 }
        return Int(
            scalarInt(
                "SELECT COUNT(*) FROM point WHERE uploaded_at IS NULL AND conn IS NOT ?",
                [connection.map(Value.text) ?? .null]) ?? 0)
    }

    /// The user chose to send points of a previous connection with this one.
    public func adoptParked(connection: String) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run(
            """
            UPDATE point SET conn = ?, rejected = 0, attempts = 0, retry_at = NULL
            WHERE uploaded_at IS NULL AND conn IS NOT ?
            """, [.text(connection), .text(connection)])
    }

    /// The same user on the same server got a new token: what waits for the old one goes with the new one.
    /// Points of other connections stay parked.
    public func moveUnsent(from old: String, to new: String) {
        lock.lock()
        defer { lock.unlock() }
        for index in buffer.indices where buffer[index].connection == old {
            buffer[index].connection = new
        }
        guard openIfNeeded() else { return }
        run("UPDATE point SET conn = ? WHERE uploaded_at IS NULL AND conn = ?", [.text(new), .text(old)])
    }

    /// The user chose to delete points of a previous connection.
    public func deleteParked(connection: String?) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run(
            "DELETE FROM point WHERE uploaded_at IS NULL AND conn IS NOT ?",
            [connection.map(Value.text) ?? .null])
    }

    /// Deletes every point on this phone, uploaded or not (the account they belong to was deleted).
    public func deleteAllPoints() {
        lock.lock()
        defer { lock.unlock() }
        buffer = []
        guard openIfNeeded() else { return }
        run("DELETE FROM point", [])
    }

    /// Points an upload could send now: `pendingCount` without those set aside until later.
    public func sendableCount(connection: String, now: Date) -> Int {
        lock.lock()
        defer { lock.unlock() }
        let buffered = buffer.filter { $0.connection == connection }.count
        guard openIfNeeded() else { return buffered }
        let stored = scalarInt(
            "SELECT COUNT(*) FROM point WHERE uploaded_at IS NULL AND rejected = 0 AND conn = ? AND \(Self.notWaiting)",
            [.text(connection)] + Self.notWaitingValues(now))
        return Int(stored ?? 0) + buffered
    }

    /// Takes up to `limit` pending points of the connection, oldest first, and marks them as one batch. Points that
    /// failed on their own before come after all others, one at a time.
    public func takeBatch(limit: Int, connection: String, now: Date = Date()) -> UploadBatch {
        lock.lock()
        defer { lock.unlock() }
        var batch = UploadBatch(id: Int64.random(in: 1...Int64.max), points: [])
        let free = "uploaded_at IS NULL AND rejected = 0 AND batch_id IS NULL AND conn = ?"
        func claim(_ condition: String, _ values: [Value]) -> Bool {
            run(
                "UPDATE point SET batch_id = ? WHERE id IN (SELECT id FROM point WHERE \(free) AND \(condition))",
                [.int(batch.id), .text(connection)] + values)
        }
        guard openIfNeeded(), claim("attempts = 0 ORDER BY ts LIMIT ?", [.int(Int64(limit))]) else {
            batch.claimFailed = true
            return batch
        }
        if changes() == 0 {
            let retry = "attempts > 0 AND \(Self.notWaiting) ORDER BY attempts, ts LIMIT 1"
            guard claim(retry, Self.notWaitingValues(now)) else {
                batch.claimFailed = true
                return batch
            }
            batch.attempts = Int(scalarInt("SELECT attempts FROM point WHERE batch_id = ?", [.int(batch.id)]) ?? 0)
        }
        batch.points = queryPoints(
            "SELECT \(Self.pointColumns) FROM point WHERE batch_id = ? ORDER BY ts",
            [.int(batch.id)])
        return batch
    }

    /// The longest a point is set aside.
    public static let longestWait: TimeInterval = 24 * 3_600

    /// Not set aside until later. A time further ahead than any wait means the clock was changed: don't trust it.
    private static let notWaiting = "(retry_at IS NULL OR retry_at <= ? OR retry_at > ?)"

    private static func notWaitingValues(_ now: Date) -> [Value] {
        [.double(now.timeIntervalSince1970), .double(now.timeIntervalSince1970 + longestWait)]
    }

    /// A point failed on its own: it goes behind the others, and waits until `retryAt` when the server takes others.
    public func setAside(batchId: Int64, retryAt: Date?) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run(
            "UPDATE point SET attempts = attempts + 1, retry_at = ?, batch_id = NULL WHERE batch_id = ?",
            [.optional(retryAt?.timeIntervalSince1970), .int(batchId)])
    }

    /// The user wants everything sent now: points set aside until later don't wait any longer.
    public func endWaits(connection: String) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run("UPDATE point SET retry_at = NULL WHERE retry_at IS NOT NULL AND conn = ?", [.text(connection)])
    }

    /// Points of this connection the server refused (see `markRejected`).
    public func rejectedCount(connection: String?) -> Int {
        lock.lock()
        defer { lock.unlock() }
        guard let connection, openIfNeeded() else { return 0 }
        return Int(
            scalarInt(
                "SELECT COUNT(*) FROM point WHERE uploaded_at IS NULL AND rejected = 1 AND conn = ?",
                [.text(connection)]) ?? 0)
    }

    /// The user chose to send the refused points again (e.g. after a server update).
    public func retryRejected(connection: String) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run(
            """
            UPDATE point SET rejected = 0, attempts = 0, retry_at = NULL
            WHERE uploaded_at IS NULL AND rejected = 1 AND conn = ?
            """, [.text(connection)])
    }

    /// Returns false when the database could not record it (the points stay claimed until the next launch).
    @discardableResult
    public func markUploaded(batchId: Int64, at date: Date) -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return false }
        return run(
            "UPDATE point SET uploaded_at = ?, batch_id = NULL WHERE batch_id = ?",
            [.double(date.timeIntervalSince1970), .int(batchId)])
    }

    public func releaseBatch(batchId: Int64) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run("UPDATE point SET batch_id = NULL WHERE batch_id = ?", [.int(batchId)])
    }

    /// GeoPulse refused this point on its own while it takes others. It stays on the phone, and is only sent again
    /// when the user asks (`retryRejected`).
    public func markRejected(batchId: Int64) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run("UPDATE point SET rejected = 1, batch_id = NULL WHERE batch_id = ?", [.int(batchId)])
    }

    /// No upload survives a relaunch, so batches left over from the previous process go back to pending.
    /// Returns false when the database can't be opened yet (before the first unlock): call it again later.
    @discardableResult
    public func releaseAllBatches() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return false }
        return exec("UPDATE point SET batch_id = NULL WHERE batch_id IS NOT NULL")
    }

    public struct PruneResult: Equatable, Sendable {
        public var points = 0
        public var events = 0
        public var batterySamples = 0
    }

    /// Deletes uploaded points, log events and battery samples older than the date, and the oldest events
    /// beyond `maxEvents`. Pending points are never deleted.
    @discardableResult
    public func pruneUploaded(before date: Date, maxEvents: Int = 50_000) -> PruneResult {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return PruneResult() }
        let cutoff = Value.double(date.timeIntervalSince1970)
        var result = PruneResult()
        if run("DELETE FROM point WHERE uploaded_at IS NOT NULL AND ts < ?", [cutoff]) { result.points = changes() }
        if run("DELETE FROM event WHERE ts < ?", [cutoff]) { result.events = changes() }
        if run(
            "DELETE FROM event WHERE id NOT IN (SELECT id FROM event ORDER BY id DESC LIMIT ?)",
            [.int(Int64(maxEvents))])
        {
            result.events += changes()
        }
        if run("DELETE FROM battery WHERE ts < ?", [cutoff]) { result.batterySamples = changes() }
        return result
    }

    private func changes() -> Int {
        db.map { Int(sqlite3_changes($0)) } ?? 0
    }

    public func points(from: Date, to: Date) -> [StoredPoint] {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return [] }
        return queryPoints(
            "SELECT \(Self.pointColumns) FROM point WHERE ts >= ? AND ts < ? ORDER BY ts",
            [.double(from.timeIntervalSince1970), .double(to.timeIntervalSince1970)])
    }

    public func lastPoint() -> StoredPoint? {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return nil }
        return queryPoints("SELECT \(Self.pointColumns) FROM point ORDER BY ts DESC LIMIT 1", []).first
    }

    // MARK: - Battery log

    public func logBattery(_ sample: BatterySample) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run(
            "INSERT INTO battery (ts, level, charging, low_power, phase) VALUES (?, ?, ?, ?, ?)",
            [
                .double(sample.timestamp.timeIntervalSince1970), .double(sample.level), .int(sample.charging ? 1 : 0),
                .int(sample.lowPowerMode ? 1 : 0), .text(sample.phase.rawValue)
            ])
    }

    public func batterySamples(since: Date) -> [BatterySample] {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded(),
            let stmt = prepare(
                "SELECT ts, level, charging, low_power, phase FROM battery WHERE ts >= ? ORDER BY ts",
                [.double(since.timeIntervalSince1970)])
        else { return [] }
        defer { sqlite3_finalize(stmt) }
        var samples: [BatterySample] = []
        while sqlite3_step(stmt) == SQLITE_ROW {
            samples.append(
                BatterySample(
                    timestamp: Date(timeIntervalSince1970: sqlite3_column_double(stmt, 0)),
                    level: sqlite3_column_double(stmt, 1),
                    charging: sqlite3_column_int(stmt, 2) != 0,
                    lowPowerMode: sqlite3_column_int(stmt, 3) != 0,
                    phase: TrackerPhase(rawValue: String(cString: sqlite3_column_text(stmt, 4))) ?? .idle))
        }
        return samples
    }

    // MARK: - Event log

    public func log(_ message: String, at date: Date = Date()) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        run("INSERT INTO event (ts, message) VALUES (?, ?)", [.double(date.timeIntervalSince1970), .text(message)])
    }

    public func recentEvents(limit: Int) -> [LogEvent] {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded(),
            let stmt = prepare(
                "SELECT id, ts, message FROM event ORDER BY id DESC LIMIT ?",
                [.int(Int64(limit))])
        else { return [] }
        defer { sqlite3_finalize(stmt) }
        var events: [LogEvent] = []
        while sqlite3_step(stmt) == SQLITE_ROW {
            events.append(
                LogEvent(
                    id: sqlite3_column_int64(stmt, 0),
                    timestamp: Date(timeIntervalSince1970: sqlite3_column_double(stmt, 1)),
                    message: String(cString: sqlite3_column_text(stmt, 2))))
        }
        return events
    }

    // MARK: - Key-value

    public func value(forKey key: String) -> String? {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded(), let stmt = prepare("SELECT v FROM kv WHERE k = ?", [.text(key)]) else { return nil }
        defer { sqlite3_finalize(stmt) }
        guard sqlite3_step(stmt) == SQLITE_ROW, let text = sqlite3_column_text(stmt, 0) else { return nil }
        return String(cString: text)
    }

    public func setValue(_ value: String?, forKey key: String) {
        lock.lock()
        defer { lock.unlock() }
        guard openIfNeeded() else { return }
        if let value {
            run(
                "INSERT INTO kv (k, v) VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v",
                [.text(key), .text(value)])
        } else {
            run("DELETE FROM kv WHERE k = ?", [.text(key)])
        }
    }

    // MARK: - SQLite plumbing (call with the lock held)

    private static let pointColumns =
        "id, ts, lat, lon, h_acc, alt, v_acc, speed, course, battery, trig, uploaded_at"

    private enum Value {
        case int(Int64)
        case double(Double)
        case text(String)
        case null

        static func optional(_ value: Double?) -> Value { value.map(Value.double) ?? .null }
    }

    private func openIfNeeded() -> Bool {
        if db != nil { return true }
        do {
            try FileManager.default.createDirectory(
                at: url.deletingLastPathComponent(),
                withIntermediateDirectories: true)
        } catch {
            return false
        }
        var handle: OpaquePointer?
        let flags = SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX
        guard sqlite3_open_v2(url.path, &handle, flags, nil) == SQLITE_OK, let handle else {
            if let handle { sqlite3_close(handle) }
            return false
        }
        db = handle
        // Before the first unlock the file exists but can't be read: the first statement fails.
        guard exec("PRAGMA journal_mode = WAL") else {
            sqlite3_close(handle)
            db = nil
            return false
        }
        exec("PRAGMA synchronous = NORMAL")
        exec(
            """
            CREATE TABLE IF NOT EXISTS point (
              id INTEGER PRIMARY KEY AUTOINCREMENT,
              ts REAL NOT NULL, lat REAL NOT NULL, lon REAL NOT NULL, h_acc REAL NOT NULL,
              alt REAL, v_acc REAL, speed REAL, course REAL, battery REAL,
              trig TEXT NOT NULL, batch_id INTEGER, uploaded_at REAL, rejected INTEGER NOT NULL DEFAULT 0, conn TEXT,
              attempts INTEGER NOT NULL DEFAULT 0, retry_at REAL)
            """)
        // Added after the first builds; fails harmlessly when the column exists.
        exec("ALTER TABLE point ADD COLUMN conn TEXT")
        exec("ALTER TABLE point ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0")
        exec("ALTER TABLE point ADD COLUMN retry_at REAL")
        exec("CREATE INDEX IF NOT EXISTS point_pending ON point(uploaded_at, rejected, ts)")
        exec("CREATE INDEX IF NOT EXISTS point_batch ON point(batch_id)")
        // The newest point (Status screen, after every stored point) without scanning the table.
        exec("CREATE INDEX IF NOT EXISTS point_ts ON point(ts)")
        exec("CREATE TABLE IF NOT EXISTS event (id INTEGER PRIMARY KEY AUTOINCREMENT, ts REAL NOT NULL, message TEXT NOT NULL)")
        exec("CREATE TABLE IF NOT EXISTS kv (k TEXT PRIMARY KEY, v TEXT NOT NULL)")
        exec(
            """
            CREATE TABLE IF NOT EXISTS battery (ts REAL NOT NULL, level REAL NOT NULL, charging INTEGER NOT NULL,
              low_power INTEGER NOT NULL, phase TEXT NOT NULL)
            """)
        applyFileProtection()
        return true
    }

    /// Fixes arrive while the phone is locked: the database must stay writable after the first unlock.
    private func applyFileProtection() {
        #if os(iOS)
        for suffix in ["", "-wal", "-shm"] {
            let path = url.path + suffix
            guard FileManager.default.fileExists(atPath: path) else { continue }
            try? FileManager.default.setAttributes(
                [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication], ofItemAtPath: path)
        }
        #endif
    }

    private func insertLocked(_ point: Buffered) -> Bool {
        let fix = point.fix
        return run(
            """
            INSERT INTO point (ts, lat, lon, h_acc, alt, v_acc, speed, course, battery, trig, conn)
            VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
            """,
            [
                .double(fix.timestamp.timeIntervalSince1970), .double(fix.latitude), .double(fix.longitude),
                .double(fix.horizontalAccuracy), .optional(fix.altitude), .optional(fix.verticalAccuracy),
                .optional(fix.speed), .optional(fix.course), .optional(point.battery),
                .text(point.trigger.rawValue), point.connection.map(Value.text) ?? .null
            ])
    }

    /// All buffered points in one transaction; on any failure they all stay buffered.
    @discardableResult
    private func flushBufferLocked() -> Int {
        guard !buffer.isEmpty else { return 0 }
        guard exec("BEGIN IMMEDIATE") else { return 0 }
        for point in buffer where !insertLocked(point) {
            exec("ROLLBACK")
            return 0
        }
        guard exec("COMMIT") else {
            exec("ROLLBACK")
            return 0
        }
        let written = buffer.count
        buffer.removeAll()
        return written
    }

    @discardableResult
    private func exec(_ sql: String) -> Bool {
        sqlite3_exec(db, sql, nil, nil, nil) == SQLITE_OK
    }

    private func prepare(_ sql: String, _ values: [Value]) -> OpaquePointer? {
        var stmt: OpaquePointer?
        guard sqlite3_prepare_v2(db, sql, -1, &stmt, nil) == SQLITE_OK else { return nil }
        for (index, value) in values.enumerated() {
            let position = Int32(index + 1)
            switch value {
            case .int(let v): sqlite3_bind_int64(stmt, position, v)
            case .double(let v): sqlite3_bind_double(stmt, position, v)
            case .text(let v): sqlite3_bind_text(stmt, position, v, -1, sqliteTransient)
            case .null: sqlite3_bind_null(stmt, position)
            }
        }
        return stmt
    }

    @discardableResult
    private func run(_ sql: String, _ values: [Value]) -> Bool {
        guard let stmt = prepare(sql, values) else { return false }
        defer { sqlite3_finalize(stmt) }
        return sqlite3_step(stmt) == SQLITE_DONE
    }

    private func scalarInt(_ sql: String, _ values: [Value] = []) -> Int64? {
        guard let stmt = prepare(sql, values) else { return nil }
        defer { sqlite3_finalize(stmt) }
        return sqlite3_step(stmt) == SQLITE_ROW ? sqlite3_column_int64(stmt, 0) : nil
    }

    private func queryPoints(_ sql: String, _ values: [Value]) -> [StoredPoint] {
        guard let stmt = prepare(sql, values) else { return [] }
        defer { sqlite3_finalize(stmt) }
        func optionalDouble(_ column: Int32) -> Double? {
            sqlite3_column_type(stmt, column) == SQLITE_NULL ? nil : sqlite3_column_double(stmt, column)
        }
        var points: [StoredPoint] = []
        while sqlite3_step(stmt) == SQLITE_ROW {
            let fix = Fix(
                timestamp: Date(timeIntervalSince1970: sqlite3_column_double(stmt, 1)),
                latitude: sqlite3_column_double(stmt, 2),
                longitude: sqlite3_column_double(stmt, 3),
                horizontalAccuracy: sqlite3_column_double(stmt, 4),
                altitude: optionalDouble(5), verticalAccuracy: optionalDouble(6),
                speed: optionalDouble(7), course: optionalDouble(8))
            let trigger = PointTrigger(rawValue: String(cString: sqlite3_column_text(stmt, 10))) ?? .moving
            points.append(
                StoredPoint(
                    id: sqlite3_column_int64(stmt, 0), fix: fix, trigger: trigger,
                    battery: optionalDouble(9),
                    uploadedAt: optionalDouble(11).map(Date.init(timeIntervalSince1970:))))
        }
        return points
    }
}
