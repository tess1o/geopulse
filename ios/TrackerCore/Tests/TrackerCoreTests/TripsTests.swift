import XCTest

@testable import TrackerCore

final class TripsTests: XCTestCase {
    private func date(_ text: String) -> Date { GeoPulseClient.parseInstant(text)! }

    private var london: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/London")!
        return calendar
    }

    func testDecodesTripsAndToleratesAnUnknownStatus() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/trips": { _ in
                jsonResult([
                    [
                        "id": 4, "userId": "me", "ownerFullName": "Me", "timelineLabelId": 12, "name": "London",
                        "startTime": "2026-03-03T00:00:00Z", "endTime": "2026-03-18T23:59:59.999Z", "status": "COMPLETED",
                        "color": "#3b82f6", "notes": "Museums", "isOwner": true, "accessRole": "OWNER"
                    ],
                    [
                        "id": 5, "name": "Someday", "startTime": NSNull(), "endTime": NSNull(), "status": "UNPLANNED",
                        "isOwner": true
                    ],
                    [
                        "id": 6, "name": "Alex's trip", "startTime": "2026-04-01T00:00:00Z", "endTime": "2026-04-02T00:00:00Z",
                        "status": "SOMETHING_NEW", "isOwner": false, "ownerFullName": "Alex", "accessRole": "VIEW"
                    ]
                ])
            }
        ])
        let trips = try await testClient(transport).trips()
        XCTAssertEqual(trips.map(\.id), [4, 5, 6])
        XCTAssertEqual(trips[0].status, .completed)
        XCTAssertEqual(trips[0].timelineLabelId, 12)
        XCTAssertNil(trips[1].range)
        XCTAssertEqual(trips[1].currentStatus(), .unplanned)
        XCTAssertNil(trips[2].status)
        XCTAssertFalse(trips[2].owned)
    }

    func testTheCurrentStatusFollowsTheDatesUnlessCancelled() {
        let start = date("2026-03-03T00:00:00Z")
        let end = date("2026-03-05T00:00:00Z")
        var trip = TravelTrip(id: 1, name: "T", startTime: start, endTime: end, status: .upcoming)
        XCTAssertEqual(trip.currentStatus(now: date("2026-03-01T00:00:00Z")), .upcoming)
        XCTAssertEqual(trip.currentStatus(now: date("2026-03-04T00:00:00Z")), .active)
        XCTAssertEqual(trip.currentStatus(now: date("2026-03-06T00:00:00Z")), .completed, "a stored status goes stale")
        trip.status = .cancelled
        XCTAssertEqual(trip.currentStatus(now: date("2026-03-04T00:00:00Z")), .cancelled)
    }

    func testATripsDaysRunFromItsFirstToItsLastDay() {
        let calendar = london
        // 3 March 00:00 to 5 March 23:59:59.999 London time (GMT in March, before the clocks change).
        let trip = TravelTrip(id: 1, name: "T", startTime: date("2026-03-03T00:00:00Z"), endTime: date("2026-03-05T23:59:59.999Z"))
        XCTAssertEqual(trip.days(in: calendar), [date("2026-03-03T00:00:00Z"), date("2026-03-04T00:00:00Z"), date("2026-03-05T00:00:00Z")])
        let endsAtMidnight = TravelTrip(id: 2, name: "T", startTime: date("2026-03-03T10:00:00Z"), endTime: date("2026-03-05T00:00:00Z"))
        XCTAssertEqual(endsAtMidnight.days(in: calendar).count, 2, "an end at midnight doesn't add the next day")
        // Across the clock change (29 March): days are calendar days, not 24 h steps.
        let spring = TravelTrip(id: 3, name: "T", startTime: date("2026-03-28T00:00:00Z"), endTime: date("2026-03-30T22:59:59.999Z"))
        XCTAssertEqual(
            spring.days(in: calendar), [date("2026-03-28T00:00:00Z"), date("2026-03-29T00:00:00Z"), date("2026-03-29T23:00:00Z")])
    }

    func testADraftsDatesAreWholeDaysInTheProfileTimezone() {
        var kyiv = Calendar(identifier: .gregorian)
        kyiv.timeZone = TimeZone(identifier: "Europe/Kyiv")!
        let range = TripDraft.range(firstDay: date("2026-06-08T12:00:00Z"), lastDay: date("2026-06-06T12:00:00Z"), in: kyiv)
        XCTAssertEqual(range.start, date("2026-06-05T21:00:00Z"), "6 June 00:00 in Kyiv; the days may come in either order")
        XCTAssertEqual(range.end, date("2026-06-08T20:59:59.999Z"), "the last instant of 8 June")
    }

    func testADraftIsCheckedLikeTheServer() {
        XCTAssertEqual(TripDraft(name: "  ").problem, "Give the trip a name.")
        XCTAssertEqual(TripDraft(name: "T", startTime: Date()).problem, "Choose both dates, or neither.")
        let now = Date()
        XCTAssertEqual(TripDraft(name: "T", startTime: now, endTime: now).problem, "The trip must end after it starts.")
        XCTAssertEqual(TripDraft(name: "T", color: "blue").problem, "Choose a color.")
        XCTAssertNil(TripDraft(name: "T", startTime: now, endTime: now.addingTimeInterval(60)).problem)
        XCTAssertNil(TripDraft(name: "Someday").problem, "a trip without dates is unplanned")
    }

    func testCreateAndUpdateSendTheWebsBodies() async throws {
        let answer: [String: Any] = [
            "id": 7, "name": "Lviv", "startTime": "2026-06-05T21:00:00Z",
            "endTime": "2026-06-08T20:59:59.999Z", "status": "CANCELLED", "color": "#ff6b6b"
        ]
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/trips": { _ in jsonResult(answer, status: 201) },
            "PUT /geopulse/api/v1/trips/7": { _ in jsonResult(answer) },
            "DELETE /geopulse/api/v1/trips/7": { _ in HTTPResult(status: 204) },
            "POST /geopulse/api/v1/trips/from-timeline-label/12": { _ in jsonResult(answer, status: 201) }
        ])
        let client = testClient(transport)
        var draft = TripDraft(
            name: " Lviv ", startTime: date("2026-06-05T21:00:00Z"), endTime: date("2026-06-08T20:59:59.999Z"),
            color: "#FF6B6B", notes: "  ")
        _ = try await client.createTrip(draft)
        var body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["name"] as? String, "Lviv")
        XCTAssertEqual(body["color"] as? String, "#ff6b6b")
        XCTAssertTrue(body["notes"] is NSNull, "empty notes are cleared")
        XCTAssertEqual(body["startTime"] as? String, "2026-06-05T21:00:00.000Z")
        XCTAssertEqual(body["endTime"] as? String, "2026-06-08T20:59:59.999Z")
        XCTAssertNil(body["status"], "a new trip's status follows its dates")

        draft.cancelled = true
        let updated = try await client.updateTrip(id: 7, draft)
        body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["status"] as? String, "CANCELLED")
        XCTAssertEqual(updated.status, .cancelled)
        draft.cancelled = false
        _ = try await client.updateTrip(id: 7, draft)
        XCTAssertNil(transport.body()?["status"], "not cancelled: the dates decide")

        let unplanned = TripDraft(name: "Someday")
        _ = try await client.createTrip(unplanned)
        XCTAssertTrue(transport.body()?["startTime"] is NSNull)

        try await client.deleteTrip(id: 7, deletingLabel: true)
        XCTAssertEqual(transport.query("mode"), "delete_both")
        try await client.deleteTrip(id: 7, deletingLabel: false)
        XCTAssertEqual(transport.query("mode"), "unlink_only")
        _ = try await client.createTrip(fromLabel: 12)
        XCTAssertEqual(transport.last?.httpMethod, "POST")
    }

    func testTripTimelinePathAndSummary() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/trips/4/timeline": { _ in
                jsonResult([
                    "stays": [
                        [
                            "id": 1, "timestamp": "2026-03-03T09:00:00Z", "stayDuration": 3600,
                            "latitude": 51.5, "longitude": -0.1, "locationName": "Hotel"
                        ]
                    ]
                ])
            },
            "GET /geopulse/api/v1/trips/4/path": { _ in
                jsonResult([
                    "userId": "me", "pointCount": 2, "points": [],
                    "segments": [
                        [
                            ["latitude": 51.5, "longitude": -0.1, "timestamp": "2026-03-03T09:00:00Z"],
                            ["latitude": 51.6, "longitude": -0.1, "timestamp": "2026-03-03T10:00:00Z"]
                        ]
                    ]
                ])
            },
            "GET /geopulse/api/v1/trips/4/summary": { _ in
                jsonResult([
                    "tripId": 4, "planItemsTotal": 0, "planItemsVisited": 0, "planCompletionRate": 0,
                    "timelineStays": 12, "timelineTrips": 9, "totalDistanceMeters": 45_300,
                    "totalTripDurationSeconds": 7_200, "actualPlacesCount": 8
                ])
            }
        ])
        let client = testClient(transport)
        let timeline = try await client.tripTimeline(id: 4, locationTimezones: true)
        XCTAssertEqual(transport.query("includeLocationTimezones"), "true")
        XCTAssertEqual(timeline.stays.first?.locationName, "Hotel")
        let path = try await client.tripPath(id: 4)
        XCTAssertEqual(path.first?.count, 2)
        let summary = try await client.tripSummary(id: 4)
        XCTAssertEqual(summary.actualPlacesCount, 8)
        XCTAssertEqual(summary.totalDistanceMeters, 45_300)
    }

    private func stay(
        _ id: Int64, _ start: String, hours: Double, favorite: Int64? = nil, geocoding: Int64? = nil,
        name: String, latitude: Double = 51.5
    ) throws -> Timeline.Stay {
        var object: [String: Any] = [
            "id": id, "timestamp": start, "stayDuration": hours * 3_600, "latitude": latitude,
            "longitude": -0.1, "locationName": name, "city": "London"
        ]
        if let favorite { object["favoriteId"] = favorite }
        if let geocoding { object["geocodingId"] = geocoding }
        return try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: object))
    }

    func testPlacesAddUpTheirStaysInsideTheTrip() throws {
        let stays = try [
            stay(1, "2026-03-02T20:00:00Z", hours: 13, favorite: 10, name: "Hotel"),  // 4 of its 13 h before the trip
            stay(2, "2026-03-03T10:00:00Z", hours: 2, geocoding: 20, name: "Museum"),
            stay(3, "2026-03-03T20:00:00Z", hours: 12, favorite: 10, name: "Hotel"),
            stay(4, "2026-03-04T12:00:00Z", hours: 1, name: "Bench"),
            stay(5, "2026-03-04T14:00:00Z", hours: 1, name: "Bench", latitude: 51.6)  // another bench, 11 km away
        ]
        let range = (start: date("2026-03-03T00:00:00Z"), end: date("2026-03-05T00:00:00Z"))
        let places = TripPlace.places(of: stays, within: range)
        XCTAssertEqual(places.map(\.name), ["Hotel", "Museum", "Bench", "Bench"])
        XCTAssertEqual(places[0].visits, 2)
        XCTAssertEqual(places[0].seconds, (9 + 12) * 3_600, "only the part inside the trip counts")
        XCTAssertEqual(places[0].ref, PlaceRef(kind: .favorite, id: 10))
        XCTAssertEqual(places[0].firstArrival, date("2026-03-02T20:00:00Z"))
        XCTAssertEqual(places[1].ref, PlaceRef(kind: .geocoding, id: 20))
        XCTAssertNil(places[2].ref)
        XCTAssertNotEqual(places[2].id, places[3].id, "same name, other spot: two places")
    }

    func testTripStaysPageLikeTheServer() throws {
        let visits = try (1...5).map { index -> PlaceVisit in
            try XCTUnwrap(
                PlaceVisit(
                    stay: stay(
                        Int64(index), "2026-03-0\(index)T10:00:00Z", hours: Double(6 - index) / 2,
                        name: "P\(index)")))
        }
        let first = PlaceVisit.page(visits, page: 0, size: 2, order: .newest)
        XCTAssertEqual(first.items.map(\.id), [5, 4])
        XCTAssertEqual(first.totalElements, 5)
        XCTAssertEqual(first.totalPages, 3)
        XCTAssertTrue(first.hasMore)
        let last = PlaceVisit.page(visits, page: 2, size: 2, order: .newest)
        XCTAssertEqual(last.items.map(\.id), [1])
        XCTAssertFalse(last.hasMore)
        XCTAssertEqual(PlaceVisit.page(visits, page: 0, size: 5, order: .oldest).items.map(\.id), [1, 2, 3, 4, 5])
        XCTAssertEqual(PlaceVisit.page(visits, page: 0, size: 2, order: .longest).items.map(\.id), [1, 2])
        XCTAssertTrue(PlaceVisit.page(visits, page: 9, size: 2, order: .newest).items.isEmpty)
        XCTAssertEqual(visits[0].locationName, "P1")
    }

    func testATripsPhotosAreEveryPhotoOfItsDates() {
        let trip = TravelTrip(id: 1, name: "T", startTime: date("2026-03-03T00:00:00Z"), endTime: date("2026-03-05T23:59:59.999Z"))
        let query = PhotoQuery.trip(trip)
        XCTAssertEqual(query?.from, trip.startTime)
        XCTAssertEqual(query?.to, trip.endTime)
        XCTAssertNil(query?.latitude)
        XCTAssertEqual(query?.items.map(\.name), ["from", "to"])
        XCTAssertNil(PhotoQuery.trip(TravelTrip(id: 2, name: "Someday", startTime: nil, endTime: nil)))
    }

    func testATripPathWithOnlyPointsIsOneLine() async throws {
        // What the server sends for /trips/{id}/path: simplified points, no segments.
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/trips/5/path": { _ in
                jsonResult([
                    "userId": "me", "pointCount": 2, "segments": NSNull(),
                    "points": [
                        ["id": 1, "latitude": 51.5, "longitude": -0.1, "timestamp": "2026-03-03T08:40:00Z"],
                        ["id": 2, "latitude": 51.6, "longitude": -0.1, "timestamp": "2026-03-03T09:40:00Z"]
                    ]
                ])
            },
            "GET /geopulse/api/v1/trips/6/path": { _ in jsonResult(["userId": "me", "pointCount": 0, "points": []]) }
        ])
        let client = testClient(transport)
        let path = try await client.tripPath(id: 5)
        XCTAssertEqual(path.map(\.count), [2])
        let empty = try await client.tripPath(id: 6)
        XCTAssertTrue(empty.isEmpty)
    }

    func testEmptyDaysInARowShareARow() {
        XCTAssertEqual(
            TripDayRun.runs([false, true, true, true, false, true, false]),
            [.day(0), .empty(1, 3), .day(4), .day(5), .day(6)])
        XCTAssertEqual(TripDayRun.runs([true, true]), [.empty(0, 1)])
        XCTAssertEqual(TripDayRun.runs([]), [])
    }

    /// Chile moves its clocks at midnight: 6 September 2026 starts at 01:00 (04:00 UTC); 7 September at 00:00 (03:00 UTC).
    func testDaysAreRightWhereADayStartsAtOneOClock() {
        var santiago = Calendar(identifier: .gregorian)
        santiago.timeZone = TimeZone(identifier: "America/Santiago")!
        let sixth = date("2026-09-06T04:00:00Z")
        let seventh = date("2026-09-07T03:00:00Z")
        XCTAssertEqual(santiago.startOfDay(for: date("2026-09-06T12:00:00Z")), sixth)
        let range = TripDraft.range(firstDay: sixth, lastDay: sixth, in: santiago)
        XCTAssertEqual(range.start, sixth)
        XCTAssertEqual(range.end, seventh.addingTimeInterval(-0.001), "the 6th ends at midnight, not at 01:00 on the 7th")
        let trip = TravelTrip(
            id: 1, name: "T", startTime: date("2026-09-05T04:00:00Z"), endTime: seventh.addingTimeInterval(86_400 - 0.001))
        XCTAssertEqual(trip.days(in: santiago), [date("2026-09-05T04:00:00Z"), sixth, seventh], "5, 6 and 7 September")
    }
}
