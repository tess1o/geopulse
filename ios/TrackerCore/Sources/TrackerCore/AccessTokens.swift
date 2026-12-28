import Foundation

// The Security section's access: personal API tokens (ApiTokensManagement.vue, apiTokenScopes.js) and the single
// sign-on accounts linked to the user (OidcManagement.vue).

// MARK: - API tokens

/// `GET /api-tokens` (`ApiTokenResponse`).
public struct APIToken: Decodable, Equatable, Sendable, Identifiable {
    public var id: String
    public var name: String?
    /// The token's first characters ("gp_ab12…").
    public var preview: String?
    public var createdAt: Date?
    public var expiresAt: Date?
    public var revokedAt: Date?
    public var lastUsedAt: Date?
    /// "ACTIVE", "EXPIRED" or "REVOKED".
    public var status: String?
    public var scopes: [String]?

    public init(
        id: String, name: String? = nil, preview: String? = nil, createdAt: Date? = nil, expiresAt: Date? = nil,
        revokedAt: Date? = nil, lastUsedAt: Date? = nil, status: String? = nil, scopes: [String]? = nil
    ) {
        self.id = id
        self.name = name
        self.preview = preview
        self.createdAt = createdAt
        self.expiresAt = expiresAt
        self.revokedAt = revokedAt
        self.lastUsedAt = lastUsedAt
        self.status = status
        self.scopes = scopes
    }

    public var isActive: Bool { status?.uppercased() == "ACTIVE" }

    public var statusText: String {
        switch status?.uppercased() {
        case "ACTIVE": return "Active"
        case "EXPIRED": return "Expired"
        case "REVOKED": return "Revoked"
        default: return status ?? ""
        }
    }

    /// "Read only", "Home Assistant", or the scopes of a custom token ("Read, Export").
    public var accessText: String {
        let scopes = scopes ?? []
        let preset = TokenAccess.preset(for: scopes)
        guard preset == .custom else { return preset.title }
        return scopes.map(TokenAccess.scopeTitle).joined(separator: ", ")
    }

    /// Active tokens first (newest first), then the expired and revoked ones.
    public static func sorted(_ tokens: [APIToken]) -> [APIToken] {
        tokens.sorted { a, b in
            if a.isActive != b.isActive { return a.isActive }
            return (a.createdAt ?? .distantPast) > (b.createdAt ?? .distantPast)
        }
    }
}

/// What a token may do: a preset, or scopes chosen one by one. Scopes are fixed once the token exists.
public enum TokenAccess: String, CaseIterable, Sendable, Identifiable {
    case full, readOnly, homeAssistant, backup, custom

    public var id: String { rawValue }

    public static let scopes = ["read", "write", "gps:ingest", "export", "import"]
    public static let fullScope = "all"

    /// Nil for custom (the chosen scopes are used).
    public var scopes: [String]? {
        switch self {
        case .full: return [Self.fullScope]
        case .readOnly: return ["read"]
        case .homeAssistant: return ["read", "gps:ingest"]
        case .backup: return ["read", "export"]
        case .custom: return nil
        }
    }

    public var title: String {
        switch self {
        case .full: return "Full Access"
        case .readOnly: return "Read Only"
        case .homeAssistant: return "Home Assistant"
        case .backup: return "Backup"
        case .custom: return "Custom"
        }
    }

    public var summary: String {
        switch self {
        case .full: return "Everything you can do, including managing API tokens and, for admins, the admin area."
        case .readOnly: return "View your data and use MCP clients. Cannot change anything."
        case .homeAssistant: return "Read your data and send locations from Home Assistant."
        case .backup: return "Read your data and create and download exports."
        case .custom: return "Choose individual permissions."
        }
    }

    /// The preset with exactly these scopes, or custom.
    public static func preset(for scopes: [String]) -> TokenAccess {
        allCases.first { $0.scopes.map { Set($0) == Set(scopes) && $0.count == scopes.count } ?? false } ?? .custom
    }

    /// The scopes to send: the preset's, or the checked ones in the server's order.
    public func scopes(custom: Set<String>) -> [String] {
        scopes ?? Self.scopes.filter(custom.contains)
    }

    /// A checkbox change in the custom picker: writing without reading is rarely useful, so Write also checks
    /// Read; unchecking Read leaves Write as chosen.
    public static func toggle(_ scope: String, on: Bool, in chosen: Set<String>) -> Set<String> {
        var next = chosen
        if on {
            next.insert(scope)
            if scope == "write" { next.insert("read") }
        } else {
            next.remove(scope)
        }
        return next
    }

    public static func scopeTitle(_ scope: String) -> String {
        switch scope {
        case "all": return "Full Access"
        case "read": return "Read"
        case "write": return "Write"
        case "gps:ingest": return "Send Locations"
        case "export": return "Export"
        case "import": return "Import"
        default: return scope
        }
    }

    public static func scopeSummary(_ scope: String) -> String {
        switch scope {
        case "read": return "View timeline, places, statistics, friends and settings."
        case "write": return "Change or delete data and settings."
        case "gps:ingest": return "Send GPS points with this token."
        case "export": return "Create and download exports."
        case "import": return "Import files that add data. Imports that replace existing data also need Write."
        default: return ""
        }
    }
}

/// Creating a token, or renaming one and changing when it expires.
public struct TokenDraft: Equatable, Sendable {
    public var name: String
    public var expires: Bool
    public var expiresAt: Date
    public var access: TokenAccess
    public var customScopes: Set<String>
    /// Editing an existing token: scopes stay as they are.
    public let editing: Bool

    public init(now: Date = Date()) {
        name = ""
        expires = false
        expiresAt = now.addingTimeInterval(90 * 86_400)
        access = .readOnly
        customScopes = ["read"]
        editing = false
    }

    public init(editing token: APIToken, now: Date = Date()) {
        name = token.name ?? ""
        expires = token.expiresAt != nil
        expiresAt = token.expiresAt ?? now.addingTimeInterval(90 * 86_400)
        access = TokenAccess.preset(for: token.scopes ?? [])
        customScopes = Set(token.scopes ?? [])
        editing = true
    }

    public var problem: String? {
        let trimmed = name.trimmingCharacters(in: .whitespaces)
        if trimmed.isEmpty { return "Token name is required" }
        if trimmed.count > 120 { return "Token name can't be longer than 120 characters" }
        if !editing && access.scopes(custom: customScopes).isEmpty { return "Choose at least one permission" }
        return nil
    }

    /// `POST /api-tokens` (with scopes) or `PUT /api-tokens/{id}` (name and expiry only). No expiry is null.
    public func request() throws -> Data {
        var body: [String: Any] = [
            "name": name.trimmingCharacters(in: .whitespaces),
            "expiresAt": expires ? GeoPulseClient.instant(expiresAt) : NSNull()
        ]
        if !editing { body["scopes"] = access.scopes(custom: customScopes) }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }
}

/// `POST /api-tokens` answers the token once, with its secret.
public struct CreatedAPIToken: Decodable, Equatable, Sendable {
    public var apiToken: APIToken?
    public var token: String
}

// MARK: - Single sign-on

/// A provider the server offers (`GET /auth/oidc/providers`).
public struct OIDCProvider: Decodable, Equatable, Sendable, Identifiable {
    public var name: String
    public var displayName: String?
    /// An icon URL, or an icon class of the web's icon font.
    public var icon: String?
    public var id: String { name }
    public var title: String { displayName.flatMap { $0.isEmpty ? nil : $0 } ?? name.capitalized }

    public init(name: String, displayName: String? = nil, icon: String? = nil) {
        self.name = name
        self.displayName = displayName
        self.icon = icon
    }
}

/// A provider linked to the user (`GET /auth/oidc/connections`).
public struct OIDCConnection: Decodable, Equatable, Sendable, Identifiable {
    public var providerName: String
    public var providerDisplayName: String?
    public var providerIcon: String?
    /// The account's name at the provider.
    public var displayName: String?
    public var email: String?
    public var id: String { providerName }
    public var title: String { providerDisplayName ?? providerName }
    /// Who is signed in there: the email, else the name.
    public var account: String? { [email, displayName].compactMap { $0?.isEmpty == false ? $0 : nil }.first }
}

public enum SignInMethods {
    /// The providers not linked yet.
    public static func linkable(_ providers: [OIDCProvider], linked: [OIDCConnection]) -> [OIDCProvider] {
        let names = Set(linked.map(\.providerName))
        return providers.filter { !names.contains($0.name) }
    }

    /// A linked account can go when another way to sign in stays: a password, or another linked account.
    public static func canUnlink(hasPassword: Bool, linkedCount: Int) -> Bool {
        hasPassword || linkedCount > 1
    }

    /// The icon to draw for a provider: only an http(s) image URL; icon-font classes have no native image.
    public static func iconURL(_ icon: String?) -> URL? {
        guard let icon, let url = URL(string: icon), ["http", "https"].contains(url.scheme?.lowercased() ?? "") else { return nil }
        return url
    }
}

// MARK: - Requests

extension GeoPulseClient {
    public func apiTokens() async throws -> [APIToken] {
        try await authorizedJSON("api/v1/api-tokens")
    }

    public func createAPIToken(_ draft: TokenDraft) async throws -> CreatedAPIToken {
        try await authorizedJSON("api/v1/api-tokens", method: "POST", body: try draft.request())
    }

    public func updateAPIToken(id: String, _ draft: TokenDraft) async throws {
        _ = try await authorized("api/v1/api-tokens/\(id)", method: "PUT", query: [], body: try draft.request())
    }

    public func revokeAPIToken(id: String) async throws {
        _ = try await authorized("api/v1/api-tokens/\(id)", method: "DELETE", query: [], body: nil)
    }

    /// Needs no session: the sign-in page lists them too.
    public func oidcProviders() async throws -> [OIDCProvider] {
        let result = try await send(jsonRequest("api/v1/auth/oidc/providers", method: "GET"))
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        return try Self.decode(result.body)
    }

    public func oidcConnections() async throws -> [OIDCConnection] {
        try await authorizedJSON("api/v1/auth/oidc/connections")
    }

    public func unlinkOIDC(provider: String) async throws {
        _ = try await authorized("api/v1/auth/oidc/connections/\(Self.segment(provider))", method: "DELETE", query: [], body: nil)
    }

    /// Starts linking a provider: the address of the provider's sign-in. The provider sends the browser back to the
    /// web UI, which completes the link and then opens `redirectPath`.
    public func startOIDCLink(provider: String, redirectPath: String) async throws -> URL {
        struct Started: Decodable { var authorizationUrl: String }
        let started: Started = try await authorizedJSON(
            "api/v1/auth/oidc/connections/\(Self.segment(provider))/authorizations", method: "POST",
            query: [URLQueryItem(name: "redirectUri", value: redirectPath)])
        guard let url = URL(string: started.authorizationUrl) else {
            throw APIError.invalidResponse("not a URL: \(started.authorizationUrl)")
        }
        return url
    }
}
