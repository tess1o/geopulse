import XCTest

@testable import TrackerCore

final class DigestTests: XCTestCase {
    private var london: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/London")!
        return calendar
    }

    func testPeriodsStepAndSpanWholeMonthsAndYears() {
        XCTAssertEqual(DigestPeriod.month(year: 2026, month: 1).shifted(-1), .month(year: 2025, month: 12))
        XCTAssertEqual(DigestPeriod.month(year: 2025, month: 12).shifted(1), .month(year: 2026, month: 1))
        XCTAssertEqual(DigestPeriod.year(2026).shifted(-1), .year(2025))
        let march = DigestPeriod.month(year: 2026, month: 3).range(in: london)
        XCTAssertEqual(march.start, GeoPulseClient.parseInstant("2026-03-01T00:00:00Z"))
        XCTAssertEqual(march.end, GeoPulseClient.parseInstant("2026-03-31T23:00:00Z"), "April starts in summer time")
        XCTAssertEqual(
            DigestPeriod.containing(GeoPulseClient.parseInstant("2026-03-31T23:30:00Z")!, yearly: false, calendar: london),
            .month(year: 2026, month: 4), "00:30 on 1 April in London")
        XCTAssertEqual(DigestPeriod.month(year: 2026, month: 3).title, "March 2026")
        XCTAssertEqual(DigestPeriod.year(2026).title, "2026")
        XCTAssertFalse(
            DigestPeriod.month(year: 2027, month: 1).hasStarted(now: GeoPulseClient.parseInstant("2026-12-23T00:00:00Z")!, calendar: london)
        )
    }

    func testDecodesADigestAndAsksForThePeriod() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/digests/monthly": { _ in
                jsonResult([
                    "period": ["year": 2026, "month": 3],
                    "metrics": [
                        "totalDistance": 37850.5, "activeDays": 5, "citiesVisited": 2, "tripCount": 9, "stayCount": 18,
                        "carDistance": 30000, "timeMoving": 20760, "dailyAverageDistance": 1221.0
                    ],
                    "comparison": [
                        "totalDistance": 12000, "percentChange": 215.4, "direction": "increase",
                        "activeDays": 2, "activeDaysChange": 3
                    ],
                    "highlights": [
                        "longestTrip": ["distance": 9800, "destination": "Greenwich", "date": "2026-03-15T10:00:00Z"],
                        "mostVisited": ["name": "Tower Bridge", "visits": 3],
                        "busiestDay": ["date": "2026-03-15T00:00:00Z", "trips": 3, "distance": 13990],
                        "peakHours": ["08:00", "12:00"]
                    ],
                    "topPlaces": [["name": "Tower Bridge", "visits": 3, "duration": 21600, "coordinates": [51.5055, -0.0754]]],
                    "activityChart": ["chartsByTripType": ["CAR": ["labels": ["Mar 1"], "data": [30.0], "sortKeys": ["2026-03-01"]]]],
                    "milestones": [
                        [
                            "id": "first_10k", "title": ["key": "m.t", "parameters": [:], "fallback": "10 km club"],
                            "description": ["key": "m.d", "parameters": [:], "fallback": "You covered 10 km"],
                            "icon": "🏅", "tier": "bronze", "category": "distance"
                        ]
                    ]
                ])
            },
            "GET /geopulse/api/v1/digest-heatmaps/yearly": { _ in
                jsonResult([["lat": 51.5, "lng": -0.12, "durationSeconds": 3600, "visits": 2, "name": "Home"]])
            }
        ])
        let client = testClient(transport)
        let digest = try await client.digest(.month(year: 2026, month: 3))
        XCTAssertEqual(transport.query("year"), "2026")
        XCTAssertEqual(transport.query("month"), "3")
        XCTAssertEqual(digest.metrics?.tripCount, 9)
        XCTAssertEqual(digest.comparison?.direction, "increase")
        XCTAssertEqual(digest.highlights?.mostVisited?.name, "Tower Bridge")
        XCTAssertEqual(digest.milestones?.first?.title?.text, "10 km club")
        XCTAssertFalse(digest.isEmpty)
        let bars = UserStatistics.distanceBars(digest.activityChart?.chartsByTripType ?? [:], calendar: london)
        XCTAssertEqual(bars.bars.map(\.kilometers), [30])
        let heat = try await client.digestHeatmap(.year(2026), layer: "stays")
        XCTAssertNil(transport.query("month"))
        XCTAssertEqual(transport.query("layer"), "stays")
        XCTAssertEqual(heat.first?.visits, 2)
    }

    func testAYearlyChartIsByMonth() {
        let charts = [
            "WALK": UserStatistics.Chart(
                labels: ["Jan", "Feb", "Mar"], data: [0, 5, 7],
                sortKeys: ["2026-01-01", "2026-02-01", "2026-03-01"])
        ]
        let bars = UserStatistics.distanceBars(charts, calendar: london)
        XCTAssertEqual(bars.bars.count, 2, "empty months are left out")
        XCTAssertTrue(bars.weekly, "a month apart counts as more than a day")
    }
}
