import SQLite3
import XCTest

@testable import TrackerCore

/// No point is lost or stuck, whatever the network, a proxy or the server does.
final class UploadRecoveryTests: XCTestCase {
    private final class Clock: @unchecked Sendable {
        private let lock = NSLock()
        private var date = Date(timeIntervalSince1970: 1_800_000_000)
        var now: Date { lock.withLock { date } }
        func advance(_ seconds: TimeInterval) { lock.withLock { date += seconds } }
    }

    private var store: PointStore!
    private var storeURL: URL!
    private let clock = Clock()
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private let connection = "conn-a"
    private var config: UploadConfig {
        UploadConfig(
            serverURL: URL(string: "https://geo.example.com")!, token: "gp_token", deviceId: "device-1",
            connectionId: connection)
    }

    override func setUp() {
        storeURL = FileManager.default.temporaryDirectory
            .appendingPathComponent("recovery-\(UUID().uuidString)/points.sqlite")
        store = PointStore(url: storeURL)
        store.connectionId = connection
    }

    private static func proxyPage(_ status: Int) -> HTTPResult {
        HTTPResult(status: status, body: Data("<html>nginx</html>".utf8))
    }

    private func addPoints(_ count: Int, from offset: Int = 0, latitude: Double = 49.84) {
        for i in offset..<(offset + count) {
            store.insert(
                Fix(
                    timestamp: t0.addingTimeInterval(Double(i)), latitude: latitude, longitude: 24.03,
                    horizontalAccuracy: 8, altitude: 296, speed: 1.4),
                trigger: .moving, battery: 82)
        }
    }

    /// Whether the batch has the point the server can't take (latitude 1).
    private static func hasBadPoint(_ request: URLRequest) -> Bool {
        let json = try! JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
        return (json["points"] as! [[String: Any]]).contains { ($0["coordinates"] as! [String: Double])["lat"] == 1 }
    }

    private func makeUploader(_ transport: FakeTransport) async -> Uploader {
        let clock = clock
        let uploader = Uploader(store: store, transport: transport, now: { clock.now }, jitter: { 0.5 })
        await uploader.configure(config)
        return uploader
    }

    private var pending: Int { store.pendingCount(connection: connection) }

    private func sql(_ statement: String) {
        var db: OpaquePointer?
        XCTAssertEqual(sqlite3_open(storeURL.path, &db), SQLITE_OK)
        defer { sqlite3_close(db) }
        XCTAssertEqual(sqlite3_exec(db, statement, nil, nil, nil), SQLITE_OK)
    }

    /// Runs due uploads until nothing is pending, at most `rounds` times.
    private func drain(_ uploader: Uploader, rounds: Int, every seconds: TimeInterval = 3_700) async {
        for _ in 0..<rounds where pending > 0 {
            _ = await uploader.upload(reason: .timer, settings: .balanced)
            clock.advance(seconds)
        }
    }

    // MARK: - Refusals

    func testAServerThatRefusesEverythingLosesNoPoint() async {
        for refusal in [geoPulseProblem(400, "BAD_REQUEST"), Self.proxyPage(400), Self.proxyPage(413), geoPulseProblem(422, "X")] {
            sql("DELETE FROM point")
            addPoints(300)
            let transport = FakeTransport { _ in refusal }
            let uploader = await makeUploader(transport)
            await uploader.configure(nil)
            await uploader.configure(config)

            let result = await uploader.upload(reason: .timer, settings: .balanced)
            guard case .failed = result else { return XCTFail("HTTP \(refusal.status) must be reported: \(result)") }
            XCTAssertEqual(pending, 300, "HTTP \(refusal.status)")
            XCTAssertLessThan(transport.requests.count, 12, "no request per point")
            let status = await uploader.status
            XCTAssertNotNil(status.lastError)
            XCTAssertNotNil(status.nextRetryAt)

            await drain(uploader, rounds: 3)
            XCTAssertEqual(pending, 300, "retries don't give up either")
            transport.respond { _ in geoPulseSuccess }
            await drain(uploader, rounds: 3)
            XCTAssertEqual(pending, 0, "everything arrives once the server is right again")
        }
    }

    func testADuplicateAnswerForABatchDoesNotAcknowledgeTheOtherPoints() async {
        addPoints(4)
        let transport = FakeTransport { request in
            pointCount(request) > 1 ? geoPulseProblem(409, "GPS_POINT_DUPLICATE") : geoPulseSuccess
        }
        let uploader = await makeUploader(transport)
        await drain(uploader, rounds: 5)
        XCTAssertEqual(pending, 0)
        XCTAssertEqual(
            transport.requests.filter { pointCount($0) == 1 }.count, 4, "each point needed an answer of its own")
    }

    func testARefusedPointCanBeSentAgainByTheUser() async {
        addPoints(1, latitude: 1)
        addPoints(20, from: 1)
        let transport = FakeTransport { Self.hasBadPoint($0) ? geoPulseProblem(400, "BAD_REQUEST") : geoPulseSuccess }
        let uploader = await makeUploader(transport)
        await drain(uploader, rounds: 5)
        XCTAssertEqual(pending, 0)
        XCTAssertEqual(store.rejectedCount(connection: connection), 1, "refused while others were taken")

        transport.respond { _ in geoPulseSuccess }
        store.retryRejected(connection: connection)
        XCTAssertEqual(store.rejectedCount(connection: connection), 0)
        let result = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(result, .uploaded(1))
    }

    func testAnInfiniteAltitudeCostsOnlyTheAltitude() async {
        store.insert(
            Fix(timestamp: t0, latitude: 49.84, longitude: 24.03, horizontalAccuracy: 8, altitude: .infinity, speed: nil),
            trigger: .moving, battery: nil)
        let uploader = await makeUploader(FakeTransport { _ in geoPulseSuccess })
        let result = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(result, .uploaded(1))
    }

    // MARK: - A batch that can't get through

    func testAPointTheServerFailsOnDoesNotBlockTheOthers() async {
        addPoints(1, latitude: 1)
        addPoints(500, from: 1)
        let transport = FakeTransport { Self.hasBadPoint($0) ? geoPulseProblem(500, "INTERNAL_ERROR") : geoPulseSuccess }
        let uploader = await makeUploader(transport)

        for _ in 0..<15 {
            _ = await uploader.upload(reason: .timer, settings: .balanced)
            clock.advance(3_700)
        }
        XCTAssertEqual(pending, 1, "only the bad point waits")

        transport.respond { _ in geoPulseSuccess }
        clock.advance(2 * 86_400)
        _ = await uploader.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(pending, 0, "and it was not given up")
    }

    func testAPointThatAlwaysEndsInAGatewayTimeoutDoesNotBlockTheOthers() async {
        addPoints(1, latitude: 1)
        addPoints(500, from: 1)
        let uploader = await makeUploader(
            FakeTransport { Self.hasBadPoint($0) ? Self.proxyPage(504) : geoPulseSuccess })
        for _ in 0..<15 {
            _ = await uploader.upload(reason: .timer, settings: .balanced)
            clock.advance(3_700)
        }
        XCTAssertEqual(pending, 1)
    }

    func testAPointThatWaitsForItsRetryCausesNoWakeupsAndNoRequests() async {
        addPoints(1, latitude: 1)
        addPoints(3, from: 1)
        let transport = FakeTransport { Self.hasBadPoint($0) ? geoPulseProblem(500, "INTERNAL_ERROR") : geoPulseSuccess }
        let uploader = await makeUploader(transport)
        for _ in 0..<5 {
            _ = await uploader.upload(reason: .timer, settings: .balanced)
            clock.advance(301)
        }
        XCTAssertEqual(pending, 1)
        XCTAssertEqual(store.sendableCount(connection: connection, now: clock.now), 0)
        let before = transport.requests.count
        let wakeup = await uploader.nextWakeup(settings: .balanced)
        XCTAssertNil(wakeup, "a past deadline would make the timer fire every second")
        let due = await uploader.isDue(reason: .timer, settings: .balanced)
        XCTAssertFalse(due)
        XCTAssertEqual(transport.requests.count, before)

        let manual = await uploader.isDue(reason: .manual, settings: .balanced)
        XCTAssertTrue(manual, "the user can still send it now")
        _ = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertGreaterThan(transport.requests.count, before)
    }

    func testTheSmallerBatchSurvivesARelaunch() async {
        addPoints(200)
        let first = await makeUploader(FakeTransport { _ in throw URLError(.timedOut) })
        _ = await first.upload(reason: .timer, settings: .balanced)
        let transport = FakeTransport { _ in geoPulseSuccess }
        let relaunched = await makeUploader(transport)
        _ = await relaunched.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(transport.requests.map(pointCount), [100, 100])
    }

    func testTimeoutsMakeTheBatchSmaller() async {
        addPoints(500)
        let transport = FakeTransport { request in
            if pointCount(request) > 50 { throw URLError(.timedOut) }
            return geoPulseSuccess
        }
        let uploader = await makeUploader(transport)
        await drain(uploader, rounds: 20)
        XCTAssertEqual(pending, 0)
    }

    func testRunningOutOfBackgroundTimeMakesTheBatchSmaller() async {
        addPoints(200)
        let transport = FakeTransport { _ in
            try await Task.sleep(for: .seconds(5))
            return geoPulseSuccess
        }
        let uploader = await makeUploader(transport)
        let run = Task { await uploader.upload(reason: .manual, settings: .balanced) }
        try? await Task.sleep(for: .milliseconds(50))
        run.cancel()
        let cancelled = await run.value
        XCTAssertEqual(cancelled, .cancelled)

        transport.respond { _ in geoPulseSuccess }
        _ = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(transport.requests.map(pointCount).dropFirst().first, 100)
        XCTAssertEqual(pending, 0)
    }

    // MARK: - A refused token

    func testARefusedTokenIsTriedAgainEveryHour() async {
        addPoints(1)
        let transport = FakeTransport { _ in geoPulseProblem(401, "AUTHENTICATION_REQUIRED") }
        let uploader = await makeUploader(transport)
        _ = await uploader.upload(reason: .timer, settings: .balanced)
        let blocked = await uploader.status.authBlocked
        XCTAssertTrue(blocked)
        clock.advance(3_000)
        for reason in [UploadReason.timer, .network, .foreground, .background] {
            let result = await uploader.upload(reason: reason, settings: .balanced)
            XCTAssertEqual(result, .blocked, "\(reason)")
        }
        XCTAssertEqual(transport.requests.count, 1)

        transport.respond { _ in geoPulseSuccess }
        clock.advance(700)
        let result = await uploader.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(result, .uploaded(1))
        let stillBlocked = await uploader.status.authBlocked
        XCTAssertFalse(stillBlocked)
    }

    func testAProxys403IsAnOrdinaryFailure() async {
        addPoints(1)
        let transport = FakeTransport { _ in Self.proxyPage(403) }
        let uploader = await makeUploader(transport)
        _ = await uploader.upload(reason: .timer, settings: .balanced)
        let blocked = await uploader.status.authBlocked
        XCTAssertFalse(blocked, "GeoPulse did not refuse the token")
        transport.respond { _ in geoPulseSuccess }
        clock.advance(31)
        let result = await uploader.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(result, .uploaded(1))
    }

    // MARK: - Recovering quickly

    func testOpeningTheAppOrABackgroundRefreshRetriesAtOnce() async {
        for reason in [UploadReason.foreground, .background] {
            addPoints(1)
            let transport = FakeTransport { _ in throw URLError(.timedOut) }
            let uploader = await makeUploader(transport)
            _ = await uploader.upload(reason: .manual, settings: .balanced)
            transport.respond { _ in geoPulseSuccess }
            let result = await uploader.upload(reason: reason, settings: .balanced)
            XCTAssertEqual(result, .uploaded(1), "\(reason)")
        }
    }

    func testConnectionErrorsWaitAtMostAQuarterOfAnHour() async throws {
        addPoints(1)
        let uploader = await makeUploader(FakeTransport { _ in throw URLError(.cannotConnectToHost) })
        for _ in 0..<12 { _ = await uploader.upload(reason: .manual, settings: .balanced) }
        let retryAt = await uploader.status.nextRetryAt
        XCTAssertEqual(try XCTUnwrap(retryAt).timeIntervalSince(clock.now), 900, accuracy: 1)
    }

    func testAnAbsurdRetryAfterIsCapped() async throws {
        addPoints(1)
        let uploader = await makeUploader(FakeTransport { _ in HTTPResult(status: 503, retryAfter: 31_536_000) })
        _ = await uploader.upload(reason: .timer, settings: .balanced)
        let retryAt = await uploader.status.nextRetryAt
        XCTAssertLessThanOrEqual(try XCTUnwrap(retryAt).timeIntervalSince(clock.now), 6 * 3_600)
    }

    func testOnlyAnActualNetworkChangeIsWorthARetry() {
        let none = NetworkState(connected: false, interface: nil)
        let cellular = NetworkState(connected: true, interface: "cellular")
        let wifi = NetworkState(connected: true, interface: "wifi")
        XCTAssertTrue(wifi.isWorthARetry(after: none))
        XCTAssertTrue(wifi.isWorthARetry(after: cellular), "uploads over cellular may be off")
        XCTAssertFalse(wifi.isWorthARetry(after: wifi))
        XCTAssertFalse(none.isWorthARetry(after: wifi))
        XCTAssertFalse(wifi.isWorthARetry(after: nil), "the first report after a launch")
    }

    // MARK: - The phone's own database

    func testAStoreOfAnEarlierVersionKeepsItsPoints() async {
        let old = storeURL.deletingLastPathComponent().appendingPathComponent("old.sqlite")
        var db: OpaquePointer?
        XCTAssertEqual(sqlite3_open(old.path, &db), SQLITE_OK)
        XCTAssertEqual(
            sqlite3_exec(
                db,
                """
                CREATE TABLE point (id INTEGER PRIMARY KEY AUTOINCREMENT, ts REAL NOT NULL, lat REAL NOT NULL,
                  lon REAL NOT NULL, h_acc REAL NOT NULL, alt REAL, v_acc REAL, speed REAL, course REAL, battery REAL,
                  trig TEXT NOT NULL, batch_id INTEGER, uploaded_at REAL, rejected INTEGER NOT NULL DEFAULT 0, conn TEXT);
                INSERT INTO point (ts, lat, lon, h_acc, trig, conn) VALUES (1800000000, 49, 24, 8, 'moving', 'conn-a');
                INSERT INTO point (ts, lat, lon, h_acc, trig, conn, rejected) VALUES (1800000001, 49, 24, 8, 'moving', 'conn-a', 1);
                """, nil, nil, nil), SQLITE_OK)
        sqlite3_close(db)

        store = PointStore(url: old)
        XCTAssertEqual(pending, 1)
        XCTAssertEqual(store.rejectedCount(connection: connection), 1, "points an earlier version gave up on can be sent again")
        store.retryRejected(connection: connection)
        let uploader = await makeUploader(FakeTransport { _ in geoPulseSuccess })
        let result = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(result, .uploaded(2))
    }

    func testANewTokenOfTheSameUserTakesOverOnlyItsOwnUnsentPoints() {
        store.connectionId = "other-server"
        addPoints(3)
        store.connectionId = connection
        addPoints(2, from: 10)
        store.moveUnsent(from: connection, to: "conn-b")
        XCTAssertEqual(store.pendingCount(connection: "conn-b"), 2)
        XCTAssertEqual(store.parkedCount(connection: "conn-b"), 3, "another server's points still wait for the user")
    }

    func testADatabaseThatCantClaimPointsIsReported() async {
        addPoints(2)
        sql("CREATE TRIGGER fail_claim BEFORE UPDATE OF batch_id ON point BEGIN SELECT RAISE(ABORT, 'full'); END")
        let uploader = await makeUploader(FakeTransport { _ in geoPulseSuccess })
        guard case .failed = await uploader.upload(reason: .manual, settings: .balanced) else {
            return XCTFail("nothing was sent, but the run looked fine")
        }
        sql("DROP TRIGGER fail_claim")
        let result = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(result, .uploaded(2))
    }
}
