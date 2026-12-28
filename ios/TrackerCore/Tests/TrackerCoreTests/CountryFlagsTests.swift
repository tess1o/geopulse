import XCTest

@testable import TrackerCore

final class CountryFlagsTests: XCTestCase {
    func testFlagsFromNamesInSeveralLanguagesAndAliases() {
        XCTAssertEqual(CountryFlags.emoji(for: "United Kingdom"), "🇬🇧")
        XCTAssertEqual(CountryFlags.emoji(for: "Ukraine"), "🇺🇦")
        XCTAssertEqual(CountryFlags.emoji(for: "Україна"), "🇺🇦", "Ukrainian")
        XCTAssertEqual(CountryFlags.emoji(for: "Deutschland"), "🇩🇪", "German")
        XCTAssertEqual(CountryFlags.emoji(for: "The Netherlands"), "🇳🇱", "a leading the")
        XCTAssertEqual(CountryFlags.emoji(for: "Côte d'Ivoire"), "🇨🇮", "accents and an apostrophe")
        XCTAssertEqual(CountryFlags.emoji(for: "Russian Federation"), "🇷🇺")
        XCTAssertEqual(CountryFlags.emoji(for: "USA"), "🇺🇸")
        XCTAssertEqual(CountryFlags.emoji(for: "Bosnia & Herzegovina"), "🇧🇦", "ampersand as and")
        XCTAssertEqual(CountryFlags.emoji(for: "pl"), "🇵🇱", "a code")
        XCTAssertEqual(CountryFlags.code(for: "UK"), "gb")
        XCTAssertNil(CountryFlags.emoji(for: "Atlantis"))
        XCTAssertNil(CountryFlags.emoji(for: ""))
        XCTAssertNil(CountryFlags.emoji(for: nil))
    }
}
