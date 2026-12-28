import XCTest

@testable import TrackerCore

final class StatisticsTests: XCTestCase {
    private var calendar: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/London")!
        return calendar
    }

    private func decode(_ json: String) throws -> UserStatistics {
        try JSONDecoder().decode(UserStatistics.self, from: Data(json.utf8))
    }

    func testDecodesTheServerShape() throws {
        let stats = try decode(
            """
            {"totalDistanceMeters":37851.0,"timeMoving":20760,"dailyAverageDistanceMeters":6308.5,"uniqueLocationsCount":12,
             "averageSpeed":6.56,"mostActiveDay":{"date":"03/15","day":"Sunday","distanceTraveled":41.979,"travelTime":12420.0,
             "locationsVisited":3},"places":[{"icon":null,"name":"British Museum","visits":3,"duration":10080,
             "coordinates":[51.519,-0.126]}],"routes":{"uniqueRoutesCount":12,"longestTripDurationSeconds":2340.0,
             "avgTripDurationSeconds":1730.0,"longestTripDistanceMeters":10344.0,"mostCommonRoute":{"name":"A -> B","count":3}},
             "distanceChartsByTripType":{"WALK":{"labels":[],"data":[],"sortKeys":[]}}}
            """)
        XCTAssertEqual(stats.places?.first?.latitude, 51.519)
        XCTAssertEqual(stats.routes?.mostCommonRoute?.count, 3)
        XCTAssertFalse(stats.isEmpty)
    }

    func testAnEmptyPeriod() throws {
        let stats = try decode(
            """
            {"totalDistanceMeters":0.0,"timeMoving":0,"uniqueLocationsCount":0,"mostActiveDay":null,"places":[],
             "routes":{"uniqueRoutesCount":0,"mostCommonRoute":{"name":null,"count":0}}}
            """)
        XCTAssertTrue(stats.isEmpty)
        XCTAssertTrue(stats.distanceBars(calendar: calendar).bars.isEmpty)
    }

    func testBarsAreMergedByDayInAFixedTypeOrderWithoutZeros() throws {
        let stats = try decode(
            """
            {"distanceChartsByTripType":{
              "WALK":{"labels":["SUN","MON"],"data":[1.5,0],"sortKeys":["2026-03-15","2026-03-16"]},
              "CAR":{"labels":["MON","TUE"],"data":[4.2,3.0],"sortKeys":["2026-03-16","2026-03-17"]}}}
            """)
        let (bars, weekly) = stats.distanceBars(calendar: calendar)
        XCTAssertFalse(weekly)
        XCTAssertEqual(bars.map(\.movement), ["WALK", "CAR", "CAR"])
        XCTAssertEqual(bars.map(\.kilometers), [1.5, 4.2, 3.0])
        XCTAssertEqual(calendar.component(.day, from: bars[1].day), 16)
    }

    func testWeeksAreRecognised() throws {
        let stats = try decode(
            """
            {"distanceChartsByTripType":{"CAR":{"labels":["03/02","03/09"],"data":[6.1,19.0],"sortKeys":["2026-03-02","2026-03-09"]}}}
            """)
        XCTAssertTrue(stats.distanceBars(calendar: calendar).weekly)
    }

    func testSparseDaysStayDailyAndEachDayIsItsOwnCategory() throws {
        // Distance on Mon 12, Wed 14 and Mon 19 Jan; the server sends every day of the period.
        let keys = (12...19).map { "\"2026-01-\($0)\"" }.joined(separator: ",")
        let data = (12...19).map { [12, 14, 19].contains($0) ? "5.0" : "0" }.joined(separator: ",")
        let stats = try decode(
            """
            {"distanceChartsByTripType":{"CAR":{"data":[\(data)],"sortKeys":[\(keys)]}}}
            """)
        let chart = stats.distanceChart(calendar: calendar)
        XCTAssertEqual(chart.granularity, .day, "gaps between bars are days without distance, not weeks")
        XCTAssertEqual(chart.buckets.map(\.key), (12...19).map { "2026-01-\($0)" }, "every day of the period on the axis")
        XCTAssertEqual(
            chart.bars.map(\.key), ["2026-01-12", "2026-01-14", "2026-01-19"],
            "the two Mondays are two bars, not one 'Mon' category")
        XCTAssertEqual(Set(chart.buckets.map(\.key)).count, chart.buckets.count)

        // Distance on the 1st and the 9th only: still days.
        let sparseKeys = (1...9).map { "\"2026-01-0\($0)\"" }.joined(separator: ",")
        let sparseData = (1...9).map { [1, 9].contains($0) ? "2.0" : "0" }.joined(separator: ",")
        let sparse = try decode(
            """
            {"distanceChartsByTripType":{"WALK":{"data":[\(sparseData)],"sortKeys":[\(sparseKeys)]}}}
            """)
        XCTAssertEqual(sparse.distanceChart(calendar: calendar).granularity, .day)
        XCTAssertFalse(sparse.distanceBars(calendar: calendar).weekly, "8 days between two bars made the days 'weeks'")
    }

    func testAYearIsByMonthWithTheMonthsWithoutDistance() throws {
        let stats = try decode(
            """
            {"distanceChartsByTripType":{"WALK":{"data":[3,0,2],"sortKeys":["2026-01-01","2026-02-01","2026-03-01"]}}}
            """)
        let chart = stats.distanceChart(calendar: calendar, byMonth: true)
        XCTAssertEqual(chart.granularity, .month)
        XCTAssertEqual(chart.buckets.map(\.key), ["2026-01-01", "2026-02-01", "2026-03-01"])
        XCTAssertEqual(chart.bars.count, 2)
        XCTAssertEqual(chart.movements, ["WALK"])
    }

    func testMovementPaletteFollowsTheColorScheme() throws {
        XCTAssertEqual(MapAppearance(preferences: nil).movementColors["CAR"], "#3b82f6")
        let safe = try JSONDecoder().decode(UserProfile.Preferences.self, from: Data(#"{"colorScheme":"RED_GREEN_SAFE"}"#.utf8))
        XCTAssertEqual(MapAppearance(preferences: safe).movementColors["CAR"], "#88ccee")
    }
}
