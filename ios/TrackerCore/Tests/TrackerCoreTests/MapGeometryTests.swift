import XCTest

@testable import TrackerCore

final class MapGeometryTests: XCTestCase {
    func testTheCenterOfPointsAcrossTheAntimeridianIsBetweenThem() throws {
        let center = try XCTUnwrap(Geo.center([(-16.5, 179.9998), (-16.5, -179.9998)]))
        XCTAssertEqual(abs(center.longitude), 180, accuracy: 0.001, "not 0°, on the other side of the world")
        let fiji = try XCTUnwrap(Geo.center([(-17, 178), (-18, -179)]))
        XCTAssertEqual(fiji.longitude, 179.5, accuracy: 0.001)
        XCTAssertEqual(fiji.latitude, -17.5, accuracy: 0.001)
        let london = try XCTUnwrap(Geo.center([(51.5, -0.2), (51.6, 0.2)]))
        XCTAssertEqual(london.longitude, 0, accuracy: 0.001, "an ordinary box is unchanged")
        XCTAssertNil(Geo.center([]))
        XCTAssertEqual(Geo.span([(-16.5, 179.9998), (-16.5, -179.9998)]), 42.6, accuracy: 1, "about 43 m apart")
    }

    func testStaysShareAMarkerByPlaceOrWithin25MetresWithoutOne() {
        let stays = [
            StayGrouping.Stay(placeKey: "f1", latitude: 51.5, longitude: -0.1),
            StayGrouping.Stay(placeKey: nil, latitude: 51.6, longitude: -0.1),
            StayGrouping.Stay(placeKey: "f1", latitude: 51.7, longitude: -0.1),
            StayGrouping.Stay(placeKey: nil, latitude: 51.6001, longitude: -0.1),
            StayGrouping.Stay(placeKey: nil, latitude: 51.601, longitude: -0.1),
            StayGrouping.Stay(placeKey: "g2", latitude: 51.6, longitude: -0.1)
        ]
        XCTAssertEqual(
            StayGrouping.groups(stays), [[0, 2], [1, 3], [4], [5]],
            "the same favorite anywhere; 11 m without a place; 111 m is another; a known place never joins one without")
    }

    func testHeatWeightsAreEasedAndNeverZero() {
        let points = [
            HeatmapPoint(lat: 0, lng: 0, durationSeconds: 3_600, visits: nil),
            HeatmapPoint(lat: 0, lng: 0, durationSeconds: 0, visits: nil),
            HeatmapPoint(lat: 0, lng: 0, durationSeconds: 900, visits: nil),
            HeatmapPoint(lat: 0, lng: 0, durationSeconds: nil, visits: nil)
        ]
        let weights = HeatmapPoint.weights(points)
        XCTAssertEqual(weights[0], 1)
        XCTAssertEqual(weights[1], 0.05)
        XCTAssertEqual(weights[2], pow(0.25, 0.6), accuracy: 0.0001, "a quarter of the most, eased up")
        XCTAssertEqual(weights[3], 0.05, "no duration: one visit, next to nothing")
    }

    func testTimeInRangeClipsToTheDaysAndCountsOverlapsOnce() {
        let at = { (hour: Double) in Date(timeIntervalSince1970: hour * 3_600) }
        let total = TimelineSummary.time(
            in: [(at(-2), at(1)), (at(3), at(5)), (at(4), at(6)), (at(23), at(26))],
            from: at(0), to: at(24))
        XCTAssertEqual(total, (1 + 3 + 1) * 3_600, "the overnight parts outside the day are cut, 3–5 and 4–6 are 3 hours")
    }

    func testALabelChipShowsOnceOnItsFirstDayWithItems() {
        let label = { (id: Int64) in
            TimelineLabel(id: id, name: "L\(id)", startTime: Date(timeIntervalSince1970: 0), endTime: nil)
        }
        let chips = TimelineSummary.labelChips(
            perDay: [[label(1)], [label(1), label(2)], [label(2), label(3)]],
            dayHasItems: [false, true, true], skip: { $0.id == 3 })
        XCTAssertEqual(chips.map { $0.map(\.id) }, [[], [1, 2], []])
    }

    func testTheTripsToMatchLeaveOutHandDrawnRoutesExcludedTypesAndRepeats() {
        func trip(_ id: Int64, _ movement: String, manual: Bool = false) -> TimelineEntry {
            var entry = TimelineEntry(
                id: "t\(id)-\(manual)", itemId: "trip-\(id)", serverId: id,
                start: Date(timeIntervalSince1970: 0), end: Date(timeIntervalSince1970: 60),
                visibleStart: Date(timeIntervalSince1970: 0), visibleEnd: Date(timeIntervalSince1970: 60),
                kind: .trip(
                    movement: movement, distanceMeters: 1, startLatitude: 0, startLongitude: 0,
                    endLatitude: 0, endLongitude: 0))
            if manual { entry.manualRouteLine = [(0, 0), (1, 1)] }
            return entry
        }
        let entries = [trip(1, "CAR"), trip(1, "CAR"), trip(2, "WALK"), trip(3, "CAR", manual: true), trip(4, "FLIGHT")]
        XCTAssertEqual(MapMatching.trips(of: entries).map(\.id), [1, 2, 3, 4])
        XCTAssertEqual(MapMatching.eligible(entries, excluded: ["FLIGHT"]).map(\.id), [1, 2])
    }
}
