import XCTest

@testable import TrackerCore

final class TimelineCorrectionsTests: XCTestCase {
    private func at(_ hour: Double) -> Date { Date(timeIntervalSince1970: 1_773_619_200 + hour * 3600) }  // 16 Mar 00:00 UTC

    private func stay(_ id: Int64, _ from: Double, _ to: Double, favorite: Int64? = nil, lat: Double = 51.5) -> TimelineEntry {
        var entry = TimelineEntry(
            id: "s\(id)", itemId: "stay-\(id)", serverId: id, start: at(from), end: at(to),
            visibleStart: at(from), visibleEnd: at(to),
            kind: .stay(name: "Place \(id)", place: nil, latitude: lat, longitude: -0.1))
        entry.favoriteId = favorite
        entry.locationName = "Place \(id)"
        return entry
    }

    private func trip(_ id: Int64, _ from: Double, _ to: Double, _ movement: String = "CAR") -> TimelineEntry {
        TimelineEntry(
            id: "t\(id)", itemId: "trip-\(id)", serverId: id, start: at(from), end: at(to),
            visibleStart: at(from), visibleEnd: at(to),
            kind: .trip(
                movement: movement, distanceMeters: 1000, startLatitude: 1, startLongitude: 2,
                endLatitude: 3, endLongitude: 4))
    }

    func testMergeJoinsTheNearestSameKindItemAtMostOneAway() {
        let a = stay(1, 8, 9, favorite: 7)
        let t1 = trip(2, 9, 9.5)
        let b = stay(3, 9.5, 10, favorite: 7)
        let t2 = trip(4, 10, 11, "WALK")
        let c = stay(5, 11, 12, favorite: 8)
        let entries = [a, t1, b, t2, c]
        let around = TimelineCorrections.neighbours(of: b, in: entries)
        XCTAssertEqual(around.previous?.id, "t2")
        XCTAssertEqual(around.next?.id, "t4")
        XCTAssertEqual(around.mergePrevious?.id, "s1", "same favorite, one trip between")
        XCTAssertNil(around.mergeNext, "another favorite")
        XCTAssertNil(TimelineCorrections.neighbours(of: t1, in: entries).mergeNext, "a walk doesn't merge with a car trip")
    }

    func testAnOvernightItemCountsOnce() {
        let night = stay(1, -4, 8)
        var dayTwo = night
        dayTwo.id = "d2-s1"
        let morning = trip(2, 8, 9)
        let around = TimelineCorrections.neighbours(of: morning, in: [night, dayTwo, morning])
        XCTAssertEqual(around.previous?.itemId, "stay-1")
        XCTAssertNil(around.next)
    }

    func testRequestsAreAnchoredOnTheItemAndCoverTheNeighbours() throws {
        let a = stay(1, 8, 9)
        let t1 = trip(2, 9, 9.5)
        let b = stay(3, 9.5, 10)
        let around = TimelineCorrections.neighbours(of: t1, in: [a, t1, b])
        let label = TimelineCorrections.request(.setTripType, entry: t1, neighbours: around, movement: "TRAIN")
        XCTAssertEqual(label["op"] as? String, "SET_TRIP_TYPE")
        XCTAssertEqual(label["anchorStart"] as? String, "2026-03-16T09:00:00.000Z")
        XCTAssertEqual(label["affectedFrom"] as? String, "2026-03-16T08:00:00.000Z")
        XCTAssertEqual(label["affectedTo"] as? String, "2026-03-16T10:00:00.000Z")
        let payload = try XCTUnwrap(label["payload"] as? [String: Any])
        XCTAssertEqual(payload["movementType"] as? String, "TRAIN")
        XCTAssertEqual(payload["sourceType"] as? String, "TRIP", "a movement change names the trip's ends")
        XCTAssertEqual(payload["sourceEndLongitude"] as? Double, 4)

        let split = TimelineCorrections.request(
            .placeStay, entry: b, neighbours: TimelineCorrections.neighbours(of: b, in: [a, t1, b]),
            place: .init(favoriteId: 9, name: "Café"), splitAt: at(9.75))
        XCTAssertEqual(split["anchorStart"] as? String, "2026-03-16T09:45:00.000Z", "the second part is filled")
        XCTAssertEqual(split["affectedFrom"] as? String, "2026-03-16T09:00:00.000Z", "from the trip before the visit")
        let splitPayload = try XCTUnwrap(split["payload"] as? [String: Any])
        XCTAssertEqual(splitPayload["favoriteId"] as? Int64, 9, "a favorite goes by reference")
        XCTAssertNil(splitPayload["locationName"])

        let custom = TimelineCorrections.request(
            .setPlace, entry: b, neighbours: Neighbours(),
            place: .init(latitude: 1, longitude: 2, name: "Office"))
        let customPayload = try XCTUnwrap(custom["payload"] as? [String: Any])
        XCTAssertEqual(customPayload["locationName"] as? String, "Office")
        XCTAssertEqual(customPayload["latitude"] as? Double, 1)
    }

    func testPreviewsDecode() throws {
        let preview: CorrectionPreview = try GeoPulseClient.decode(
            Data(
                """
                {"events":[{"type":"STAY","start":"2026-03-16T08:00:00Z","end":"2026-03-16T08:56:00Z","label":"Morning","locationName":"British Museum"}],
                 "startTime":"2026-03-15T14:39:00Z","endTime":"2026-03-16T09:28:00Z","warnings":[],"token":"abc"}
                """.utf8))
        XCTAssertEqual(preview.events.first?.label, "Morning")
        XCTAssertEqual(preview.token, "abc")
    }
}

private typealias Neighbours = TimelineCorrections.Neighbours

final class GapFillTests: XCTestCase {
    func testAGapIsFilledWithStaysAndTripsLikeTheWeb() throws {
        let start = Date(timeIntervalSince1970: 1_773_619_200)
        let home = TimelineCorrections.Place(favoriteId: 7, name: "Home")
        let shop = TimelineCorrections.Place(latitude: 51.5, longitude: -0.1, name: "Shop")
        let trip = GapFill.Activity(
            kind: .trip, start: start, end: start.addingTimeInterval(600), movement: "WALK",
            from: home, to: shop)
        let stay = GapFill.Activity(
            kind: .stay, start: start.addingTimeInterval(600), end: start.addingTimeInterval(3600),
            place: shop, visitName: "  Groceries ")
        XCTAssertNil(trip.problem)
        XCTAssertEqual(GapFill.Activity(kind: .stay, start: start, end: start).problem, "The end must be after the start.")

        let request = GapFill.request([trip, stay], context: DateInterval(start: start, duration: 7200))
        XCTAssertEqual(request["contextStart"] as? String, "2026-03-16T00:00:00.000Z")
        XCTAssertNil(request["previewToken"], "the token goes on at saving (CorrectionRequest)")
        let activities = try XCTUnwrap(request["activities"] as? [[String: Any]])
        XCTAssertEqual(activities[0]["segmentType"] as? String, "TRIP")
        XCTAssertEqual((activities[0]["startPlace"] as? [String: Any])?["favoriteId"] as? Int64, 7)
        XCTAssertEqual((activities[0]["endPlace"] as? [String: Any])?["latitude"] as? Double, 51.5)
        XCTAssertEqual(activities[1]["locationName"] as? String, "Shop", "a stay's place is flat in the activity")
        XCTAssertEqual(activities[1]["visitName"] as? String, "Groceries")
    }

    private func at(_ hour: Double) -> Date { Date(timeIntervalSince1970: 1_773_619_200 + hour * 3600) }  // 16 Mar 00:00 UTC

    private func gap(_ id: Int64, _ from: Double, _ to: Double, ongoing: Bool = false, day: Double = 0) -> TimelineEntry {
        TimelineEntry(
            id: "d\(day)-g\(id)", itemId: "gap-\(id)", serverId: id, start: at(from), end: at(to),
            visibleStart: max(at(from), at(day)), visibleEnd: min(at(to), at(day + 24)), kind: .gap(ongoing: ongoing))
    }

    private var utc: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        return calendar
    }

    /// Like the web's missingActivityGaps: an ongoing gap can't be filled as a whole, and a gap reaching outside
    /// the shown days is cut to them.
    func testOnlyCompletedGapsOfTheShownDaysCanBeFilled() {
        let entries = [
            gap(1, -10, 8),  // from the evening before
            gap(2, 14, 30), gap(2, 14, 30, day: 24),  // overnight: a row on each day
            gap(3, 40, 200, ongoing: true, day: 24)
        ]  // still going
        let gaps = GapFill.gaps(in: entries.reversed(), from: at(0), to: at(48))
        XCTAssertEqual(
            gaps,
            [
                GapFill.Gap(id: "gap-1", start: at(0), end: at(8)),
                GapFill.Gap(id: "gap-2", start: at(14), end: at(30))
            ])
        XCTAssertEqual(
            GapFill.gaps(in: entries, from: at(24), to: at(48)),
            [GapFill.Gap(id: "gap-2", start: at(24), end: at(30))])
        // Its row isn't offered "Fill In…" either (the web's gap card hides "Add missing data").
        XCTAssertTrue(entries[0].canFill)
        XCTAssertFalse(entries[3].canFill)
    }

    /// The web offers "Add missing activity…" on every map, gaps or not: one gap is chosen for the user, several
    /// are a choice, and without one the user sets the times.
    func testTheMissingActivityStartsInTheOnlyGapOrAtAUsableTime() {
        let one = [GapFill.Gap(id: "gap-1", start: at(9), end: at(11))]
        XCTAssertEqual(GapFill.initialGap(one), one[0])
        XCTAssertNil(GapFill.initialGap(one + [GapFill.Gap(id: "gap-2", start: at(14), end: at(15))]))
        XCTAssertNil(GapFill.initialGap([]))

        // A day in the past: midday, an hour long.
        XCTAssertEqual(
            GapFill.defaultWindow(from: at(0), to: at(24), now: at(100), calendar: utc),
            DateInterval(start: at(12), end: at(13)))
        // Today: the hour before now (to the last 5 minutes); an activity must end in the past.
        XCTAssertEqual(
            GapFill.defaultWindow(from: at(0), to: at(24), now: at(15.2), calendar: utc),
            DateInterval(start: at(14) + 600, end: at(15) + 600))
        // Just after midnight: from midnight to now.
        XCTAssertEqual(
            GapFill.defaultWindow(from: at(0), to: at(24), now: at(0) + 120, calendar: utc),
            DateInterval(start: at(0), end: at(0) + 120))
    }

    /// Without a gap the web sends no context: the server bounds the preview by the activities.
    func testAnActivityOutsideAGapSendsNoContext() {
        let stay = GapFill.Activity(
            kind: .stay, start: at(12), end: at(13),
            place: TimelineCorrections.Place(latitude: 51.5, longitude: -0.1, name: "Dropped Pin"))
        let request = GapFill.request([stay], context: nil)
        XCTAssertNil(request["contextStart"])
        XCTAssertNil(request["contextEnd"])
        XCTAssertEqual((request["activities"] as? [[String: Any]])?.count, 1)
    }
}
