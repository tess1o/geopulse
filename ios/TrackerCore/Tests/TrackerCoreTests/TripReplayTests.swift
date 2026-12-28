import XCTest

@testable import TrackerCore

final class TripReplayTests: XCTestCase {
    private let start = Date(timeIntervalSince1970: 1_000_000)

    private func point(_ seconds: TimeInterval, _ latitude: Double, _ longitude: Double) -> PathPoint {
        PathPoint(latitude: latitude, longitude: longitude, timestamp: start.addingTimeInterval(seconds))
    }

    func testNeedsTwoPointsWithTimeBetweenThem() {
        XCTAssertNil(TripReplay(points: [point(0, 0, 0)]))
        XCTAssertNil(TripReplay(points: [point(0, 0, 0), point(0, 1, 1)]))
        XCTAssertNotNil(TripReplay(points: [point(0, 0, 0), point(10, 1, 1)]))
    }

    func testPositionFollowsTripTime() throws {
        // Out of order on purpose: the replay sorts by time.
        let replay = try XCTUnwrap(TripReplay(points: [point(100, 10, 10), point(0, 0, 0), point(50, 0, 10)]))
        XCTAssertEqual(replay.duration, 100)
        XCTAssertEqual(replay.position(at: 25).longitude, 5, accuracy: 1e-9)
        XCTAssertEqual(replay.position(at: 25).latitude, 0, accuracy: 1e-9)
        XCTAssertEqual(replay.position(at: 75).latitude, 5, accuracy: 1e-9)
        XCTAssertEqual(replay.position(at: 75).time, start.addingTimeInterval(75))
        // Clamped to the trip.
        XCTAssertEqual(replay.position(at: -5).latitude, 0)
        XCTAssertEqual(replay.position(at: 500).latitude, 10)
    }

    func testCrossesTheAntimeridianTheShortWay() throws {
        let replay = try XCTUnwrap(TripReplay(points: [point(0, 0, 179), point(10, 0, -179)]))
        let middle = replay.position(at: 5).longitude
        XCTAssertEqual(abs(middle), 180, accuracy: 1e-9)
    }

    func testAdvanceAtSpeedStopsAtTheEnd() throws {
        let replay = try XCTUnwrap(TripReplay(points: [point(0, 0, 0), point(100, 1, 1)]))
        XCTAssertEqual(replay.advance(10, by: 2, speed: 4), 18)
        XCTAssertEqual(replay.advance(90, by: 10, speed: 32), 100)
    }

    func testClock() {
        XCTAssertEqual(TripReplay.clock(245), "4:05")
        XCTAssertEqual(TripReplay.clock(3723), "1:02:03")
    }
}
