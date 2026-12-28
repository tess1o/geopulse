import XCTest

@testable import TrackerCore

/// The web's global search (`LocationSearchBar.vue`, `globalSearchScoring.js`, `globalSearchRegistry.js`).
final class GlobalSearchTests: XCTestCase {
    private let user = GlobalSearch.Access(signedIn: true)
    private let admin = GlobalSearch.Access(signedIn: true, admin: true)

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

    func testSettingsAndItsPagesOpenTheNativeSettings() {
        XCTAssertEqual(GlobalSearch.pages("settings", access: user).first?.target, .page(.app(.settings)))
        for query in ["profile", "timezone", "password", "api token", "immich", "units", "appearance", "timeline & map"] {
            XCTAssertEqual(GlobalSearch.pages(query, access: user).first?.target, .page(.app(.settings)), query)
        }
    }

    func testTimelineProcessingIsFoundByItsOldNameAndItsSettings() {
        XCTAssertEqual(GlobalSearch.pages("timeline processing", access: user).first?.target, .page(.app(.timelinePreferences)))
        for query in [
            "timeline preferences", "timeline settings", "stay detection", "classification", "boat detection", "merge stays",
            "gap inference"
        ] {
            XCTAssertEqual(GlobalSearch.pages(query, access: user).first?.target, .page(.app(.timelinePreferences)), query)
        }
    }

    func testPagesOpenTheAppsScreenOrTheWebAndAdminPagesOnlyForAdmins() {
        XCTAssertEqual(GlobalSearch.pages("gps", access: user).first?.target, .page(.app(.gpsData)))
        XCTAssertEqual(GlobalSearch.pages("rewind", access: user).first?.target, .page(.app(.rewind)))
        XCTAssertEqual(
            GlobalSearch.pages("geocoding", access: user).first?.target, .page(.app(.geocoding)),
            "Reverse Geocoding Management is native now")
        for query in ["export", "import", "takeout", "data export"] {
            XCTAssertEqual(GlobalSearch.pages(query, access: user).first?.target, .page(.app(.dataExportImport)), query)
        }
        XCTAssertTrue(GlobalSearch.pages("system settings", access: user).isEmpty)
        XCTAssertEqual(GlobalSearch.pages("system settings", access: admin).first?.target, .page(.admin(.settings)))
        XCTAssertLessThanOrEqual(GlobalSearch.pages("a", access: admin).count, 8)
    }

    /// Pages the app has natively never open the web UI.
    func testLibraryAndAdminPagesOpenNatively() {
        let screens: [String: GlobalSearch.Screen] = [
            "favorites": .favorites, "shared links": .sharedLinks, "share links": .sharedLinks, "open shared link": .openSharedLink,
            "tracking": .tracking, "recording": .tracking, "tracking settings": .trackingSettings, "heartbeat": .trackingSettings,
            "log": .log, "geofences": .geofences
        ]
        for (query, screen) in screens {
            XCTAssertEqual(GlobalSearch.pages(query, access: user).first?.target, .page(.app(screen)), query)
        }
        let adminPages: [String: GlobalSearch.AdminPage] = [
            "administration": .overview, "system settings": .settings, "backups": .backups, "manage users": .users,
            "user invitations": .invitations, "oidc": .oidcProviders, "audit logs": .auditLogs, "timeline regeneration": .campaigns
        ]
        for (query, page) in adminPages {
            let hit = GlobalSearch.pages(query, access: admin).first
            XCTAssertEqual(hit?.target, .page(.admin(page)), query)
            XCTAssertEqual(hit?.admin, true, query)
        }
    }

    func testTheDemoAdminDoesNotFindWhatTheServerKeepsFromIt() {
        let demo = GlobalSearch.Access(signedIn: true, admin: true, adminReadOnly: true)
        XCTAssertFalse(GlobalSearch.pages("audit logs", access: demo).contains { $0.target == .page(.admin(.auditLogs)) })
        XCTAssertFalse(GlobalSearch.pages("backups", access: demo).contains { $0.target == .page(.admin(.backups)) })
        XCTAssertEqual(GlobalSearch.pages("manage users", access: demo).first?.target, .page(.admin(.users)))
    }

    /// The same rule as Library's Administration row: the role is enough, without `canViewAdmin`.
    func testAccessFollowsTheProfile() throws {
        let profile = try JSONDecoder().decode(UserProfile.self, from: Data(#"{"role":"ADMIN"}"#.utf8))
        XCTAssertEqual(GlobalSearch.Access(signedIn: true, profile: profile), admin)
        XCTAssertFalse(GlobalSearch.pages("users", access: .init(signedIn: false, profile: profile)).contains(where: \.admin))
    }

    func testSignedOutOnlyPagesThatWorkWithoutAnAccount() {
        let signedOut = GlobalSearch.Access(signedIn: false)
        XCTAssertEqual(GlobalSearch.pages("tracking", access: signedOut).first?.target, .page(.app(.tracking)))
        XCTAssertEqual(GlobalSearch.pages("open shared link", access: signedOut).first?.target, .page(.app(.openSharedLink)))
        for (query, screen) in [("favorites", GlobalSearch.Screen.favorites), ("settings", .settings), ("gps points", .gpsData)] {
            XCTAssertFalse(GlobalSearch.pages(query, access: signedOut).contains { $0.target == .page(.app(screen)) }, query)
        }
    }
}
