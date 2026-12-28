import XCTest

@testable import TrackerCore

/// The web's global search (`LocationSearchBar.vue`, `globalSearchScoring.js`, `globalSearchRegistry.js`).
final class GlobalSearchTests: XCTestCase {
    private func results(_ json: String) throws -> [PlaceSearchResult] {
        try JSONDecoder().decode([PlaceSearchResult].self, from: Data(json.utf8))
    }

    func testScoringFollowsTheWeb() {
        XCTAssertEqual(GlobalSearch.score("львів", title: "Львів"), 1000, "exact, any case and script")
        XCTAssertEqual(GlobalSearch.score("lon", title: "London, United Kingdom"), 700, "prefix")
        XCTAssertEqual(GlobalSearch.score("don", title: "London"), 500, "inside")
        XCTAssertEqual(GlobalSearch.score("lndon", title: "London"), 150, "letters in order, 5 or more")
        XCTAssertEqual(GlobalSearch.score("ldn", title: "London"), 0, "too short for letters in order")
        XCTAssertEqual(GlobalSearch.score("ukr", title: "Lviv", subtitle: "Ukraine"), 500, "the subtitle counts 200 less")
        XCTAssertEqual(
            GlobalSearch.score("travel", title: "Timeline", keywords: ["history", "travel"]), 850,
            "a keyword counts 150 less")
        XCTAssertEqual(GlobalSearch.score("time pref", title: "Timeline Preferences"), 90, "every word somewhere")
    }

    /// "Львів" is a city the user visited: it must be found (the Timeline's list filter only looked at one day).
    func testLocationsAndLabelsAreFoundAndTheMostVisitedComeFirst() throws {
        let found = try results(
            """
            [{"type":"place","name":"Львівська копальня кави","displayName":"Львівська копальня кави, Львів","category":"geocoding","id":44,
              "country":"Ukraine","visitCount":3},
             {"type":"city","name":"Львів","displayName":"Львів, Ukraine","country":"Ukraine","visitCount":17},
             {"type":"country","name":"Ukraine","displayName":"Ukraine","visitCount":40}]
            """)
        let labels = [
            TimelineLabel(id: 1, name: "Львів weekend", startTime: Date(timeIntervalSince1970: 0)),
            TimelineLabel(id: 2, name: "Paris", startTime: Date(timeIntervalSince1970: 0))
        ]
        let hits = GlobalSearch.locations("Львів", results: found, labels: labels)
        XCTAssertEqual(
            hits.map(\.title), ["Львів", "Львівська копальня кави", "Львів weekend"],
            "most stays first; a label has none; the country doesn't match the words")
        XCTAssertEqual(hits.first?.target, .city("Львів"))
        XCTAssertEqual(hits.last?.target, .label(labels[0]))
        XCTAssertEqual(hits[1].target, .place(PlaceRef(kind: .geocoding, id: 44)))
        XCTAssertEqual(hits.first?.stays, 17)
        XCTAssertTrue(GlobalSearch.locations("Л", results: found, labels: labels).isEmpty, "at least 2 characters")
    }

    func testProfileAndItsSettingsOpenTheNativeProfilePage() {
        XCTAssertEqual(GlobalSearch.pages("profile", admin: false).first?.target, .page(.app(.profile)))
        for query in ["timezone", "password", "api token", "immich", "units"] {
            XCTAssertEqual(GlobalSearch.pages(query, admin: false).first?.target, .page(.app(.profile)), query)
        }
    }

    func testTimelinePreferencesAndItsSettingsOpenTheNativePage() {
        XCTAssertEqual(GlobalSearch.pages("timeline preferences", admin: false).first?.target, .page(.app(.timelinePreferences)))
        for query in ["timeline settings", "stay detection", "classification", "boat detection", "merge stays", "gap inference"] {
            XCTAssertEqual(GlobalSearch.pages(query, admin: false).first?.target, .page(.app(.timelinePreferences)), query)
        }
    }

    func testPagesOpenTheAppsScreenOrTheWebAndAdminPagesOnlyForAdmins() {
        XCTAssertEqual(GlobalSearch.pages("gps", admin: false).first?.target, .page(.app(.gpsData)))
        XCTAssertEqual(GlobalSearch.pages("rewind", admin: false).first?.target, .page(.app(.rewind)))
        XCTAssertEqual(
            GlobalSearch.pages("geocoding", admin: false).first?.target, .page(.app(.geocoding)),
            "Reverse Geocoding Management is native now")
        for query in ["export", "import", "takeout", "data export"] {
            XCTAssertEqual(GlobalSearch.pages(query, admin: false).first?.target, .page(.app(.dataExportImport)), query)
        }
        XCTAssertTrue(GlobalSearch.pages("system settings", admin: false).isEmpty)
        XCTAssertEqual(GlobalSearch.pages("system settings", admin: true).first?.target, .page(.web("/app/admin/settings")))
        XCTAssertLessThanOrEqual(GlobalSearch.pages("a", admin: true).count, 8)
    }
}
