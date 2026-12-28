import XCTest

@testable import TrackerCore

final class TrackerPoliciesTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    func testTheProbeSendsTheUploadersRequestWithAnEmptyBatch() throws {
        let server = URL(string: "https://geo.example.com/geopulse")!
        let probe = IngestProbe.request(serverURL: server, token: "tok", deviceId: "ios-1")
        let config = UploadConfig(serverURL: server, token: "tok", deviceId: "ios-1", connectionId: "c")
        let upload = try Uploader.makeRequest(batch: UploadBatch(id: 1, points: []), config: config, allowCellular: true)
        XCTAssertEqual(probe.url, upload.url)
        XCTAssertEqual(probe.httpMethod, "POST")
        XCTAssertEqual(probe.allHTTPHeaderFields, upload.allHTTPHeaderFields, "the same headers as a real upload")
        XCTAssertEqual(String(decoding: probe.httpBody ?? Data(), as: UTF8.self), #"{"points":[]}"#)
        XCTAssertEqual(probe.timeoutInterval, 15, "a quick answer for the sign-in screen")
    }

    func testTheProbeOnlyTrustsGeoPulsesOwnAnswer() async {
        XCTAssertTrue(IngestProbe.classify(HTTPResult(status: 200, body: Data(#"{"status":"success"}"#.utf8))).ok)
        XCTAssertFalse(IngestProbe.classify(HTTPResult(status: 200, body: Data("<html>".utf8))).ok)
        XCTAssertEqual(
            IngestProbe.classify(HTTPResult(status: 403)).message,
            "HTTP 403: the token can't send points. It needs the gps:ingest scope.")
        XCTAssertFalse(IngestProbe.classify(HTTPResult(status: 302)).ok)
        struct Offline: UploadTransport {
            func send(_ request: URLRequest) async throws -> HTTPResult { throw URLError(.notConnectedToInternet) }
        }
        let offline = await IngestProbe.run(serverURL: URL(string: "https://x")!, token: "t", deviceId: "d", transport: Offline())
        XCTAssertFalse(offline.ok)
    }

    func testTheWatchdogRestartsAfterTwoSilentMinutesAtMostEveryFive() {
        var watchdog = MovingWatchdog()
        XCTAssertFalse(watchdog.shouldRestart(now: t0.addingTimeInterval(119), moving: true, lastCallbackAt: t0))
        XCTAssertFalse(watchdog.shouldRestart(now: t0.addingTimeInterval(500), moving: false, lastCallbackAt: t0), "not moving")
        XCTAssertTrue(watchdog.shouldRestart(now: t0.addingTimeInterval(121), moving: true, lastCallbackAt: t0))
        XCTAssertFalse(watchdog.shouldRestart(now: t0.addingTimeInterval(300), moving: true, lastCallbackAt: t0), "cooldown")
        XCTAssertTrue(watchdog.shouldRestart(now: t0.addingTimeInterval(421), moving: true, lastCallbackAt: t0))
    }

    func testHeartbeatsCountPerDayWithTheirDelay() throws {
        let day = t0
        let next = t0.addingTimeInterval(86_400)
        let late = HeartbeatStats.beat(
            due: t0, startedAt: t0.addingTimeInterval(400), now: t0.addingTimeInterval(900),
            reused: false, timeout: 60, interval: 300)
        XCTAssertEqual(late, HeartbeatStats.Beat(delay: 400, burst: 60, late: true), "the burst ran its timeout at most")
        let reused = HeartbeatStats.beat(
            due: t0, startedAt: t0.addingTimeInterval(-5), now: t0, reused: true, timeout: 60,
            interval: 300)
        XCTAssertEqual(reused, HeartbeatStats.Beat(delay: 0, burst: 0, late: false))

        var stats = HeartbeatStats(day: day)
        stats.record(late, taken: true, today: day)
        stats.record(reused, taken: false, today: day)
        XCTAssertEqual(stats.taken, 1)
        XCTAssertEqual(stats.missed, 1)
        XCTAssertEqual(stats.averageDelay, 200)
        XCTAssertEqual(stats.maxDelay, 400)
        stats.record(reused, taken: true, today: next)
        XCTAssertEqual(
            stats,
            {
                var fresh = HeartbeatStats(day: next)
                fresh.taken = 1
                return fresh
            }())

        let stored = try JSONDecoder().decode(HeartbeatStats.self, from: JSONEncoder().encode(stats))
        XCTAssertEqual(HeartbeatStats.restored(stored, today: next), stats)
        XCTAssertEqual(HeartbeatStats.restored(stored, today: next.addingTimeInterval(86_400)).taken, 0)
    }

    func testARecordingGapIsTwoIntervalsAndAtLeastAQuarterHour() {
        XCTAssertEqual(RecordingGap.expected(stationaryIntervalMinutes: 5), 15 * 60)
        XCTAssertEqual(RecordingGap.expected(stationaryIntervalMinutes: 15), 30 * 60)
        XCTAssertNil(RecordingGap.gap(since: t0, now: t0.addingTimeInterval(899), stationaryIntervalMinutes: 5))
        XCTAssertEqual(RecordingGap.gap(since: t0, now: t0.addingTimeInterval(901), stationaryIntervalMinutes: 5), 901)
    }
}
