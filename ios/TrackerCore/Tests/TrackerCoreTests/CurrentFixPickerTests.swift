import XCTest

@testable import TrackerCore

final class CurrentFixPickerTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func fix(_ seconds: TimeInterval, accuracy: Double, lat: Double = 49.84) -> Fix {
        Fix(timestamp: t0.addingTimeInterval(seconds), latitude: lat, longitude: 24.03, horizontalAccuracy: accuracy)
    }

    func testPreciseFreshFixEndsTheBurst() {
        var picker = CurrentFixPicker(requestedAt: t0)
        XCTAssertTrue(picker.offer(fix(1, accuracy: 8)))
        XCTAssertEqual(picker.best?.horizontalAccuracy, 8)
    }

    func testKeepsTheMostPreciseFixUntilOneIsGoodEnough() {
        var picker = CurrentFixPicker(requestedAt: t0)
        XCTAssertFalse(picker.offer(fix(1, accuracy: 65)))
        XCTAssertFalse(picker.offer(fix(2, accuracy: 35)))
        XCTAssertFalse(picker.offer(fix(3, accuracy: 50)))
        XCTAssertEqual(picker.best?.horizontalAccuracy, 35, "a worse later fix does not replace a better one")
        XCTAssertTrue(picker.offer(fix(4, accuracy: 12)))
        XCTAssertEqual(picker.best?.horizontalAccuracy, 12)
    }

    func testCachedFixFromBeforeTheRequestIsIgnored() {
        var picker = CurrentFixPicker(requestedAt: t0)
        XCTAssertFalse(picker.offer(fix(-60, accuracy: 5)))
        XCTAssertNil(picker.best)
        // Taken just before the tap: still where the phone is.
        XCTAssertTrue(picker.offer(fix(-1, accuracy: 5)))
    }

    func testCoarseFixIsNeverSentButIsRemembered() {
        var picker = CurrentFixPicker(requestedAt: t0)
        XCTAssertFalse(picker.offer(fix(1, accuracy: 1_400)))
        XCTAssertFalse(picker.offer(fix(2, accuracy: 3_000)))
        XCTAssertNil(picker.best)
        XCTAssertEqual(picker.bestCoarseAccuracy, 1_400)
        XCTAssertFalse(picker.offer(fix(3, accuracy: 200)), "200 m is still sent, but not good enough to stop")
        XCTAssertEqual(picker.best?.horizontalAccuracy, 200)
    }

    func testInvalidFixesAreIgnored() {
        var picker = CurrentFixPicker(requestedAt: t0)
        XCTAssertFalse(picker.offer(fix(1, accuracy: -1)))
        XCTAssertFalse(picker.offer(fix(1, accuracy: 5, lat: 120)))
        XCTAssertFalse(picker.offer(fix(3_600, accuracy: 5)), "a timestamp far in the future")
        XCTAssertNil(picker.best)
        XCTAssertNil(picker.bestCoarseAccuracy)
    }
}
