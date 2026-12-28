import XCTest

@testable import TrackerCore

final class TimelineRefreshTests: XCTestCase {
    private var calendar: Calendar = {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/Kyiv")!
        return calendar
    }()

    /// 2026-12-27 00:00 in Kyiv.
    private var today: Date { calendar.date(from: DateComponents(year: 2026, month: 12, day: 27))! }
    private var tomorrow: Date { calendar.date(byAdding: .day, value: 1, to: today)! }
    private var yesterday: Date { calendar.date(byAdding: .day, value: -1, to: today)! }

    private func decide(
        _ trigger: TimelineRefresh.Trigger, loadedAgo: TimeInterval?, now: Date? = nil,
        rangeStart: Date? = nil, rangeEnd: Date? = nil, followsToday: Bool = true
    ) -> TimelineRefresh.Decision {
        let now = now ?? today.addingTimeInterval(15 * 3600)
        return TimelineRefresh.decide(
            trigger: trigger, lastLoadedAt: loadedAgo.map { now.addingTimeInterval(-$0) }, now: now,
            rangeStart: rangeStart ?? calendar.startOfDay(for: now), rangeEnd: rangeEnd ?? tomorrow,
            todayStart: calendar.startOfDay(for: now), followsToday: followsToday)
    }

    func testOpeningTheAppReloadsTodayLoadedHoursAgo() {
        XCTAssertEqual(decide(.foreground, loadedAgo: 3 * 3600), .refresh)
        XCTAssertEqual(decide(.tabShown, loadedAgo: 3 * 3600), .refresh)
        XCTAssertEqual(decide(.upload, loadedAgo: 3 * 3600), .refresh)
    }

    func testNotMoreThanOncePerMinute() {
        XCTAssertEqual(decide(.foreground, loadedAgo: 30), .none)
        XCTAssertEqual(decide(.upload, loadedAgo: 59), .none)
        XCTAssertEqual(decide(.upload, loadedAgo: 60), .refresh)
    }

    func testWhileOpenEveryFiveMinutes() {
        XCTAssertEqual(decide(.tick, loadedAgo: 4 * 60), .none)
        XCTAssertEqual(decide(.tick, loadedAgo: 5 * 60), .refresh)
    }

    func testPastDaysAreNotReloaded() {
        // Yesterday, picked by the user: only edits change it, and they reload on their own.
        XCTAssertEqual(
            decide(.foreground, loadedAgo: 3 * 3600, rangeStart: yesterday, rangeEnd: today, followsToday: false), .none)
    }

    func testARangeThatReachesTodayIsReloaded() {
        let weekStart = calendar.date(byAdding: .day, value: -6, to: today)!
        XCTAssertEqual(
            decide(.foreground, loadedAgo: 3 * 3600, rangeStart: weekStart, rangeEnd: tomorrow, followsToday: false),
            .refresh)
    }

    func testFollowingTodayMovesToTheNewDayAtOnce() {
        // Loaded last night as "today": this morning it is yesterday. Not throttled.
        let morning = tomorrow.addingTimeInterval(8 * 3600)
        XCTAssertEqual(
            decide(.foreground, loadedAgo: 20, now: morning, rangeStart: today, rangeEnd: tomorrow), .newDay)
        XCTAssertEqual(decide(.tick, loadedAgo: 20, now: morning, rangeStart: today, rangeEnd: tomorrow), .newDay)
    }

    func testNothingBeforeTheFirstLoad() {
        XCTAssertEqual(decide(.foreground, loadedAgo: nil), .none)
    }
}
