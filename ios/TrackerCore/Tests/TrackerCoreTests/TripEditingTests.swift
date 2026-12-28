import XCTest

@testable import TrackerCore

final class TripEditingTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_000_000)

    /// A trip going east along a parallel, 0.001° (~70 m at 51°N) per minute, pausing at minute 10–15.
    private var path: [PathPoint] {
        var points: [PathPoint] = []
        var longitude = 0.0
        for minute in 0...30 {
            if !(10...15).contains(minute) || minute == 10 { longitude += 0.001 }
            points.append(PathPoint(latitude: 51, longitude: longitude, timestamp: t0.addingTimeInterval(Double(minute) * 60)))
        }
        return points
    }

    func testWindowCoversThePointsAroundTheStop() throws {
        let stop = path[12]
        let window = try TripSplit.window(
            points: path, latitude: stop.latitude + 0.0002, longitude: stop.longitude, radius: 50,
            tripStart: t0, tripEnd: t0.addingTimeInterval(1800)
        ).get()
        XCTAssertEqual(window.start, t0.addingTimeInterval(10 * 60))
        XCTAssertEqual(window.end, t0.addingTimeInterval(15 * 60))
    }

    func testTooFarAndEndpointsAreRefused() {
        let far = TripSplit.window(points: path, latitude: 52, longitude: 0, tripStart: t0, tripEnd: t0.addingTimeInterval(1800))
        guard case .failure(.tooFar) = far else { return XCTFail("\(far)") }
        let first = path[0]
        let atStart = TripSplit.window(
            points: path, latitude: first.latitude, longitude: first.longitude, radius: 10,
            tripStart: t0, tripEnd: t0.addingTimeInterval(1800))
        XCTAssertEqual(atStart, .failure(.endpoint))
        XCTAssertEqual(TripSplit.window(points: [], latitude: 0, longitude: 0, tripStart: t0, tripEnd: t0), .failure(.noPath))
    }

    func testASinglePointGetsFiveMinutesEachSideWithinTheTrip() throws {
        let point = path[20]
        let window = try TripSplit.window(
            points: path, latitude: point.latitude, longitude: point.longitude, radius: 10,
            tripStart: t0, tripEnd: t0.addingTimeInterval(22 * 60)
        ).get()
        XCTAssertEqual(window.start, point.timestamp.addingTimeInterval(-300))
        XCTAssertEqual(window.end, t0.addingTimeInterval(22 * 60 - 1))
    }

    func testRadiusIsAtLeast150() {
        XCTAssertEqual(TripSplit.radius(staypointRadius: 50), 150)
        XCTAssertEqual(TripSplit.radius(staypointRadius: 300), 300)
    }

    func testSplitRequestIsAStayInTheTripsInterval() throws {
        let request = TripSplit.request(
            tripStart: t0, tripEnd: t0.addingTimeInterval(1800), start: t0.addingTimeInterval(600),
            end: t0.addingTimeInterval(900), place: TimelineCorrections.Place(favoriteId: 7, name: "Cafe"))
        let activity = try XCTUnwrap((request["activities"] as? [[String: Any]])?.first)
        XCTAssertEqual(activity["segmentType"] as? String, "STAY")
        XCTAssertEqual(activity["favoriteId"] as? Int64, 7)
        XCTAssertNotNil(request["contextStart"])
    }

    func testRouteInsertGoesBetweenTheNearestPoints() {
        var draft = RouteDraft(
            start: .init(latitude: 0, longitude: 0), end: .init(latitude: 0, longitude: 0.03),
            via: [.init(latitude: 0, longitude: 0.01), .init(latitude: 0, longitude: 0.02)])
        draft.insert(.init(latitude: 0.001, longitude: 0.025))
        XCTAssertEqual(draft.via.map(\.longitude), [0.01, 0.02, 0.025])
        draft.insert(.init(latitude: 0.001, longitude: 0.005))
        XCTAssertEqual(draft.via.map(\.longitude), [0.005, 0.01, 0.02, 0.025])
        XCTAssertEqual(draft.nearestVia(to: .init(latitude: 0, longitude: 0.0101), within: 50), 1)
        XCTAssertNil(draft.nearestVia(to: .init(latitude: 0.01, longitude: 0.01), within: 50))
    }

    func testInitialViaKeepsADrawnRouteElseThinsThePath() {
        let drawn: [RouteDraft.Point] = [
            .init(latitude: 0, longitude: 0), .init(latitude: 1, longitude: 1), .init(latitude: 2, longitude: 2)
        ]
        XCTAssertEqual(RouteDraft.initialVia(manualRoute: drawn, path: []), [.init(latitude: 1, longitude: 1)])
        let long = (0..<1002).map { PathPoint(latitude: 0, longitude: Double($0) / 1000, timestamp: t0.addingTimeInterval(Double($0))) }
        XCTAssertLessThanOrEqual(RouteDraft.initialVia(manualRoute: [], path: long).count, 200)
    }

    func testRouteAndStayOnlyRequests() throws {
        let trip = TimelineEntry.testTrip(start: t0, end: t0.addingTimeInterval(600))
        let route = TimelineCorrections.routeRequest(trip, waypoints: [(0, 0), (1, 1)])
        XCTAssertEqual(route["op"] as? String, "SET_ROUTE")
        XCTAssertEqual(((route["payload"] as? [String: Any])?["waypoints"] as? [[String: Double]])?.count, 2)
        let stay = TimelineEntry.testStay(start: t0, end: t0.addingTimeInterval(600))
        let rename = try XCTUnwrap(TimelineCorrections.renameStayRequest(stay, favoriteId: 3, name: " Mum's "))
        let payload = try XCTUnwrap(rename["payload"] as? [String: Any])
        XCTAssertEqual(payload["locationName"] as? String, "Mum's")
        XCTAssertEqual(payload["locationNameCustom"] as? Bool, true)
        XCTAssertNil(TimelineCorrections.renameStayRequest(trip, favoriteId: 3, name: "x"))
    }
}

extension TimelineEntry {
    static func testTrip(start: Date, end: Date) -> TimelineEntry {
        TimelineEntry(
            id: "t", itemId: "trip-1", serverId: 1, start: start, end: end, visibleStart: start, visibleEnd: end,
            kind: .trip(
                movement: "CAR", distanceMeters: 1000, startLatitude: 1, startLongitude: 2,
                endLatitude: 3, endLongitude: 4))
    }

    static func testStay(start: Date, end: Date) -> TimelineEntry {
        TimelineEntry(
            id: "s", itemId: "stay-1", serverId: 1, start: start, end: end, visibleStart: start, visibleEnd: end,
            kind: .stay(name: "Place", place: nil, latitude: 51.5, longitude: -0.1))
    }
}
