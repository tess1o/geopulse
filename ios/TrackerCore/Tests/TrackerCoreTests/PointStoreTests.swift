import SQLite3
import XCTest

@testable import TrackerCore

final class PointStoreTests: XCTestCase {
    private var url: URL!
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    override func setUp() {
        url = FileManager.default.temporaryDirectory
            .appendingPathComponent("store-\(UUID().uuidString)/points.sqlite")
    }

    private func fix(_ seconds: TimeInterval, accuracy: Double = 8) -> Fix {
        Fix(
            timestamp: t0.addingTimeInterval(seconds), latitude: 49.84, longitude: 24.03,
            horizontalAccuracy: accuracy, altitude: nil, speed: nil)
    }

    func testBatchesAreTakenOldestFirstAndNotTwice() {
        let store = PointStore(url: url)
        store.connectionId = "c"
        store.insert(fix(20), trigger: .moving, battery: nil)
        store.insert(fix(10), trigger: .heartbeat, battery: 50)
        store.insert(fix(30), trigger: .departure, battery: nil)

        let first = store.takeBatch(limit: 2, connection: "c")
        XCTAssertEqual(first.points.map(\.fix.timestamp), [t0.addingTimeInterval(10), t0.addingTimeInterval(20)])
        XCTAssertEqual(first.points.first?.trigger, .heartbeat)
        XCTAssertEqual(first.points.first?.battery, 50)
        XCTAssertNil(first.points.first?.fix.altitude)

        let second = store.takeBatch(limit: 2, connection: "c")
        XCTAssertEqual(second.points.count, 1, "points in an open batch are not taken again")

        store.markUploaded(batchId: first.id, at: t0)
        store.releaseBatch(batchId: second.id)
        XCTAssertEqual(store.pendingCount(connection: "c"), 1)
    }

    func testBatchesLeftByAPreviousProcessGoBackToPending() {
        let store = PointStore(url: url)
        store.connectionId = "c"
        store.insert(fix(0), trigger: .moving, battery: nil)
        _ = store.takeBatch(limit: 10, connection: "c")
        XCTAssertTrue(store.takeBatch(limit: 10, connection: "c").points.isEmpty)

        let relaunched = PointStore(url: url)
        relaunched.connectionId = "c"
        relaunched.releaseAllBatches()
        XCTAssertEqual(relaunched.takeBatch(limit: 10, connection: "c").points.count, 1)
    }

    func testPruneDeletesOnlyOldUploadedPoints() {
        let store = PointStore(url: url)
        store.connectionId = "c"
        store.insert(fix(0), trigger: .moving, battery: nil)
        store.insert(fix(1), trigger: .moving, battery: nil)
        store.insert(fix(100), trigger: .moving, battery: nil)
        let batch = store.takeBatch(limit: 1, connection: "c")
        store.markUploaded(batchId: batch.id, at: t0)

        store.pruneUploaded(before: t0.addingTimeInterval(50))
        let left = store.points(from: t0, to: t0.addingTimeInterval(1_000))
        XCTAssertEqual(
            left.map(\.fix.timestamp), [t0.addingTimeInterval(1), t0.addingTimeInterval(100)],
            "the old pending point stays")
    }

    func testBufferedPointsStayBufferedUntilTheyAreCommitted() throws {
        let store = PointStore(url: url)
        store.connectionId = "c"
        // Make inserts fail, as a full disk or a database error would.
        try sql("CREATE TRIGGER fail_inserts BEFORE INSERT ON point BEGIN SELECT RAISE(ABORT, 'disk full'); END")

        XCTAssertFalse(store.insert(fix(0), trigger: .moving, battery: nil))
        XCTAssertFalse(store.insert(fix(1), trigger: .moving, battery: nil))
        XCTAssertEqual(store.flushBuffer(), 0, "a failed flush reports nothing written")
        XCTAssertEqual(store.bufferedCount, 2, "and keeps every point")

        try sql("DROP TRIGGER fail_inserts")
        XCTAssertEqual(store.flushBuffer(), 2)
        XCTAssertEqual(store.bufferedCount, 0)
        XCTAssertEqual(store.takeBatch(limit: 10, connection: "c").points.count, 2)
    }

    func testPointsWithoutAConnectionStayParkedUntilAdoptedExplicitly() {
        let store = PointStore(url: url)
        store.insert(fix(0), trigger: .moving, battery: nil)  // connection unknown, e.g. before the first unlock
        store.connectionId = "new"
        XCTAssertEqual(store.pendingCount(connection: "new"), 0, "a newly entered connection doesn't get them")
        XCTAssertEqual(store.parkedCount(connection: "new"), 1)

        store.adoptUnassigned(connection: "new")
        XCTAssertEqual(store.pendingCount(connection: "new"), 1)
    }

    func testBufferedPointsKeepTheConnectionTheyWereRecordedFor() throws {
        let store = PointStore(url: url)
        store.connectionId = "a"
        try sql("CREATE TRIGGER fail_inserts BEFORE INSERT ON point BEGIN SELECT RAISE(ABORT, 'disk full'); END")
        store.insert(fix(0), trigger: .moving, battery: nil)  // buffered while connection a is active

        store.connectionId = "b"
        try sql("DROP TRIGGER fail_inserts")
        XCTAssertEqual(store.flushBuffer(), 1)
        XCTAssertEqual(store.pendingCount(connection: "b"), 0, "written after the switch, but recorded for a")
        XCTAssertEqual(store.pendingCount(connection: "a"), 1)
    }

    /// Runs SQL on the store's database through a second connection.
    private func sql(_ statement: String) throws {
        var db: OpaquePointer?
        guard sqlite3_open(url.path, &db) == SQLITE_OK else { throw NSError(domain: "sqlite", code: 1) }
        defer { sqlite3_close(db) }
        guard sqlite3_exec(db, statement, nil, nil, nil) == SQLITE_OK else {
            throw NSError(domain: "sqlite", code: 2, userInfo: [NSLocalizedDescriptionKey: String(cString: sqlite3_errmsg(db))])
        }
    }

    func testKeyValueAndLog() {
        let store = PointStore(url: url)
        store.connectionId = "c"
        store.setValue("3", forKey: "k")
        XCTAssertEqual(store.value(forKey: "k"), "3")
        store.setValue(nil, forKey: "k")
        XCTAssertNil(store.value(forKey: "k"))

        store.log("first", at: t0)
        store.log("second", at: t0.addingTimeInterval(1))
        XCTAssertEqual(store.recentEvents(limit: 10).map(\.message), ["second", "first"])
    }

    func testPruneReportsWhatItDeletedAndCapsTheLog() {
        let store = PointStore(url: url)
        store.connectionId = "c"
        store.insert(fix(0), trigger: .moving, battery: nil)
        let batch = store.takeBatch(limit: 1, connection: "c")
        store.markUploaded(batchId: batch.id, at: t0)
        for i in 0..<5 { store.log("event \(i)", at: t0.addingTimeInterval(100 + Double(i))) }
        store.log("old", at: t0)

        let result = store.pruneUploaded(before: t0.addingTimeInterval(50), maxEvents: 3)
        XCTAssertEqual(result.points, 1)
        XCTAssertEqual(result.events, 3, "one too old, two over the cap")
        XCTAssertEqual(store.recentEvents(limit: 10).map(\.message), ["event 4", "event 3", "event 2"])
    }

    func testPointsDroppedFromAFullMemoryBufferAreCounted() throws {
        let store = PointStore(url: url)
        store.connectionId = "c"
        try sql("CREATE TRIGGER fail_inserts BEFORE INSERT ON point BEGIN SELECT RAISE(ABORT, 'disk full'); END")
        for i in 0...PointStore.memoryBufferLimit { store.insert(fix(Double(i)), trigger: .moving, battery: nil) }
        XCTAssertEqual(store.bufferedCount, PointStore.memoryBufferLimit)
        XCTAssertEqual(store.droppedFromBuffer, 1)
    }

    func testLastPointDoesNotScanTheTable() throws {
        _ = PointStore(url: url)
        var db: OpaquePointer?
        XCTAssertEqual(sqlite3_open(url.path, &db), SQLITE_OK)
        defer { sqlite3_close(db) }
        var stmt: OpaquePointer?
        XCTAssertEqual(
            sqlite3_prepare_v2(db, "EXPLAIN QUERY PLAN SELECT * FROM point ORDER BY ts DESC LIMIT 1", -1, &stmt, nil),
            SQLITE_OK)
        defer { sqlite3_finalize(stmt) }
        var plan: [String] = []
        while sqlite3_step(stmt) == SQLITE_ROW { plan.append(String(cString: sqlite3_column_text(stmt, 3))) }
        XCTAssertFalse(plan.joined().contains("TEMP B-TREE"), plan.joined(separator: "; "))
    }

    func testDeletingAllPointsLeavesNoneOfAnyConnection() {
        let store = PointStore(url: url)
        store.connectionId = "a"
        store.insert(fix(0), trigger: .moving, battery: nil)
        store.markUploaded(batchId: store.takeBatch(limit: 1, connection: "a").id, at: t0)
        store.insert(fix(10), trigger: .moving, battery: nil)
        store.connectionId = "b"
        store.insert(fix(20), trigger: .wake, battery: nil)

        store.deleteAllPoints()

        XCTAssertNil(store.lastPoint())
        XCTAssertEqual(store.pendingCount(connection: "a") + store.pendingCount(connection: "b"), 0)
        XCTAssertEqual(store.parkedCount(connection: nil), 0)
    }
}
