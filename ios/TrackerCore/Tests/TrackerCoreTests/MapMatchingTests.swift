import XCTest

@testable import TrackerCore

final class MapMatchingTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private func at(_ seconds: Double) -> Date { t0.addingTimeInterval(seconds) }
    private func point(_ lat: Double, _ seconds: Double) -> PathPoint { PathPoint(latitude: lat, longitude: 0, timestamp: at(seconds)) }

    func testExcludedMovementTypesUseTheWebNames() {
        let trips = [
            MapMatching.Trip(id: 1, start: t0, end: t0, movement: "CAR"),
            MapMatching.Trip(id: 2, start: t0, end: t0, movement: "WALK"),
            MapMatching.Trip(id: 3, start: t0, end: t0, movement: "BICYCLE")
        ]
        XCTAssertEqual(MapMatching.eligible(trips, excluded: ["walking", "Cycling"]).map(\.id), [1])
    }

    func testMatchedRoutesShowOnlyWhenEveryTripIsSettled() {
        var resolved = MapMatching.merge(
            [:],
            [
                MapMatchedTrip(tripId: 1, status: "COMPLETED", segments: [[.init(latitude: 1, longitude: 1)]]),
                MapMatchedTrip(tripId: 2, status: "QUEUED", targetId: 9, pollAfterMs: 1500)
            ])
        XCTAssertFalse(MapMatching.settled([1, 2], resolved))
        XCTAssertEqual(MapMatching.pollDelay(resolved.values.filter(\.isPending), attempt: 3), 1.5, "the server's hint wins")
        XCTAssertEqual(MapMatching.pollDelay([], attempt: 0), 2.5)
        XCTAssertEqual(MapMatching.pollDelay([], attempt: 20), 15)
        resolved = MapMatching.merge(resolved, [MapMatchedTrip(tripId: 2, status: "SKIPPED", targetId: 9)])
        XCTAssertTrue(MapMatching.settled([1, 2], resolved))
        XCTAssertEqual(resolved[1]?.segments?.first?.count, 1, "an answer without segments keeps the earlier ones")
    }

    func testMatchedVerticesAreSpreadOverTheTripTime() {
        let stamped = MapMatching.timestamped(
            [
                [.init(latitude: 0, longitude: 0), .init(latitude: 1, longitude: 0)],
                [.init(latitude: 2, longitude: 0)]
            ], start: at(0), end: at(100))
        XCTAssertEqual(stamped.flatMap { $0 }.map(\.timestamp), [at(0), at(50), at(100)])
    }

    func testThePathIsTheTripsMatchedOrRawPlusTheirConnectors() {
        // Stay jitter at 0–100 s, trip 1 (matched) 100–200 s, points between 200–300 s, trip 2 (not matched)
        // 300–400 s.
        let raw = [
            [
                point(0, 0), point(0.1, 50), point(1, 100), point(2, 150), point(3, 200), point(3.5, 250),
                point(4, 300), point(5, 350), point(6, 400)
            ]
        ]
        let trips = [
            MapMatching.Trip(id: 1, start: at(100), end: at(200), movement: "CAR"),
            MapMatching.Trip(id: 2, start: at(300), end: at(400), movement: "CAR")
        ]
        let matched = [
            Int64(1): MapMatchedTrip(
                tripId: 1, status: "COMPLETED",
                segments: [[.init(latitude: 1, longitude: 9), .init(latitude: 3, longitude: 9)]]),
            Int64(2): MapMatchedTrip(tripId: 2, status: "SKIPPED")
        ]
        let path = MapMatching.activePath(raw: raw, trips: trips, matched: matched)
        XCTAssertEqual(
            path.map { $0.map(\.latitude) }, [[1, 3], [3, 3.5, 4], [4, 5, 6]],
            "matched trip, connector from its end to the next trip, the unmatched trip's own points")
        XCTAssertEqual(path[0].map(\.longitude), [9, 9], "the matched route replaces the GPS line")
        XCTAssertEqual(MapMatching.activePath(raw: raw, trips: trips, matched: [:]), raw, "nothing matched: the GPS path")
    }

    func testDecodesResolutionsAndAsksByIds() async throws {
        let resolution =
            try GeoPulseClient.decode(
                Data(
                    """
                    {"enabled":true,"provider":"valhalla","trips":[
                      {"tripId":83132,"status":"COMPLETED","targetId":6606,"pollAfterMs":0,
                       "segments":[[{"longitude":-0.14,"latitude":51.49},{"longitude":-0.13,"latitude":51.5}]]},
                      {"tripId":83133,"status":"SKIPPED","targetId":6607,"segments":[],
                       "error":{"key":"mapMatching.error.failed","fallback":"Valhalla matched only a partial route"}}]}
                    """.utf8)) as MapMatchingResolution
        XCTAssertTrue(resolution.enabled)
        XCTAssertTrue(resolution.trips[0].isMatched)
        XCTAssertFalse(resolution.trips[1].isMatched)
        XCTAssertEqual(resolution.trips[1].error?.fallback, "Valhalla matched only a partial route")
    }
}

final class TripFlagsTests: XCTestCase {
    func testEditedMovementAndHandDrawnRoutesReachTheRows() throws {
        let timeline: Timeline = try GeoPulseClient.decode(
            Data(
                """
                {"stays":[],"dataGaps":[],"trips":[
                  {"id":1,"timestamp":"2026-03-15T09:00:00Z","latitude":0,"longitude":0,"endLatitude":0,"endLongitude":0,
                   "tripDuration":600,"distanceMeters":10,"movementType":"WALK","movementTypeSource":"MANUAL","manualRoute":null},
                  {"id":2,"timestamp":"2026-03-15T10:00:00Z","latitude":0,"longitude":0,"endLatitude":0,"endLongitude":0,
                   "tripDuration":600,"distanceMeters":10,"movementType":"CAR","movementTypeSource":"AUTO",
                   "manualRoute":[{"latitude":51.5,"longitude":-0.1},{"latitude":51.6,"longitude":-0.2}]}]}
                """.utf8))
        let start = try Date("2026-03-15T00:00:00Z", strategy: .iso8601)
        let day = TimelineDay(timeline: timeline, dayStart: start, dayEnd: start.addingTimeInterval(86_400))
        XCTAssertEqual(day.entries.map(\.movementEdited), [true, false])
        XCTAssertEqual(day.entries.map(\.manualRoute), [false, true])
        XCTAssertEqual(day.entries[1].manualRouteLine.map(\.latitude), [51.5, 51.6])
    }
}
