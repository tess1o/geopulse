import XCTest

@testable import TrackerCore

final class TimelineDayTests: XCTestCase {
    // Monday 21 Dec 2026, 00:00 Kyiv (UTC+2)
    private let dayStart = Date(timeIntervalSince1970: 1_797_804_000)
    private var dayEnd: Date { dayStart.addingTimeInterval(86_400) }

    private func at(_ hours: Double) -> Date { dayStart.addingTimeInterval(hours * 3_600) }

    private func timeline(_ json: String) throws -> Timeline {
        try GeoPulseClient.decode(Data(json.utf8))
    }

    private func iso(_ date: Date) -> String { date.formatted(Date.ISO8601FormatStyle()) }

    /// The day from the screenshot: home overnight, a drive, a stay, a drive home.
    private func sampleDay() throws -> Timeline {
        try timeline(
            """
            {"stays":[
              {"id":1,"timestamp":"\(iso(at(-8)))","locationName":"Home","city":"London","country":"United Kingdom",
               "stayDuration":\(16 * 3600 + 50 * 60),"latitude":51.51,"longitude":-0.13,"favoriteId":7},
              {"id":2,"timestamp":"\(iso(at(8 + 58.0 / 60)))","locationName":"Office","stayDuration":1920,
               "latitude":51.52,"longitude":-0.12},
              {"id":3,"timestamp":"\(iso(at(20)))","locationName":"Home","stayDuration":\(10 * 3600),
               "latitude":51.51,"longitude":-0.13,"favoriteId":7}],
             "trips":[
              {"id":4,"timestamp":"\(iso(at(8 + 52.0 / 60)))","latitude":51.51,"longitude":-0.13,"endLatitude":51.52,
               "endLongitude":-0.12,"tripDuration":360,"distanceMeters":1500,"movementType":"CAR"},
              {"id":5,"timestamp":"\(iso(at(9.5)))","latitude":51.52,"longitude":-0.12,"endLatitude":51.51,
               "endLongitude":-0.13,"tripDuration":360,"distanceMeters":1400,"movementType":"CAR"}],
             "dataGaps":[]}
            """)
    }

    func testOvernightStaysShowTheirPartOfTheDay() throws {
        let day = TimelineDay(timeline: try sampleDay(), dayStart: dayStart, dayEnd: dayEnd)
        let home = try XCTUnwrap(day.entries.first)
        XCTAssertTrue(home.startsBeforeDay, "continued from the previous day")
        XCTAssertEqual(home.visibleStart, dayStart)
        XCTAssertEqual(home.visibleDuration, 8 * 3600 + 50 * 60, "on this day 00:00 – 08:50 (8h 50m)")
        XCTAssertEqual(home.duration, 16 * 3600 + 50 * 60, "total 16h 50m")

        let evening = try XCTUnwrap(day.entries.last)
        XCTAssertTrue(evening.endsAfterDay)
        XCTAssertEqual(evening.visibleEnd, dayEnd)
    }

    func testSummaryMatchesTheWeb() throws {
        let day = TimelineDay(timeline: try sampleDay(), dayStart: dayStart, dayEnd: dayEnd)
        XCTAssertEqual(day.summary.distanceMeters, 2900)
        XCTAssertEqual(day.summary.movingSeconds, 720)
        XCTAssertEqual(day.summary.stays, 3)
        XCTAssertEqual(day.summary.places, 2, "Home twice is one place")
        XCTAssertEqual(day.entries.compactMap(\.stayNumber), [1, 2, 3])
    }

    func testATripCrossingMidnightCountsItsShare() throws {
        let crossing = try timeline(
            """
            {"stays":[],"trips":[{"id":1,"timestamp":"\(iso(at(23)))","latitude":0,"longitude":0,"endLatitude":0,
              "endLongitude":1,"tripDuration":7200,"distanceMeters":10000,"movementType":"CAR"}],"dataGaps":[]}
            """)
        let day = TimelineDay(timeline: crossing, dayStart: dayStart, dayEnd: dayEnd)
        XCTAssertEqual(day.summary.distanceMeters, 5000, accuracy: 0.001, "half of the trip is on this day")
        XCTAssertEqual(day.summary.movingSeconds, 3600)
    }

    func testItemsOfOtherDaysAreLeftOut() throws {
        let other = try timeline(
            """
            {"stays":[{"id":1,"timestamp":"\(iso(at(-5)))","locationName":"Yesterday","stayDuration":3600,
              "latitude":0,"longitude":0}],"trips":[],"dataGaps":[]}
            """)
        XCTAssertTrue(TimelineDay(timeline: other, dayStart: dayStart, dayEnd: dayEnd).entries.isEmpty)
    }

    func testWeatherIsMatchedByTimeAndPlace() throws {
        let samples = [
            WeatherSample(latitude: 51.51, longitude: -0.13, observedAt: at(3), weatherCode: 3, temperature: 2),
            WeatherSample(latitude: 51.51, longitude: -0.13, observedAt: at(5), weatherCode: 3, temperature: 4),
            // 900 km away: never matches the stay
            WeatherSample(latitude: 41.0, longitude: 28.9, observedAt: at(4), weatherCode: 0, temperature: 15),
            WeatherSample(latitude: 51.52, longitude: -0.12, observedAt: at(10), weatherCode: 61, temperature: 1)
        ]
        let day = TimelineDay(timeline: try sampleDay(), dayStart: dayStart, dayEnd: dayEnd, weather: samples)
        let home = try XCTUnwrap(day.entries.first?.weather)
        XCTAssertEqual(home.averageTemperature, 3)
        XCTAssertEqual(home.weatherCode, 3)

        // The office stay (08:58–09:30) has no sample inside; the 10:00 one is within an hour.
        let office = try XCTUnwrap(day.entries.first { $0.id == "stay-2" }?.weather)
        XCTAssertEqual(office.weatherCode, 61)
    }
}

final class TimelineDayDetailsTests: XCTestCase {
    func testTripsKnowWhereTheyGoAndExplanationsReadLikeTheWeb() throws {
        let json = """
            {"stays":[
              {"id":1,"timestamp":"2026-03-16T08:00:00Z","locationName":"Home","stayDuration":3600,"latitude":51.5,"longitude":-0.1,
               "explanation":{"start":{"code":"FIRST_POINT","params":{}},
                              "notes":[{"code":"CONFIRMED","params":{"radiusMeters":50,"minMinutes":7}}],
                              "end":{"code":"MOVED_AWAY","params":{"distanceMeters":180.4,"radiusMeters":50}}}},
              {"id":2,"timestamp":"2026-03-16T09:30:00Z","locationName":"Office","stayDuration":3600,"latitude":51.51,"longitude":-0.09}],
             "trips":[{"id":3,"timestamp":"2026-03-16T09:00:00Z","latitude":51.5,"longitude":-0.1,"endLatitude":51.51,
               "endLongitude":-0.09,"tripDuration":1800,"distanceMeters":2890,"movementType":"CAR",
               "explanation":{"start":{"code":"WATER_TRANSITION","params":{"toWater":true}},"notes":[],"end":{"code":"NEW_CODE"}}}],
             "dataGaps":[]}
            """
        let timeline: Timeline = try GeoPulseClient.decode(Data(json.utf8))
        let start = try XCTUnwrap(GeoPulseClient.parseInstant("2026-03-16T00:00:00Z"))
        let day = TimelineDay(timeline: timeline, dayStart: start, dayEnd: start.addingTimeInterval(86_400))

        let trip = try XCTUnwrap(day.entries.first(where: \.isTrip))
        XCTAssertEqual(trip.originName, "Home")
        XCTAssertEqual(trip.destinationName, "Office")
        XCTAssertEqual(trip.serverId, 3)

        // A trip followed by a gap does not borrow a later stay as its destination.
        let gapped: Timeline = try GeoPulseClient.decode(
            Data(
                """
                {"stays":[{"id":1,"timestamp":"2026-03-16T08:00:00Z","locationName":"Home","stayDuration":600,"latitude":0,"longitude":0},
                          {"id":2,"timestamp":"2026-03-16T12:00:00Z","locationName":"Far","stayDuration":600,"latitude":1,"longitude":1}],
                 "trips":[{"id":3,"timestamp":"2026-03-16T08:10:00Z","latitude":0,"longitude":0,"endLatitude":0.5,"endLongitude":0.5,
                           "tripDuration":600,"distanceMeters":1000,"movementType":"WALK"}],
                 "dataGaps":[{"id":4,"startTime":"2026-03-16T08:20:00Z","endTime":"2026-03-16T12:00:00Z","durationSeconds":13200}]}
                """.utf8))
        let gappedTrip = try XCTUnwrap(
            TimelineDay(timeline: gapped, dayStart: start, dayEnd: start.addingTimeInterval(86_400))
                .entries.first(where: \.isTrip))
        XCTAssertEqual(gappedTrip.originName, "Home")
        XCTAssertNil(gappedTrip.destinationName)
        XCTAssertEqual(trip.apiKind, .trip)

        let format = { (lines: [String]) in lines }
        let stayLines = format(
            ExplanationText.lines(
                day.entries[0].explanation,
                duration: { "\(Int($0 / 60)) min" },
                distance: { "\(Int($0.rounded())) m" }))
        XCTAssertEqual(
            stayLines,
            [
                "Starts with the first GPS point there is.",
                "Counts as a stay: the points stayed within 50 m for at least 7 min.",
                "Ends when a point 180 m away was recorded (stay radius 50 m)."
            ])
        XCTAssertEqual(
            ExplanationText.lines(trip.explanation, duration: { _ in "" }, distance: { _ in "" }),
            ["Starts where you moved from land onto water."], "an unknown code is left out, not shown raw")
    }
}

final class TimelineRangeTests: XCTestCase {
    func testARangeSplitsIntoDaysWithOvernightItemsOnEachDay() throws {
        let json = """
            {"stays":[
              {"id":1,"timestamp":"2026-03-15T20:00:00Z","locationName":"Home","stayDuration":43200,"latitude":0,"longitude":0},
              {"id":2,"timestamp":"2026-03-16T09:00:00Z","locationName":"Office","stayDuration":3600,"latitude":0.01,"longitude":0}],
             "trips":[{"id":3,"timestamp":"2026-03-16T08:00:00Z","latitude":0,"longitude":0,"endLatitude":0.01,"endLongitude":0,
                       "tripDuration":3600,"distanceMeters":1500,"movementType":"CAR"}],
             "dataGaps":[]}
            """
        let timeline: Timeline = try GeoPulseClient.decode(Data(json.utf8))
        let first = try XCTUnwrap(GeoPulseClient.parseInstant("2026-03-15T00:00:00Z"))
        let second = first.addingTimeInterval(86_400)
        let days = TimelineDay.days(timeline: timeline, dayStarts: [first, second], rangeEnd: second.addingTimeInterval(86_400))

        XCTAssertEqual(days.map { $0.entries.count }, [1, 3], "the overnight stay shows on both days")
        let ids = days.flatMap { $0.entries.map(\.id) }
        XCTAssertEqual(Set(ids).count, ids.count, "every row has its own id")
        XCTAssertEqual(
            days.flatMap { $0.entries.compactMap(\.stayNumber) }, [1, 1, 2],
            "numbering runs through the range, and the overnight stay keeps its number on both days")
        XCTAssertEqual(days[0].entries[0].itemId, days[1].entries[0].itemId)
        XCTAssertEqual(days[0].entries[0].visibleDuration, 4 * 3600, "20:00–24:00 on the first day")
        XCTAssertEqual(days[1].entries[0].visibleDuration, 8 * 3600, "00:00–08:00 on the second day")

        let whole = TimelineDay(timeline: timeline, dayStart: first, dayEnd: second.addingTimeInterval(86_400))
        XCTAssertEqual(whole.summary.distanceMeters, days.map(\.summary.distanceMeters).reduce(0, +))
        XCTAssertEqual(whole.summary.places, 2, "range totals count each place once")
    }

    func testAnOngoingGapKeepsTheLikelyPlace() throws {
        let timeline: Timeline = try GeoPulseClient.decode(
            Data(
                """
                {"stays":[],"trips":[],"dataGaps":[{"id":4,"startTime":"2026-03-16T08:20:00Z",
                 "endTime":"2026-03-16T12:00:00Z","durationSeconds":13200,"ongoing":true,"likelyPlaceName":"Home"}]}
                """.utf8))
        let start = ISO8601DateFormatter().date(from: "2026-03-16T00:00:00Z")!
        let entry = try XCTUnwrap(
            TimelineDay(timeline: timeline, dayStart: start, dayEnd: start.addingTimeInterval(86_400)).entries.first)
        XCTAssertEqual(entry.likelyPlaceName, "Home")
        XCTAssertEqual(entry.kind, .gap(ongoing: true))
    }
}
