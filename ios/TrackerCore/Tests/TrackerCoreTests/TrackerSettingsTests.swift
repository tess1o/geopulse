import XCTest

@testable import TrackerCore

final class TrackerSettingsTests: XCTestCase {
    func testPickingAPresetTakesAllItsValues() {
        var picked = TrackerSettings.balanced
        picked.preset = .precise  // what the picker changes
        XCTAssertEqual(TrackerSettings.afterEdit(from: .balanced, to: picked), .precise)
        var saver = TrackerSettings.precise
        saver.preset = .batterySaver
        XCTAssertEqual(TrackerSettings.afterEdit(from: .precise, to: saver), .batterySaver)
    }

    func testChangingAValueSwitchesToCustom() {
        var edited = TrackerSettings.balanced
        edited.movingDistanceMeters = 40
        let result = TrackerSettings.afterEdit(from: .balanced, to: edited)
        XCTAssertEqual(result.preset, .custom)
        XCTAssertEqual(result.movingDistanceMeters, 40, "the edit stays")
    }

    func testPickingCustomKeepsTheValuesAndCustomStaysCustom() {
        var custom = TrackerSettings.precise
        custom.preset = .custom
        XCTAssertEqual(TrackerSettings.afterEdit(from: .precise, to: custom), custom)
        var edited = custom
        edited.stationaryIntervalMinutes = 10
        XCTAssertEqual(TrackerSettings.afterEdit(from: custom, to: edited), edited)
    }

    func testAPresetsOwnValuesStayThatPreset() {
        XCTAssertEqual(TrackerSettings.afterEdit(from: .balanced, to: .balanced), .balanced)
    }

    func testChangesNameEachEditedValue() {
        var edited = TrackerSettings.balanced
        edited.preset = .custom
        edited.movingDistanceMeters = 40
        edited.uploadOnHeartbeat = false
        XCTAssertEqual(
            edited.changes(from: .balanced),
            ["preset Balanced → Custom", "moving distance 25 → 40 m", "upload on heartbeat on → off"])
        XCTAssertEqual(TrackerSettings.balanced.changes(from: .balanced), [])
    }

    func testSummaryDescribesWhatTheTrackerDoes() {
        XCTAssertEqual(
            TrackerSettings.balanced.summary,
            "Balanced: moving 10 m, a point every 25 m or 30 s; stationary after 5 min within 150 m; "
                + "heartbeat every 5 min (±100 m, 20 s); upload every 5 min, on heartbeats, cellular on")
    }

    func testBalancedHeartbeatsAcceptAWiFiFix() {
        XCTAssertEqual(
            TrackerSettings.balanced.heartbeatAccuracyTargetMeters, 100,
            "indoors a Wi-Fi fix (about 65 m) is enough for a heartbeat, without a GPS burst")
    }

    func testASavedPresetFollowsThePresetsCurrentValues() {
        var saved = TrackerSettings.balanced
        saved.heartbeatAccuracyTargetMeters = 30  // Balanced before the default changed
        XCTAssertEqual(saved.normalized, .balanced)
        var custom = saved
        custom.preset = .custom
        XCTAssertEqual(custom.normalized, custom, "Custom keeps the user's values")
    }
}
