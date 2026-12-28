import Foundation

/// The web's global search (`LocationSearchBar.vue`): places, cities and countries from
/// `/location-analytics/search` and the user's timeline labels ("Locations"), then the app's pages, scored like
/// `globalSearchScoring.js`. The web's settings index (every profile, timeline and admin setting) isn't ported:
/// settings are in the web UI, which the pages open.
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

    /// A page: one of the app's screens, or a page of the web UI (`/app/…`).
    public enum Page: Equatable, Sendable {
        case app(Screen)
        case web(String)
    }

    public enum Screen: String, Sendable {
        case timeline, friends, trips, dashboard, places, journeys, rewind, gpsData, geocoding, profile, timelinePreferences, geofences
        case dataExportImport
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
        var admin = false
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
            title: "Profile", page: .app(.profile),
            keywords: [
                "account", "user", "preferences", "name", "avatar", "language", "timezone", "date format", "time format",
                "units", "distance", "temperature", "home page", "password", "security", "api token", "sign-in",
                "map style", "map matching", "appearance", "colors", "color blind", "notifications", "immich", "memos",
                "ai assistant", "mcp"
            ]),
        PageEntry(title: "Notifications", page: .web("/app/notifications")),
        PageEntry(title: "Location Sources", page: .web("/app/location-sources")),
        // Native, with the words of its settings (the page also has its own search, TimelinePreferencesSearch).
        PageEntry(
            title: "Timeline Preferences", page: .app(.timelinePreferences),
            keywords: [
                "detection", "classification", "timeline settings", "stay detection", "stay radius", "merge stays",
                "trip detection", "arrival", "movement types", "speed thresholds", "walking", "cycling", "running", "train",
                "flight", "boat detection", "data gaps settings", "gap inference", "regenerate timeline", "rebuild timeline"
            ]),
        PageEntry(title: "Timeline Generation Jobs", page: .web("/app/timeline/jobs")),
        PageEntry(title: "Share Links", page: .web("/app/share-links")),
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
        PageEntry(title: "Favorites", page: .web("/app/favorites-management")),
        PageEntry(title: "Geofences", page: .app(.geofences), keywords: ["geofence events", "notification templates"]),
        PageEntry(title: "Timeline Labels", page: .web("/app/timeline-labels")),
        PageEntry(title: "Trip Plans", page: .app(.trips)),
        PageEntry(title: "AI Assistant", page: .web("/app/ai/chat")),
        PageEntry(title: "Location Analytics", page: .app(.places), keywords: ["places", "cities", "countries", "analytics"]),
        PageEntry(title: "Coverage Explorer", page: .web("/app/coverage")),
        PageEntry(title: "Overview", page: .web("/app/admin"), admin: true),
        PageEntry(
            title: "System Settings", page: .web("/app/admin/settings"),
            keywords: ["system settings", "admin settings", "configuration"], admin: true),
        PageEntry(title: "Backups & Restore", page: .web("/app/admin/backups"), admin: true),
        PageEntry(title: "Manage Users", page: .web("/app/admin/users"), admin: true),
        PageEntry(title: "Invitations", page: .web("/app/admin/invitations"), admin: true),
        PageEntry(title: "OIDC Providers", page: .web("/app/admin/oidc-providers"), admin: true),
        PageEntry(title: "Audit Logs", page: .web("/app/admin/audit-logs"), admin: true),
        PageEntry(title: "Timeline Regeneration Campaigns", page: .web("/app/admin/timeline-regeneration-campaigns"), admin: true)
    ]

    /// The pages part: scored at least 120, best first, at most 8; admin pages only for users who may see them.
    public static func pages(_ query: String, admin: Bool) -> [Hit] {
        let text = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard text.count >= minimumLength else { return [] }
        var scored: [(entry: PageEntry, score: Int)] = []
        for entry in pageIndex where admin || !entry.admin {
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
