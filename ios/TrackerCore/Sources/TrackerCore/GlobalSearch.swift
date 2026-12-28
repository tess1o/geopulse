import Foundation

/// The web's global search (`LocationSearchBar.vue`): places, cities and countries from
/// `/location-analytics/search` and the user's timeline labels ("Locations"), then the app's pages, scored like
/// `globalSearchScoring.js`. The web's settings index (every profile, timeline and admin setting) isn't ported:
/// the words of the settings are keywords of the pages they are on.
public enum GlobalSearch {
    /// What a result opens.
    public enum Target: Equatable, Sendable {
        case place(PlaceRef)
        case city(String)
        case country(String)
        /// A named period: its days on the Timeline.
        case label(TimelineLabel)
        case page(Page)
    }

    /// A page: one of the app's screens, an admin page of the app, or a page of the web UI (`/app/…`).
    public enum Page: Equatable, Sendable {
        case app(Screen)
        case admin(AdminPage)
        case web(String)
    }

    public enum Screen: String, Sendable {
        case timeline, friends, trips, dashboard, places, journeys, rewind
        case gpsData, geocoding, favorites, geofences, sharedLinks, dataExportImport
        case settings, timelinePreferences
        case tracking, trackingSettings, log, openSharedLink

        /// Shows data of the signed-in account and has no sign-in prompt of its own (the tabs do; tracking and a
        /// received link work without a session).
        var needsAccount: Bool {
            switch self {
            case .gpsData, .geocoding, .favorites, .geofences, .sharedLinks, .dataExportImport, .settings, .timelinePreferences:
                return true
            case .timeline, .friends, .trips, .dashboard, .places, .journeys, .rewind, .tracking, .trackingSettings, .log,
                .openSharedLink:
                return false
            }
        }
    }

    public enum AdminPage: String, Sendable {
        case overview, settings, backups, users, invitations, oidcProviders, auditLogs, campaigns

        /// The web and the server keep these from the demo admin.
        var needsFullAdmin: Bool { self == .auditLogs || self == .backups }
    }

    /// Who searches: decides which pages are offered, like the rows of Library and Administration.
    public struct Access: Equatable, Sendable {
        var signedIn: Bool
        var admin: Bool
        var adminReadOnly: Bool

        public init(signedIn: Bool, admin: Bool = false, adminReadOnly: Bool = false) {
            self.signedIn = signedIn
            self.admin = admin
            self.adminReadOnly = adminReadOnly
        }

        public init(signedIn: Bool, profile: UserProfile?) {
            self.init(
                signedIn: signedIn, admin: signedIn && profile?.showsAdmin == true,
                adminReadOnly: profile?.adminIsReadOnly ?? false)
        }

        func allows(_ page: Page) -> Bool {
            switch page {
            case .app(let screen): return signedIn || !screen.needsAccount
            case .admin(let page): return admin && !(adminReadOnly && page.needsFullAdmin)
            case .web: return true
            }
        }
    }

    public struct Hit: Identifiable, Equatable, Sendable {
        public var id: String
        public var title: String
        /// A place's or city's country.
        public var country: String?
        /// How many stays the place, city or country has (nil for labels and pages).
        public var stays: Int?
        public var target: Target
        /// Pages: "Administration" for admin pages.
        public var admin = false
    }

    /// The web shows nothing under two characters.
    public static let minimumLength = 2

    // MARK: Scoring (globalSearchScoring.js)

    private static func normalize(_ value: String) -> String { value.lowercased().trimmingCharacters(in: .whitespacesAndNewlines) }
    private static func tokens(_ value: String) -> [String] { normalize(value).split(whereSeparator: \.isWhitespace).map(String.init) }

    private static func isSubsequence(_ needle: String, of haystack: String) -> Bool {
        var remaining = Substring(needle)
        for character in haystack where remaining.first == character { remaining = remaining.dropFirst() }
        return remaining.isEmpty
    }

    private static func scoreField(_ query: String, _ value: String) -> Int {
        let target = normalize(value)
        guard !target.isEmpty else { return 0 }
        if target == query { return 1000 }
        if target.hasPrefix(query) { return 700 }
        if target.contains(query) { return 500 }
        if query.count >= 5, tokens(target).contains(where: { isSubsequence(query, of: $0) }) { return 150 }
        return 0
    }

    /// How well an item matches, like the web's `scoreSearchItem`.
    public static func score(_ query: String, title: String, subtitle: String = "", keywords: [String] = []) -> Int {
        let query = normalize(query)
        guard !query.isEmpty else { return 0 }
        var score = max(0, scoreField(query, title), scoreField(query, subtitle) - 200)
        score = max(score, keywords.map { scoreField(query, $0) - 150 }.max() ?? 0)
        let words = tokens(query)
        let text = ([normalize(title), normalize(subtitle)] + keywords.map(normalize)).joined(separator: " ")
        if words.count > 1, words.allSatisfy({ text.contains($0) }) { score += 90 }
        return score
    }

    // MARK: Locations

    /// The locations part: the server's places, cities and countries and the labels whose name contains the
    /// words, scored (at least 90), the most stays first, at most 12.
    public static func locations(_ query: String, results: [PlaceSearchResult], labels: [TimelineLabel]) -> [Hit] {
        let text = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard text.count >= minimumLength else { return [] }
        var candidates: [(hit: Hit, subtitle: String, keywords: [String])] = []
        for label in labels where label.name.lowercased().contains(text.lowercased()) {
            candidates.append((Hit(id: "label:\(label.id)", title: label.name, target: .label(label)), "", []))
        }
        for result in results {
            guard let target = result.target else { continue }
            let kind: Target
            switch target {
            case let .place(ref): kind = .place(ref)
            case let .city(name): kind = .city(name)
            case let .country(name): kind = .country(name)
            }
            // The web titles a location with its name (a place's full address is its displayName).
            let title = result.name ?? result.displayName ?? ""
            candidates.append(
                (
                    Hit(
                        id: "location:\(result.id)", title: title,
                        country: result.type?.lowercased() == "country" ? nil : result.country,
                        stays: result.visitCount ?? 0, target: kind),
                    result.country ?? "",
                    [result.country, result.category, result.type, result.name].compactMap { $0 }
                ))
        }
        var seen = Set<String>()
        return
            candidates
            .map { ($0.hit, score(text, title: $0.hit.title, subtitle: $0.subtitle, keywords: $0.keywords)) }
            .filter { $0.1 >= 90 && seen.insert($0.0.id).inserted }
            .sorted { a, b in
                if (a.0.stays ?? 0) != (b.0.stays ?? 0) { return (a.0.stays ?? 0) > (b.0.stays ?? 0) }
                if a.1 != b.1 { return a.1 > b.1 }
                return a.0.title.localizedCompare(b.0.title) == .orderedAscending
            }
            .prefix(12)
            .map(\.0)
    }

    // MARK: Pages (globalSearchRegistry.js buildPageIndex)

    private struct PageEntry {
        let title: String
        let page: Page
        var keywords: [String] = []

        var admin: Bool {
            if case .admin = page { return true }
            return false
        }
    }

    /// The web's pages (router titles and keywords); the ones the app has natively open here.
    private static let pageIndex: [PageEntry] = [
        PageEntry(title: "Timeline", page: .app(.timeline), keywords: ["history", "movement", "travel"]),
        PageEntry(
            title: "Timeline Reports", page: .web("/app/timeline-reports"),
            keywords: ["report", "tables", "stays", "trips", "data gaps"]),
        PageEntry(title: "Dashboard", page: .app(.dashboard), keywords: ["summary", "overview", "stats"]),
        PageEntry(title: "Friends", page: .app(.friends)),
        // Native, with the words of its settings (the web's profileSettingsSearchIndex.js names them one by one).
        PageEntry(
            title: "Settings", page: .app(.settings),
            keywords: [
                "profile", "account", "user", "preferences", "name", "avatar", "language", "timezone", "date format", "time format",
                "units", "distance", "temperature", "home page", "password", "security", "api token", "sign-in",
                "timeline & map", "map style", "map matching", "road matching", "map & paths", "appearance", "map colors", "colors",
                "color blind", "notifications", "immich", "memos",
                "ai assistant", "mcp"
            ]),
        PageEntry(title: "Notifications", page: .web("/app/notifications")),
        PageEntry(title: "Location Sources", page: .web("/app/location-sources")),
        // Native, with the words of its settings (the page also has its own search, TimelinePreferencesSearch).
        PageEntry(
            title: "Timeline Processing", page: .app(.timelinePreferences),
            keywords: [
                "timeline preferences", "detection", "classification", "timeline settings", "stay detection", "stay radius", "merge stays",
                "trip detection", "arrival", "movement types", "speed thresholds", "walking", "cycling", "running", "train",
                "flight", "boat detection", "data gaps settings", "gap inference", "regenerate timeline", "rebuild timeline"
            ]),
        PageEntry(title: "Timeline Generation Jobs", page: .web("/app/timeline/jobs")),
        PageEntry(title: "Shared Links", page: .app(.sharedLinks), keywords: ["share links", "share location"]),
        PageEntry(title: "Open Shared Link", page: .app(.openSharedLink)),
        // This iPhone's tracker: only the app has these.
        PageEntry(
            title: "Tracking", page: .app(.tracking),
            keywords: ["recording", "send current location", "upload queue", "battery", "device id", "change server", "status"]),
        PageEntry(
            title: "Tracking Settings", page: .app(.trackingSettings),
            keywords: ["preset", "accuracy", "heartbeat", "upload settings", "cellular", "tracking alerts", "low power mode"]),
        PageEntry(title: "Log", page: .app(.log), keywords: ["diagnostics", "tracker events"]),
        PageEntry(
            title: "Data Export & Import", page: .app(.dataExportImport),
            keywords: [
                "export", "import", "backup", "download", "upload", "gpx", "owntracks", "google timeline", "takeout",
                "geojson", "csv", "immich photos"
            ]),
        PageEntry(title: "Debug Data Export", page: .web("/app/debug-export")),
        PageEntry(title: "Import Debug Data", page: .web("/app/debug-import")),
        PageEntry(title: "Help & Support", page: .web("/app/help")),
        PageEntry(title: "Journey Insights", page: .app(.journeys)),
        PageEntry(title: "Rewind", page: .app(.rewind)),
        PageEntry(title: "GPS Points", page: .app(.gpsData), keywords: ["gps data"]),
        PageEntry(title: "Addresses", page: .app(.geocoding), keywords: ["reverse geocoding", "geocoding"]),
        PageEntry(title: "Favorites", page: .app(.favorites)),
        PageEntry(title: "Geofences", page: .app(.geofences), keywords: ["geofence events", "notification templates"]),
        PageEntry(title: "Timeline Labels", page: .web("/app/timeline-labels")),
        PageEntry(title: "Trip Plans", page: .app(.trips)),
        PageEntry(title: "AI Assistant", page: .web("/app/ai/chat")),
        PageEntry(title: "Location Analytics", page: .app(.places), keywords: ["places", "cities", "countries", "analytics"]),
        PageEntry(title: "Coverage Explorer", page: .web("/app/coverage")),
        PageEntry(title: "Administration", page: .admin(.overview), keywords: ["overview", "admin dashboard", "instance health"]),
        PageEntry(
            title: "System Settings", page: .admin(.settings),
            keywords: ["system settings", "admin settings", "configuration"]),
        PageEntry(title: "Backups & Restore", page: .admin(.backups)),
        PageEntry(title: "Manage Users", page: .admin(.users)),
        PageEntry(title: "User Invitations", page: .admin(.invitations)),
        PageEntry(title: "OIDC Providers", page: .admin(.oidcProviders)),
        PageEntry(title: "Audit Logs", page: .admin(.auditLogs)),
        PageEntry(title: "Timeline Regeneration", page: .admin(.campaigns), keywords: ["timeline regeneration campaigns"])
    ]

    /// The pages part: scored at least 120, best first, at most 8; only pages this user can open.
    public static func pages(_ query: String, access: Access) -> [Hit] {
        let text = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard text.count >= minimumLength else { return [] }
        var scored: [(entry: PageEntry, score: Int)] = []
        for entry in pageIndex where access.allows(entry.page) {
            let value = score(text, title: entry.title, subtitle: entry.admin ? "Administration" : "Page", keywords: entry.keywords)
            if value >= 120 { scored.append((entry, value)) }
        }
        scored.sort { a, b in
            if a.score != b.score { return a.score > b.score }
            return a.entry.title.localizedCompare(b.entry.title) == .orderedAscending
        }
        return scored.prefix(8).map { item in
            Hit(id: "page:\(item.entry.title)", title: item.entry.title, target: .page(item.entry.page), admin: item.entry.admin)
        }
    }
}
