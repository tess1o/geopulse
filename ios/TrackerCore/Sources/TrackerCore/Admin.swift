import Foundation

// The Administration pages of the web UI (views/app/admin, stores/admin.js): the overview with the instance's health,
// users, invitations, single sign-on providers, audit logs and timeline regeneration campaigns. Backups and the
// system settings are in AdminSettings.swift. The server checks every change: a demo admin (`adminReadOnly`) may
// look but not change anything.

// MARK: - Shared

/// A page of a list (`PageResponse`).
public struct AdminPage<Item: Decodable & Sendable>: Decodable, Sendable {
    public var items: [Item]
    public var page: Int
    public var size: Int
    public var totalElements: Int
    public var totalPages: Int

    public init(items: [Item], page: Int = 0, size: Int = 20, totalElements: Int? = nil, totalPages: Int = 1) {
        self.items = items
        self.page = page
        self.size = size
        self.totalElements = totalElements ?? items.count
        self.totalPages = totalPages
    }

    public var hasMore: Bool { page + 1 < totalPages }

    private enum CodingKeys: String, CodingKey { case items, page, size, totalElements, totalPages }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        items = try container.decodeIfPresent([Item].self, forKey: .items) ?? []
        page = try container.decodeIfPresent(Int.self, forKey: .page) ?? 0
        size = try container.decodeIfPresent(Int.self, forKey: .size) ?? items.count
        totalElements = try container.decodeIfPresent(Int.self, forKey: .totalElements) ?? items.count
        totalPages = try container.decodeIfPresent(Int.self, forKey: .totalPages) ?? 1
    }
}

/// Any JSON value (audit log details, connection test answers).
public enum JSONValue: Decodable, Equatable, Sendable, CustomStringConvertible {
    case string(String)
    case number(Double)
    case bool(Bool)
    case object([String: JSONValue])
    case array([JSONValue])
    case null

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let value = try? container.decode(Bool.self) {
            self = .bool(value)
        } else if let value = try? container.decode(Double.self) {
            self = .number(value)
        } else if let value = try? container.decode(String.self) {
            self = .string(value)
        } else if let value = try? container.decode([JSONValue].self) {
            self = .array(value)
        } else if let value = try? container.decode([String: JSONValue].self) {
            self = .object(value)
        } else {
            self = .null
        }
    }

    /// Text for a details row: strings as they are, whole numbers without ".0", objects as compact JSON.
    public var description: String {
        switch self {
        case .string(let text): return text
        case .number(let number):
            return number.rounded() == number && abs(number) < 1e15 ? String(Int64(number)) : String(number)
        case .bool(let flag): return flag ? "true" : "false"
        case .null: return "—"
        case .array(let values): return "[" + values.map(\.description).joined(separator: ", ") + "]"
        case .object(let values):
            return "{" + values.keys.sorted().map { "\($0): \(values[$0]!.description)" }.joined(separator: ", ") + "}"
        }
    }

    public subscript(key: String) -> JSONValue? {
        if case .object(let values) = self { return values[key] }
        return nil
    }

    public var string: String? {
        switch self {
        case .string(let text): return text.isEmpty ? nil : text
        case .number, .bool: return description
        default: return nil
        }
    }

    public var bool: Bool? {
        if case .bool(let flag) = self { return flag }
        return nil
    }
}

/// "ADMIN_FULL_BACKUP_CREATED" → "Admin Full Backup Created"; "OIDC" and "API" stay in capitals.
public func adminEnumTitle(_ value: String) -> String {
    let upper: Set<String> = ["OIDC", "API", "GPS", "ID", "IP", "URL", "AI", "POI", "TLS", "JWKS", "TTL"]
    return value.split(whereSeparator: { $0 == "_" || $0 == "-" }).map { word in
        let text = String(word).uppercased()
        return upper.contains(text) ? text : text.prefix(1) + text.dropFirst().lowercased()
    }.joined(separator: " ")
}

// MARK: - Overview (`GET /admin/dashboard`)

public struct AdminDashboard: Decodable, Equatable, Sendable {
    public var totalUsers: Int64
    public var activeUsers24h: Int64
    public var totalGpsPoints: Int64
    public var gpsActivity24h: Int64
    public var weatherStatus: WeatherStatus?
    public var health: Health?

    public struct IntegrationHealth: Decodable, Equatable, Sendable {
        /// HEALTHY, PROVIDER_QUOTA_EXCEEDED, INTERNAL_QUOTA_EXCEEDED, PROVIDER_UNAVAILABLE, CONFIG_ERROR, UNKNOWN.
        public var status: String?
        public var providerKey: String?
        public var lastSuccessAt: Date?
        public var lastFailureAt: Date?
        public var lastErrorMessage: String?
        public var circuitOpenUntil: Date?
        public var nextProbeAt: Date?
        public var failureCount: Int?
    }

    public struct WeatherStatus: Decodable, Equatable, Sendable {
        public struct Processing: Decodable, Equatable, Sendable { public var running: Bool? }
        public struct Reconciliation: Decodable, Equatable, Sendable { public var pendingUserRanges: Int64? }
        public var enabled: Bool?
        public var configured: Bool?
        public var provider: String?
        public var dailyRequestLimit: Int64?
        public var requestsUsedToday: Int64?
        public var requestsRemainingToday: Int64?
        public var targetsByStatus: [String: Int64]?
        public var claimablePendingTargets: Int64?
        public var fetchBlockedReason: String?
        public var reconciliation: Reconciliation?
        public var processing: Processing?
        public var lastCompletedAt: Date?
        public var providerHealth: IntegrationHealth?
    }

    public struct Health: Decodable, Equatable, Sendable {
        public var backup: Backup?
        public var ingestion: Ingestion?
        public var geocoding: Geocoding?
        public var mapMatching: MapMatching?
        public var timeline: TimelineJobs?
        public var security: Security?
    }

    public struct Backup: Decodable, Equatable, Sendable {
        public var scheduled: Bool?
        public var latestBackupAt: Date?
        public var healthMaxAgeDays: Int?
        public var stale: Bool?
    }

    public struct Ingestion: Decodable, Equatable, Sendable {
        public var latestReceivedAt: Date?
        public var pointsLast24h: Int64?
    }

    public struct Geocoding: Decodable, Equatable, Sendable {
        /// HEALTHY, DEGRADED, CIRCUIT_OPEN, UNKNOWN or NOT_CONFIGURED.
        public var status: String?
        public var providers: [Provider]?

        public struct Provider: Decodable, Equatable, Sendable {
            public var name: String?
            public var displayName: String?
            public var primary: Bool?
            public var fallback: Bool?
            public var status: String?
            public var lastSuccessAt: Date?
            public var lastFailureAt: Date?
            public var lastErrorMessage: String?
            public var circuitBreakerObservedOpenAt: Date?
        }
    }

    public struct MapMatching: Decodable, Equatable, Sendable {
        public var enabled: Bool?
        public var configured: Bool?
        public var provider: String?
        public var providerHealth: IntegrationHealth?
        public var status: MapMatchingStatus?
    }

    public struct TimelineJobs: Decodable, Equatable, Sendable {
        public var totalJobs: Int64?
        public var queuedJobs: Int64?
        public var runningJobs: Int64?
        public var completedJobs: Int64?
        public var failedJobs: Int64?
        public var activeUserJobs: Int64?
    }

    public struct Security: Decodable, Equatable, Sendable {
        public var warnings: [String]?
    }
}

/// `MapMatchingAdminStatusDTO`: the road-snapping worker, its queue and the historical backfill.
public struct MapMatchingStatus: Decodable, Equatable, Sendable {
    public struct Worker: Decodable, Equatable, Sendable {
        public var running: Bool?
        public var phase: String?
        public var lastActivityAt: Date?
        public var lastError: String?
    }
    public struct Backfill: Decodable, Equatable, Sendable {
        public var enabled: Bool?
        public var totalTrips: Int64?
        public var remainingTrips: Int64?
        public var percent: Double?
    }
    public struct Queue: Decodable, Equatable, Sendable {
        public var queued: Int64?
        public var processing: Int64?
        public var oldestQueuedAt: Date?
    }
    public var enabled: Bool?
    public var configured: Bool?
    public var worker: Worker?
    public var backfill: Backfill?
    public var queue: Queue?
}

/// How a health card reads: fine, needs a look, broken, or off / not known.
public enum AdminSeverity: Sendable, Equatable {
    case ok, info, warning, problem, neutral
}

/// One card of the overview's Instance Health, worked out like AdminDashboardPage.vue's `healthCards`.
public struct AdminHealthCard: Equatable, Sendable, Identifiable {
    public enum Kind: String, Sendable, CaseIterable {
        case backups, ingestion, geocoding, weather, mapMatching, security
    }
    public var kind: Kind
    public var status: String
    public var severity: AdminSeverity
    public var detail: String?
    /// Reverse geocoding: the providers, primary first, each with its status line.
    public var providers: [ProviderLine] = []
    public var id: Kind { kind }

    public struct ProviderLine: Equatable, Sendable {
        public var name: String
        public var role: String?
        public var status: String
        public var severity: AdminSeverity
        public var detail: String
    }
}

extension AdminDashboard {
    static let ingestionStaleAfter: TimeInterval = 24 * 3600

    /// The things that need attention, in the web's order (an empty list when health isn't known).
    public func warnings(now: Date = .now) -> [String] {
        guard let health else { return [] }
        var warnings = securityWarnings
        if health.backup?.latestBackupAt == nil {
            warnings.append("No local backup found")
        } else if health.backup?.stale == true {
            warnings.append("Latest backup is older than the configured \(health.backup?.healthMaxAgeDays ?? 0)-day limit")
        }
        if let received = health.ingestion?.latestReceivedAt {
            if now.timeIntervalSince(received) > Self.ingestionStaleAfter {
                warnings.append("GPS ingestion has been inactive for over 24 hours")
            }
        } else {
            warnings.append("No GPS data received")
        }
        let geocoding = health.geocoding?.status ?? "UNKNOWN"
        if ["NOT_CONFIGURED", "DEGRADED", "CIRCUIT_OPEN"].contains(geocoding) {
            warnings.append("Reverse geocoding needs attention")
        } else if !(health.geocoding?.providers ?? []).contains(where: { $0.fallback == true }) {
            warnings.append("No reverse-geocoding fallback configured")
        }
        if let matching = health.mapMatching, matching.enabled == true,
            matching.configured != true || matching.status?.worker?.lastError != nil
                || (matching.providerHealth?.status).map({ $0 != "HEALTHY" }) == true
        {
            warnings.append("Map matching needs attention")
        }
        return warnings
    }

    var securityWarnings: [String] {
        (health?.security?.warnings ?? []).map { $0 == "SCHEDULED_BACKUPS_DISABLED" ? "Scheduled backups are disabled" : $0 }
    }

    /// `badge`: the map matching state the web shows (DISABLED, NOT CONFIGURED, BLOCKED or the provider's).
    public var mapMatchingBadge: String {
        let matching = health?.mapMatching
        if matching?.enabled != true { return "DISABLED" }
        if matching?.configured != true { return "NOT CONFIGURED" }
        if matching?.status?.worker?.lastError != nil { return "BLOCKED" }
        return matching?.providerHealth?.status ?? "UNKNOWN"
    }

    /// The six cards of Instance Health. `format` writes a date ("12 Mar 2026 at 14:05").
    public func healthCards(now: Date = .now, format: (Date) -> String) -> [AdminHealthCard] {
        guard let health else { return [] }
        var cards: [AdminHealthCard] = []

        let backup = health.backup
        if let latest = backup?.latestBackupAt {
            let stale = backup?.stale == true
            cards.append(
                AdminHealthCard(
                    kind: .backups, status: stale ? "Stale" : "Ready", severity: stale ? .warning : .ok,
                    detail: "Latest backup \(format(latest))"
                        + (stale ? " (older than \(backup?.healthMaxAgeDays ?? 0) days)" : "")))
        } else {
            cards.append(
                AdminHealthCard(
                    kind: .backups, status: "Action Needed", severity: .warning,
                    detail: "No local backup found yet."))
        }

        if let received = health.ingestion?.latestReceivedAt {
            let stale = now.timeIntervalSince(received) > Self.ingestionStaleAfter
            cards.append(
                AdminHealthCard(
                    kind: .ingestion, status: stale ? "Stale" : "Receiving", severity: stale ? .warning : .ok,
                    detail: "Latest point received \(format(received))"))
        } else {
            cards.append(
                AdminHealthCard(
                    kind: .ingestion, status: "No Data", severity: .warning,
                    detail: "No GPS points have been received."))
        }

        let geocodingStatus = health.geocoding?.status ?? "UNKNOWN"
        let providers = (health.geocoding?.providers ?? []).sorted {
            ($0.primary == true ? 1 : 0, $0.fallback == true ? 1 : 0) > ($1.primary == true ? 1 : 0, $1.fallback == true ? 1 : 0)
        }
        var geocoding = AdminHealthCard(
            kind: .geocoding, status: adminEnumTitle(geocodingStatus),
            severity: Self.geocodingSeverity(geocodingStatus),
            detail: geocodingStatus == "NOT_CONFIGURED"
                ? "No enabled providers configured."
                : providers.contains(where: { $0.fallback == true }) ? nil : "No fallback provider.")
        geocoding.providers = providers.map { provider in
            let status = provider.status ?? "UNKNOWN"
            let detail: String
            switch status {
            case "UNKNOWN": detail = "No provider requests observed."
            case "CIRCUIT_OPEN":
                detail = "Circuit breaker was last observed open \(provider.circuitBreakerObservedOpenAt.map(format) ?? "")."
            case "DEGRADED":
                detail = provider.lastErrorMessage ?? "Last failure \(provider.lastFailureAt.map(format) ?? "")."
            default: detail = "Last success \(provider.lastSuccessAt.map(format) ?? "")."
            }
            return AdminHealthCard.ProviderLine(
                name: provider.displayName ?? provider.name ?? "Provider",
                role: provider.primary == true ? "Primary" : provider.fallback == true ? "Fallback" : nil,
                status: adminEnumTitle(status), severity: Self.geocodingSeverity(status),
                detail: detail)
        }
        cards.append(geocoding)

        let weather = weatherStatus
        let weatherProblem = weather?.enabled == true && (weather?.providerHealth?.status).map { $0 != "HEALTHY" } == true
        if weatherProblem {
            cards.append(
                AdminHealthCard(
                    kind: .weather, status: "Attention", severity: .warning,
                    detail: weather?.providerHealth?.status.map(adminEnumTitle) ?? "Provider needs attention"))
        } else if weather?.enabled == false {
            cards.append(AdminHealthCard(kind: .weather, status: "Disabled", severity: .neutral, detail: "Weather enrichment is disabled."))
        } else {
            cards.append(AdminHealthCard(kind: .weather, status: "Ready", severity: .ok, detail: "Weather provider is available."))
        }

        let badge = mapMatchingBadge
        let running = health.mapMatching?.status?.worker?.running == true
        let matchingStatus: String
        let matchingSeverity: AdminSeverity
        switch badge {
        case "HEALTHY": (matchingStatus, matchingSeverity) = (running ? "Processing" : "Operational", running ? .info : .ok)
        case "UNKNOWN": (matchingStatus, matchingSeverity) = ("No Requests Yet", .neutral)
        case "DISABLED": (matchingStatus, matchingSeverity) = ("Disabled", .neutral)
        case "PROVIDER_UNAVAILABLE", "CONFIG_ERROR": (matchingStatus, matchingSeverity) = (adminEnumTitle(badge), .problem)
        default: (matchingStatus, matchingSeverity) = (adminEnumTitle(badge.replacingOccurrences(of: " ", with: "_")), .warning)
        }
        let matching = health.mapMatching
        let matchingDetail =
            matching?.enabled != true
            ? "Optional map matching is disabled."
            : matching?.configured != true
                ? "Valhalla is not configured."
                : matching?.providerHealth?.lastSuccessAt.map { "Last Valhalla success \(format($0))" }
                    ?? "No Valhalla requests observed yet."
        cards.append(AdminHealthCard(kind: .mapMatching, status: matchingStatus, severity: matchingSeverity, detail: matchingDetail))

        let security = securityWarnings
        cards.append(
            AdminHealthCard(
                kind: .security, status: security.isEmpty ? "Ready" : "Action Needed",
                severity: security.isEmpty ? .ok : .warning,
                detail: security.first ?? "No configuration warnings."))
        return cards
    }

    static func geocodingSeverity(_ status: String) -> AdminSeverity {
        switch status {
        case "HEALTHY": return .ok
        case "DEGRADED", "NOT_CONFIGURED": return .warning
        case "CIRCUIT_OPEN": return .problem
        default: return .neutral
        }
    }

    /// The weather line: what the provider is doing now.
    public var weatherStatusText: String {
        guard let weather = weatherStatus else { return "Unknown" }
        if weather.processing?.running == true { return "Processing weather" }
        switch weather.providerHealth?.status {
        case "HEALTHY": return "Operational"
        case "PROVIDER_QUOTA_EXCEEDED": return "Open-Meteo quota reached"
        case "INTERNAL_QUOTA_EXCEEDED": return "Internal quota reached"
        case "PROVIDER_UNAVAILABLE": return "Provider unavailable"
        case "CONFIG_ERROR": return "Configuration error"
        default: return weather.enabled == true ? "Unknown" : "Disabled"
        }
    }
}

// MARK: - Users

/// A user deletion: the user is locked out at once and the data goes in the background (`UserDeletionResponse`).
public struct UserDeletion: Decodable, Equatable, Sendable {
    /// QUEUED, RUNNING, FAILED or COMPLETED.
    public var status: String
    /// WAITING, TIMELINE, LOCATION_DATA, GPS_POINTS or FINALIZING.
    public var phase: String?
    public var deletedGpsPoints: Int64?
    public var attempts: Int?
    public var lastError: String?
    public var requestedAt: Date?
    public var completedAt: Date?

    public init(status: String, phase: String? = nil, deletedGpsPoints: Int64? = nil, lastError: String? = nil) {
        self.status = status
        self.phase = phase
        self.deletedGpsPoints = deletedGpsPoints
        self.lastError = lastError
    }

    public var isFailed: Bool { status == "FAILED" }
    public var isDone: Bool { status == "COMPLETED" }

    public var title: String {
        switch status {
        case "QUEUED": return "Queued for deletion"
        case "RUNNING": return "Deleting"
        case "FAILED": return "Deletion failed"
        case "COMPLETED": return "Deleted"
        default: return adminEnumTitle(status)
        }
    }

    /// What it is doing ("Deleting GPS points · 12,000 GPS points deleted").
    public var progress: String? {
        var parts: [String] = []
        switch phase {
        case "WAITING": parts.append("Waiting for timeline processing to finish")
        case "TIMELINE": parts.append("Deleting timeline")
        case "LOCATION_DATA": parts.append("Deleting places and location data")
        case "GPS_POINTS": parts.append("Deleting GPS points")
        case "FINALIZING": parts.append("Finishing")
        default: break
        }
        if let points = deletedGpsPoints, points > 0 { parts.append("\(points.formatted()) GPS points deleted") }
        return parts.isEmpty ? nil : parts.joined(separator: " · ")
    }
}

/// A user in the admin list, and with `details` its page (`UserListResponse`, `UserDetailsResponse`).
public struct AdminUser: Decodable, Equatable, Sendable, Identifiable {
    public var id: String
    public var email: String
    public var fullName: String?
    /// "ADMIN" or "USER".
    public var role: String
    public var active: Bool
    public var createdAt: Date?
    public var updatedAt: Date?
    public var gpsPointsCount: Int64?
    public var linkedOidcProviders: [String]?
    /// Set while the user is being deleted (or the deletion failed).
    public var deletion: UserDeletion?
    // The user's page only:
    public var emailVerified: Bool?
    public var avatar: String?
    public var timezone: String?
    public var lastGpsPointAt: Date?
    public var hasPassword: Bool?

    public init(
        id: String, email: String, fullName: String? = nil, role: String = "USER", active: Bool = true,
        deletion: UserDeletion? = nil
    ) {
        self.id = id
        self.email = email
        self.fullName = fullName
        self.role = role
        self.active = active
        self.deletion = deletion
    }

    public var isAdmin: Bool { role.uppercased() == "ADMIN" }

    private enum CodingKeys: String, CodingKey {
        case id, email, fullName, role, active, isActive, createdAt, updatedAt, gpsPointsCount, linkedOidcProviders,
            deletion, emailVerified, avatar, timezone, lastGpsPointAt, hasPassword
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        email = try container.decodeIfPresent(String.self, forKey: .email) ?? ""
        fullName = try container.decodeIfPresent(String.self, forKey: .fullName)
        role = try container.decodeIfPresent(String.self, forKey: .role) ?? "USER"
        // Lombok's `isActive` reaches JSON as "active".
        active =
            try container.decodeIfPresent(Bool.self, forKey: .active)
            ?? container.decodeIfPresent(Bool.self, forKey: .isActive) ?? true
        createdAt = try container.decodeIfPresent(Date.self, forKey: .createdAt)
        updatedAt = try container.decodeIfPresent(Date.self, forKey: .updatedAt)
        gpsPointsCount = try container.decodeIfPresent(Int64.self, forKey: .gpsPointsCount)
        linkedOidcProviders = try container.decodeIfPresent([String].self, forKey: .linkedOidcProviders)
        deletion = try container.decodeIfPresent(UserDeletion.self, forKey: .deletion)
        emailVerified = try container.decodeIfPresent(Bool.self, forKey: .emailVerified)
        avatar = try container.decodeIfPresent(String.self, forKey: .avatar)
        timezone = try container.decodeIfPresent(String.self, forKey: .timezone)
        lastGpsPointAt = try container.decodeIfPresent(Date.self, forKey: .lastGpsPointAt)
        hasPassword = try container.decodeIfPresent(Bool.self, forKey: .hasPassword)
    }
}

// MARK: - Invitations

public struct AdminInvitation: Decodable, Equatable, Sendable, Identifiable {
    public struct Person: Decodable, Equatable, Sendable {
        public var id: String?
        public var email: String?
        public var fullName: String?
    }

    public var id: String
    public var token: String
    public var createdBy: Person?
    public var createdAt: Date?
    public var expiresAt: Date?
    /// PENDING, USED, EXPIRED or REVOKED.
    public var status: String
    public var usedAt: Date?
    public var usedBy: Person?
    public var revokedAt: Date?

    public var isPending: Bool { status == "PENDING" }

    /// The registration link: the configured base URL, or the server's address (like the web's `window.location.origin`).
    public static func link(token: String, baseURL: String?, server: URL) -> URL? {
        let configured = baseURL?.trimmingCharacters(in: .whitespacesAndNewlines)
        var root: URL?
        if let configured, !configured.isEmpty, let url = URL(string: configured), ["http", "https"].contains(url.scheme?.lowercased()) {
            root = url
        } else if var components = URLComponents(url: server, resolvingAgainstBaseURL: false) {
            // The web UI is served from the server's origin.
            components.path = ""
            components.query = nil
            components.fragment = nil
            root = components.url
        }
        guard let root else { return nil }
        return GeoPulseClient.url("register/invite/\(GeoPulseClient.segment(token))", on: root)
    }
}

public enum InvitationStatus: String, CaseIterable, Sendable {
    case pending = "PENDING"
    case used = "USED"
    case expired = "EXPIRED"
    case revoked = "REVOKED"
    public var title: String { adminEnumTitle(rawValue) }
}

public struct CreatedInvitation: Decodable, Equatable, Sendable {
    public var id: String
    public var token: String
    public var baseUrl: String?
    public var expiresAt: Date?
}

// MARK: - Single sign-on providers

public struct AdminOidcProvider: Decodable, Equatable, Sendable, Identifiable {
    public var name: String
    public var displayName: String?
    public var enabled: Bool
    public var clientId: String?
    public var hasClientSecret: Bool?
    public var discoveryUrl: String?
    public var icon: String?
    public var scopes: String?
    /// ENVIRONMENT or DATABASE.
    public var source: String?
    /// Also defined in environment variables: deleting reverts to that configuration.
    public var hasEnvironmentConfig: Bool?
    public var metadataValid: Bool?
    public var metadataCachedAt: Date?
    public var createdAt: Date?
    public var updatedAt: Date?

    public var id: String { name }
    /// Environment-only: it can't be deleted here (remove it from the environment instead).
    public var isEnvironmentOnly: Bool { source == "ENVIRONMENT" }
    public var revertsToEnvironment: Bool { source == "DATABASE" && hasEnvironmentConfig == true }
}

/// The provider form (OidcProviderDialog.vue).
public struct OidcProviderDraft: Equatable, Sendable {
    public var name: String
    public var displayName: String
    public var enabled: Bool
    public var clientId: String
    /// Empty when editing keeps the stored secret.
    public var clientSecret: String
    public var discoveryUrl: String
    public var icon: String
    public var scopes: String
    public let editing: Bool
    /// Editing a provider with a stored secret: leaving the field empty keeps it.
    public let hadSecret: Bool

    public init(editing provider: AdminOidcProvider? = nil) {
        name = provider?.name ?? ""
        displayName = provider?.displayName ?? ""
        enabled = provider?.enabled ?? true
        clientId = provider?.clientId ?? ""
        clientSecret = ""
        discoveryUrl = provider?.discoveryUrl ?? ""
        icon = provider?.icon ?? ""
        scopes = provider?.scopes ?? "openid profile email"
        editing = provider != nil
        hadSecret = provider?.hasClientSecret == true
    }

    private func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    public var problem: String? {
        if !editing {
            let name = trimmed(self.name)
            if name.count < 2 || name.count > 50 { return "Enter a provider name of 2 to 50 characters." }
            if name.range(of: "^[a-z0-9-]+$", options: .regularExpression) == nil {
                return "The name may only have lowercase letters, digits and hyphens."
            }
        }
        if !(2...100).contains(trimmed(displayName).count) { return "Enter a display name of 2 to 100 characters." }
        if trimmed(clientId).isEmpty { return "Enter the client ID." }
        if trimmed(clientSecret).isEmpty && !editing { return "Enter the client secret." }
        let discovery = trimmed(discoveryUrl)
        guard let url = URL(string: discovery), ["http", "https"].contains(url.scheme?.lowercased()), url.host != nil else {
            return "Enter the discovery URL (https://…/.well-known/openid-configuration)."
        }
        return nil
    }

    func body() throws -> Data {
        if let problem { throw APIError.invalidResponse(problem) }
        var body: [String: Any] = [
            "displayName": trimmed(displayName), "enabled": enabled, "clientId": trimmed(clientId),
            "discoveryUrl": trimmed(discoveryUrl), "icon": trimmed(icon),
            "scopes": trimmed(scopes).isEmpty ? "openid profile email" : trimmed(scopes)
        ]
        if !editing { body["name"] = trimmed(name) }
        if !trimmed(clientSecret).isEmpty { body["clientSecret"] = trimmed(clientSecret) }
        return try JSONSerialization.data(withJSONObject: body)
    }

    /// The update body to turn a provider on or off without touching the rest (the secret stays).
    static func toggleBody(_ provider: AdminOidcProvider, enabled: Bool) throws -> Data {
        var body: [String: Any] = ["enabled": enabled]
        for (key, value) in [
            ("displayName", provider.displayName), ("clientId", provider.clientId),
            ("discoveryUrl", provider.discoveryUrl), ("icon", provider.icon), ("scopes", provider.scopes)
        ] {
            if let value { body[key] = value }
        }
        return try JSONSerialization.data(withJSONObject: body)
    }
}

public struct OidcProviderTest: Decodable, Equatable, Sendable {
    public var success: Bool
    public var detail: String?
    public var authorizationEndpoint: String?
    public var tokenEndpoint: String?
    public var userinfoEndpoint: String?
    public var jwksUri: String?
    public var issuer: String?
    public var errorType: String?
    public var errorDetails: String?
}

// MARK: - Audit logs

public struct AuditLogEntry: Decodable, Equatable, Sendable, Identifiable {
    public var id: Int64
    public var timestamp: Date
    public var adminUserId: String?
    public var adminEmail: String?
    public var actionType: String
    public var targetType: String?
    public var targetId: String?
    public var details: [String: JSONValue]?
    public var ipAddress: String?

    public var actionTitle: String { adminEnumTitle(actionType) }
}

/// The filters of the audit log. The server filters action, target and dates; the admin email is matched on the
/// loaded entries, like the web.
public struct AuditLogFilter: Equatable, Sendable {
    public var actionType: String?
    public var targetType: String?
    public var from: Date?
    /// Inclusive day: entries up to the end of it.
    public var to: Date?
    public var adminEmail = ""

    public init(actionType: String? = nil, targetType: String? = nil, from: Date? = nil, to: Date? = nil) {
        self.actionType = actionType
        self.targetType = targetType
        self.from = from
        self.to = to
    }

    public static let actionTypes = [
        "SETTING_CHANGED", "SETTING_RESET", "ADMIN_SETTINGS_EXPORTED", "ADMIN_SETTINGS_IMPORTED",
        "ADMIN_FULL_BACKUP_CREATED", "ADMIN_FULL_BACKUP_DOWNLOADED", "ADMIN_FULL_BACKUP_IMPORTED", "ADMIN_FULL_BACKUP_DELETED",
        "ADMIN_FULL_RESTORE_RETRIED", "ADMIN_FULL_RESTORE_DISCARDED", "USER_ENABLED", "USER_DISABLED",
        "USER_DELETION_REQUESTED", "USER_DELETED", "USER_ROLE_CHANGED", "USER_PASSWORD_RESET", "OIDC_PROVIDER_CREATED",
        "OIDC_PROVIDER_UPDATED", "OIDC_PROVIDER_DELETED", "OIDC_PROVIDER_RESET", "INVITATION_CREATED", "INVITATION_REVOKED",
        "API_TOKEN_CREATED", "API_TOKEN_UPDATED", "API_TOKEN_REVOKED", "API_TOKEN_ADMIN_REVOKED",
        "TIMELINE_REGENERATION_CAMPAIGN_CREATED", "TIMELINE_REGENERATION_CAMPAIGN_RETRIED",
        "MAP_MATCHING_HISTORICAL_REBUILD", "MAP_MATCHING_CACHE_CLEARED", "GEOCODING_CACHE_PURGED", "ADMIN_LOGIN"
    ]
    public static let targetTypes = [
        "SETTING", "USER", "OIDC_PROVIDER", "INVITATION", "API_TOKEN",
        "TIMELINE_REGENERATION_CAMPAIGN", "BACKUP"
    ]

    public var isEmpty: Bool { actionType == nil && targetType == nil && from == nil && to == nil && adminEmail.isEmpty }

    func query(calendar: Calendar) -> [URLQueryItem] {
        var items: [URLQueryItem] = []
        if let actionType { items.append(URLQueryItem(name: "actionType", value: actionType)) }
        if let targetType { items.append(URLQueryItem(name: "targetType", value: targetType)) }
        func millis(_ date: Date) -> String { String(Int64((date.timeIntervalSince1970 * 1000).rounded())) }
        if let from { items.append(URLQueryItem(name: "from", value: millis(calendar.startOfDay(for: from)))) }
        if let to, let end = calendar.date(byAdding: .day, value: 1, to: calendar.startOfDay(for: to)) {
            items.append(URLQueryItem(name: "to", value: millis(end.addingTimeInterval(-0.001))))
        }
        return items
    }

    public func matches(_ entry: AuditLogEntry) -> Bool {
        let email = adminEmail.trimmingCharacters(in: .whitespaces)
        return email.isEmpty || (entry.adminEmail ?? "").localizedCaseInsensitiveContains(email)
    }
}

// MARK: - Timeline regeneration campaigns

public struct RegenerationCampaign: Decodable, Equatable, Sendable, Identifiable {
    public var id: String
    public var campaignKey: String
    public var affectedFrom: Date?
    public var reason: String?
    /// RELEASE or ADMIN.
    public var source: String?
    /// ACTIVE, COMPLETED or CANCELLED.
    public var status: String
    public var totalUsers: Int
    public var pendingUsers: Int
    public var runningUsers: Int
    public var completedUsers: Int
    public var failedUsers: Int
    public var skippedUsers: Int
    public var createdAt: Date?
    public var updatedAt: Date?
    public var completedAt: Date?

    public var processed: Int { completedUsers + failedUsers + skippedUsers }
    public var fraction: Double { totalUsers > 0 ? Double(processed) / Double(totalUsers) : 1 }
}

public struct RegenerationCampaignUser: Decodable, Equatable, Sendable, Identifiable {
    public var id: Int64
    public var userId: String?
    public var email: String?
    public var fullName: String?
    /// PENDING, RUNNING, COMPLETED, FAILED or SKIPPED.
    public var status: String
    public var attempts: Int?
    public var lastError: String?
    public var nextAttemptAt: Date?
}

public struct RegenerationCampaignDetails: Decodable, Equatable, Sendable {
    public var campaign: RegenerationCampaign
    public var inProgressUsers: [RegenerationCampaignUser]?
    public var failedUsers: [RegenerationCampaignUser]?
}

public struct RegenerationPreview: Decodable, Equatable, Sendable {
    public var affectedFrom: Date?
    public var affectedUsers: Int
}

/// The create form: a key, a cutoff and the reason users see. Creating needs a preview of the same cutoff.
public struct RegenerationCampaignDraft: Equatable, Sendable {
    public var campaignKey: String
    public var affectedFrom: Date
    public var reason = ""

    public init(now: Date = .now) {
        let format = Date.ISO8601FormatStyle(timeZone: .gmt).year().month().day().time(includingFractionalSeconds: false)
        let stamp = now.formatted(format).replacingOccurrences(of: "-", with: "").replacingOccurrences(of: ":", with: "")
            .replacingOccurrences(of: "T", with: "").replacingOccurrences(of: "Z", with: "")
        campaignKey = "admin-\(stamp)"
        affectedFrom = now.addingTimeInterval(-7 * 86_400)
    }

    public var problem: String? {
        if campaignKey.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "Enter a campaign key." }
        if reason.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "Explain why timelines must be regenerated." }
        return nil
    }

    static func instant(_ date: Date) -> String {
        date.formatted(Date.ISO8601FormatStyle(includingFractionalSeconds: false))
    }
}

// MARK: - Client

extension GeoPulseClient {
    public func adminDashboard() async throws -> AdminDashboard {
        try await authorizedJSON("api/v1/admin/dashboard")
    }

    // Users

    /// A page of users, newest first; `search` matches email or name.
    public func adminUsers(search: String = "", page: Int = 0, size: Int = 25) async throws -> AdminPage<AdminUser> {
        var query = [
            URLQueryItem(name: "page", value: String(page)), URLQueryItem(name: "size", value: String(size)),
            URLQueryItem(name: "sortBy", value: "createdAt"), URLQueryItem(name: "sortDirection", value: "desc")
        ]
        let search = search.trimmingCharacters(in: .whitespacesAndNewlines)
        if !search.isEmpty { query.append(URLQueryItem(name: "search", value: search)) }
        return try await authorizedJSON("api/v1/admin/users", query: query)
    }

    public func adminUser(id: String) async throws -> AdminUser {
        try await authorizedJSON("api/v1/admin/users/\(Self.segment(id))")
    }

    public func setUserActive(id: String, active: Bool) async throws {
        _ = try await authorized(
            "api/v1/admin/users/\(Self.segment(id))/status", method: "PUT", query: [],
            body: try JSONSerialization.data(withJSONObject: ["active": active]))
    }

    /// `role`: "ADMIN" or "USER".
    public func setUserRole(id: String, role: String) async throws {
        _ = try await authorized(
            "api/v1/admin/users/\(Self.segment(id))/role", method: "PUT", query: [],
            body: try JSONSerialization.data(withJSONObject: ["role": role]))
    }

    /// A new temporary password for the user (shown once).
    public func resetUserPassword(id: String) async throws -> String {
        struct Reset: Decodable { var temporaryPassword: String }
        let reset: Reset = try await authorizedJSON(
            "api/v1/admin/users/\(Self.segment(id))/password-resets", method: "POST",
            body: Data("{}".utf8))
        return reset.temporaryPassword
    }

    /// Starts deleting a user: locked out now, data deleted in the background.
    public func deleteUser(id: String) async throws -> UserDeletion {
        try await authorizedJSON("api/v1/admin/users/\(Self.segment(id))", method: "DELETE")
    }

    public func userDeletion(id: String) async throws -> UserDeletion {
        try await authorizedJSON("api/v1/admin/users/\(Self.segment(id))/deletion")
    }

    public func retryUserDeletion(id: String) async throws -> UserDeletion {
        try await authorizedJSON("api/v1/admin/users/\(Self.segment(id))/deletion/retries", method: "POST", body: Data("{}".utf8))
    }

    public func userAPITokens(userId: String, page: Int = 0, size: Int = 50) async throws -> AdminPage<APIToken> {
        try await authorizedJSON(
            "api/v1/admin/api-tokens",
            query: [
                URLQueryItem(name: "userId", value: userId), URLQueryItem(name: "page", value: String(page)),
                URLQueryItem(name: "size", value: String(size))
            ])
    }

    public func adminRevokeAPIToken(id: String) async throws {
        _ = try await authorized("api/v1/admin/api-tokens/\(Self.segment(id))", method: "DELETE", query: [], body: nil)
    }

    // Invitations

    public func invitations(status: InvitationStatus? = nil, page: Int = 0, size: Int = 50) async throws -> AdminPage<AdminInvitation> {
        var query = [URLQueryItem(name: "page", value: String(page)), URLQueryItem(name: "size", value: String(size))]
        if let status { query.append(URLQueryItem(name: "status", value: status.rawValue)) }
        return try await authorizedJSON("api/v1/admin/invitations", query: query)
    }

    /// The public base URL for invitation links; nil when it isn't configured.
    public func invitationBaseURL() async throws -> String? {
        struct Base: Decodable { var baseUrl: String? }
        let base: Base = try await authorizedJSON("api/v1/admin/invitations/base-url")
        return base.baseUrl.flatMap { $0.isEmpty ? nil : $0 }
    }

    /// `expiresAt`: nil for the server's default.
    public func createInvitation(expiresAt: Date?) async throws -> CreatedInvitation {
        var body: [String: Any] = [:]
        if let expiresAt { body["expiresAt"] = RegenerationCampaignDraft.instant(expiresAt) }
        return try await authorizedJSON(
            "api/v1/admin/invitations", method: "POST",
            body: try JSONSerialization.data(withJSONObject: body))
    }

    public func revokeInvitation(id: String) async throws {
        _ = try await authorized("api/v1/admin/invitations/\(Self.segment(id))", method: "DELETE", query: [], body: nil)
    }

    // Single sign-on providers

    public func adminOidcProviders() async throws -> [AdminOidcProvider] {
        try await authorizedJSON("api/v1/admin/oidc-providers")
    }

    public func createOidcProvider(_ draft: OidcProviderDraft) async throws -> AdminOidcProvider {
        try await authorizedJSON("api/v1/admin/oidc-providers", method: "POST", body: try draft.body())
    }

    public func updateOidcProvider(name: String, _ draft: OidcProviderDraft) async throws -> AdminOidcProvider {
        try await authorizedJSON("api/v1/admin/oidc-providers/\(Self.segment(name))", method: "PUT", body: try draft.body())
    }

    public func setOidcProviderEnabled(_ provider: AdminOidcProvider, enabled: Bool) async throws -> AdminOidcProvider {
        try await authorizedJSON(
            "api/v1/admin/oidc-providers/\(Self.segment(provider.name))", method: "PUT",
            body: try OidcProviderDraft.toggleBody(provider, enabled: enabled))
    }

    /// Deletes a custom provider, or the database copy of one also in the environment (it reverts to that).
    public func deleteOidcProvider(name: String) async throws {
        _ = try await authorized("api/v1/admin/oidc-providers/\(Self.segment(name))", method: "DELETE", query: [], body: nil)
    }

    public func testOidcProvider(name: String) async throws -> OidcProviderTest {
        // A failed connection is a 200 with `success: false`; some servers answer it with an error status.
        let result = try await authorizedResult(
            "api/v1/admin/oidc-providers/\(Self.segment(name))/connection-tests",
            method: "POST", query: [], body: Data("{}".utf8))
        if let test: OidcProviderTest = try? Self.decode(result.body), test.success || test.errorType != nil || test.detail != nil {
            return test
        }
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        return try Self.decode(result.body)
    }

    // Audit logs

    public func auditLogs(
        _ filter: AuditLogFilter, page: Int = 0, size: Int = 50,
        calendar: Calendar = .current
    ) async throws -> AdminPage<AuditLogEntry> {
        try await authorizedJSON(
            "api/v1/admin/audit-logs",
            query: filter.query(calendar: calendar) + [
                URLQueryItem(name: "page", value: String(page)), URLQueryItem(name: "size", value: String(size))
            ])
    }

    // Timeline regeneration campaigns

    public func regenerationCampaigns() async throws -> [RegenerationCampaign] {
        try await authorizedJSON("api/v1/admin/timeline-regeneration-campaigns")
    }

    public func regenerationCampaign(id: String) async throws -> RegenerationCampaignDetails {
        try await authorizedJSON("api/v1/admin/timeline-regeneration-campaigns/\(Self.segment(id))")
    }

    /// How many users have GPS data at or after the cutoff.
    public func previewRegenerationCampaign(affectedFrom: Date) async throws -> RegenerationPreview {
        try await authorizedJSON(
            "api/v1/admin/timeline-regeneration-campaigns/preview", method: "POST",
            body: try JSONSerialization.data(withJSONObject: [
                "affectedFrom": RegenerationCampaignDraft.instant(affectedFrom)
            ]))
    }

    public func createRegenerationCampaign(_ draft: RegenerationCampaignDraft) async throws -> RegenerationCampaign {
        if let problem = draft.problem { throw APIError.invalidResponse(problem) }
        return try await authorizedJSON(
            "api/v1/admin/timeline-regeneration-campaigns", method: "POST",
            body: try JSONSerialization.data(withJSONObject: [
                "campaignKey": draft.campaignKey.trimmingCharacters(in: .whitespacesAndNewlines),
                "affectedFrom": RegenerationCampaignDraft.instant(draft.affectedFrom),
                "reason": draft.reason.trimmingCharacters(in: .whitespacesAndNewlines)
            ]))
    }

    public func retryRegenerationCampaign(id: String) async throws -> RegenerationCampaign {
        try await authorizedJSON(
            "api/v1/admin/timeline-regeneration-campaigns/\(Self.segment(id))/retry-failed",
            method: "POST", body: Data("{}".utf8))
    }
}

/// Follows a user's deletion until it is done or failed, like the admin pages show it: a poll every `interval`; a
/// poll that fails for a moment is tried again; a lost session or cancelling the task ends the follow.
public struct UserDeletionFollower: Sendable {
    public typealias Sleep = @Sendable (Duration) async throws -> Void

    private let poll: @Sendable () async throws -> UserDeletion
    private let interval: Duration
    private let sleep: Sleep

    public init(
        client: GeoPulseClient, userId: String, interval: Duration = .seconds(2),
        sleep: @escaping Sleep = { try await Task.sleep(for: $0) }
    ) {
        self.init(poll: { try await client.userDeletion(id: userId) }, interval: interval, sleep: sleep)
    }

    init(poll: @escaping @Sendable () async throws -> UserDeletion, interval: Duration = .seconds(2), sleep: @escaping Sleep) {
        self.poll = poll
        self.interval = interval
        self.sleep = sleep
    }

    /// Calls `update` with each new state and returns the last one (done or failed), or nil when the follow ended
    /// first.
    public func follow(_ deletion: UserDeletion, update: @Sendable (UserDeletion) async -> Void) async -> UserDeletion? {
        var current = deletion
        while !current.isDone, !current.isFailed {
            do {
                try await sleep(interval)
                current = try await poll()
                await update(current)
            } catch let error as APIError where error == .signedOut {
                return nil
            } catch is CancellationError {
                return nil
            } catch {
                if Task.isCancelled { return nil }
            }
        }
        return current
    }
}
