import XCTest

@testable import TrackerCore

final class DisplayPreferencesTests: XCTestCase {
    private func profile(_ ui: String) throws -> UserProfile {
        try GeoPulseClient.decode(Data("{\"timezone\":\"Europe/London\",\"uiPreferences\":\(ui)}".utf8))
    }

    func testTheProfileDecidesUnitsClockAndDates() throws {
        let metric = DisplayPreferences(
            profile: try profile(
                #"{"distanceUnit":"KILOMETERS","temperatureUnit":"CELSIUS","timeFormat":"24h","dateFormat":"DMY"}"#))
        XCTAssertEqual(metric.distance(850), "850 m")
        XCTAssertEqual(metric.distance(3_649), "3.65 km")
        XCTAssertEqual(metric.distance(10_000), "10 km", "no trailing zeros")
        XCTAssertEqual(metric.speed(kmh: 42.4), "42 km/h")
        XCTAssertEqual(metric.temperature(celsius: 8.6), "9°C")
        XCTAssertEqual(metric.firstWeekday, 2)
        XCTAssertFalse(metric.monthFirst)

        let imperial = DisplayPreferences(
            profile: try profile(
                #"{"distanceUnit":"MILES","temperatureUnit":"FAHRENHEIT","timeFormat":"12h","dateFormat":"MDY"}"#))
        XCTAssertEqual(imperial.distance(300), "984 ft", "feet below a mile")
        XCTAssertEqual(imperial.distance(3_649), "2.27 mi")
        XCTAssertEqual(imperial.speed(kmh: 42.4), "26 mph")
        XCTAssertEqual(imperial.temperature(celsius: 10), "50°F")
        XCTAssertEqual(imperial.firstWeekday, 1)

        let london = TimeZone(identifier: "Europe/London")!
        let at = Date(timeIntervalSince1970: 1_773_673_500)  // 2026-03-16 15:05 UTC
        XCTAssertEqual(metric.time(at, in: london), "15:05")
        XCTAssertEqual(imperial.time(at, in: london), "3:05 PM")
        XCTAssertEqual(imperial.day(at, in: london), "Mon, Mar 16")
        XCTAssertEqual(metric.day(at, in: london), "Mon 16 Mar")
    }

    func testMissingPreferencesUseTheWebDefaults() {
        let defaults = DisplayPreferences(profile: nil)
        XCTAssertFalse(defaults.miles)
        XCTAssertFalse(defaults.twelveHour)
        XCTAssertEqual(defaults.dateFormat, "MDY")
        XCTAssertFalse(defaults.locationTime)
    }

    func testTheScaleBarFollowsTheProfile() throws {
        XCTAssertTrue(DisplayPreferences(profile: nil).mapScale)
        XCTAssertTrue(DisplayPreferences(profile: try GeoPulseClient.decode(Data(devProfileJSON.utf8))).mapScale)
        let off: UserProfile = try GeoPulseClient.decode(Data(#"{"timelineDisplay":{"preferences":{"showMapScale":false}}}"#.utf8))
        XCTAssertFalse(DisplayPreferences(profile: off).mapScale)
    }

    func testAPlaceIsAbroadByOffsetOrCountry() {
        let london = TimeZone(identifier: "Europe/London")!
        let winter = Date(timeIntervalSince1970: 1_768_000_000)  // January: London is UTC+0
        XCTAssertTrue(LocationZone(timezone: "Europe/Kyiv", countryCode: "UA").isForeign(at: winter, profile: london, homeCountry: "GB"))
        XCTAssertTrue(
            LocationZone(timezone: "Europe/Lisbon", countryCode: "PT").isForeign(at: winter, profile: london, homeCountry: "GB"),
            "same offset, other country")
        XCTAssertFalse(LocationZone(timezone: "Europe/London", countryCode: "GB").isForeign(at: winter, profile: london, homeCountry: "GB"))
        XCTAssertFalse(
            LocationZone(timezone: "Europe/Lisbon", countryCode: "PT").isForeign(at: winter, profile: london, homeCountry: nil),
            "country unknown: offset only")
    }

    func testExplanationSpeedsUseTheUnit() {
        let explanation = Explanation(
            start: .init(
                code: "ARRIVAL",
                params: [
                    "points": .number(2), "stopSpeedKmh": .number(9),
                    "stopSeconds": .number(600)
                ]),
            notes: [], end: nil)
        let lines = ExplanationText.lines(
            explanation, duration: { _ in "10m" }, distance: { "\($0)" },
            speed: { DisplayPreferences(miles: true).speed(kmh: $0) })
        XCTAssertEqual(lines, ["Starts where you stopped moving: 2 points slower than 6 mph for 10m."])
    }
}

final class PanoramaxTests: XCTestCase {
    func testTheViewerIsOnTheSiteNextToTheAPI() throws {
        let profile: UserProfile = try GeoPulseClient.decode(
            Data(
                """
                {"timelineDisplay":{"capabilities":{"panoramaxAvailable":true,"panoramaxEndpoint":"https://api.panoramax.xyz/api"}}}
                """.utf8))
        XCTAssertEqual(
            profile.panoramaxViewer(latitude: 51.5, longitude: -0.12)?.absoluteString,
            "https://panoramax.xyz/#focus=map&map=18/51.5/-0.12")
        let off: UserProfile = try GeoPulseClient.decode(Data(#"{"timelineDisplay":{"capabilities":{"panoramaxAvailable":false}}}"#.utf8))
        XCTAssertNil(off.panoramaxViewer(latitude: 0, longitude: 0))
    }
}
