import XCTest

@testable import GeoPulse

/// The user hears about it when tracking stops without them turning it off.
@MainActor
final class TrackingAlertsTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func alerts(enabled: Bool = true, permission: Bool = true) -> (TrackingAlerts, FakeAlertCenter) {
        let center = FakeAlertCenter(permission: permission)
        return (TrackingAlerts(center: center, enabled: enabled, saveEnabled: { center.saved = $0 }), center)
    }

    func testTheReminderIsPushedBackWheneverTheAppRuns() {
        let (alerts, center) = alerts()
        alerts.appRan(recording: true, now: t0)
        XCTAssertEqual(center.waiting[TrackingAlerts.reminderId], 12 * 3_600)
        XCTAssertEqual(center.scheduled, 1)
        alerts.appRan(recording: true, now: t0.addingTimeInterval(60))
        XCTAssertEqual(center.scheduled, 1, "not on every fix")
        alerts.appRan(recording: true, now: t0.addingTimeInterval(601))
        XCTAssertEqual(center.scheduled, 2)
    }

    func testClosingTheAppWhileRecordingLeavesANotification() {
        let (alerts, center) = alerts()
        alerts.appWillClose(recording: true)
        XCTAssertEqual(center.waiting[TrackingAlerts.stoppedId], 1)

        alerts.appRan(recording: true, now: t0)
        XCTAssertNil(center.waiting[TrackingAlerts.stoppedId], "opened again: it records")
    }

    func testNothingIsSaidWithRecordingOrAlertsOff() {
        let (notRecording, center) = alerts()
        notRecording.appRan(recording: false, now: t0)
        notRecording.appWillClose(recording: false)
        XCTAssertEqual(center.scheduled, 0)

        let (off, offCenter) = alerts(enabled: false)
        off.appRan(recording: true, now: t0)
        off.appWillClose(recording: true)
        XCTAssertEqual(offCenter.scheduled, 0)
    }

    func testTurningRecordingOffTakesTheReminderAway() {
        let (alerts, center) = alerts()
        alerts.appRan(recording: true, now: t0)
        alerts.recordingStopped()
        XCTAssertTrue(center.waiting.isEmpty)
        alerts.appRan(recording: true, now: t0.addingTimeInterval(5))
        XCTAssertNotNil(center.waiting[TrackingAlerts.reminderId], "recording again sets a new one at once")
    }

    func testARefusedTokenIsReportedUntilUploadsWork() {
        let (alerts, center) = alerts()
        alerts.uploadsRefused(waiting: 12)
        XCTAssertNotNil(center.waiting[TrackingAlerts.uploadsId])
        alerts.recordingStopped()
        XCTAssertNotNil(center.waiting[TrackingAlerts.uploadsId], "the points still wait")
        alerts.uploadsWork()
        XCTAssertNil(center.waiting[TrackingAlerts.uploadsId])

        let (off, offCenter) = self.alerts(enabled: false)
        off.uploadsRefused(waiting: 12)
        XCTAssertEqual(offCenter.scheduled, 0)
    }

    func testTurningTheAlertsOnNeedsPermission() async {
        let (refused, refusedCenter) = alerts(enabled: false, permission: false)
        await refused.setEnabled(true, recording: true, now: t0)
        XCTAssertFalse(refused.isEnabled)
        XCTAssertEqual(refused.isAllowed, false)
        XCTAssertNil(refusedCenter.saved)

        let (allowed, center) = alerts(enabled: false)
        await allowed.setEnabled(true, recording: true, now: t0)
        XCTAssertTrue(allowed.isEnabled)
        XCTAssertEqual(center.saved, true)
        XCTAssertNotNil(center.waiting[TrackingAlerts.reminderId])
        await allowed.setEnabled(false, recording: true, now: t0)
        XCTAssertEqual(center.saved, false)
        XCTAssertTrue(center.waiting.isEmpty)
    }
}

private final class FakeAlertCenter: AlertCenter, @unchecked Sendable {
    private let permission: Bool
    private(set) var waiting: [String: TimeInterval] = [:]
    private(set) var scheduled = 0
    var saved: Bool?

    init(permission: Bool) { self.permission = permission }

    func schedule(id: String, title: String, body: String, after delay: TimeInterval, done: @escaping @Sendable () -> Void) {
        waiting[id] = delay
        scheduled += 1
        done()
    }

    func remove(ids: [String]) { for id in ids { waiting[id] = nil } }
    func requestPermission() async -> Bool { permission }
    func isAllowed() async -> Bool { permission }
}
