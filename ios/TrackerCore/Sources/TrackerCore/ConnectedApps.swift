import Foundation

// The profile page's Notifications section (NotificationsPreferencesTab.vue) and its Connected Apps (ConnectedAppsTab.vue:
// AIAssistantTab, ImmichTab, MemosTab, McpTab). Stored secrets never come back from the server: Immich and Memos send
// "********" when a key is set, the AI settings a flag; sending the mask (or nothing) back keeps the stored key.

/// The server's placeholder for a stored secret (`SecretMask`).
public let secretMask = "********"

// MARK: - Notifications

/// `GET/PUT /notifications/preferences`: the same document both ways.
public struct NotificationSettings: Codable, Equatable, Sendable {
    /// Where one kind of alert goes.
    public struct Channel: Codable, Equatable, Sendable {
        public var inAppEnabled: Bool
        public var appriseEnabled: Bool
        /// "URLS" (destination URLs) or "KEY_TAG" (a stored Apprise configuration and tag).
        public var routingMode: String
        public var destination: String
        public var appriseConfigKey: String
        public var appriseTag: String

        public init(
            inAppEnabled: Bool = true, appriseEnabled: Bool = false, routingMode: String = "URLS",
            destination: String = "", appriseConfigKey: String = "", appriseTag: String = ""
        ) {
            self.inAppEnabled = inAppEnabled
            self.appriseEnabled = appriseEnabled
            self.routingMode = routingMode
            self.destination = destination
            self.appriseConfigKey = appriseConfigKey
            self.appriseTag = appriseTag
        }

        public init(from decoder: Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            inAppEnabled = try container.decodeIfPresent(Bool.self, forKey: .inAppEnabled) ?? true
            appriseEnabled = try container.decodeIfPresent(Bool.self, forKey: .appriseEnabled) ?? false
            routingMode = try container.decodeIfPresent(String.self, forKey: .routingMode) ?? "URLS"
            destination = try container.decodeIfPresent(String.self, forKey: .destination) ?? ""
            appriseConfigKey = try container.decodeIfPresent(String.self, forKey: .appriseConfigKey) ?? ""
            appriseTag = try container.decodeIfPresent(String.self, forKey: .appriseTag) ?? ""
        }
    }

    public var gpsHealthEnabled: Bool
    /// Minutes without points from any live source before the first alert, 1 to 10,080 (a week).
    public var gpsSilenceMinutes: Int
    public var gpsHealth: Channel
    public var rewindEnabled: Bool
    public var rewind: Channel
    public var whatsNewEnabled: Bool

    public static let silenceRange = 1...10_080

    public init(
        gpsHealthEnabled: Bool = false, gpsSilenceMinutes: Int = 60, gpsHealth: Channel = Channel(),
        rewindEnabled: Bool = false, rewind: Channel = Channel(), whatsNewEnabled: Bool = true
    ) {
        self.gpsHealthEnabled = gpsHealthEnabled
        self.gpsSilenceMinutes = gpsSilenceMinutes
        self.gpsHealth = gpsHealth
        self.rewindEnabled = rewindEnabled
        self.rewind = rewind
        self.whatsNewEnabled = whatsNewEnabled
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        gpsHealthEnabled = try container.decodeIfPresent(Bool.self, forKey: .gpsHealthEnabled) ?? false
        let minutes = try container.decodeIfPresent(Int.self, forKey: .gpsSilenceMinutes) ?? 0
        gpsSilenceMinutes = minutes > 0 ? minutes : 60
        gpsHealth = try container.decodeIfPresent(Channel.self, forKey: .gpsHealth) ?? Channel()
        rewindEnabled = try container.decodeIfPresent(Bool.self, forKey: .rewindEnabled) ?? false
        rewind = try container.decodeIfPresent(Channel.self, forKey: .rewind) ?? Channel()
        whatsNewEnabled = try container.decodeIfPresent(Bool.self, forKey: .whatsNewEnabled) ?? true
    }

    /// "1 hour", "90 minutes", "2 days" for the silence threshold.
    public static func silenceText(_ minutes: Int) -> String {
        if minutes % 1440 == 0 { return minutes == 1440 ? "1 day" : "\(minutes / 1440) days" }
        if minutes % 60 == 0 { return minutes == 60 ? "1 hour" : "\(minutes / 60) hours" }
        return minutes == 1 ? "1 minute" : "\(minutes) minutes"
    }

    /// The thresholds the picker offers, plus the saved one when it is something else.
    public static func silenceChoices(including current: Int) -> [Int] {
        var choices = [15, 30, 60, 120, 180, 360, 720, 1440, 2880, 10_080]
        if !choices.contains(current) {
            choices.append(current)
            choices.sort()
        }
        return choices
    }
}

// MARK: - Immich

/// `GET /integrations/immich`. The API key is the mask when one is stored.
public struct ImmichSettings: Decodable, Equatable, Sendable {
    public var serverUrl: String?
    public var enabled: Bool?
    public var apiKey: String?
}

/// The Immich form. The server requires a URL and a key on every save, enabled or not (`UpdateImmichConfigRequest`).
public struct ImmichForm: Equatable, Sendable {
    public var enabled: Bool
    public var serverUrl: String
    /// A new key; empty keeps the stored one.
    public var apiKey: String
    public let keyStored: Bool

    public init(_ settings: ImmichSettings?) {
        enabled = settings?.enabled ?? false
        serverUrl = settings?.serverUrl ?? ""
        apiKey = ""
        keyStored = !(settings?.apiKey ?? "").isEmpty
    }

    public enum Field: Hashable, Sendable { case serverUrl, apiKey }

    /// The web checks only while enabled; the server also needs both to save it switched off.
    public var problems: [Field: String] {
        var problems: [Field: String] = [:]
        let url = serverUrl.trimmingCharacters(in: .whitespaces)
        if url.isEmpty {
            problems[.serverUrl] = enabled ? "Server URL is required when the integration is on" : "Enter the server URL to save"
        } else if !ConnectedApps.isWebURL(url) {
            problems[.serverUrl] = "Enter a valid URL, like https://photos.example.com"
        }
        if apiKey.trimmingCharacters(in: .whitespaces).isEmpty && !keyStored {
            problems[.apiKey] = enabled ? "API key is required when the integration is on" : "Enter the API key to save"
        }
        return problems
    }

    public var canTest: Bool {
        !serverUrl.trimmingCharacters(in: .whitespaces).isEmpty && (keyStored || !apiKey.trimmingCharacters(in: .whitespaces).isEmpty)
    }

    /// `PUT /integrations/immich`; the mask keeps the stored key.
    public func request() throws -> Data {
        let key = apiKey.trimmingCharacters(in: .whitespaces)
        return try JSONSerialization.data(
            withJSONObject: [
                "serverUrl": serverUrl.trimmingCharacters(in: .whitespaces),
                "apiKey": key.isEmpty ? secretMask : key,
                "enabled": enabled
            ] as [String: Any], options: [.sortedKeys])
    }

    /// `POST /integrations/immich/connection-tests`; without a new key the server tries the stored one.
    public func testRequest() throws -> Data {
        let key = apiKey.trimmingCharacters(in: .whitespaces)
        return try JSONSerialization.data(
            withJSONObject: [
                "serverUrl": serverUrl.trimmingCharacters(in: .whitespaces),
                "apiKey": key.isEmpty ? NSNull() : key
            ] as [String: Any], options: [.sortedKeys])
    }
}

/// The answer of a connection test (Immich or Memos).
public struct ConnectionTestResult: Decodable, Equatable, Sendable {
    public var success: Bool?
    public var status: String?
    public var totalAssets: Int?
    public var memoCount: Int?
    public var details: String?

    public var succeeded: Bool { success == true }

    /// The web's sentences for the status codes (ImmichTab.vue, MemosTab.vue).
    public var message: String {
        switch status {
        case "CONNECTED": return "Connected."
        case "USER_NOT_FOUND": return "The user of this API key could not be found."
        case "API_KEY_REQUIRED": return "An API key is required."
        case "AUTHENTICATION_FAILED": return "The server rejected the API key."
        case "SERVER_NOT_FOUND": return "The server could not be found."
        case "CONNECTION_TIMEOUT": return "The connection timed out."
        case "CONNECTION_FAILED": return "Couldn't connect to the server."
        default: return succeeded ? "Connected." : "The connection test failed."
        }
    }

    /// "12,345 photos and videos", "120 memos", or the server's details.
    public var detail: String? {
        if let totalAssets { return totalAssets == 1 ? "1 photo or video" : "\(totalAssets.formatted()) photos and videos" }
        if let memoCount { return memoCount == 1 ? "1 memo" : "\(memoCount.formatted()) memos" }
        return details.flatMap { $0.isEmpty ? nil : $0 }
    }
}

// MARK: - Memos

/// `GET /integrations/memos` (204 when it was never set up).
public struct MemosConfig: Decodable, Equatable, Sendable {
    public var serverUrl: String?
    public var apiKey: String?
    public var enabled: Bool?
    public var defaultSaveDestination: String?
    public var defaultVisibility: String?
    public var searchCacheEnabled: Bool?
    public var includeTags: [String]?
    public var excludeTags: [String]?
}

public struct MemosForm: Equatable, Sendable {
    public var enabled: Bool
    public var serverUrl: String
    public var apiKey: String
    public let keyStored: Bool
    /// "GEOPULSE" or "MEMOS".
    public var defaultSaveDestination: String
    /// "PRIVATE", "PROTECTED" or "PUBLIC".
    public var defaultVisibility: String
    public var searchCacheEnabled: Bool
    public var includeTags: [String]
    public var excludeTags: [String]

    public static let destinations = [
        GeneralSettings.Option(value: "GEOPULSE", label: "GeoPulse"),
        GeneralSettings.Option(value: "MEMOS", label: "Memos")
    ]
    public static let visibilities = [
        GeneralSettings.Option(value: "PRIVATE", label: "Private"),
        GeneralSettings.Option(value: "PROTECTED", label: "Protected"),
        GeneralSettings.Option(value: "PUBLIC", label: "Public")
    ]

    public init(_ config: MemosConfig?) {
        enabled = config?.enabled ?? false
        serverUrl = config?.serverUrl ?? ""
        apiKey = ""
        keyStored = !(config?.apiKey ?? "").isEmpty
        defaultSaveDestination = config?.defaultSaveDestination ?? "GEOPULSE"
        defaultVisibility = config?.defaultVisibility ?? "PRIVATE"
        searchCacheEnabled = config?.searchCacheEnabled ?? true
        includeTags = Self.tags(config?.includeTags ?? [])
        excludeTags = Self.tags(config?.excludeTags ?? [])
    }

    /// Like the web: trimmed, without leading "#", without blanks and repeats, in the order given.
    public static func tags(_ list: [String]) -> [String] {
        var seen = Set<String>()
        return list.compactMap { tag in
            var text = tag.trimmingCharacters(in: .whitespaces)
            while text.hasPrefix("#") { text = String(text.dropFirst()).trimmingCharacters(in: .whitespaces) }
            guard !text.isEmpty, seen.insert(text).inserted else { return nil }
            return text
        }
    }

    public enum Field: Hashable, Sendable { case serverUrl, apiKey }

    /// The web checks only while enabled.
    public var problems: [Field: String] {
        guard enabled else { return [:] }
        var problems: [Field: String] = [:]
        let url = serverUrl.trimmingCharacters(in: .whitespaces)
        if url.isEmpty {
            problems[.serverUrl] = "Server URL is required when the integration is on"
        } else if !ConnectedApps.isWebURL(url) {
            problems[.serverUrl] = "Enter a valid URL"
        }
        if apiKey.trimmingCharacters(in: .whitespaces).isEmpty && !keyStored {
            problems[.apiKey] = "API key is required when the integration is on"
        }
        return problems
    }

    public var canTest: Bool {
        !serverUrl.trimmingCharacters(in: .whitespaces).isEmpty && (keyStored || !apiKey.trimmingCharacters(in: .whitespaces).isEmpty)
    }

    public func request() throws -> Data {
        let key = apiKey.trimmingCharacters(in: .whitespaces)
        let url = serverUrl.trimmingCharacters(in: .whitespaces)
        return try JSONSerialization.data(
            withJSONObject: [
                "serverUrl": url.isEmpty ? NSNull() : url,
                "apiKey": key.isEmpty ? (keyStored ? secretMask as Any : NSNull()) : key,
                "enabled": enabled,
                "defaultSaveDestination": defaultSaveDestination,
                "defaultVisibility": defaultVisibility,
                "searchCacheEnabled": searchCacheEnabled,
                "includeTags": Self.tags(includeTags),
                "excludeTags": Self.tags(excludeTags)
            ] as [String: Any], options: [.sortedKeys])
    }

    public func testRequest() throws -> Data {
        let key = apiKey.trimmingCharacters(in: .whitespaces)
        return try JSONSerialization.data(
            withJSONObject: [
                "serverUrl": serverUrl.trimmingCharacters(in: .whitespaces),
                "apiKey": key.isEmpty ? NSNull() : key
            ] as [String: Any], options: [.sortedKeys])
    }
}

// MARK: - AI Assistant

/// `GET /integrations/ai`: the key itself never comes back, only whether one is stored.
public struct AISettings: Decodable, Equatable, Sendable {
    public var enabled: Bool?
    public var openaiApiUrl: String?
    public var openaiModel: String?
    public var openaiApiKeyConfigured: Bool?
    public var apiKeyRequired: Bool?
    public var customSystemMessage: String?
    public var reasoningEffort: String?
}

public struct AIForm: Equatable, Sendable {
    public var enabled: Bool
    public var apiUrl: String
    public var model: String
    public var apiKeyRequired: Bool
    /// A new key; empty keeps the stored one.
    public var apiKey: String
    public let keyStored: Bool
    public var systemMessage: String
    /// "" for the provider's default.
    public var reasoningEffort: String

    public static let defaultURL = "https://api.openai.com/v1"
    /// Sent as `reasoning_effort` (AIAssistantTab.vue).
    public static let reasoningEfforts = ["none", "minimal", "low", "medium", "high", "xhigh"]

    /// `defaultSystemMessage` fills an empty message, like the web, so the user edits the text in use.
    public init(_ settings: AISettings?, defaultSystemMessage: String? = nil) {
        enabled = settings?.enabled == true
        apiUrl = settings?.openaiApiUrl.flatMap { $0.isEmpty ? nil : $0 } ?? Self.defaultURL
        model = settings?.openaiModel ?? ""
        apiKeyRequired = settings?.apiKeyRequired != false
        apiKey = ""
        keyStored = settings?.openaiApiKeyConfigured == true
        let message = settings?.customSystemMessage?.trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        systemMessage = message.isEmpty ? (defaultSystemMessage ?? "") : message
        reasoningEffort = settings?.reasoningEffort ?? ""
    }

    /// Only turning the assistant on needs a model.
    public var modelMissing: Bool { enabled && model.trimmingCharacters(in: .whitespaces).isEmpty }

    /// Compares what would be saved (a new key always counts).
    public func differs(from original: AIForm) -> Bool {
        enabled != original.enabled || apiUrl.trimmingCharacters(in: .whitespaces) != original.apiUrl
            || model.trimmingCharacters(in: .whitespaces) != original.model || apiKeyRequired != original.apiKeyRequired
            || !apiKey.trimmingCharacters(in: .whitespaces).isEmpty
            || systemMessage.trimmingCharacters(in: .whitespacesAndNewlines)
                != original.systemMessage.trimmingCharacters(in: .whitespacesAndNewlines)
            || reasoningEffort.trimmingCharacters(in: .whitespaces) != original.reasoningEffort
    }

    /// `PUT /integrations/ai`. The key only when a new one is typed and one is needed; blanks are null, and an
    /// empty system message brings the server default back.
    public func request() throws -> Data {
        func blankToNull(_ text: String) -> Any {
            let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
            return trimmed.isEmpty ? NSNull() : trimmed
        }
        var body: [String: Any] = [
            "enabled": enabled,
            "openaiApiUrl": apiUrl.trimmingCharacters(in: .whitespaces),
            "openaiModel": blankToNull(model),
            "apiKeyRequired": apiKeyRequired,
            "customSystemMessage": blankToNull(systemMessage),
            "reasoningEffort": blankToNull(reasoningEffort)
        ]
        let key = apiKey.trimmingCharacters(in: .whitespaces)
        if apiKeyRequired && !key.isEmpty { body["openaiApiKey"] = key }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }

    /// `POST /integrations/ai/connection-tests`: lists the provider's models. Without a new key the server uses the stored one.
    public func testRequest() throws -> Data {
        let key = apiKey.trimmingCharacters(in: .whitespaces)
        return try JSONSerialization.data(
            withJSONObject: [
                "openaiApiUrl": apiUrl.trimmingCharacters(in: .whitespaces),
                "openaiApiKey": key.isEmpty ? NSNull() : key,
                "isApiKeyNeeded": apiKeyRequired
            ] as [String: Any], options: [.sortedKeys])
    }
}

// MARK: - MCP

/// The MCP server GeoPulse runs (McpTab.vue): its address and ready-to-paste client configurations.
public enum MCPSetup {
    public enum Client: String, CaseIterable, Sendable, Identifiable {
        case claudeDesktop, claudeCode, other
        public var id: String { rawValue }
        public var title: String {
            switch self {
            case .claudeDesktop: return "Claude Desktop"
            case .claudeCode: return "Claude Code"
            case .other: return "Other Clients"
            }
        }
        public var hint: String {
            switch self {
            case .claudeDesktop: return "Add this to claude_desktop_config.json, then restart Claude Desktop. It needs Node.js for npx."
            case .claudeCode: return "Run this in a terminal, then start Claude Code."
            case .other: return "Use these values in any client that supports Streamable HTTP and custom headers."
            }
        }
    }

    public static let tokenPlaceholder = "YOUR_API_TOKEN"
    public static let docsURL = URL(string: "https://geopulse.cc/docs/api/mcp")!

    /// "/mcp" on the server's origin, like the web (nginx serves it next to the UI, outside any path prefix).
    public static func serverURL(for server: URL) -> URL? {
        guard var components = URLComponents(url: server, resolvingAgainstBaseURL: false), components.host != nil else { return nil }
        components.path = "/mcp"
        components.query = nil
        components.fragment = nil
        return components.url
    }

    /// The configuration for a client, with the token or its placeholder (mcpClientSnippets.js).
    public static func snippet(_ client: Client, serverURL: String, token: String?) -> String {
        let secret = (token?.isEmpty == false ? token : nil) ?? tokenPlaceholder
        switch client {
        case .claudeDesktop:
            return """
                {
                  "mcpServers": {
                    "geopulse": {
                      "command": "npx",
                      "args": [
                        "-y",
                        "mcp-remote@latest",
                        "\(serverURL)",
                        "--header",
                        "Authorization:${MCP_TOKEN}"
                      ],
                      "env": {
                        "MCP_TOKEN": "Bearer \(secret)"
                      }
                    }
                  }
                }
                """
        case .claudeCode:
            return "claude mcp add --transport http geopulse \(serverURL) --header \"Authorization: Bearer \(secret)\""
        case .other:
            return "URL:    \(serverURL)\nHeader: Authorization: Bearer \(secret)"
        }
    }

    /// The token name the web gives a client's token ("MCP (Claude Desktop)"): read only, one per client.
    public static func tokenName(_ client: Client) -> String { "MCP (\(client.title))" }

    /// What the tools can read, with an example question each (the web's tool areas).
    public static let toolAreas: [(title: String, example: String, symbol: String)] = [
        ("Timeline", "What did I do last Saturday?", "calendar"),
        ("Right Now", "Where am I?", "location"),
        ("Places", "Which countries have I visited?", "building.2"),
        ("Summaries", "Summarise my October.", "chart.bar"),
        ("Trips and Periods", "When was my Japan trip?", "suitcase"),
        ("Notes, Photos and Weather", "What was the weather on the hike?", "photo.on.rectangle"),
        ("Geofences", "When did I last leave work?", "circle.dashed"),
        ("Friends", "Where is Alex right now?", "person.2")
    ]
}

public enum ConnectedApps {
    /// An http(s) URL with a host (the web checks `new URL(...)`, which only needs a scheme; a service needs http).
    public static func isWebURL(_ text: String) -> Bool {
        guard let components = URLComponents(string: text), let scheme = components.scheme?.lowercased(),
            scheme == "http" || scheme == "https", let host = components.host, !host.isEmpty
        else { return false }
        return true
    }
}

// MARK: - Requests

extension GeoPulseClient {
    public func notificationSettings() async throws -> NotificationSettings {
        try await authorizedJSON("api/v1/notifications/preferences")
    }

    public func updateNotificationSettings(_ settings: NotificationSettings) async throws -> NotificationSettings {
        try await authorizedJSON("api/v1/notifications/preferences", method: "PUT", body: try Self.encode(settings))
    }

    /// Nil when Immich was never set up.
    public func immichSettings() async throws -> ImmichSettings? {
        let result = try await authorized("api/v1/integrations/immich", method: "GET", query: [], body: nil)
        guard result.status != 204, !result.body.isEmpty else { return nil }
        return try Self.decode(result.body)
    }

    public func updateImmich(_ form: ImmichForm) async throws {
        _ = try await authorized("api/v1/integrations/immich", method: "PUT", query: [], body: try form.request())
    }

    public func testImmich(_ form: ImmichForm) async throws -> ConnectionTestResult {
        try await authorizedJSON("api/v1/integrations/immich/connection-tests", method: "POST", body: try form.testRequest())
    }

    /// Nil when Memos was never set up (the server answers 204).
    public func memosConfig() async throws -> MemosConfig? {
        let result = try await authorized("api/v1/integrations/memos", method: "GET", query: [], body: nil)
        guard result.status != 204, !result.body.isEmpty else { return nil }
        return try Self.decode(result.body)
    }

    public func updateMemos(_ form: MemosForm) async throws {
        _ = try await authorized("api/v1/integrations/memos", method: "PUT", query: [], body: try form.request())
    }

    public func testMemos(_ form: MemosForm) async throws -> ConnectionTestResult {
        try await authorizedJSON("api/v1/integrations/memos/connection-tests", method: "POST", body: try form.testRequest())
    }

    public func aiSettings() async throws -> AISettings {
        try await authorizedJSON("api/v1/integrations/ai")
    }

    /// The server's own instruction, shown when the user has none.
    public func defaultAISystemMessage() async throws -> String {
        struct Message: Decodable { var message: String? }
        let message: Message = try await authorizedJSON("api/v1/ai/system-messages/default")
        return message.message ?? ""
    }

    public func updateAI(_ form: AIForm) async throws {
        _ = try await authorized("api/v1/integrations/ai", method: "PUT", query: [], body: try form.request())
    }

    /// The models the provider offers.
    public func testAI(_ form: AIForm) async throws -> [String] {
        try await authorizedJSON("api/v1/integrations/ai/connection-tests", method: "POST", body: try form.testRequest())
    }
}
