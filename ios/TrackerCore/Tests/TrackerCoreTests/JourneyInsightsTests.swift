import XCTest

@testable import TrackerCore

final class JourneyInsightsTests: XCTestCase {
    func testDecodesInsightsAndGroupsBadges() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/journey-insights": { _ in
                jsonResult([
                    "geographic": ["countries": [["name": "United Kingdom"]], "cities": [["name": "London", "visits": 17]]],
                    "timePatterns": [
                        "mostActiveYearMonth": "2026-03", "busiestDayOfWeek": 3, "mostActiveHour": 9,
                        "monthlyComparison": ["key": "insights.x", "parameters": ["n": 3], "fallback": "3 more trips than last month"],
                        "dayInsight": NSNull(), "timeInsight": ["key": "k", "parameters": [:], "fallback": NSNull()]
                    ],
                    "achievements": [
                        "badges": [
                            [
                                "id": "total_distance_100", "title": "Century", "description": "Travel 100 km", "icon": "🛣️", "earned": true,
                                "earnedDate": "2026-03-16T00:00:00Z", "progress": 100, "current": 100, "target": 100
                            ],
                            [
                                "id": "weather_rain_walker", "title": "Rain walker", "earned": false, "progress": 140, "current": 7,
                                "target": 5
                            ],
                            ["id": "mystery_new_badge", "title": "New", "earned": false, "progress": NSNull()]
                        ]
                    ],
                    "distanceTraveled": ["byCar": 30, "byWalk": 7, "byTrain": 0, "byFlight": 0, "total": 37],
                    "weather": [
                        "samplesCount": 40, "averageTemperature": 8.5,
                        "hottestTemperature": ["observedAt": "2026-03-16T14:00:00Z", "temperature": 17.2, "weatherCode": 1],
                        "wettestDay": ["date": "2026-03-10", "precipitation": 4.2], "rainySamplesCount": 6,
                        "dominantCondition": ["weatherCode": 3, "label": "Overcast", "severity": "info", "samplesCount": 20]
                    ]
                ])
            }
        ])
        let insights = try await testClient(transport).journeyInsights()
        XCTAssertTrue(insights.hasData)
        XCTAssertEqual(insights.distanceTraveled?.total, 37)
        XCTAssertEqual(insights.distanceTraveled?.shares.map(\.type), ["CAR", "WALK"])
        XCTAssertEqual(insights.distanceTraveled?.shares.map(\.percent), [81, 19])
        XCTAssertEqual(insights.timePatterns?.monthlyComparison?.text, "3 more trips than last month")
        XCTAssertEqual(insights.timePatterns?.timeInsight?.text, "k", "no English text: the key")
        XCTAssertEqual(insights.weather?.dominantCondition?.label, "Overcast")
        let groups = insights.badgesByGroup()
        XCTAssertEqual(groups.map(\.key), ["distance", "weather", "other"])
        XCTAssertEqual(groups[1].badges.first?.percent, 100, "progress is capped")
        XCTAssertEqual(groups[1].badges.first?.progressText, "7/5")
        XCTAssertEqual(groups[2].badges.first?.percent, 0)
    }

    func testASmallShareStillShowsAndNoDistanceMeansNoShares() throws {
        let distance: JourneyInsights.Distance = try GeoPulseClient.decode(Data(#"{"byCar": 1000, "byBoat": 2}"#.utf8))
        XCTAssertEqual(distance.shares.map(\.percent), [100, 1])
        let none: JourneyInsights.Distance = try GeoPulseClient.decode(Data("{}".utf8))
        XCTAssertTrue(none.shares.isEmpty)
        let empty: JourneyInsights = try GeoPulseClient.decode(Data("{}".utf8))
        XCTAssertFalse(empty.hasData)
    }

    func testPrecipitationLikeTheWeb() {
        let metric = DisplayPreferences()
        XCTAssertNil(metric.precipitation(mm: 0))
        XCTAssertEqual(metric.precipitation(mm: 0.05), "<0.1 mm")
        XCTAssertEqual(metric.precipitation(mm: 4.24), "4.2 mm")
        XCTAssertEqual(metric.precipitation(mm: 12.6), "13 mm")
        let imperial = DisplayPreferences(miles: true)
        XCTAssertEqual(imperial.precipitation(mm: 0.2), "<0.01 in")
        XCTAssertEqual(imperial.precipitation(mm: 1), "0.04 in")
        XCTAssertEqual(imperial.precipitation(mm: 12.7), "0.5 in")
    }
}
