import XCTest

@testable import TrackerCore

final class MapAppearanceTests: XCTestCase {
    func testDefaultsFollowTheDefaultScheme() {
        let appearance = MapAppearance(preferences: nil)
        XCTAssertEqual(appearance.defaultPathColor, "#007bff")
        XCTAssertEqual(appearance.activePathColor, "#ef4444")
        XCTAssertEqual(appearance.speedBandColors?.slow, "#ef4444")
        XCTAssertEqual(appearance.pathWidth, 4)
        XCTAssertEqual(appearance.highlightedPathWidth, 6)
        XCTAssertFalse(appearance.outlineEnabled)
        XCTAssertFalse(appearance.dayColorsByDefault)
    }

    func testAnOverrideWinsOverTheSchemeAndAnEmptyOneFollowsIt() {
        let appearance = MapAppearance(
            preferences: .init(
                colorScheme: "RED_GREEN_SAFE", defaultPathColor: "#ABCDEF",
                activePathColor: "", pathWidth: 30))
        XCTAssertEqual(appearance.defaultPathColor, "#abcdef")
        XCTAssertEqual(appearance.activePathColor, "#ffb000", "empty follows the scheme")
        XCTAssertEqual(appearance.speedBandColors?.fast, "#fde725")
        XCTAssertEqual(appearance.pathWidth, 10, "clamped like the web")
    }

    func testSpeedBandsCanBeTurnedOff() {
        XCTAssertNil(MapAppearance(preferences: .init(speedBandPalette: "OFF")).speedBandColors)
        XCTAssertEqual(
            MapAppearance(preferences: .init(speedBandPalette: "NOPE")).speedBandColors?.slow, "#ef4444",
            "an unknown palette follows the scheme")
    }

    func testDayColorsSkipTheSelectedColorAndUseTheGradientForLongRanges() {
        let appearance = MapAppearance(preferences: .init(pathColorMode: "DAY"))
        XCTAssertTrue(appearance.dayColorsByDefault)
        XCTAssertNil(appearance.dayColors(count: 1))
        XCTAssertEqual(appearance.dayColors(count: 3), ["#1f77b4", "#2ca02c", "#9467bd"])
        let long = appearance.dayColors(count: 12)!
        XCTAssertEqual(long.count, 12)
        XCTAssertEqual(Set(long).count, 12, "every day differs")
        for color in long {
            XCTAssertGreaterThanOrEqual(
                MapAppearance.colorDistance(color, appearance.activePathColor)!, 25,
                "no day looks like the selected trip")
        }
    }

    func testGradientSamplingAndOutline() {
        let gradient = MapAppearance.heatmapGradients["CLASSIC"]!
        XCTAssertEqual(MapAppearance.sample(gradient, at: 0), "#2563eb")
        XCTAssertEqual(MapAppearance.sample(gradient, at: 1), "#dc2626")
        XCTAssertEqual(MapAppearance.sample([(0, "#000000"), (1, "#ffffff")], at: 0.5), "#808080")
        XCTAssertEqual(MapAppearance.outlineColor("#fde725"), "#111827")
        XCTAssertEqual(MapAppearance.outlineColor("#007bff"), "#ffffff")
    }

    func testSpeedBandsUseAMinuteAroundEachPiece() {
        let t0 = Date(timeIntervalSince1970: 0)
        // ~0.0009° latitude ≈ 100 m. 100 m per 30 s = 12 km/h (medium); per 10 s = 36 km/h (fast).
        func point(_ meters: Double, _ seconds: Double) -> PathPoint {
            PathPoint(latitude: meters / 111_195, longitude: 0, timestamp: t0.addingTimeInterval(seconds))
        }
        let slow = [point(0, 0), point(50, 60), point(100, 120)]  // 3 km/h
        XCTAssertEqual(SpeedBand.bands(slow), [.slow, .slow])
        let medium = [point(0, 0), point(100, 30), point(200, 60)]  // 12 km/h
        XCTAssertEqual(SpeedBand.bands(medium), [.medium, .medium])
        let fast = [point(0, 0), point(100, 10), point(200, 20)]  // 36 km/h
        XCTAssertEqual(SpeedBand.bands(fast), [.fast, .fast])
        // Far apart in time: the window holds only the piece's own points, so its own speed counts.
        let sparse = [point(0, 0), point(10_000, 600)]  // 60 km/h
        XCTAssertEqual(SpeedBand.bands(sparse), [.fast])
        XCTAssertEqual(SpeedBand.bands([point(0, 0), point(0, 0)]), [.unknown], "no elapsed time")
    }

    func testThePathIsCutAtMidnightWithoutAGap() {
        let day1 = Date(timeIntervalSince1970: 0)
        let day2 = day1.addingTimeInterval(86_400)
        func point(_ hours: Double) -> PathPoint {
            PathPoint(latitude: hours, longitude: 0, timestamp: day1.addingTimeInterval(hours * 3600))
        }
        let pieces = PathPoint.splitByDay([[point(22), point(23), point(25), point(26)], [point(30)]], dayStarts: [day1, day2])
        XCTAssertEqual(pieces.map(\.day), [0, 1])
        XCTAssertEqual(pieces[0].points.map(\.latitude), [22, 23])
        XCTAssertEqual(pieces[1].points.map(\.latitude), [23, 25, 26], "starts with the last point before midnight")
    }
}
