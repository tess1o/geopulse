import SQLite3
import XCTest

@testable import TrackerCore

/// Records requests and answers with a scripted response per request.
final class FakeTransport: UploadTransport, @unchecked Sendable {
    typealias Responder = @Sendable (URLRequest) async throws -> HTTPResult
    private let lock = NSLock()
    private var responder: Responder
    private var recorded: [URLRequest] = []

    init(_ responder: @escaping Responder) {
        self.responder = responder
    }

    func respond(_ responder: @escaping Responder) {
        lock.withLock { self.responder = responder }
    }

    var requests: [URLRequest] { lock.withLock { recorded } }

    func send(_ request: URLRequest) async throws -> HTTPResult {
        let responder = lock.withLock {
            recorded.append(request)
            return self.responder
        }
        return try await responder(request)
    }
}

let geoPulseSuccess = HTTPResult(status: 200, body: Data(#"{"status":"success","data":"OK"}"#.utf8))

/// GeoPulse's own problem response, as opposed to a proxy's error page.
func geoPulseProblem(_ status: Int, _ code: String) -> HTTPResult {
    HTTPResult(status: status, body: Data(#"{"status":\#(status),"code":"\#(code)","errorId":"e-1"}"#.utf8))
}

let refusedToken = geoPulseProblem(401, "AUTHENTICATION_REQUIRED")

func pointCount(_ request: URLRequest) -> Int {
    let json = try! JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
    return (json["points"] as! [[String: Any]]).count
}

final class UploaderTests: XCTestCase {
    private var store: PointStore!
    private var storeURL: URL!
    private let config = UploadConfig(
        serverURL: URL(string: "https://geo.example.com/prefix")!,
        token: "gp_token", deviceId: "device-1", connectionId: "conn-a")
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    override func setUp() {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("uploader-\(UUID().uuidString)/points.sqlite")
        storeURL = url
        store = PointStore(url: url)
        store.connectionId = config.connectionId
    }

    /// Runs SQL on the store's database through a second connection.
    private func sql(_ statement: String) {
        var db: OpaquePointer?
        XCTAssertEqual(sqlite3_open(storeURL.path, &db), SQLITE_OK)
        defer { sqlite3_close(db) }
        XCTAssertEqual(sqlite3_exec(db, statement, nil, nil, nil), SQLITE_OK)
    }

    private func addPoints(_ count: Int, from offset: Int = 0) {
        for i in offset..<(offset + count) {
            store.insert(
                Fix(
                    timestamp: t0.addingTimeInterval(Double(i)), latitude: 49.84, longitude: 24.03,
                    horizontalAccuracy: 8, altitude: 296, speed: 1.4),
                trigger: .moving, battery: 82)
        }
    }

    private func makeUploader(_ transport: FakeTransport, now: Date? = nil) async -> Uploader {
        let fixed = now ?? t0
        let uploader = Uploader(store: store, transport: transport, now: { fixed }, jitter: { 0.5 })
        await uploader.configure(config)
        return uploader
    }

    func testUploadsInBatchesAndMarksPointsUploaded() async {
        addPoints(450)
        let transport = FakeTransport { _ in geoPulseSuccess }
        let uploader = await makeUploader(transport)

        let result = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(result, .uploaded(450))
        XCTAssertEqual(transport.requests.map(pointCount), [200, 200, 50])
        XCTAssertEqual(store.pendingCount(connection: "conn-a"), 0)
    }

    func testRequestMatchesTheGeoPulseMobileContract() async throws {
        addPoints(1)
        let transport = FakeTransport { _ in geoPulseSuccess }
        let uploader = await makeUploader(transport)
        _ = await uploader.upload(reason: .manual, settings: .balanced)

        let request = try XCTUnwrap(transport.requests.first)
        XCTAssertEqual(request.url?.absoluteString, "https://geo.example.com/prefix/api/v1/gps/points")
        XCTAssertEqual(request.httpMethod, "POST")
        XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer gp_token")
        XCTAssertEqual(request.value(forHTTPHeaderField: "X-Device-Id"), "device-1")

        let json = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
        let point = (json["points"] as! [[String: Any]])[0]
        XCTAssertEqual(point["timestamp"] as? String, "2027-01-15T08:00:00.000Z")
        XCTAssertEqual((point["coordinates"] as? [String: Double])?["lat"], 49.84)
        XCTAssertEqual((point["coordinates"] as? [String: Double])?["lng"], 24.03)
        XCTAssertEqual(point["accuracy"] as? Double, 8)
        XCTAssertEqual(point["velocity"] as? Double, 1.4)
        XCTAssertEqual(point["battery"] as? Double, 82)
    }

    func testA200ThatIsNotGeoPulseKeepsPointsPending() async {
        addPoints(3)
        // e.g. a reverse proxy's login page
        let transport = FakeTransport { _ in HTTPResult(status: 200, body: Data("<html>Sign in</html>".utf8)) }
        let uploader = await makeUploader(transport)

        guard case .failed(let message) = await uploader.upload(reason: .manual, settings: .balanced) else {
            return XCTFail("expected failure")
        }
        XCTAssertTrue(message.contains("not a GeoPulse response"))
        XCTAssertEqual(store.pendingCount(connection: "conn-a"), 3)
    }

    func testRedirectIsNotASuccess() {
        XCTAssertEqual(
            UploadOutcome.classify(HTTPResult(status: 302)),
            .retry(after: nil, reason: "HTTP 302 redirect: check the server URL"))
        XCTAssertEqual(
            UploadOutcome.classify(HTTPResult(status: 409, body: Data("{}".utf8))),
            .retry(after: nil, reason: "HTTP 409"), "only GeoPulse's duplicate code counts as stored")
        XCTAssertEqual(
            UploadOutcome.classify(geoPulseProblem(409, "GPS_POINT_DUPLICATE")), .duplicate)
    }

    func testPointsAreNeverSentWithAnotherConnection() async {
        addPoints(2)  // recorded for conn-a
        let transport = FakeTransport { _ in geoPulseSuccess }
        let uploader = await makeUploader(transport)

        let serverB = UploadConfig(
            serverURL: URL(string: "https://other.example.com")!, token: "other",
            deviceId: "device-1", connectionId: "conn-b")
        store.connectionId = serverB.connectionId
        await uploader.configure(serverB)
        addPoints(1, from: 10)  // recorded for conn-b

        let result = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(result, .uploaded(1))
        XCTAssertEqual(transport.requests.map(pointCount), [1])
        XCTAssertEqual(store.parkedCount(connection: "conn-b"), 2, "server A's points wait for the user's choice")

        store.adoptParked(connection: "conn-b")
        let adopted = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(adopted, .uploaded(2))
    }

    func testNetworkErrorKeepsPointsAndBacksOff() async {
        addPoints(3)
        let transport = FakeTransport { _ in throw URLError(.notConnectedToInternet) }
        let uploader = await makeUploader(transport)

        guard case .failed = await uploader.upload(reason: .manual, settings: .balanced) else {
            return XCTFail("expected failure")
        }
        XCTAssertEqual(store.pendingCount(connection: "conn-a"), 3)
        let retryAt = await uploader.status.nextRetryAt
        XCTAssertEqual(retryAt, t0.addingTimeInterval(30), "first retry after 30 s (jitter 0.5 = no change)")
        let second = await uploader.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(second, .backingOff)
        XCTAssertEqual(transport.requests.count, 1)
    }

    func testBackoffIsRestoredAfterARelaunch() async {
        addPoints(1)
        let first = await makeUploader(FakeTransport { _ in HTTPResult(status: 503, retryAfter: 120) })
        _ = await first.upload(reason: .manual, settings: .balanced)

        let relaunched = Uploader(store: store, transport: FakeTransport { _ in geoPulseSuccess }, now: { self.t0 })
        await relaunched.configure(config)
        let retryAt = await relaunched.status.nextRetryAt
        XCTAssertEqual(retryAt, t0.addingTimeInterval(120), "Retry-After 120 s beats the 30 s backoff")
        let result = await relaunched.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(result, .backingOff)
    }

    func testDueRetryIgnoresTheBatchingThreshold() async {
        var settings = TrackerSettings.balanced
        settings.uploadMode = .everyPoints
        settings.uploadEveryPoints = 100
        addPoints(201)
        // The first 200 go through, the 1-point tail fails.
        let transport = FakeTransport { request in pointCount(request) == 200 ? geoPulseSuccess : HTTPResult(status: 503) }
        let failing = await makeUploader(transport)
        _ = await failing.upload(reason: .timer, settings: settings)
        XCTAssertEqual(store.pendingCount(connection: "conn-a"), 1)

        transport.respond { _ in geoPulseSuccess }
        let later = Uploader(store: store, transport: transport, now: { self.t0.addingTimeInterval(60) })
        await later.configure(config)
        let result = await later.upload(reason: .timer, settings: settings)
        XCTAssertEqual(result, .uploaded(1), "1 point is below the 100-point threshold, but it is a due retry")
        let wake = await later.nextWakeup(settings: settings)
        XCTAssertNil(wake, "no expired deadline left to spin on")
    }

    func testRefusedTokenBlocksUntilReconfigured() async {
        addPoints(2)
        let transport = FakeTransport { _ in geoPulseProblem(403, "API_TOKEN_SCOPE_REQUIRED") }
        let uploader = await makeUploader(transport)

        _ = await uploader.upload(reason: .manual, settings: .balanced)
        let blocked = await uploader.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(blocked, .blocked)

        transport.respond { _ in geoPulseSuccess }
        await uploader.configure(
            UploadConfig(
                serverURL: config.serverURL, token: "new", deviceId: "device-1",
                connectionId: "conn-a"))
        let result = await uploader.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(result, .uploaded(2))
    }

    func testResponseForAReplacedTokenIsIgnored() async {
        addPoints(2)
        let transport = FakeTransport { request in
            if request.value(forHTTPHeaderField: "Authorization") == "Bearer gp_token" {
                try await Task.sleep(for: .milliseconds(300))
                return refusedToken
            }
            return geoPulseSuccess
        }
        let uploader = await makeUploader(transport)
        let run = Task { await uploader.upload(reason: .manual, settings: .balanced) }
        try? await Task.sleep(for: .milliseconds(50))
        await uploader.configure(
            UploadConfig(
                serverURL: config.serverURL, token: "new", deviceId: "device-1",
                connectionId: "conn-a"))

        let result = await run.value
        XCTAssertEqual(result, .uploaded(2), "the run continued with the new token")
        let blocked = await uploader.status.authBlocked
        XCTAssertFalse(blocked, "the old token's 401 must not block the new one")
    }

    func testAFailedAcknowledgementDoesNotStrandTheBatch() async {
        addPoints(1)
        let uploader = await makeUploader(FakeTransport { _ in geoPulseSuccess })
        sql("CREATE TRIGGER fail_ack BEFORE UPDATE OF uploaded_at ON point BEGIN SELECT RAISE(ABORT, 'io'); END")
        guard case .failed = await uploader.upload(reason: .manual, settings: .balanced) else {
            return XCTFail("expected failure")
        }

        sql("DROP TRIGGER fail_ack")
        let retry = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(retry, .uploaded(1), "the point is sent again in the same process")
    }

    func testAnErrorOfAReplacedTokenDoesNotBackOffTheNewOne() async {
        addPoints(2)
        let transport = FakeTransport { request in
            if request.value(forHTTPHeaderField: "Authorization") == "Bearer gp_token" {
                try await Task.sleep(for: .milliseconds(300))
                throw URLError(.timedOut)
            }
            return geoPulseSuccess
        }
        let uploader = await makeUploader(transport)
        let run = Task { await uploader.upload(reason: .manual, settings: .balanced) }
        try? await Task.sleep(for: .milliseconds(50))
        await uploader.configure(
            UploadConfig(
                serverURL: config.serverURL, token: "new", deviceId: "device-1",
                connectionId: "conn-a"))

        let result = await run.value
        XCTAssertEqual(result, .uploaded(2))
        let retryAt = await uploader.status.nextRetryAt
        XCTAssertNil(retryAt)
    }

    func testAResponseArrivingAfterCancellationChangesNothing() async {
        addPoints(1)
        let transport = FakeTransport { _ in
            try? await Task.sleep(for: .milliseconds(300))  // the request finishes despite the cancellation
            return refusedToken
        }
        let uploader = await makeUploader(transport)
        let run = Task { await uploader.upload(reason: .manual, settings: .balanced) }
        try? await Task.sleep(for: .milliseconds(50))
        run.cancel()

        let result = await run.value
        XCTAssertEqual(result, .cancelled)
        let blocked = await uploader.status.authBlocked
        XCTAssertFalse(blocked)
        XCTAssertEqual(store.pendingCount(connection: "conn-a"), 1)
    }

    func testAQueuedRerunUsesTheNewestSettings() async {
        addPoints(1)
        let transport = FakeTransport { _ in
            try await Task.sleep(for: .milliseconds(200))
            return geoPulseSuccess
        }
        let uploader = await makeUploader(transport)
        let first = Task { await uploader.upload(reason: .manual, settings: .balanced) }
        try? await Task.sleep(for: .milliseconds(50))
        addPoints(1, from: 10)
        var noCellular = TrackerSettings.balanced
        noCellular.allowCellular = false
        let busy = await uploader.upload(reason: .manual, settings: noCellular)
        XCTAssertEqual(busy, .busy)

        _ = await first.value
        XCTAssertEqual(transport.requests.count, 2)
        XCTAssertEqual(transport.requests.last?.allowsCellularAccess, false)
    }

    func testCancelledRunReleasesTheBatchWithoutBackoff() async {
        addPoints(2)
        let transport = FakeTransport { _ in
            try await Task.sleep(for: .seconds(5))
            return geoPulseSuccess
        }
        let uploader = await makeUploader(transport)
        let run = Task { await uploader.upload(reason: .manual, settings: .balanced) }
        try? await Task.sleep(for: .milliseconds(50))
        run.cancel()

        let result = await run.value
        XCTAssertEqual(result, .cancelled)
        XCTAssertEqual(store.takeBatch(limit: 10, connection: "conn-a").points.count, 2, "batch released")
        let retryAt = await uploader.status.nextRetryAt
        XCTAssertNil(retryAt)
    }

    func testRejectedBatchesAreSplitAndASingleBadPointIsSetAside() async {
        addPoints(4)
        // The server refuses any batch containing the point at t0+2.
        let bad = "2027-01-15T08:00:02.000Z"
        let transport = FakeTransport { request in
            let body = String(data: request.httpBody!, encoding: .utf8)!
            return body.contains(bad) ? geoPulseProblem(400, "BAD_REQUEST") : geoPulseSuccess
        }
        let uploader = await makeUploader(transport)

        let result = await uploader.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(result, .uploaded(3))
        XCTAssertEqual(store.pendingCount(connection: "conn-a"), 0, "the bad point is rejected, not pending forever")
    }

    func testUploadSettingDecidesWhenToSend() {
        var settings = TrackerSettings.balanced
        settings.uploadMode = .everyMinutes
        settings.uploadEveryMinutes = 5
        XCTAssertFalse(
            UploadSchedule.shouldUpload(
                reason: .newPoint, pending: 3, lastSuccessAt: t0,
                now: t0.addingTimeInterval(60), settings: settings))
        XCTAssertTrue(
            UploadSchedule.shouldUpload(
                reason: .newPoint, pending: 3, lastSuccessAt: t0,
                now: t0.addingTimeInterval(300), settings: settings))
        XCTAssertTrue(
            UploadSchedule.shouldUpload(
                reason: .heartbeat, pending: 1, lastSuccessAt: t0,
                now: t0.addingTimeInterval(60), settings: settings))
        settings.uploadMode = .everyPoints
        settings.uploadEveryPoints = 50
        XCTAssertFalse(
            UploadSchedule.shouldUpload(
                reason: .newPoint, pending: 49, lastSuccessAt: nil,
                now: t0, settings: settings))
        XCTAssertFalse(
            UploadSchedule.shouldUpload(
                reason: .manual, pending: 0, lastSuccessAt: nil,
                now: t0, settings: settings))
    }

    func testBackoffGrowsAndCapsAtOneHour() {
        XCTAssertEqual(Backoff.delay(attempt: 1, jitter: 0.5), 30)
        XCTAssertEqual(Backoff.delay(attempt: 3, jitter: 0.5), 120)
        XCTAssertEqual(Backoff.delay(attempt: 20, jitter: 0.5), 3_600)
        XCTAssertEqual(Backoff.delay(attempt: 1, jitter: 0), 24)
    }

    // MARK: - Cheap checks and retry rules

    func testIsDueTellsWithoutTouchingTheQueue() async {
        let transport = FakeTransport { _ in geoPulseSuccess }
        let uploader = await makeUploader(transport)
        var isDue = await uploader.isDue(reason: .newPoint, settings: .balanced)
        XCTAssertFalse(isDue, "nothing pending")

        addPoints(1)
        isDue = await uploader.isDue(reason: .newPoint, settings: .balanced)
        XCTAssertTrue(isDue, "never uploaded: due")
        _ = await uploader.upload(reason: .newPoint, settings: .balanced)
        addPoints(1, from: 10)
        isDue = await uploader.isDue(reason: .newPoint, settings: .balanced)
        XCTAssertFalse(isDue, "Balanced uploads every 5 min, the last one was just now")
        isDue = await uploader.isDue(reason: .manual, settings: .balanced)
        XCTAssertTrue(isDue)
        XCTAssertEqual(transport.requests.count, 1)
    }

    func testNetworkComingBackDoesNotOverrideTheServersRetryAfter() async {
        addPoints(1)
        let transport = FakeTransport { _ in HTTPResult(status: 503, retryAfter: 600) }
        let uploader = await makeUploader(transport)
        _ = await uploader.upload(reason: .manual, settings: .balanced)
        let result = await uploader.upload(reason: .network, settings: .balanced)
        XCTAssertEqual(result, .backingOff, "the server asked for 10 min")
        XCTAssertEqual(transport.requests.count, 1)
    }

    func testNetworkComingBackRetriesAConnectionErrorAtOnce() async {
        addPoints(1)
        let transport = FakeTransport { _ in throw URLError(.notConnectedToInternet) }
        let uploader = await makeUploader(transport)
        _ = await uploader.upload(reason: .manual, settings: .balanced)
        transport.respond { _ in geoPulseSuccess }
        let result = await uploader.upload(reason: .network, settings: .balanced)
        XCTAssertEqual(result, .uploaded(1))
    }

    func testRetryAfterAsAnHTTPDate() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)  // Fri, 15 Jan 2027 08:00:00 GMT
        XCTAssertEqual(URLSessionTransport.retryAfter("120", now: now), 120)
        XCTAssertEqual(URLSessionTransport.retryAfter("Fri, 15 Jan 2027 08:05:00 GMT", now: now), 300)
        XCTAssertNil(URLSessionTransport.retryAfter("soon", now: now))
    }

    func testRefusedTokenStaysBlockedAfterARelaunch() async {
        addPoints(1)
        let first = await makeUploader(FakeTransport { _ in refusedToken })
        _ = await first.upload(reason: .manual, settings: .balanced)

        let transport = FakeTransport { _ in geoPulseSuccess }
        let relaunched = Uploader(store: store, transport: transport, now: { self.t0 })
        await relaunched.configure(config)
        let blocked = await relaunched.status.authBlocked
        XCTAssertTrue(blocked)
        let result = await relaunched.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(result, .blocked)
        XCTAssertTrue(transport.requests.isEmpty)

        await relaunched.configure(
            UploadConfig(
                serverURL: config.serverURL, token: "new", deviceId: "device-1",
                connectionId: "conn-b"))
        let unblocked = await relaunched.status.authBlocked
        XCTAssertFalse(unblocked, "a new token starts unblocked")
    }

    func testFailureNamesTheErrorCodeAndCountsAttempts() async {
        addPoints(1)
        let uploader = await makeUploader(FakeTransport { _ in throw URLError(.timedOut) })
        _ = await uploader.upload(reason: .manual, settings: .balanced)
        _ = await uploader.upload(reason: .manual, settings: .balanced)
        let status = await uploader.status
        XCTAssertTrue(status.lastError?.contains("NSURLErrorDomain -1001") == true, status.lastError ?? "nil")
        XCTAssertEqual(status.consecutiveFailures, 2)
    }

    func testASuccessfulManualUploadLiftsAPersistedBlock() async {
        addPoints(1)
        let first = await makeUploader(FakeTransport { _ in geoPulseProblem(403, "API_TOKEN_SCOPE_REQUIRED") })
        _ = await first.upload(reason: .manual, settings: .balanced)

        let transport = FakeTransport { _ in geoPulseSuccess }
        let relaunched = Uploader(store: store, transport: transport, now: { self.t0 })
        await relaunched.configure(config)
        let manual = await relaunched.upload(reason: .manual, settings: .balanced)
        XCTAssertEqual(manual, .uploaded(1))
        addPoints(1, from: 10)
        let later = Uploader(store: store, transport: transport, now: { self.t0.addingTimeInterval(600) })
        await later.configure(config)
        let automatic = await later.upload(reason: .timer, settings: .balanced)
        XCTAssertEqual(automatic, .uploaded(1), "the token works again, also after another relaunch")
    }

    func testAShortRetryAfterStillHoldsOffANetworkChange() async {
        addPoints(1)
        let transport = FakeTransport { _ in HTTPResult(status: 503, retryAfter: 10) }
        let uploader = await makeUploader(transport)
        _ = await uploader.upload(reason: .manual, settings: .balanced)
        let result = await uploader.upload(reason: .network, settings: .balanced)
        XCTAssertEqual(result, .backingOff)
    }

    func testMalformedRetryAfterIsIgnored() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        XCTAssertNil(URLSessionTransport.retryAfter("inf", now: now))
        XCTAssertNil(URLSessionTransport.retryAfter("nan", now: now))
        XCTAssertNil(URLSessionTransport.retryAfter("-5", now: now))
    }
}
