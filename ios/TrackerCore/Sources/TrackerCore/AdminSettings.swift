import Foundation

// The admin System Settings (AdminSettingsPage.vue and its tabs) and Backups & Restore (AdminFullBackupSection.vue).
// Settings are generic on the server: a key, a string value with a type, and whether it still uses the default.

// MARK: - Settings

/// One system setting (`SettingInfo`).
public struct AdminSetting: Decodable, Equatable, Sendable, Identifiable {
    public var key: String
    /// The value as text ("true", "25", a URL). Secrets come masked.
    public var value: String?
    /// STRING, BOOLEAN, INTEGER or ENCRYPTED.
    public var valueType: String
    public var category: String?
    /// The server's description (the web's label is preferred, see `title`).
    public var description: String?
    public var isDefault: Bool
    public var defaultValue: String?

    public var id: String { key }

    public init(
        key: String, value: String?, valueType: String = "STRING", category: String? = nil,
        description: String? = nil, isDefault: Bool = true, defaultValue: String? = nil
    ) {
        self.key = key
        self.value = value
        self.valueType = valueType
        self.category = category
        self.description = description
        self.isDefault = isDefault
        self.defaultValue = defaultValue
    }

    private enum CodingKeys: String, CodingKey { case key, value, valueType, category, description, isDefault, `default`, defaultValue }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        key = try container.decode(String.self, forKey: .key)
        value = try container.decodeIfPresent(String.self, forKey: .value)
        valueType = try container.decodeIfPresent(String.self, forKey: .valueType) ?? "STRING"
        category = try container.decodeIfPresent(String.self, forKey: .category)
        description = try container.decodeIfPresent(String.self, forKey: .description)
        // A record's `isDefault` component is "isDefault" in JSON; accept "default" too.
        isDefault =
            try container.decodeIfPresent(Bool.self, forKey: .isDefault)
            ?? container.decodeIfPresent(Bool.self, forKey: .default) ?? true
        defaultValue = try container.decodeIfPresent(String.self, forKey: .defaultValue)
    }

    public enum Kind: Equatable, Sendable {
        case toggle, integer, text, secret
        /// A fixed list: (value, title). An empty value means "none".
        case choice([Choice])
    }

    public struct Choice: Equatable, Sendable, Hashable {
        public var value: String
        public var title: String
        public init(_ value: String, _ title: String) {
            self.value = value
            self.title = title
        }
    }

    static let geocodingProviders = [
        Choice("nominatim", "Nominatim"), Choice("photon", "Photon"),
        Choice("googlemaps", "Google Maps"), Choice("mapbox", "Mapbox"),
        Choice("geoapify", "Geoapify"), Choice("chibigeo", "ChibiGeo")
    ]
    static let weatherProviders = [Choice("OPEN_METEO", "Open-Meteo"), Choice("PIRATE_WEATHER", "Pirate Weather")]

    /// How it is edited. `customGeocoders`: names of the admin's custom geocoding providers, also offered as providers.
    public func kind(customGeocoders: [String] = []) -> Kind {
        let none = Choice("", "None")
        let geocoders = Self.geocodingProviders + customGeocoders.map { Choice($0, $0) }
        switch key {
        case "geocoding.primary-provider": return .choice(geocoders)
        case "geocoding.fallback-provider": return .choice([none] + geocoders)
        case "weather.primary-provider": return .choice(Self.weatherProviders)
        case "weather.secondary-provider": return .choice([none] + Self.weatherProviders)
        case "map-matching.provider": return .choice([Choice("valhalla", "Valhalla")])
        case "system.logging.application-level":
            return .choice(["ERROR", "WARN", "INFO", "DEBUG"].map { Choice($0, $0) })
        default: break
        }
        switch valueType.uppercased() {
        case "BOOLEAN": return .toggle
        case "INTEGER": return .integer
        case "ENCRYPTED": return .secret
        default: return .text
        }
    }

    /// The web's label, or the key's last parts ("auth.oidc.jwks-cache.ttl-hours" → "Jwks Cache Ttl Hours").
    public var title: String {
        if let label = Self.webLabels[key]?.label, !label.isEmpty { return label }
        let parts = key.split(separator: ".").dropFirst()
        let words = parts.joined(separator: " ").replacingOccurrences(of: "-", with: " ")
        return words.split(separator: " ").map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: " ")
    }

    public var help: String? {
        if let text = Self.webLabels[key]?.description, !text.isEmpty { return text }
        return description.flatMap { $0.isEmpty ? nil : $0 }
    }

    /// Shown in the web as read-only (worked out by the server).
    public var readOnly: Bool { key == "import.drop-folder.runtime-identity" }

    public var isOn: Bool { value?.lowercased() == "true" }

    /// A masked secret: the server never sends it back.
    public var hasStoredSecret: Bool { valueType.uppercased() == "ENCRYPTED" && !(value ?? "").isEmpty && value != "\"\"" }

    /// The value for a text field ("" for an empty string the server sends as `""`).
    public var text: String {
        guard let value, value != "\"\"" else { return "" }
        return value
    }

    /// The new value checked for its type: nil when it is fine.
    public func problem(with newValue: String) -> String? {
        switch kind() {
        case .integer:
            guard Int32(newValue.trimmingCharacters(in: .whitespaces)) != nil else { return "Enter a whole number." }
        case .toggle:
            guard ["true", "false"].contains(newValue) else { return "Choose on or off." }
        default: break
        }
        return nil
    }
}

/// The settings sections, in the web's order (its tabs). `prefix` picks keys out of a category.
public enum AdminSettingsSection: String, CaseIterable, Sendable, Identifiable {
    case authentication, notifications, gps, importing, exporting, geocoding, weather, mapMatching, panoramax, poi, ai, system

    public var id: String { rawValue }

    public var title: String {
        switch self {
        case .authentication: return "Authentication"
        case .notifications: return "Notifications"
        case .gps: return "GPS Processing"
        case .importing: return "Import"
        case .exporting: return "Export"
        case .geocoding: return "Geocoding"
        case .weather: return "Weather"
        case .mapMatching: return "Map Matching"
        case .panoramax: return "Panoramax"
        case .poi: return "Place Discovery"
        case .ai: return "AI Assistant"
        case .system: return "System"
        }
    }

    public var group: String {
        switch self {
        case .authentication, .notifications: return "Access & Security"
        case .gps, .importing, .exporting, .geocoding, .weather: return "Data Processing"
        case .mapMatching, .panoramax, .poi, .ai: return "Integrations & Maps"
        case .system: return "System"
        }
    }

    /// The server category it reads.
    public var category: String {
        switch self {
        case .authentication: return "auth"
        case .notifications, .system: return "system"
        case .gps: return "gps"
        case .importing: return "import"
        case .exporting: return "export"
        case .geocoding: return "geocoding"
        case .weather: return "weather"
        case .mapMatching: return "map-matching"
        case .panoramax: return "panoramax"
        case .poi: return "poi"
        case .ai: return "ai"
        }
    }

    /// The section's own settings from its category.
    public func settings(_ all: [AdminSetting]) -> [AdminSetting] {
        switch self {
        case .notifications: return all.filter { $0.key.hasPrefix("system.notifications.") }
        case .system: return all.filter { !$0.key.hasPrefix("system.notifications.") }
        default: return all
        }
    }

    /// The settings grouped like the web's cards: by the key's second part ("weather.pirate.api-key" → "Pirate").
    public func groups(_ settings: [AdminSetting]) -> [(title: String?, settings: [AdminSetting])] {
        var order: [String] = []
        var groups: [String: [AdminSetting]] = [:]
        let depth = self == .notifications ? 2 : 1
        for setting in settings {
            let parts = setting.key.split(separator: ".")
            let group = parts.count > depth + 1 ? String(parts[depth]) : ""
            if groups[group] == nil { order.append(group) }
            groups[group, default: []].append(setting)
        }
        // Loose settings ("weather.enabled") first, as the section's general settings.
        order.sort { ($0.isEmpty ? 0 : 1) < ($1.isEmpty ? 0 : 1) }
        return order.map { key in (key.isEmpty ? nil : Self.groupTitle(key), groups[key] ?? []) }
    }

    static func groupTitle(_ key: String) -> String {
        let known = [
            "oidc": "OIDC", "open-meteo": "Open-Meteo", "pirate": "Pirate Weather", "googlemaps": "Google Maps",
            "chibigeo": "ChibiGeo", "geoapify": "Geoapify", "apprise": "Apprise", "geonames": "GeoNames",
            "valhalla": "Valhalla", "wikidata": "Wikidata", "commons": "Wikimedia Commons", "drop-folder": "Drop Folder",
            "version-check": "Version Check", "water-dataset": "Water Dataset", "geofence-events": "Geofence Events",
            "user-notifications": "User Notifications"
        ]
        if let title = known[key] { return title }
        return key.split(separator: "-").map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: " ")
    }

    /// The connection test the section offers, if any.
    public var connectionTest: AdminConnectionTest? {
        switch self {
        case .weather: return .weather
        case .mapMatching: return .valhalla
        case .panoramax: return .panoramax
        case .poi: return .poi
        default: return nil
        }
    }
}

public enum AdminConnectionTest: String, Sendable {
    case weather, valhalla, panoramax, poi

    var path: String {
        switch self {
        case .weather: return "api/v1/admin/settings/weather/connection-tests"
        case .valhalla: return "api/v1/admin/settings/map-matching/valhalla/connection-tests"
        case .panoramax: return "api/v1/admin/settings/panoramax/connection-tests"
        case .poi: return "api/v1/admin/settings/poi/connection-tests"
        }
    }

    public var title: String {
        switch self {
        case .weather: return "Test Weather Provider"
        case .valhalla: return "Test Valhalla Connection"
        case .panoramax: return "Test Panoramax Connection"
        case .poi: return "Test Wikidata & Commons"
        }
    }
}

/// What a connection test answered: worked or not, and the lines worth showing.
public struct AdminTestResult: Equatable, Sendable {
    public var success: Bool
    public var lines: [String]

    init(json: JSONValue) {
        success = json["success"]?.bool ?? false
        var lines: [String] = []
        for key in ["message", "detail", "provider", "url", "endpoint"] {
            if let text = json[key]?.string { lines.append(text) }
        }
        if let status = json["statusCode"]?.string, status != "0" { lines.append("HTTP \(status)") }
        // Weather: forecast and archive; place discovery: Wikidata and Commons.
        for (key, title) in [("forecast", "Forecast"), ("archive", "Archive")] {
            if let part = json[key], case .object = part {
                let ok = part["success"]?.bool == true
                lines.append(
                    "\(title): \(ok ? "OK" : "failed")" + (part["message"]?.string ?? part["detail"]?.string).map { " — \($0)" }.orEmpty)
            }
        }
        for (prefix, title) in [("wikidata", "Wikidata"), ("commons", "Commons")] {
            if let ok = json["\(prefix)Success"]?.bool {
                lines.append("\(title): \(ok ? "OK" : "failed")" + (json["\(prefix)Detail"]?.string).map { " — \($0)" }.orEmpty)
            }
        }
        self.lines = lines
    }
}

private extension Optional where Wrapped == String {
    var orEmpty: String { self ?? "" }
}

public struct MapMatchingRebuild: Decodable, Equatable, Sendable {
    public var mode: String?
    public var queuedUsers: Int64?
    public var affectedTargets: Int64?
}

// MARK: - Backups

public struct AdminBackupConfig: Codable, Equatable, Sendable {
    public var passwordConfigured: Bool
    public var scheduledEnabled: Bool
    public var scheduledCron: String
    public var localPath: String
    public var retentionCount: Int
    public var operationTimeoutMinutes: Int
    public var healthMaxAgeDays: Int
    public var healthAppriseEnabled: Bool
    /// URLS or KEY_TAG.
    public var healthAppriseRoutingMode: String
    public var healthAppriseDestination: String
    public var healthAppriseConfigKey: String
    public var healthAppriseTag: String

    public init() {
        passwordConfigured = false
        scheduledEnabled = false
        scheduledCron = ""
        localPath = ""
        retentionCount = 7
        operationTimeoutMinutes = 60
        healthMaxAgeDays = 0
        healthAppriseEnabled = false
        healthAppriseRoutingMode = "URLS"
        healthAppriseDestination = ""
        healthAppriseConfigKey = ""
        healthAppriseTag = ""
    }

    private enum CodingKeys: String, CodingKey {
        case passwordConfigured, scheduledEnabled, scheduledCron, localPath, retentionCount, operationTimeoutMinutes,
            healthMaxAgeDays, healthAppriseEnabled, healthAppriseRoutingMode, healthAppriseDestination,
            healthAppriseConfigKey, healthAppriseTag
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        let empty = AdminBackupConfig()
        passwordConfigured = try container.decodeIfPresent(Bool.self, forKey: .passwordConfigured) ?? false
        scheduledEnabled = try container.decodeIfPresent(Bool.self, forKey: .scheduledEnabled) ?? false
        scheduledCron = try container.decodeIfPresent(String.self, forKey: .scheduledCron) ?? ""
        localPath = try container.decodeIfPresent(String.self, forKey: .localPath) ?? ""
        retentionCount = try container.decodeIfPresent(Int.self, forKey: .retentionCount) ?? empty.retentionCount
        operationTimeoutMinutes =
            try container.decodeIfPresent(Int.self, forKey: .operationTimeoutMinutes)
            ?? empty.operationTimeoutMinutes
        healthMaxAgeDays = try container.decodeIfPresent(Int.self, forKey: .healthMaxAgeDays) ?? 0
        healthAppriseEnabled = try container.decodeIfPresent(Bool.self, forKey: .healthAppriseEnabled) ?? false
        healthAppriseRoutingMode = try container.decodeIfPresent(String.self, forKey: .healthAppriseRoutingMode) ?? "URLS"
        healthAppriseDestination = try container.decodeIfPresent(String.self, forKey: .healthAppriseDestination) ?? ""
        healthAppriseConfigKey = try container.decodeIfPresent(String.self, forKey: .healthAppriseConfigKey) ?? ""
        healthAppriseTag = try container.decodeIfPresent(String.self, forKey: .healthAppriseTag) ?? ""
    }

    public var problem: String? {
        if scheduledEnabled && scheduledCron.trimmingCharacters(in: .whitespaces).isEmpty { return "Enter a schedule (cron)." }
        if scheduledEnabled && !passwordConfigured { return "Set a backup password before turning on scheduled backups." }
        if !(1...365).contains(retentionCount) { return "Keep 1 to 365 backups." }
        if !(1...1440).contains(operationTimeoutMinutes) { return "Enter a timeout of 1 to 1440 minutes." }
        if !(0...365).contains(healthMaxAgeDays) { return "Enter 0 to 365 days." }
        return nil
    }
}

public struct AdminBackupFile: Decodable, Equatable, Sendable, Identifiable {
    public var fileName: String
    public var sizeBytes: Int64
    public var lastModifiedAt: Date?
    public var id: String { fileName }
}

/// What the backup or restore is doing (`AdminBackupStatusDto`).
public struct AdminBackupStatus: Decodable, Equatable, Sendable {
    public struct Message: Decodable, Equatable, Sendable {
        public var key: String?
        public var fallback: String?
    }

    /// Restore state: PREPARING, PREPARATION_FAILED, ACTIVATION_RETRYABLE, ACTIVATION_FAILED, COMPLETED, DISCARDED…
    public var state: String?
    public var restartRequired: Bool?
    public var backupRunning: Bool?
    public var restoreRunning: Bool?
    public var restoreRequired: Bool?
    /// running, completed or failed.
    public var status: String?
    /// manual-local, scheduled, download or restore.
    public var operation: String?
    public var fileName: String?
    public var bytesWritten: Int64?
    /// snapshot, dumping or finalizing.
    public var phase: String?
    public var message: Message?
    public var progressPercent: Int?
    public var startedAt: Date?
    public var completedAt: Date?
    public var error: String?

    public var isRunning: Bool { backupRunning == true || restoreRunning == true }
    public var preparationFailed: Bool { state == "PREPARATION_FAILED" }
    public var activationRetryable: Bool { state == "ACTIVATION_RETRYABLE" }

    /// The progress line, like the web's.
    public var progressText: String {
        if backupRunning == true {
            switch phase {
            case "snapshot": return "Preparing a consistent snapshot"
            case "dumping": return "Writing the database"
            case "finalizing": return "Finishing the backup file"
            default: break
            }
        }
        return error ?? message?.fallback ?? phase ?? "Waiting for status"
    }

    /// The outcome of the last backup (not a restore or a download), when it finished.
    public var lastResult: (failed: Bool, text: String)? {
        guard !isRunning, !preparationFailed, !["restore", "download"].contains(operation ?? ""),
            ["completed", "failed"].contains(status ?? "")
        else { return nil }
        if status == "failed" { return (true, error ?? message?.fallback ?? "The last backup failed.") }
        return (false, "The last backup completed" + (fileName.map { " — \($0)" } ?? ""))
    }
}

public enum BackupPassword {
    public static func problem(_ password: String, confirmation: String) -> String? {
        if password.count < 12 || password.count > 1024 { return "Use 12 to 1024 characters." }
        if password != confirmation { return "The passwords don't match." }
        return nil
    }
}

// MARK: - Client

extension GeoPulseClient {
    /// Every setting, by category.
    public func adminSettings() async throws -> [String: [AdminSetting]] {
        try await authorizedJSON("api/v1/admin/settings")
    }

    public func adminSettings(category: String) async throws -> [AdminSetting] {
        try await authorizedJSON("api/v1/admin/settings/categories/\(Self.segment(category))")
    }

    /// Saves settings together (geocoding and weather settings are validated together; nothing is saved when one fails).
    public func updateAdminSettings(_ values: [(key: String, value: String)]) async throws {
        let body = ["settings": values.map { ["key": $0.key, "value": $0.value] }]
        _ = try await authorized(
            "api/v1/admin/settings/bulk", method: "POST", query: [],
            body: try JSONSerialization.data(withJSONObject: body))
    }

    /// Back to the default; returns it.
    public func resetAdminSetting(key: String) async throws -> String? {
        struct Reset: Decodable { var defaultValue: String? }
        let reset: Reset = try await authorizedJSON("api/v1/admin/settings/keys/\(Self.segment(key))", method: "DELETE")
        return reset.defaultValue
    }

    public func testConnection(_ test: AdminConnectionTest) async throws -> AdminTestResult {
        let result = try await authorizedResult(test.path, method: "POST", query: [], body: Data("{}".utf8))
        if let json: JSONValue = try? Self.decode(result.body), json["success"] != nil {
            return AdminTestResult(json: json)
        }
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        return AdminTestResult(json: try Self.decode(result.body))
    }

    /// Names of the custom geocoding providers (Photon- or Nominatim-compatible servers the admin added).
    public func customGeocodingProviders() async throws -> [String] {
        struct Provider: Decodable { var name: String }
        let providers: [Provider] = try await authorizedJSON("api/v1/admin/geocoding/providers")
        return providers.map(\.name)
    }

    public func mapMatchingStatus() async throws -> MapMatchingStatus {
        try await authorizedJSON("api/v1/admin/settings/map-matching/status")
    }

    /// Re-matches historical trips: `UNSUCCESSFUL` (only the ones that failed) or `ALL`.
    public func rebuildMapMatching(mode: String) async throws -> MapMatchingRebuild {
        try await authorizedJSON(
            "api/v1/admin/settings/map-matching/rebuilds",
            method: "POST", query: [URLQueryItem(name: "mode", value: mode)])
    }

    public func weatherStatus() async throws -> AdminDashboard.WeatherStatus {
        try await authorizedJSON("api/v1/admin/weather/status")
    }

    /// Fetches pending weather now instead of waiting for the schedule.
    public func processWeatherNow() async throws {
        _ = try await authorized("api/v1/admin/weather/process-now", method: "POST", query: [], body: nil)
    }

    /// Cached reverse-geocoding results no user's timeline uses.
    public func unusedGeocodingCacheCount() async throws -> Int64 {
        struct Count: Decodable { var count: Int64 }
        let count: Count = try await authorizedJSON("api/v1/admin/geocoding/cache/unused")
        return count.count
    }

    public func purgeUnusedGeocodingCache() async throws -> Int64 {
        struct Count: Decodable { var count: Int64 }
        let count: Count = try await authorizedJSON("api/v1/admin/geocoding/cache/unused", method: "DELETE")
        return count.count
    }

    // Backups

    public func backupConfig() async throws -> AdminBackupConfig {
        try await authorizedJSON("api/v1/admin/backups/config")
    }

    public func updateBackupConfig(_ config: AdminBackupConfig) async throws -> AdminBackupConfig {
        if let problem = config.problem { throw APIError.invalidResponse(problem) }
        return try await authorizedJSON("api/v1/admin/backups/config", method: "PUT", body: try Self.encode(config))
    }

    public func setBackupPassword(_ password: String) async throws -> AdminBackupConfig {
        try await authorizedJSON(
            "api/v1/admin/backups/password", method: "PUT",
            body: try JSONSerialization.data(withJSONObject: ["password": password]))
    }

    public func backupStatus() async throws -> AdminBackupStatus {
        try await authorizedJSON("api/v1/admin/backups/status")
    }

    public func backupFiles() async throws -> [AdminBackupFile] {
        try await authorizedJSON("api/v1/admin/backups/files")
    }

    /// Writes a backup to the server's backup folder. It can outlast the request: follow `backupStatus`.
    public func runBackupNow() async throws -> AdminBackupFile {
        struct Created: Decodable {
            var fileName: String
            var sizeBytes: Int64
        }
        let created: Created = try await authorizedJSON("api/v1/admin/backups/run-now", method: "POST", body: Data("{}".utf8))
        return AdminBackupFile(fileName: created.fileName, sizeBytes: created.sizeBytes)
    }

    public func deleteBackupFile(_ fileName: String) async throws {
        _ = try await authorized("api/v1/admin/backups/files/\(Self.segment(fileName))", method: "DELETE", query: [], body: nil)
    }

    /// Prepares a restore of a backup in the server's folder. When it activates, everything newer is replaced and
    /// everyone is signed out.
    public func restoreBackupFile(_ fileName: String, password: String) async throws {
        _ = try await authorized(
            "api/v1/admin/backups/restore/local", method: "POST", query: [],
            body: try JSONSerialization.data(withJSONObject: ["fileName": fileName, "password": password]))
    }

    public func retryPreparedRestore() async throws {
        _ = try await authorized("api/v1/admin/backups/restore/retry", method: "POST", query: [], body: Data("{}".utf8))
    }

    public func discardPreparedRestore() async throws {
        _ = try await authorized("api/v1/admin/backups/restore/discard", method: "POST", query: [], body: Data("{}".utf8))
    }
}
