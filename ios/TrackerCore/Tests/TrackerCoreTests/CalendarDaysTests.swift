import XCTest

@testable import TrackerCore

final class CalendarDaysTests: XCTestCase {
    private func calendar(_ zone: String) -> Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: zone)!
        return calendar
    }

    private func date(_ text: String) -> Date { try! Date(text, strategy: .iso8601) }

    func testAnEndAtMidnightBelongsToTheDayBeforeButHalfASecondLaterToItsOwnDay() {
        let utc = calendar("UTC")
        let start = date("2026-03-16T22:00:00Z")
        let midnight = date("2026-03-17T00:00:00Z")
        XCTAssertTrue(DayRange.isOneDay(start: start, end: midnight, in: utc))
        XCTAssertFalse(
            DayRange.isOneDay(start: start, end: midnight.addingTimeInterval(0.5), in: utc),
            "a visit until 00:00:00.5 reaches into the next day")
        XCTAssertTrue(
            utc.isDate(
                DayRange.lastInstant(start: start, end: midnight.addingTimeInterval(0.5), in: utc),
                inSameDayAs: midnight))
        XCTAssertEqual(DayRange.lastInstant(start: midnight, end: midnight, in: utc), midnight, "an empty item is its day")
    }

    func testDaysAreCalendarDaysAcrossAClockChange() {
        let newYork = calendar("America/New_York")
        let midnight = newYork.startOfDay(for: date("2026-11-01T12:00:00Z"))  // the day the clocks go back
        let next = DayRange.adding(days: 1, to: midnight, in: newYork)
        XCTAssertEqual(newYork.component(.day, from: next), 2, "86,400 s after midnight is still 1 November there")
        XCTAssertEqual(next.timeIntervalSince(midnight), 25 * 3_600)

        let day = DayRange.instants(from: midnight, to: midnight, in: newYork)
        XCTAssertEqual(day.end.timeIntervalSince(day.start), 25 * 3_600 - 0.001, accuracy: 0.0001, "the day is 25 hours long")
    }

    func testARangeCoversWholeDaysAcrossAYearEnd() {
        let kyiv = calendar("Europe/Kyiv")
        let range = DayRange.instants(from: date("2026-12-31T10:00:00Z"), to: date("2027-01-01T10:00:00Z"), in: kyiv)
        XCTAssertEqual(range.start, date("2026-12-30T22:00:00Z"))
        XCTAssertEqual(range.end, date("2027-01-01T21:59:59.999Z"))
    }

    func testTimelineDurationsNeverShowSecondsAndTheTrackersDo() {
        XCTAssertEqual(DurationText.timeline(0), "0m")
        XCTAssertEqual(DurationText.timeline(20), "1m", "under a minute rounds up")
        XCTAssertEqual(DurationText.timeline(7_800), "2h 10m")
        XCTAssertEqual(DurationText.timeline(3 * 86_400 + 4 * 3_600 + 59), "3d 4h")
        XCTAssertEqual(DurationText.precise(252), "4 min 12 s")
        XCTAssertEqual(DurationText.precise(.nan), "?")
    }

    func testATimeShowsInThePlacesZoneOnlyInLocationTimeAndIsLabelledAbroad() {
        let kyiv = TimeZone(identifier: "Europe/Kyiv")!
        let at = date("2026-07-01T12:00:00Z")
        let london = LocationZone(timezone: "Europe/London", countryCode: "GB")
        XCTAssertEqual(london.display(at: at, profile: kyiv, homeCountry: "UA", locationTime: false).zone, kyiv)
        let abroad = london.display(at: at, profile: kyiv, homeCountry: "UA", locationTime: true)
        XCTAssertEqual(abroad.zone.identifier, "Europe/London")
        XCTAssertTrue(abroad.labelled)
        let home = LocationZone(timezone: "Europe/Kyiv", countryCode: "UA")
            .display(at: at, profile: kyiv, homeCountry: "UA", locationTime: true)
        XCTAssertEqual(home.zone, kyiv)
        XCTAssertFalse(home.labelled)
        let sameOffset = LocationZone(timezone: "Europe/Riga", countryCode: "LV")
            .display(at: at, profile: kyiv, homeCountry: "UA", locationTime: true)
        XCTAssertTrue(sameOffset.labelled, "same offset, another country: still abroad")
    }
}
