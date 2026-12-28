import XCTest

@testable import TrackerCore

final class DiagnosticsTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    func testStationarySummaryWithTheMotionWatcher() {
        var window = DiagnosticsWindow(start: t0)
        window.watcherUpdates = 42
        window.watcherActiveSeconds = 70
        window.watcherPauses = 2
        window.watcherResumes = 1
        XCTAssertEqual(
            window.summary(fixes: FixStats(since: t0), phase: .stationary, end: t0.addingTimeInterval(900)),
            "Last 15 min, stationary: no location updates. "
                + "Motion watcher: 42 updates, active 1 min 10 s, paused 2 times, resumed once.")
    }

    func testMovingSummary() {
        var fixes = FixStats(since: t0)
        fixes.received = 812
        fixes.stored = 31
        fixes.thinned = 770
        fixes.coarse = 9
        fixes.late = 2
        fixes.bestAccuracy = 4
        fixes.worstAccuracy = 65.4
        fixes.longestGap = 3
        var window = DiagnosticsWindow(start: t0)
        window.uploadedPoints = 31
        window.uploadRuns = 3
        XCTAssertEqual(
            window.summary(fixes: fixes, phase: .moving, end: t0.addingTimeInterval(900)),
            "Last 15 min, moving: 812 fixes ±4–65 m (31 stored, 770 thinned, 9 worse than 200 m, 2 late); "
                + "longest wait 3 s. Uploaded 31 points in 3 runs.")
    }

    func testStationarySummaryWithHeartbeats() {
        var fixes = FixStats(since: t0)
        fixes.received = 600
        fixes.bestAccuracy = 35
        fixes.worstAccuracy = 65
        fixes.longestGap = 2
        var window = DiagnosticsWindow(start: t0)
        window.recordHeartbeat(accuracy: 8, delay: 2, burstSeconds: 0, reused: true)
        window.recordHeartbeat(accuracy: 45, delay: 12, burstSeconds: 20, reused: false)
        window.recordHeartbeat(accuracy: nil, delay: 1, burstSeconds: 20, reused: false)
        window.significantChanges = 2
        window.failedUploads = 1
        XCTAssertEqual(
            window.summary(fixes: fixes, phase: .stationary, end: t0.addingTimeInterval(900)),
            "Last 15 min, stationary: 600 fixes ±35–65 m; longest wait 2 s. "
                + "Heartbeats: 2 taken (1 without a GPS burst), 1 missed, ±8–45 m, up to 12 s late, GPS bursts 40 s. "
                + "1 failed upload. 2 significant-change fixes.")
    }

    func testSummaryWithoutAnyFix() {
        let fixes = FixStats(since: t0, lastReceivedAt: t0.addingTimeInterval(-60))
        let window = DiagnosticsWindow(start: t0)
        XCTAssertEqual(
            window.summary(fixes: fixes, phase: .moving, end: t0.addingTimeInterval(300)),
            "Last 5 min, moving: no location updates (the last one was 6 min ago).")
    }

    func testHugeAccuracyDoesNotTrap() {
        var fixes = FixStats(since: t0)
        fixes.received = 1
        fixes.bestAccuracy = 1e300
        fixes.worstAccuracy = 1e300
        let line = DiagnosticsWindow(start: t0).summary(fixes: fixes, phase: .moving, end: t0.addingTimeInterval(60))
        XCTAssertTrue(line.contains("±? m"), line)
    }

    func testDurations() {
        XCTAssertEqual(Diagnostics.duration(42), "42 s")
        XCTAssertEqual(Diagnostics.duration(252), "4 min 12 s")
        XCTAssertEqual(Diagnostics.duration(900), "15 min")
        XCTAssertEqual(Diagnostics.duration(7_500), "2 h 5 min")
        XCTAssertEqual(Diagnostics.duration(.infinity), "?")
        XCTAssertEqual(Diagnostics.meters(.nan), "?")
        XCTAssertEqual(Diagnostics.meters(12.6), "13 m")
    }
}
