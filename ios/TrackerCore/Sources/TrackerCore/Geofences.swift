import Foundation

// Geofences (`/api/v1/geofences`): rules that watch a rectangle for you or friends who share their live location,
// the enter and leave events they record, and the notification templates that word and deliver them. Like the web's
// GeofencesPage.vue, stores/geofences.js and useGeofenceTemplateEditor.js.

public enum GeofenceRuleStatus: String, Codable, CaseIterable, Sendable {
    case active = "ACTIVE"
    case paused = "PAUSED"
}

public enum GeofenceEventType: String, Codable, CaseIterable, Sendable {
    case enter = "ENTER"
    case leave = "LEAVE"
}

public enum GeofenceDeliveryStatus: String, Sendable {
    case pending = "PENDING"
    case sent = "SENT"
    case failed = "FAILED"
    case skipped = "SKIPPED"
}

/// How a template reaches Apprise: its own URLs, or a config key (and tag) stored in Apprise.
public enum GeofenceRouting: String, Codable, CaseIterable, Sendable {
    case urls = "URLS"
    case keyTag = "KEY_TAG"
}

/// A rule's rectangle: latitudes and longitudes in degrees, south ≤ north and west ≤ east.
public struct GeofenceBounds: Equatable, Sendable {
    public var south: Double
    public var west: Double
    public var north: Double
    public var east: Double

    /// Any two opposite corners.
    public init(_ a: (latitude: Double, longitude: Double), _ b: (latitude: Double, longitude: Double)) {
        south = min(a.latitude, b.latitude)
        north = max(a.latitude, b.latitude)
        west = min(a.longitude, b.longitude)
        east = max(a.longitude, b.longitude)
    }

    public init(south: Double, west: Double, north: Double, east: Double) {
        self.init((south, west), (north, east))
    }

    public var center: (latitude: Double, longitude: Double) { ((south + north) / 2, (west + east) / 2) }

    /// The corners clockwise from the north-west one, as the map draws them.
    public var corners: [(latitude: Double, longitude: Double)] {
        [(north, west), (north, east), (south, east), (south, west)]
    }

    /// East–west and north–south size in meters, measured through the middle.
    public var size: (width: Double, height: Double) {
        let metersPerDegree = 111_320.0
        let width = (east - west) * metersPerDegree * cos(center.latitude * .pi / 180)
        return (abs(width), (north - south) * metersPerDegree)
    }

    public func contains(latitude: Double, longitude: Double) -> Bool {
        (south...north).contains(latitude) && (west...east).contains(longitude)
    }

    /// Rounded to 6 decimals (about 10 cm), as the web saves them.
    var rounded: GeofenceBounds {
        func round6(_ value: Double) -> Double { (value * 1_000_000).rounded() / 1_000_000 }
        return GeofenceBounds(south: round6(south), west: round6(west), north: round6(north), east: round6(east))
    }

    var isValid: Bool {
        [south, west, north, east].allSatisfy(\.isFinite) && (-90...90).contains(south) && (-90...90).contains(north)
            && (-180...180).contains(west) && (-180...180).contains(east)
    }
}

// MARK: - Rules

public struct GeofenceRule: Decodable, Identifiable, Equatable, Sendable {
    public struct Subject: Decodable, Equatable, Sendable {
        public var userId: String
        public var displayName: String

        public init(userId: String, displayName: String) {
            self.userId = userId
            self.displayName = displayName
        }

        enum CodingKeys: String, CodingKey { case userId, displayName }

        public init(from decoder: Decoder) throws {
            let container = try decoder.container(keyedBy: CodingKeys.self)
            userId = try container.decode(String.self, forKey: .userId).lowercased()
            displayName = try container.decodeIfPresent(String.self, forKey: .displayName) ?? "Unknown"
        }
    }

    public var id: Int64
    public var name: String
    public var subjects: [Subject]
    public var northEastLat: Double?
    public var northEastLon: Double?
    public var southWestLat: Double?
    public var southWestLon: Double?
    public var monitorEnter: Bool
    public var monitorLeave: Bool
    public var cooldownSeconds: Int
    public var enterTemplateId: Int64?
    public var leaveTemplateId: Int64?
    public var status: GeofenceRuleStatus
    public var createdAt: Date?
    public var updatedAt: Date?

    enum CodingKeys: String, CodingKey {
        case id, name, subjects, northEastLat, northEastLon, southWestLat, southWestLon, monitorEnter, monitorLeave
        case cooldownSeconds, enterTemplateId, leaveTemplateId, status, createdAt, updatedAt
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(Int64.self, forKey: .id)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? ""
        subjects = try container.decodeIfPresent([Subject].self, forKey: .subjects) ?? []
        northEastLat = try container.decodeIfPresent(Double.self, forKey: .northEastLat)
        northEastLon = try container.decodeIfPresent(Double.self, forKey: .northEastLon)
        southWestLat = try container.decodeIfPresent(Double.self, forKey: .southWestLat)
        southWestLon = try container.decodeIfPresent(Double.self, forKey: .southWestLon)
        monitorEnter = try container.decodeIfPresent(Bool.self, forKey: .monitorEnter) ?? false
        monitorLeave = try container.decodeIfPresent(Bool.self, forKey: .monitorLeave) ?? false
        cooldownSeconds = try container.decodeIfPresent(Int.self, forKey: .cooldownSeconds) ?? 0
        enterTemplateId = try container.decodeIfPresent(Int64.self, forKey: .enterTemplateId)
        leaveTemplateId = try container.decodeIfPresent(Int64.self, forKey: .leaveTemplateId)
        let rawStatus = try container.decodeIfPresent(String.self, forKey: .status)
        status = rawStatus.flatMap(GeofenceRuleStatus.init(rawValue:)) ?? .active
        createdAt = try container.decodeIfPresent(Date.self, forKey: .createdAt)
        updatedAt = try container.decodeIfPresent(Date.self, forKey: .updatedAt)
    }

    public var bounds: GeofenceBounds? {
        guard let northEastLat, let northEastLon, let southWestLat, let southWestLon else { return nil }
        let bounds = GeofenceBounds((northEastLat, northEastLon), (southWestLat, southWestLon))
        return bounds.isValid ? bounds : nil
    }

    public var isActive: Bool { status == .active }

    /// "Enter / Leave", "Enter", "Leave".
    public var eventsSummary: String {
        [monitorEnter ? "Enter" : nil, monitorLeave ? "Leave" : nil].compactMap { $0 }.joined(separator: " / ")
    }

    public var subjectsSummary: String {
        subjects.isEmpty ? "No one" : subjects.map(\.displayName).joined(separator: ", ")
    }

    public func templateId(for type: GeofenceEventType) -> Int64? {
        type == .enter ? enterTemplateId : leaveTemplateId
    }
}

/// Someone a rule can watch: you, or a friend who shares their live location with you. A subject of a saved rule who
/// no longer shares is kept, marked unavailable, so saving the rule doesn't drop them silently.
public struct GeofenceSubjectOption: Identifiable, Equatable, Sendable {
    public var id: String
    public var name: String
    public var isMe: Bool
    public var unavailable: Bool

    /// You first, then friends who share their live location (by name), then the rule's subjects no longer offered.
    public static func options(meId: String?, meName: String?, friends: [Friend], keeping rule: GeofenceRule? = nil)
        -> [GeofenceSubjectOption]
    {
        var options: [GeofenceSubjectOption] = []
        var seen = Set<String>()
        func add(_ id: String, _ name: String, isMe: Bool = false, unavailable: Bool = false) {
            let key = id.lowercased()
            guard !key.isEmpty, seen.insert(key).inserted else { return }
            options.append(GeofenceSubjectOption(id: key, name: name, isMe: isMe, unavailable: unavailable))
        }
        if let meId { add(meId, meName?.nonBlank ?? "Me", isMe: true) }
        let sharing = friends.filter(\.friendSharesLiveLocation)
            .map { (id: $0.friendId, name: $0.fullName?.nonBlank ?? $0.email?.nonBlank ?? "Friend") }
            .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
        for friend in sharing { add(friend.id, friend.name) }
        for subject in rule?.subjects ?? [] { add(subject.userId, subject.displayName, unavailable: true) }
        return options
    }
}

/// A rule being created or edited. PATCH replaces both templates with what it receives (no template means the
/// default), so every save sends the whole rule.
public struct GeofenceRuleDraft: Equatable, Sendable {
    public var name: String
    public var subjectIds: [String]
    public var bounds: GeofenceBounds?
    public var monitorEnter: Bool
    public var monitorLeave: Bool
    public var cooldown: String
    public var enterTemplateId: Int64?
    public var leaveTemplateId: Int64?
    public var status: GeofenceRuleStatus

    public enum Field: Hashable, Sendable { case name, subjects, area, events, cooldown }

    /// A new rule: watches you, both events, two minutes apart, like the web's form.
    public init(meId: String?) {
        name = ""
        subjectIds = meId.map { [$0.lowercased()] } ?? []
        bounds = nil
        monitorEnter = true
        monitorLeave = true
        cooldown = "120"
        enterTemplateId = nil
        leaveTemplateId = nil
        status = .active
    }

    public init(editing rule: GeofenceRule) {
        name = rule.name
        subjectIds = rule.subjects.map(\.userId)
        bounds = rule.bounds
        monitorEnter = rule.monitorEnter
        monitorLeave = rule.monitorLeave
        cooldown = String(rule.cooldownSeconds)
        enterTemplateId = rule.enterTemplateId
        leaveTemplateId = rule.leaveTemplateId
        status = rule.status
    }

    public mutating func toggle(subject id: String) {
        let key = id.lowercased()
        if let index = subjectIds.firstIndex(of: key) { subjectIds.remove(at: index) } else { subjectIds.append(key) }
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var cooldownSeconds: Int32? { Int32(cooldown.trimmingCharacters(in: .whitespaces)).flatMap { $0 >= 0 ? $0 : nil } }

    public var problems: [Field: String] {
        var problems: [Field: String] = [:]
        if trimmedName.isEmpty {
            problems[.name] = "Enter a name."
        } else if trimmedName.count > 120 {
            problems[.name] = "Use at most 120 characters."
        }
        if subjectIds.isEmpty { problems[.subjects] = "Choose at least one person to watch." }
        if bounds?.isValid != true { problems[.area] = "Draw the area on the map." }
        if !monitorEnter && !monitorLeave { problems[.events] = "Turn on Enter, Leave or both." }
        if cooldownSeconds == nil { problems[.cooldown] = "Enter a whole number of seconds." }
        return problems
    }

    /// The first problem, in the form's order.
    public var problem: String? {
        let problems = problems
        return [Field.name, .subjects, .area, .events, .cooldown].lazy.compactMap { problems[$0] }.first
    }

    func request(includeStatus: Bool) throws -> Data {
        if let problem { throw APIError.invalidResponse(problem) }
        guard let bounds = bounds?.rounded, let cooldownSeconds else { throw APIError.invalidResponse("Incomplete rule") }
        var unique: [String] = []
        for id in subjectIds where !unique.contains(id) { unique.append(id) }
        var body: [String: Any] = [
            "name": trimmedName,
            "subjectUserIds": unique,
            "northEastLat": bounds.north,
            "northEastLon": bounds.east,
            "southWestLat": bounds.south,
            "southWestLon": bounds.west,
            "monitorEnter": monitorEnter,
            "monitorLeave": monitorLeave,
            "cooldownSeconds": cooldownSeconds,
            "enterTemplateId": enterTemplateId.map { $0 as Any } ?? NSNull(),
            "leaveTemplateId": leaveTemplateId.map { $0 as Any } ?? NSNull()
        ]
        if includeStatus { body["status"] = status.rawValue }
        return try JSONSerialization.data(withJSONObject: body)
    }
}

// MARK: - Templates

public struct GeofenceTemplate: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var name: String
    /// Apprise URLs, one per line; nil for an API token without full access.
    public var destination: String?
    public var externalRoutingMode: GeofenceRouting
    public var appriseConfigKey: String?
    public var appriseTag: String?
    public var titleTemplate: String?
    public var bodyTemplate: String?
    public var defaultForEnter: Bool
    public var defaultForLeave: Bool
    public var enabled: Bool
    public var sendInApp: Bool

    enum CodingKeys: String, CodingKey {
        case id, name, destination, externalRoutingMode, appriseConfigKey, appriseTag, titleTemplate, bodyTemplate
        case defaultForEnter, defaultForLeave, enabled, sendInApp
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(Int64.self, forKey: .id)
        name = try container.decodeIfPresent(String.self, forKey: .name) ?? ""
        destination = try container.decodeIfPresent(String.self, forKey: .destination)
        let mode = try container.decodeIfPresent(String.self, forKey: .externalRoutingMode)
        externalRoutingMode = mode.flatMap(GeofenceRouting.init(rawValue:)) ?? .urls
        appriseConfigKey = try container.decodeIfPresent(String.self, forKey: .appriseConfigKey)
        appriseTag = try container.decodeIfPresent(String.self, forKey: .appriseTag)
        titleTemplate = try container.decodeIfPresent(String.self, forKey: .titleTemplate)
        bodyTemplate = try container.decodeIfPresent(String.self, forKey: .bodyTemplate)
        defaultForEnter = try container.decodeIfPresent(Bool.self, forKey: .defaultForEnter) ?? false
        defaultForLeave = try container.decodeIfPresent(Bool.self, forKey: .defaultForLeave) ?? false
        enabled = try container.decodeIfPresent(Bool.self, forKey: .enabled) ?? false
        sendInApp = try container.decodeIfPresent(Bool.self, forKey: .sendInApp) ?? true
    }

    public func isDefault(for type: GeofenceEventType) -> Bool { type == .enter ? defaultForEnter : defaultForLeave }

    /// Where it goes besides the app: "In-app only", "tgram://*** (+1 more)", "key:my-confi*** tag:family".
    public var routeSummary: String {
        if externalRoutingMode == .keyTag {
            let key = (appriseConfigKey ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            guard !key.isEmpty else { return "In-app only" }
            let masked = key.count <= 8 ? key : String(key.prefix(8)) + "***"
            let tag = (appriseTag ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            return tag.isEmpty ? "key:\(masked)" : "key:\(masked) tag:\(tag)"
        }
        let lines = GeofenceTemplateDraft.lines(destination, legacySeparators: true)
        guard let first = lines.first else { return "In-app only" }
        let masked =
            first.range(of: "^[a-zA-Z][a-zA-Z0-9+.-]*://", options: .regularExpression)
            .map { String(first[$0]) + "***" } ?? "***"
        return lines.count == 1 ? masked : "\(masked) (+\(lines.count - 1) more)"
    }

    /// Has a way out besides the app (what the server checks before queueing for Apprise).
    public var hasExternalRoute: Bool {
        externalRoutingMode == .keyTag
            ? !(appriseConfigKey ?? "").trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            : !GeofenceTemplateDraft.lines(destination, legacySeparators: true).isEmpty
    }
}

public struct GeofenceDeliveryCapabilities: Decodable, Equatable, Sendable {
    public var appriseEnabled: Bool
    public var appriseConfigured: Bool

    public init(appriseEnabled: Bool = false, appriseConfigured: Bool = false) {
        self.appriseEnabled = appriseEnabled
        self.appriseConfigured = appriseConfigured
    }
}

/// Which template a rule's event uses, as the server picks it: the rule's own when it's enabled, else the enabled
/// default for that event, else none (the event is only listed).
public enum GeofenceTemplateChoice {
    public static func enabledDefault(for type: GeofenceEventType, in templates: [GeofenceTemplate]) -> GeofenceTemplate? {
        templates.first { $0.isDefault(for: type) && $0.enabled }
    }

    public static func resolved(_ id: Int64?, for type: GeofenceEventType, in templates: [GeofenceTemplate]) -> GeofenceTemplate? {
        if let id, let chosen = templates.first(where: { $0.id == id }), chosen.enabled { return chosen }
        return enabledDefault(for: type, in: templates)
    }

    /// The name of "no template chosen": "Default (Arrivals)", or "Event list only" when there is no default. The
    /// templates GeoPulse creates for everyone ("In-App Enter (Default)") already say so.
    public static func automaticTitle(for type: GeofenceEventType, in templates: [GeofenceTemplate]) -> String {
        guard let template = enabledDefault(for: type, in: templates) else { return "Event list only" }
        return template.name.localizedCaseInsensitiveContains("default") ? template.name : "Default (\(template.name))"
    }

    /// For a rule's row and card: the template name, "Default (…)", "Event list only", or "Unknown template".
    public static func title(_ id: Int64?, for type: GeofenceEventType, in templates: [GeofenceTemplate]) -> String {
        guard let id else { return automaticTitle(for: type, in: templates) }
        guard let chosen = templates.first(where: { $0.id == id }) else { return "Unknown template" }
        return chosen.enabled ? chosen.name : "\(chosen.name) (disabled)"
    }
}

/// A placeholder a template can use, with what it becomes.
public struct GeofenceMacro: Identifiable, Sendable {
    public var name: String
    public var meaning: String
    public var example: String
    public var id: String { name }
    public var token: String { "{{\(name)}}" }
}

/// A template being created or edited, checked like the web's form (and the server).
public struct GeofenceTemplateDraft: Equatable, Sendable {
    public var name: String
    public var titleTemplate: String
    public var bodyTemplate: String
    public var sendInApp: Bool
    public var sendExternal: Bool
    public var routing: GeofenceRouting
    public var destination: String
    public var configKey: String
    public var tag: String
    public var defaultForEnter: Bool
    public var defaultForLeave: Bool
    public var enabled: Bool
    private let editing: Bool

    public enum Field: Hashable, Sendable { case name, destination, configKey, tag, title, body, channels }

    public static let macros: [GeofenceMacro] = [
        GeofenceMacro(name: "subjectName", meaning: "The person's name", example: "Peter"),
        GeofenceMacro(name: "eventVerb", meaning: "“entered” or “left”", example: "entered"),
        GeofenceMacro(name: "geofenceName", meaning: "The rule's name", example: "Home"),
        GeofenceMacro(name: "timestamp", meaning: "When, in your timezone and date format", example: "03/24/2026 02:04:47"),
        GeofenceMacro(name: "timestampUtc", meaning: "When, in UTC (ISO 8601)", example: "2026-03-24T00:04:47Z"),
        GeofenceMacro(name: "eventCode", meaning: "ENTER or LEAVE", example: "ENTER"),
        GeofenceMacro(name: "lat", meaning: "Latitude of the point", example: "51.507085"),
        GeofenceMacro(name: "lon", meaning: "Longitude of the point", example: "-0.124082")
    ]

    public init(editing template: GeofenceTemplate? = nil, appriseEnabled: Bool) {
        editing = template != nil
        name = template?.name ?? ""
        titleTemplate = template?.titleTemplate ?? ""
        bodyTemplate = template?.bodyTemplate ?? ""
        sendInApp = template?.sendInApp ?? true
        sendExternal = appriseEnabled && template?.hasExternalRoute == true
        routing = template?.externalRoutingMode ?? .urls
        destination = template?.destination ?? ""
        configKey = template?.appriseConfigKey ?? ""
        tag = template?.appriseTag ?? ""
        defaultForEnter = template?.defaultForEnter ?? false
        defaultForLeave = template?.defaultForLeave ?? false
        enabled = template?.enabled ?? true
    }

    // MARK: Checks

    /// Non-empty lines; `legacySeparators` also splits old values joined with commas or semicolons.
    static func lines(_ text: String?, legacySeparators: Bool = false) -> [String] {
        var text = text ?? ""
        if legacySeparators { text = text.replacingOccurrences(of: ";", with: "\n").replacingOccurrences(of: ",", with: "\n") }
        return text.components(separatedBy: .newlines).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
    }

    static func destinationProblem(_ destination: String) -> String? {
        for (index, line) in lines(destination).enumerated() {
            if line.contains(",") || line.contains(";") {
                return "Line \(index + 1) has more than one URL. Put each destination on its own line."
            }
            if line.range(of: "^[a-zA-Z][a-zA-Z0-9+.-]*://.+$", options: .regularExpression) == nil {
                return "Line \(index + 1) isn't a URL (scheme://…)."
            }
        }
        return nil
    }

    private static let macroPattern = try! NSRegularExpression(pattern: #"\{\{\s*([a-zA-Z][a-zA-Z0-9]*)\s*\}\}"#)

    static func syntaxProblem(_ template: String, field: String) -> String? {
        guard !template.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return nil }
        let range = NSRange(template.startIndex..., in: template)
        let known = Set(macros.map(\.name))
        var unknown: [String] = []
        for match in macroPattern.matches(in: template, range: range) {
            guard let nameRange = Range(match.range(at: 1), in: template) else { continue }
            let name = String(template[nameRange])
            if !known.contains(name), !unknown.contains(name) { unknown.append(name) }
        }
        if !unknown.isEmpty { return "\(field) uses unknown placeholders: \(unknown.joined(separator: ", "))." }
        let rest = macroPattern.stringByReplacingMatches(in: template, range: range, withTemplate: "")
        if rest.contains("{{") || rest.contains("}}") { return "\(field) has a broken placeholder. Write it as {{name}}." }
        return nil
    }

    private var trimmedName: String { name.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var trimmedKey: String { configKey.trimmingCharacters(in: .whitespacesAndNewlines) }
    private var trimmedTag: String { tag.trimmingCharacters(in: .whitespacesAndNewlines) }

    public func problems(appriseEnabled: Bool) -> [Field: String] {
        var problems: [Field: String] = [:]
        if trimmedName.isEmpty {
            problems[.name] = "Enter a name."
        } else if trimmedName.count > 120 {
            problems[.name] = "Use at most 120 characters."
        }
        let external = appriseEnabled && sendExternal
        let hasRoute = routing == .keyTag ? !trimmedKey.isEmpty : !Self.lines(destination).isEmpty
        if enabled && !sendInApp && !(external && hasRoute) {
            problems[.channels] = "An enabled template needs somewhere to go: the app, Apprise, or both."
        }
        if external {
            if routing == .keyTag {
                if trimmedKey.isEmpty {
                    problems[.configKey] = "Enter the Apprise config key."
                } else if trimmedKey.count > 255 {
                    problems[.configKey] = "Use at most 255 characters."
                }
                if trimmedTag.count > 255 { problems[.tag] = "Use at most 255 characters." }
            } else if let problem = Self.destinationProblem(destination) {
                problems[.destination] = problem
            } else if Self.lines(destination).isEmpty {
                problems[.destination] = "Add at least one destination URL, or turn Apprise off."
            }
        }
        if let problem = Self.syntaxProblem(titleTemplate, field: "The title") { problems[.title] = problem }
        if let problem = Self.syntaxProblem(bodyTemplate, field: "The message") { problems[.body] = problem }
        return problems
    }

    public func problem(appriseEnabled: Bool) -> String? {
        let problems = problems(appriseEnabled: appriseEnabled)
        return [Field.name, .channels, .destination, .configKey, .tag, .title, .body].lazy.compactMap { problems[$0] }.first
    }

    /// What's missing before a test message can be sent, if anything.
    public var testProblem: String? {
        if routing == .keyTag { return trimmedKey.isEmpty ? "Enter the Apprise config key first." : nil }
        if let problem = Self.destinationProblem(destination) { return problem }
        return Self.lines(destination).isEmpty ? "Add a destination URL first." : nil
    }

    // MARK: Preview

    /// The template with its placeholders filled in; unknown ones become empty, like the server's renderer.
    public static func render(_ template: String, _ values: [String: String]) -> String {
        let range = NSRange(template.startIndex..., in: template)
        var result = ""
        var last = template.startIndex
        for match in macroPattern.matches(in: template, range: range) {
            guard let whole = Range(match.range, in: template), let nameRange = Range(match.range(at: 1), in: template) else { continue }
            result += template[last..<whole.lowerBound]
            result += values[String(template[nameRange])] ?? ""
            last = whole.upperBound
        }
        result += template[last...]
        return result
    }

    /// A sample enter or leave notification: the server's built-in wording where the template is blank.
    public func preview(_ type: GeofenceEventType, subject: String, timestamp: String) -> (title: String, body: String) {
        let verb = type == .enter ? "entered" : "left"
        let values = [
            "subjectName": subject, "geofenceName": "Home", "eventCode": type.rawValue, "eventVerb": verb,
            "timestamp": timestamp, "timestampUtc": "2026-03-24T00:04:47Z", "lat": "51.507085", "lon": "-0.124082"
        ]
        let title =
            titleTemplate.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? "Geofence Alert: Home" : Self.render(titleTemplate, values)
        let body =
            bodyTemplate.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
            ? "\(subject) \(verb) geofence 'Home' at \(timestamp)" : Self.render(bodyTemplate, values)
        return (title, body)
    }

    // MARK: Requests

    /// The save body, routed like the web's: with Apprise on, only the chosen route is kept; with Apprise off (or
    /// on but not configured) an edit keeps the stored route, so it isn't lost while the admin sets Apprise up.
    func request(capabilities: GeofenceDeliveryCapabilities) throws -> Data {
        if let problem = problem(appriseEnabled: capabilities.appriseEnabled) { throw APIError.invalidResponse(problem) }
        let urls = Self.lines(destination).joined(separator: "\n")
        var mode = routing
        var destination = ""
        var key = ""
        var tag = ""
        if capabilities.appriseEnabled {
            if sendExternal {
                if routing == .keyTag { (key, tag) = (trimmedKey, trimmedTag) } else { destination = urls }
            } else if editing && !capabilities.appriseConfigured {
                (destination, key, tag) = (urls, trimmedKey, trimmedTag)
            } else {
                mode = .urls
            }
        } else if editing {
            (destination, key, tag) = (urls, trimmedKey, trimmedTag)
        }
        let body: [String: Any] = [
            "name": trimmedName,
            "destination": destination,
            "externalRoutingMode": mode.rawValue,
            "appriseConfigKey": key,
            "appriseTag": tag,
            "titleTemplate": titleTemplate.trimmingCharacters(in: .whitespacesAndNewlines),
            "bodyTemplate": bodyTemplate.trimmingCharacters(in: .whitespacesAndNewlines),
            "defaultForEnter": defaultForEnter,
            "defaultForLeave": defaultForLeave,
            "enabled": enabled,
            "sendInApp": sendInApp
        ]
        return try JSONSerialization.data(withJSONObject: body)
    }

    func testRequest(subject: String, timestamp: String) throws -> Data {
        if let testProblem { throw APIError.invalidResponse(testProblem) }
        let sample = preview(.enter, subject: subject, timestamp: timestamp)
        var body: [String: Any] = ["externalRoutingMode": routing.rawValue, "title": sample.title, "body": sample.body]
        if routing == .keyTag {
            body["appriseConfigKey"] = trimmedKey
            body["appriseTag"] = trimmedTag
        } else {
            body["destination"] = Self.lines(destination).joined(separator: "\n")
        }
        return try JSONSerialization.data(withJSONObject: body)
    }
}

public struct GeofenceTestResult: Decodable, Equatable, Sendable {
    public var success: Bool
    public var statusCode: Int?
    public var detail: String?
}

// MARK: - Events

public struct GeofenceEvent: Decodable, Identifiable, Equatable, Sendable {
    public var id: Int64
    public var ruleId: Int64?
    public var ruleName: String?
    public var subjectUserId: String?
    public var subjectDisplayName: String?
    public var eventType: GeofenceEventType
    public var occurredAt: Date
    public var title: String?
    public var message: String?
    public var deliveryStatus: GeofenceDeliveryStatus?
    public var deliveryAttempts: Int?
    public var lastDeliveryError: String?
    public var deliveredAt: Date?
    public var pointId: Int64?
    public var pointLat: Double?
    public var pointLon: Double?
    public var seenAt: Date?
    public var seen: Bool

    enum CodingKeys: String, CodingKey {
        case id, ruleId, ruleName, subjectUserId, subjectDisplayName, eventType, occurredAt, title, message
        case deliveryStatus, deliveryAttempts, lastDeliveryError, deliveredAt, pointId, pointLat, pointLon, seenAt, seen
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(Int64.self, forKey: .id)
        ruleId = try container.decodeIfPresent(Int64.self, forKey: .ruleId)
        ruleName = try container.decodeIfPresent(String.self, forKey: .ruleName)
        subjectUserId = try container.decodeIfPresent(String.self, forKey: .subjectUserId)?.lowercased()
        subjectDisplayName = try container.decodeIfPresent(String.self, forKey: .subjectDisplayName)
        let type = try container.decode(String.self, forKey: .eventType)
        guard let eventType = GeofenceEventType(rawValue: type) else {
            throw DecodingError.dataCorruptedError(forKey: .eventType, in: container, debugDescription: "Unknown event \(type)")
        }
        self.eventType = eventType
        occurredAt = try container.decode(Date.self, forKey: .occurredAt)
        title = try container.decodeIfPresent(String.self, forKey: .title)
        message = try container.decodeIfPresent(String.self, forKey: .message)
        deliveryStatus = try container.decodeIfPresent(String.self, forKey: .deliveryStatus).flatMap(GeofenceDeliveryStatus.init(rawValue:))
        deliveryAttempts = try container.decodeIfPresent(Int.self, forKey: .deliveryAttempts)
        lastDeliveryError = try container.decodeIfPresent(String.self, forKey: .lastDeliveryError)
        deliveredAt = try container.decodeIfPresent(Date.self, forKey: .deliveredAt)
        pointId = try container.decodeIfPresent(Int64.self, forKey: .pointId)
        pointLat = try container.decodeIfPresent(Double.self, forKey: .pointLat)
        pointLon = try container.decodeIfPresent(Double.self, forKey: .pointLon)
        seenAt = try container.decodeIfPresent(Date.self, forKey: .seenAt)
        seen = try container.decodeIfPresent(Bool.self, forKey: .seen) ?? (seenAt != nil)
    }

    /// "Peter entered Home".
    public var headline: String {
        "\(subjectDisplayName?.nonBlank ?? "Someone") \(eventType == .enter ? "entered" : "left") \(ruleName?.nonBlank ?? "a geofence")"
    }
}

/// The Events list's filters, sent as the server's query.
public struct GeofenceEventFilter: Equatable, Sendable {
    public enum Period: String, CaseIterable, Sendable {
        case all, day, week, month

        public var title: String {
            switch self {
            case .all: "All Time"
            case .day: "Last 24 Hours"
            case .week: "Last 7 Days"
            case .month: "Last 30 Days"
            }
        }

        var seconds: TimeInterval? {
            switch self {
            case .all: nil
            case .day: 86_400
            case .week: 7 * 86_400
            case .month: 30 * 86_400
            }
        }
    }

    public var unreadOnly = false
    public var period = Period.all
    /// nil: everyone.
    public var subjectId: String?
    /// nil: both.
    public var eventType: GeofenceEventType?
    public var newestFirst = true

    public init() {}

    public var isFiltered: Bool { unreadOnly || period != .all || subjectId != nil || eventType != nil }

    func query(page: Int, size: Int, now: Date) -> [URLQueryItem] {
        var items: [URLQueryItem] = [
            .init(name: "page", value: String(page)), .init(name: "size", value: String(size)),
            .init(name: "sortBy", value: "occurredAt"), .init(name: "sortDirection", value: newestFirst ? "desc" : "asc"),
            .init(name: "unreadOnly", value: unreadOnly ? "true" : "false")
        ]
        if let seconds = period.seconds {
            items.append(.init(name: "from", value: now.addingTimeInterval(-seconds).formatted(.iso8601)))
        }
        if let subjectId { items.append(.init(name: "subjectUserIds", value: subjectId)) }
        if let eventType { items.append(.init(name: "eventTypes", value: eventType.rawValue)) }
        return items
    }
}

// MARK: - API

extension GeoPulseClient {
    public func geofenceRules() async throws -> [GeofenceRule] {
        try await authorizedJSON("api/v1/geofences/rules")
    }

    public func createGeofenceRule(_ draft: GeofenceRuleDraft) async throws -> GeofenceRule {
        // A new rule is always active: the create request has no status.
        let created: GeofenceRule = try await authorizedJSON(
            "api/v1/geofences/rules", method: "POST",
            body: try draft.request(includeStatus: false))
        guard draft.status == .paused else { return created }
        var paused = draft
        paused.status = .paused
        return try await updateGeofenceRule(id: created.id, paused)
    }

    public func updateGeofenceRule(id: Int64, _ draft: GeofenceRuleDraft) async throws -> GeofenceRule {
        try await authorizedJSON("api/v1/geofences/rules/\(id)", method: "PATCH", body: try draft.request(includeStatus: true))
    }

    /// Pauses or resumes a rule. Sends the whole rule: PATCH would otherwise reset its templates to the defaults.
    public func setGeofenceRule(_ rule: GeofenceRule, status: GeofenceRuleStatus) async throws -> GeofenceRule {
        var draft = GeofenceRuleDraft(editing: rule)
        draft.status = status
        return try await updateGeofenceRule(id: rule.id, draft)
    }

    public func deleteGeofenceRule(id: Int64) async throws {
        _ = try await authorized("api/v1/geofences/rules/\(id)", method: "DELETE", query: [], body: nil)
    }

    public func geofenceTemplates() async throws -> [GeofenceTemplate] {
        try await authorizedJSON("api/v1/geofences/templates")
    }

    public func geofenceDeliveryCapabilities() async throws -> GeofenceDeliveryCapabilities {
        try await authorizedJSON("api/v1/geofences/templates/capabilities")
    }

    public func createGeofenceTemplate(
        _ draft: GeofenceTemplateDraft,
        capabilities: GeofenceDeliveryCapabilities
    ) async throws -> GeofenceTemplate {
        try await authorizedJSON("api/v1/geofences/templates", method: "POST", body: try draft.request(capabilities: capabilities))
    }

    public func updateGeofenceTemplate(
        id: Int64, _ draft: GeofenceTemplateDraft,
        capabilities: GeofenceDeliveryCapabilities
    ) async throws -> GeofenceTemplate {
        try await authorizedJSON(
            "api/v1/geofences/templates/\(id)", method: "PATCH",
            body: try draft.request(capabilities: capabilities))
    }

    public func deleteGeofenceTemplate(id: Int64) async throws {
        _ = try await authorized("api/v1/geofences/templates/\(id)", method: "DELETE", query: [], body: nil)
    }

    /// Sends a sample enter notification through Apprise with the draft's route.
    public func testGeofenceTemplate(
        _ draft: GeofenceTemplateDraft, subject: String,
        timestamp: String
    ) async throws -> GeofenceTestResult {
        try await authorizedJSON(
            "api/v1/geofences/templates/connection-tests", method: "POST",
            body: try draft.testRequest(subject: subject, timestamp: timestamp))
    }

    public func geofenceEvents(
        _ filter: GeofenceEventFilter, page: Int, size: Int = 50,
        now: Date = .now
    ) async throws -> Page<GeofenceEvent> {
        try await authorizedJSON("api/v1/geofences/events", query: filter.query(page: page, size: min(200, size), now: now))
    }

    public func geofenceUnreadCount() async throws -> Int {
        struct Count: Decodable { let count: Int }
        let count: Count = try await authorizedJSON("api/v1/geofences/events/unread-count")
        return count.count
    }

    public func markGeofenceEventSeen(id: Int64) async throws -> GeofenceEvent {
        try await authorizedJSON("api/v1/geofences/events/\(id)/read-status", method: "PATCH", body: Data("{}".utf8))
    }

    /// Marks every unread event seen; returns how many changed.
    public func markAllGeofenceEventsSeen() async throws -> Int {
        struct Updated: Decodable { let updatedCount: Int? }
        let result: Updated = try await authorizedJSON(
            "api/v1/geofences/events/read-status", method: "PATCH",
            body: Data("{}".utf8))
        return result.updatedCount ?? 0
    }
}

private extension String {
    var nonBlank: String? {
        let trimmed = trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? nil : trimmed
    }
}
