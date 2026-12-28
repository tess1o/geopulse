import Foundation

// Friends (`/api/v1/friends`, `/api/v1/friend-invitations`): where friends who share their live location are, what
// each side shares, invitations, and a friend's shared timeline (`/api/v1/timeline/multi-user`). Like the web's
// FriendsPage.vue and stores/friends.js.

/// A friend (`GET /friends`). The location fields are only set while the friend shares their live location with you.
public struct Friend: Decodable, Equatable, Sendable, Identifiable {
    /// The friend's user id.
    public var friendId: String
    public var email: String?
    public var fullName: String?
    /// A path on the server ("/avatars/avatar3.png"), or empty.
    public var avatar: String?
    public var lastLatitude: Double?
    public var lastLongitude: Double?
    public var lastSeen: Date?
    /// Percent, when their tracker sends it.
    public var lastBattery: Double?
    /// Meters.
    public var lastAccuracy: Double?
    /// The place at their last point, named as it was then; "N/A" without a location.
    public var lastLocation: String?
    /// "STAY" or "TRIP": what their timeline says they are doing.
    public var latestActivityType: String?
    public var latestActivityDurationSeconds: Double?
    /// What the friend shares with you.
    public var friendSharesLiveLocation: Bool
    public var friendSharesTimeline: Bool

    public var id: String { friendId }

    public init(
        friendId: String, email: String? = nil, fullName: String? = nil, avatar: String? = nil,
        lastLatitude: Double? = nil, lastLongitude: Double? = nil, lastSeen: Date? = nil,
        lastBattery: Double? = nil, lastAccuracy: Double? = nil, lastLocation: String? = nil,
        latestActivityType: String? = nil, latestActivityDurationSeconds: Double? = nil,
        friendSharesLiveLocation: Bool = false, friendSharesTimeline: Bool = false
    ) {
        self.friendId = friendId
        self.email = email
        self.fullName = fullName
        self.avatar = avatar
        self.lastLatitude = lastLatitude
        self.lastLongitude = lastLongitude
        self.lastSeen = lastSeen
        self.lastBattery = lastBattery
        self.lastAccuracy = lastAccuracy
        self.lastLocation = lastLocation
        self.latestActivityType = latestActivityType
        self.latestActivityDurationSeconds = latestActivityDurationSeconds
        self.friendSharesLiveLocation = friendSharesLiveLocation
        self.friendSharesTimeline = friendSharesTimeline
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        friendId = try container.decode(String.self, forKey: .friendId)
        email = try container.decodeIfPresent(String.self, forKey: .email)
        fullName = try container.decodeIfPresent(String.self, forKey: .fullName)
        avatar = try container.decodeIfPresent(String.self, forKey: .avatar)
        lastLatitude = try container.decodeIfPresent(Double.self, forKey: .lastLatitude)
        lastLongitude = try container.decodeIfPresent(Double.self, forKey: .lastLongitude)
        lastSeen = try container.decodeIfPresent(Date.self, forKey: .lastSeen)
        lastBattery = try container.decodeIfPresent(Double.self, forKey: .lastBattery)
        lastAccuracy = try container.decodeIfPresent(Double.self, forKey: .lastAccuracy)
        lastLocation = try container.decodeIfPresent(String.self, forKey: .lastLocation)
        latestActivityType = try container.decodeIfPresent(String.self, forKey: .latestActivityType)
        latestActivityDurationSeconds = try container.decodeIfPresent(Double.self, forKey: .latestActivityDurationSeconds)
        friendSharesLiveLocation = try container.decodeIfPresent(Bool.self, forKey: .friendSharesLiveLocation) ?? false
        friendSharesTimeline = try container.decodeIfPresent(Bool.self, forKey: .friendSharesTimeline) ?? false
    }

    private enum CodingKeys: String, CodingKey {
        case friendId, email, fullName, avatar, lastLatitude, lastLongitude, lastSeen, lastBattery, lastAccuracy
        case lastLocation, latestActivityType, latestActivityDurationSeconds, friendSharesLiveLocation, friendSharesTimeline
    }

    /// The name to show: the full name, else the email.
    public var name: String {
        let trimmed = fullName?.trimmingCharacters(in: .whitespaces) ?? ""
        return trimmed.isEmpty ? (email ?? "Friend") : trimmed
    }

    /// Up to two letters for a marker: "Alex Morgan" → "AM", "alex@example.com" → "A".
    public var initials: String { Self.initials(of: name) }

    public static func initials(of name: String) -> String {
        let local = name.split(separator: "@").first.map(String.init) ?? name
        let words = local.split(whereSeparator: { $0 == " " || $0 == "." || $0 == "-" || $0 == "_" }).filter { !$0.isEmpty }
        let letters = words.prefix(2).compactMap(\.first).map { String($0).uppercased() }
        return letters.isEmpty ? "?" : (name.contains("@") ? letters[0] : letters.joined())
    }

    /// Where they were last seen, when they share it.
    public var position: (latitude: Double, longitude: Double)? {
        guard friendSharesLiveLocation, let lastLatitude, let lastLongitude else { return nil }
        return (lastLatitude, lastLongitude)
    }

    /// The place at their last point; nil for the server's "N/A".
    public var place: String? {
        let trimmed = lastLocation?.trimmingCharacters(in: .whitespaces) ?? ""
        return trimmed.isEmpty || trimmed == "N/A" ? nil : trimmed
    }

    /// The avatar's address on `server`; nil when they have none. Only a path on the server is used.
    public func avatarURL(on server: URL) -> URL? {
        guard let avatar, avatar.hasPrefix("/"), !avatar.hasPrefix("//"), !avatar.contains("..") else { return nil }
        return GeoPulseClient.url(String(avatar.dropFirst()), on: server)
    }

    /// How fresh their last point is, like the web's friend list: online under 5 minutes, recent under an hour.
    public enum Freshness: Equatable, Sendable { case online, recent, offline, noLocation }

    public func freshness(now: Date = Date()) -> Freshness {
        guard let lastSeen, position != nil else { return .noLocation }
        let minutes = now.timeIntervalSince(lastSeen) / 60
        if minutes < 5 { return .online }
        if minutes < 60 { return .recent }
        return .offline
    }

    /// "Just now", "12 min ago", "3 h ago", "2 days ago".
    public static func ago(_ date: Date, now: Date = Date()) -> String {
        let minutes = Int(max(0, now.timeIntervalSince(date)) / 60)
        if minutes < 1 { return "Just now" }
        if minutes < 60 { return "\(minutes) min ago" }
        if minutes < 1_440 { return "\(minutes / 60) h ago" }
        let days = minutes / 1_440
        return days == 1 ? "1 day ago" : "\(days) days ago"
    }
}

/// What you share with one friend (`/friends/permissions`).
public struct FriendSharing: Decodable, Equatable, Sendable {
    public var friendId: String
    public var shareTimeline: Bool
    public var shareLiveLocation: Bool

    public init(friendId: String, shareTimeline: Bool, shareLiveLocation: Bool) {
        self.friendId = friendId
        self.shareTimeline = shareTimeline
        self.shareLiveLocation = shareLiveLocation
    }

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        friendId = try container.decode(String.self, forKey: .friendId)
        shareTimeline = try container.decodeIfPresent(Bool.self, forKey: .shareTimeline) ?? false
        shareLiveLocation = try container.decodeIfPresent(Bool.self, forKey: .shareLiveLocation) ?? false
    }

    private enum CodingKeys: String, CodingKey { case friendId, shareTimeline, shareLiveLocation }
}

/// A friend invitation, sent or received.
public struct FriendInvitation: Decodable, Equatable, Sendable, Identifiable {
    public var id: Int64
    public var senderId: String?
    public var senderName: String?
    public var receiverId: String?
    public var receiverName: String?
    /// "PENDING", "ACCEPTED", "REJECTED", "CANCELLED".
    public var invitationStatus: String?

    public var isPending: Bool { (invitationStatus ?? "PENDING").uppercased() == "PENDING" }
}

/// A user of the server who can be invited (`/friends/candidates`).
public struct InviteCandidate: Decodable, Equatable, Sendable, Identifiable {
    public var userId: String
    public var email: String
    public var fullName: String?
    public var avatar: String?

    public var id: String { userId }
}

/// A friend's recent points (`/friends/trails`), oldest first.
public struct FriendTrail: Decodable, Equatable, Sendable {
    public var friendId: String
    public var points: [PathPoint]

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        friendId = try container.decode(String.self, forKey: .friendId)
        points = (try container.decodeIfPresent([PathPoint].self, forKey: .points) ?? []).sorted { $0.timestamp < $1.timestamp }
    }

    private enum CodingKeys: String, CodingKey { case friendId, points }
}

/// How far back friends' trails go, like the web's `friendsTrailRange.js`: the last hour, six hours, or today.
public enum FriendTrailRange: String, CaseIterable, Sendable {
    case hour = "1h"
    case sixHours = "6h"
    case today

    public var title: String {
        switch self {
        case .hour: return "Last Hour"
        case .sixHours: return "Last 6 Hours"
        case .today: return "Today"
        }
    }

    /// The `minutes` to ask for (1…1440): today is the time since midnight in `calendar`'s timezone.
    public func minutes(now: Date = Date(), calendar: Calendar) -> Int {
        switch self {
        case .hour: return 60
        case .sixHours: return 360
        case .today:
            let since = now.timeIntervalSince(calendar.startOfDay(for: now)) / 60
            return min(1_440, max(1, Int(since.rounded(.up))))
        }
    }

    /// The trail's points in this range: today's only for "today" (the minutes are rounded up).
    public func keep(_ points: [PathPoint], now: Date = Date(), calendar: Calendar) -> [PathPoint] {
        guard self == .today else { return points }
        return points.filter { calendar.isDate($0.timestamp, inSameDayAs: now) }
    }
}

/// One person's timeline in `/timeline/multi-user`.
public struct SharedTimeline: Decodable, Equatable, Sendable {
    public var userId: String
    public var fullName: String?
    public var email: String?
    public var avatar: String?
    /// "#rrggbb", the color the server gives this person.
    public var assignedColor: String?
    public var timeline: Timeline
    /// The recorded path, one list per segment.
    public var pathSegments: [[PathPoint]]

    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        userId = try container.decode(String.self, forKey: .userId)
        fullName = try container.decodeIfPresent(String.self, forKey: .fullName)
        email = try container.decodeIfPresent(String.self, forKey: .email)
        avatar = try container.decodeIfPresent(String.self, forKey: .avatar)
        assignedColor = try container.decodeIfPresent(String.self, forKey: .assignedColor)
        timeline = try container.decodeIfPresent(Timeline.self, forKey: .timeline) ?? Timeline()
        pathSegments = try container.decodeIfPresent([[PathPoint]].self, forKey: .pathSegments) ?? []
    }

    private enum CodingKeys: String, CodingKey { case userId, fullName, email, avatar, assignedColor, timeline, pathSegments }
}

/// The user's own last point on the server (`/gps/points/latest`).
public struct LatestPoint: Decodable, Equatable, Sendable {
    public struct Coordinates: Decodable, Equatable, Sendable {
        public var lat: Double
        public var lng: Double
    }
    public var timestamp: Date
    public var coordinates: Coordinates
}

extension GeoPulseClient {
    public func friends() async throws -> [Friend] {
        try await authorizedJSON("api/v1/friends")
    }

    /// What you share with each friend.
    public func friendSharing() async throws -> [FriendSharing] {
        try await authorizedJSON("api/v1/friends/permissions")
    }

    public func shareTimeline(with friendId: String, _ on: Bool) async throws -> FriendSharing {
        try await authorizedJSON(
            "api/v1/friends/\(Self.segment(friendId))/permissions", method: "PUT",
            body: try JSONSerialization.data(withJSONObject: ["shareTimeline": on]))
    }

    public func shareLiveLocation(with friendId: String, _ on: Bool) async throws -> FriendSharing {
        try await authorizedJSON(
            "api/v1/friends/\(Self.segment(friendId))/permissions/live", method: "PUT",
            body: try JSONSerialization.data(withJSONObject: ["shareLiveLocation": on]))
    }

    /// Ends the friendship for both.
    public func removeFriend(_ friendId: String) async throws {
        _ = try await authorized("api/v1/friends/\(Self.segment(friendId))", method: "DELETE", query: [], body: nil)
    }

    /// The recent points of every friend who shares their live location (`minutes` 1…1440).
    public func friendTrails(minutes: Int) async throws -> [FriendTrail] {
        try await authorizedJSON(
            "api/v1/friends/trails",
            query: [URLQueryItem(name: "minutes", value: String(min(1_440, max(1, minutes))))])
    }

    /// Users matching part of an email or name (at most 20), without friends and pending invitations.
    public func inviteCandidates(_ query: String) async throws -> [InviteCandidate] {
        try await authorizedJSON("api/v1/friends/candidates", query: [URLQueryItem(name: "q", value: query)])
    }

    public func receivedInvitations() async throws -> [FriendInvitation] {
        try await authorizedJSON("api/v1/friend-invitations/received")
    }

    public func sentInvitations() async throws -> [FriendInvitation] {
        try await authorizedJSON("api/v1/friend-invitations/sent")
    }

    public func sendInvitation(to email: String) async throws -> FriendInvitation {
        try await authorizedJSON(
            "api/v1/friend-invitations", method: "POST",
            body: try JSONSerialization.data(withJSONObject: ["receiverEmail": email]))
    }

    public func acceptInvitation(_ id: Int64) async throws -> FriendInvitation {
        try await authorizedJSON("api/v1/friend-invitations/\(id)/accept", method: "POST")
    }

    public func declineInvitation(_ id: Int64) async throws -> FriendInvitation {
        try await authorizedJSON("api/v1/friend-invitations/\(id)/reject", method: "POST")
    }

    /// Withdraws an invitation you sent.
    public func cancelInvitation(_ id: Int64) async throws -> FriendInvitation {
        try await authorizedJSON("api/v1/friend-invitations/\(id)", method: "DELETE")
    }

    /// A friend's timeline and path for the range (only while they share their timeline with you).
    public func friendTimeline(_ friendId: String, from: Date, to: Date) async throws -> SharedTimeline {
        struct Response: Decodable { var timelines: [SharedTimeline]? }
        let format = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        let response: Response = try await authorizedJSON(
            "api/v1/timeline/multi-user",
            query: [
                URLQueryItem(name: "from", value: from.formatted(format)), URLQueryItem(name: "to", value: to.formatted(format)),
                URLQueryItem(name: "userIds", value: friendId)
            ])
        guard let timeline = response.timelines?.first(where: { $0.userId.lowercased() == friendId.lowercased() }) else {
            throw APIError.http(status: 403, code: "FRIEND_TIMELINE_NOT_SHARED")
        }
        return timeline
    }

    /// The user's own last point on the server; nil when there is none (an empty answer).
    public func latestPoint() async throws -> LatestPoint? {
        let result = try await authorized("api/v1/gps/points/latest", method: "GET", query: [], body: nil)
        guard result.status != 204, !result.body.isEmpty else { return nil }
        return try Self.decode(result.body)
    }
}

/// What to tell the user when an invitation or friend change fails, by GeoPulse's error code.
public enum FriendErrorText {
    public static func message(_ error: Error) -> String {
        guard case let .http(_, code, _) = error as? APIError else { return error.localizedDescription }
        switch code {
        case "FRIEND_INVITATION_RECIPIENT_NOT_FOUND": return "No one on this GeoPulse server uses that email."
        case "INVALID_FRIEND_INVITATION":
            return "You can't invite them: you may already be friends, an invitation may be waiting, or it's your own email."
        case "FRIEND_INVITATION_NOT_FOUND", "FRIEND_INVITATION_WRONG_STATUS":
            return "This invitation is no longer open."
        case "FRIEND_RELATIONSHIP_NOT_FOUND": return "You're no longer friends."
        default: return error.localizedDescription
        }
    }
}
