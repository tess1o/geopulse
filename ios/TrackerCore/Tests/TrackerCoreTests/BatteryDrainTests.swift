import XCTest

@testable import TrackerCore

final class BatteryDrainTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func sample(
        _ hours: Double, _ level: Double, charging: Bool = false,
        _ phase: TrackerPhase = .stationary
    ) -> BatterySample {
        BatterySample(
            timestamp: t0.addingTimeInterval(hours * 3_600), level: level, charging: charging,
            lowPowerMode: false, phase: phase)
    }

    func testDrainPerHourIsSplitByTrackerState() {
        let drain = BatteryDrain(samples: [
            sample(0, 100), sample(4, 96),  // stationary: 4 % in 4 h
            sample(4.001, 96, .moving), sample(5, 90)  // moving: 6 % in ~1 h
        ])
        XCTAssertEqual(drain.stationary.perHour ?? 0, 1, accuracy: 0.01)
        XCTAssertEqual(drain.moving.perHour ?? 0, 6, accuracy: 0.05)
        XCTAssertEqual(drain.overall.percent, 10, accuracy: 0.001)
    }

    func testChargingIntervalsAreLeftOut() {
        let drain = BatteryDrain(samples: [
            sample(0, 50), sample(1, 49),
            sample(2, 60, charging: true), sample(3, 80, charging: true),
            sample(4, 90),  // unplugged again, but the level rose: charged in between
            sample(6, 88)
        ])
        XCTAssertEqual(drain.overall.percent, 3, accuracy: 0.001)
        XCTAssertEqual(drain.overall.hours, 3, accuracy: 0.001)
    }

    func testNoRateFromTooLittleData() {
        XCTAssertNil(BatteryDrain(samples: [sample(0, 80), sample(0.1, 80)]).overall.perHour)
    }
}
