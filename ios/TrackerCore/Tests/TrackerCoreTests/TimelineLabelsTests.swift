import XCTest

@testable import TrackerCore

final class TimelineLabelsTests: XCTestCase {
    private var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/London")!
        return calendar
    }
    private func date(_ text: String) -> Date { try! Date(text, strategy: .iso8601) }

    func testALabelShowsItsDaysButNotThePastNow() {
        let label = TimelineLabel(
            id: 1, name: "London", startTime: date("2026-03-15T00:00:00Z"),
            endTime: date("2026-03-18T23:59:59Z"))
        let range = label.range(now: date("2026-12-22T12:00:00Z"), calendar: calendar, maxDays: 31)!
        XCTAssertEqual(range.from, date("2026-03-15T00:00:00Z"))
        XCTAssertEqual(range.to, date("2026-03-18T00:00:00Z"))
        XCTAssertFalse(range.clipped)

        let active = TimelineLabel(id: 2, name: "Now", startTime: date("2026-12-20T10:00:00Z"))
        XCTAssertEqual(
            active.range(now: date("2026-12-22T12:00:00Z"), calendar: calendar, maxDays: 31)?.to,
            date("2026-12-22T00:00:00Z"), "an active label runs until today")
        XCTAssertNil(
            TimelineLabel(id: 3, name: "Later", startTime: date("2027-01-01T00:00:00Z"))
                .range(now: date("2026-12-22T12:00:00Z"), calendar: calendar, maxDays: 31), "not started yet")
    }

    func testALabelEndsOnTheDayOfItsEndLikeTheWebAndLongLabelsAreClipped() {
        let midnight = TimelineLabel(
            id: 1, name: "Weekend", startTime: date("2026-03-14T00:00:00Z"),
            endTime: date("2026-03-16T00:00:00Z"))
        XCTAssertEqual(
            midnight.range(now: date("2026-12-22T00:00:00Z"), calendar: calendar, maxDays: 31)?.to,
            date("2026-03-16T00:00:00Z"), "the web formats the end instant's date")
        // Summer time: the profile timezone decides the day (Europe/London is UTC+1 in July).
        let late = TimelineLabel(
            id: 3, name: "Evening", startTime: date("2026-07-01T23:15:00Z"),
            endTime: date("2026-07-01T23:45:00Z"))
        let evening = late.range(now: date("2026-12-22T00:00:00Z"), calendar: calendar, maxDays: 31)!
        XCTAssertEqual(evening.from, date("2026-07-01T23:00:00Z"), "already 2 July in London")
        XCTAssertEqual(evening.to, date("2026-07-01T23:00:00Z"))
        let summer = TimelineLabel(
            id: 2, name: "Summer", startTime: date("2026-06-01T00:00:00Z"),
            endTime: date("2026-08-31T23:00:00Z"))
        let range = summer.range(now: date("2026-12-22T00:00:00Z"), calendar: calendar, maxDays: 31)!
        XCTAssertTrue(range.clipped)
        XCTAssertEqual(calendar.dateComponents([.day], from: range.from, to: range.to).day, 30, "31 days")
    }

    func testPresetsAreStartedLabelsNotHiddenNewestFirst() {
        let now = date("2026-12-22T00:00:00Z")
        let labels = [
            TimelineLabel(id: 1, name: "Old", startTime: date("2026-01-01T00:00:00Z")),
            TimelineLabel(id: 2, name: "Hidden", startTime: date("2026-05-01T00:00:00Z"), showAsPreset: false),
            TimelineLabel(id: 3, name: "Recent", startTime: date("2026-11-01T00:00:00Z")),
            TimelineLabel(id: 4, name: "Future", startTime: date("2027-01-01T00:00:00Z"))
        ]
        XCTAssertEqual(TimelineLabel.presets(labels, now: now).map(\.id), [3, 1])
        XCTAssertEqual(labels[0].hexColor, "#0ea5e9")
        XCTAssertEqual(TimelineLabel(id: 5, name: "x", startTime: now, color: "8b5cf6").hexColor, "#8b5cf6")
    }

    func testFiltersHideKindsMovementsAndSearch() {
        let t = date("2026-03-16T08:00:00Z")
        func entry(_ kind: TimelineEntry.Kind, destination: String? = nil) -> TimelineEntry {
            TimelineEntry(id: UUID().uuidString, itemId: "x", start: t, end: t, visibleStart: t, visibleEnd: t, kind: kind)
                .with(destination: destination)
        }
        let museum = entry(.stay(name: "British Museum", place: "London", latitude: 0, longitude: 0))
        let car = entry(
            .trip(
                movement: "CAR", distanceMeters: 1, startLatitude: 0, startLongitude: 0, endLatitude: 0,
                endLongitude: 0), destination: "Tower Bridge")
        let walk = entry(
            .trip(
                movement: "WALK", distanceMeters: 1, startLatitude: 0, startLongitude: 0, endLatitude: 0,
                endLongitude: 0))
        let gap = entry(.gap(ongoing: false))
        let all = [museum, car, walk, gap]

        var filter = TimelineFilter()
        XCTAssertEqual(all.filter(filter.matches).count, 4)
        XCTAssertFalse(filter.isActive)
        filter.hiddenMovements = ["CAR"]
        XCTAssertEqual(all.filter(filter.matches).map(\.id), [museum.id, walk.id, gap.id])
        filter = TimelineFilter()
        filter.showGaps = false
        filter.showStays = false
        XCTAssertEqual(all.filter(filter.matches).map(\.id), [car.id, walk.id])
        filter = TimelineFilter()
        filter.query = "  tower "
        XCTAssertEqual(all.filter(filter.matches).map(\.id), [car.id], "destination names are searched")
        filter.query = "museum"
        XCTAssertEqual(all.filter(filter.matches).map(\.id), [museum.id])
        filter.query = "walk"
        XCTAssertEqual(all.filter(filter.matches).map(\.id), [walk.id], "and movement types")
        XCTAssertEqual(filter.activeCount, 1)
        XCTAssertTrue(filter.isSearching)
        filter = TimelineFilter()
        filter.query = "   "
        XCTAssertFalse(filter.isSearching, "spaces alone don't search")
    }
}

private extension TimelineEntry {
    func with(destination: String?) -> TimelineEntry {
        var copy = self
        copy.destinationName = destination
        return copy
    }
}

final class FilteredSummaryTests: XCTestCase {
    func testTotalsOfShownRowsCountAnOvernightStayOnceAndTripsByTheirPartOfTheDay() {
        let t = Date(timeIntervalSince1970: 0)
        func entry(
            _ id: String, _ itemId: String, _ kind: TimelineEntry.Kind, start: Double, end: Double,
            visible: (Double, Double)
        ) -> TimelineEntry {
            TimelineEntry(
                id: id, itemId: itemId, start: t.addingTimeInterval(start), end: t.addingTimeInterval(end),
                visibleStart: t.addingTimeInterval(visible.0), visibleEnd: t.addingTimeInterval(visible.1),
                kind: kind)
        }
        let hotel = TimelineEntry.Kind.stay(name: "Hotel", place: nil, latitude: 0, longitude: 0)
        let car = TimelineEntry.Kind.trip(
            movement: "CAR", distanceMeters: 1_000, startLatitude: 0, startLongitude: 0,
            endLatitude: 0, endLongitude: 0)
        let entries = [
            entry("d1-s", "s", hotel, start: 0, end: 200, visible: (0, 100)),
            entry("d2-s", "s", hotel, start: 0, end: 200, visible: (100, 200)),
            entry("d2-t", "t", car, start: 300, end: 700, visible: (300, 500))
        ]
        let summary = DaySummary(entries: entries)
        XCTAssertEqual(summary.stays, 1, "one stay shown on two days")
        XCTAssertEqual(summary.distanceMeters, 500, accuracy: 0.001, "half of the trip is on the shown days")
        XCTAssertEqual(summary.movingSeconds, 200)
    }
}
