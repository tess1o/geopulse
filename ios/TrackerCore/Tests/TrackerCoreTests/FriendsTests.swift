import XCTest

@testable import TrackerCore

private final class StoredSession: SessionTokenStore, @unchecked Sendable {
    let tokens: SessionTokens
    init(_ tokens: SessionTokens) { self.tokens = tokens }
    func load() -> SessionTokens? { tokens }
    @discardableResult func save(_ tokens: SessionTokens?) -> Bool { true }
}

/// Answers by method and percent-encoded path, and remembers the requests.
final class RouteRecorder: UploadTransport, @unchecked Sendable {
    typealias Route = @Sendable (URLRequest) throws -> HTTPResult
    private let lock = NSLock()
    private let routes: [String: Route]
    private(set) var requests: [URLRequest] = []

    /// Keys are "GET /api/v1/friends"; a key without a method answers every method.
    init(_ routes: [String: Route]) { self.routes = routes }

    func send(_ request: URLRequest) async throws -> HTTPResult {
        let path = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.percentEncodedPath
        let route: Route? = lock.withLock {
            requests.append(request)
            return routes["\(request.httpMethod ?? "GET") \(path)"] ?? routes[path]
        }
        guard let route else { return HTTPResult(status: 404) }
        return try route(request)
    }

    var last: URLRequest? { lock.withLock { requests.last } }

    func query(_ name: String) -> String? {
        last.flatMap { URLComponents(url: $0.url!, resolvingAgainstBaseURL: false) }?.queryItems?.first { $0.name == name }?.value
    }

    func body() -> [String: Any]? {
        (last?.httpBody).flatMap { try? JSONSerialization.jsonObject(with: $0) as? [String: Any] }
    }
}

func jsonResult(_ object: Any, status: Int = 200) -> HTTPResult {
    HTTPResult(status: status, body: try! JSONSerialization.data(withJSONObject: object))
}

func testClient(_ transport: UploadTransport, now: Date = Date(timeIntervalSince1970: 1_800_000_000)) -> GeoPulseClient {
    let store = StoredSession(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: now.addingTimeInterval(600)))
    return GeoPulseClient(
        serverURL: URL(string: "https://geo.example.com/geopulse")!, transport: transport, tokenStore: store,
        now: { now })
}

final class FriendsTests: XCTestCase {
    private let friendId = "7f1c2a3e-0000-4000-8000-000000000001"

    func testDecodesFriendsWithAndWithoutALiveLocation() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/friends": { _ in
                jsonResult([
                    [
                        "userId": "u", "friendId": self.friendId, "email": "alex@example.com", "fullName": "Alex Morgan",
                        "avatar": "/avatars/avatar3.png", "lastLatitude": 51.5, "lastLongitude": -0.12,
                        "lastSeen": "2026-12-23T08:00:00.123456Z", "lastBattery": 54.0, "lastAccuracy": 12.0,
                        "lastLocation": "Tower of London", "latestActivityType": "STAY", "latestActivityDurationSeconds": 3600,
                        "friendSharesLiveLocation": true, "friendSharesTimeline": false
                    ],
                    [
                        "userId": "u", "friendId": "f2", "email": "sam@example.com", "fullName": "", "avatar": "",
                        "lastLatitude": NSNull(), "lastLongitude": NSNull(), "lastSeen": NSNull(), "lastLocation": "N/A",
                        "latestActivityDurationSeconds": 0, "friendSharesLiveLocation": false, "friendSharesTimeline": true
                    ]
                ])
            }
        ])
        let friends = try await testClient(transport).friends()
        XCTAssertEqual(friends.count, 2)
        let alex = friends[0]
        XCTAssertEqual(alex.name, "Alex Morgan")
        XCTAssertEqual(alex.initials, "AM")
        XCTAssertEqual(alex.position?.latitude, 51.5)
        XCTAssertEqual(alex.place, "Tower of London")
        XCTAssertEqual(alex.lastBattery, 54)
        XCTAssertEqual(alex.lastSeen, GeoPulseClient.parseInstant("2026-12-23T08:00:00.123Z"))
        XCTAssertEqual(
            alex.avatarURL(on: URL(string: "https://geo.example.com/geopulse")!)?.absoluteString,
            "https://geo.example.com/geopulse/avatars/avatar3.png")
        let sam = friends[1]
        XCTAssertEqual(sam.name, "sam@example.com", "an empty full name falls back to the email")
        XCTAssertEqual(sam.initials, "S")
        XCTAssertNil(sam.position)
        XCTAssertNil(sam.place, "the server's N/A is no place")
        XCTAssertNil(sam.avatarURL(on: URL(string: "https://geo.example.com")!))
        XCTAssertTrue(sam.friendSharesTimeline)
        XCTAssertEqual(sam.freshness(), .noLocation)
    }

    func testALocationIsOnlyShownWhileTheFriendSharesIt() {
        let friend = Friend(friendId: "f", lastLatitude: 1, lastLongitude: 2, friendSharesLiveLocation: false)
        XCTAssertNil(friend.position)
    }

    func testAnAvatarOnlyComesFromAPathOnTheServer() {
        let server = URL(string: "https://geo.example.com")!
        XCTAssertNil(Friend(friendId: "f", avatar: "https://evil.example.com/a.png").avatarURL(on: server))
        XCTAssertNil(Friend(friendId: "f", avatar: "//evil.example.com/a.png").avatarURL(on: server))
        XCTAssertNil(Friend(friendId: "f", avatar: "/avatars/../../etc").avatarURL(on: server))
        XCTAssertEqual(
            Friend(friendId: "f", avatar: "/avatars/avatar1.png").avatarURL(on: server)?.absoluteString,
            "https://geo.example.com/avatars/avatar1.png")
    }

    func testFreshnessAndAgoFollowTheWebsThresholds() {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        func friend(_ minutesAgo: Double) -> Friend {
            Friend(
                friendId: "f", lastLatitude: 1, lastLongitude: 2, lastSeen: now.addingTimeInterval(-minutesAgo * 60),
                friendSharesLiveLocation: true)
        }
        XCTAssertEqual(friend(4.9).freshness(now: now), .online)
        XCTAssertEqual(friend(5).freshness(now: now), .recent)
        XCTAssertEqual(friend(59).freshness(now: now), .recent)
        XCTAssertEqual(friend(60).freshness(now: now), .offline)
        XCTAssertEqual(Friend.ago(now.addingTimeInterval(-20), now: now), "Just now")
        XCTAssertEqual(Friend.ago(now.addingTimeInterval(-12 * 60), now: now), "12 min ago")
        XCTAssertEqual(Friend.ago(now.addingTimeInterval(-3 * 3_600 - 59), now: now), "3 h ago")
        XCTAssertEqual(Friend.ago(now.addingTimeInterval(-86_400), now: now), "1 day ago")
        XCTAssertEqual(Friend.ago(now.addingTimeInterval(-3 * 86_400), now: now), "3 days ago")
        XCTAssertEqual(Friend.ago(now.addingTimeInterval(60), now: now), "Just now", "a clock ahead isn't negative")
    }

    func testInitials() {
        XCTAssertEqual(Friend.initials(of: "Alex Morgan Smith"), "AM")
        XCTAssertEqual(Friend.initials(of: "jane.doe@example.com"), "J")
        XCTAssertEqual(Friend.initials(of: "  "), "?")
    }

    func testTodaysTrailAsksForTheMinutesSinceMidnightAndKeepsOnlyTodaysPoints() {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/Kyiv")!
        // 2026-12-23 08:30:20 in Kyiv (06:30:20 UTC).
        let now = GeoPulseClient.parseInstant("2026-12-23T06:30:20Z")!
        XCTAssertEqual(FriendTrailRange.today.minutes(now: now, calendar: calendar), 511, "8 h 30 min 20 s, rounded up")
        XCTAssertEqual(FriendTrailRange.hour.minutes(now: now, calendar: calendar), 60)
        XCTAssertEqual(FriendTrailRange.sixHours.minutes(now: now, calendar: calendar), 360)
        let justAfterMidnight = GeoPulseClient.parseInstant("2026-12-22T22:00:10Z")!
        XCTAssertEqual(FriendTrailRange.today.minutes(now: justAfterMidnight, calendar: calendar), 1)
        let points = [
            PathPoint(latitude: 1, longitude: 1, timestamp: GeoPulseClient.parseInstant("2026-12-22T21:59:00Z")!),
            PathPoint(latitude: 2, longitude: 2, timestamp: GeoPulseClient.parseInstant("2026-12-22T22:01:00Z")!)
        ]
        XCTAssertEqual(
            FriendTrailRange.today.keep(points, now: now, calendar: calendar).map(\.latitude), [2],
            "yesterday's point (23:59 in Kyiv) is left out")
        XCTAssertEqual(FriendTrailRange.hour.keep(points, now: now, calendar: calendar).count, 2)
    }

    func testTrailsAreSortedAndTheMinutesClamped() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/friends/trails": { _ in
                jsonResult([
                    [
                        "friendId": "f",
                        "points": [
                            ["id": 2, "latitude": 2, "longitude": 2, "timestamp": "2026-12-23T08:10:00Z", "accuracy": 5],
                            ["id": 1, "latitude": 1, "longitude": 1, "timestamp": "2026-12-23T08:00:00Z", "accuracy": 5]
                        ]
                    ]
                ])
            }
        ])
        let trails = try await testClient(transport).friendTrails(minutes: 5_000)
        XCTAssertEqual(transport.query("minutes"), "1440")
        XCTAssertEqual(trails.first?.points.map(\.latitude), [1, 2])
    }

    func testSharingChangesSendTheWebsBodies() async throws {
        let id = friendId
        let transport = RouteRecorder([
            "PUT /geopulse/api/v1/friends/\(id)/permissions": { _ in
                jsonResult(["userId": "me", "friendId": id, "shareTimeline": true, "shareLiveLocation": false])
            },
            "PUT /geopulse/api/v1/friends/\(id)/permissions/live": { _ in
                jsonResult(["userId": "me", "friendId": id, "shareTimeline": true, "shareLiveLocation": true])
            },
            "DELETE /geopulse/api/v1/friends/\(id)": { _ in HTTPResult(status: 204) }
        ])
        let client = testClient(transport)
        let timeline = try await client.shareTimeline(with: id, true)
        XCTAssertEqual(transport.body()?["shareTimeline"] as? Bool, true)
        XCTAssertTrue(timeline.shareTimeline)
        let live = try await client.shareLiveLocation(with: id, true)
        XCTAssertEqual(transport.body()?["shareLiveLocation"] as? Bool, true)
        XCTAssertTrue(live.shareLiveLocation)
        try await client.removeFriend(id)
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
    }

    func testInvitations() async throws {
        let invitation: [String: Any] = [
            "id": 9, "senderId": "me", "senderName": "Me", "receiverId": "f",
            "receiverName": "Alex", "invitationStatus": "PENDING"
        ]
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/friend-invitations": { _ in jsonResult(invitation, status: 201) },
            "GET /geopulse/api/v1/friend-invitations/received": { _ in jsonResult([invitation]) },
            "POST /geopulse/api/v1/friend-invitations/9/accept": { _ in
                var accepted = invitation
                accepted["invitationStatus"] = "ACCEPTED"
                return jsonResult(accepted)
            },
            "POST /geopulse/api/v1/friend-invitations/9/reject": { _ in jsonResult(invitation) },
            "DELETE /geopulse/api/v1/friend-invitations/9": { _ in jsonResult(invitation) },
            "GET /geopulse/api/v1/friends/candidates": { _ in
                jsonResult([["userId": "f", "email": "alex@example.com", "fullName": "Alex", "avatar": NSNull()]])
            }
        ])
        let client = testClient(transport)
        let sent = try await client.sendInvitation(to: "alex@example.com")
        XCTAssertEqual(transport.body()?["receiverEmail"] as? String, "alex@example.com")
        XCTAssertTrue(sent.isPending)
        let received = try await client.receivedInvitations()
        XCTAssertEqual(received.map(\.id), [9])
        let accepted = try await client.acceptInvitation(9)
        XCTAssertFalse(accepted.isPending)
        _ = try await client.declineInvitation(9)
        XCTAssertEqual(transport.last?.url?.path, "/geopulse/api/v1/friend-invitations/9/reject")
        _ = try await client.cancelInvitation(9)
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
        let candidates = try await client.inviteCandidates("al ex")
        XCTAssertEqual(transport.query("q"), "al ex")
        XCTAssertEqual(candidates.first?.email, "alex@example.com")
    }

    func testFriendErrorsSayWhatHappened() {
        XCTAssertEqual(
            FriendErrorText.message(APIError.http(status: 404, code: "FRIEND_INVITATION_RECIPIENT_NOT_FOUND")),
            "No one on this GeoPulse server uses that email.")
        XCTAssertTrue(FriendErrorText.message(APIError.http(status: 400, code: "INVALID_FRIEND_INVITATION")).contains("already"))
        XCTAssertEqual(FriendErrorText.message(APIError.http(status: 500, code: nil)), "HTTP 500")
    }

    func testAFriendsTimelineComesFromTheMultiUserTimeline() async throws {
        let id = friendId
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/timeline/multi-user": { _ in
                jsonResult([
                    "requestingUserId": "me",
                    "timelines": [
                        [
                            "userId": id.uppercased(), "fullName": "Alex", "assignedColor": "#e91e63",
                            "timeline": [
                                "stays": [
                                    [
                                        "id": 5, "timestamp": "2026-12-23T08:00:00Z", "stayDuration": 600,
                                        "latitude": 51.5, "longitude": -0.1, "locationName": "Home"
                                    ]
                                ],
                                "trips": [], "dataGaps": []
                            ],
                            "pathSegments": [
                                [
                                    ["latitude": 51.5, "longitude": -0.1, "timestamp": "2026-12-23T08:00:00Z"],
                                    ["latitude": 51.6, "longitude": -0.1, "timestamp": "2026-12-23T08:05:00Z"]
                                ]
                            ],
                            "stats": ["totalStays": 1]
                        ]
                    ]
                ])
            }
        ])
        let from = GeoPulseClient.parseInstant("2026-12-22T22:00:00Z")!
        let shared = try await testClient(transport).friendTimeline(id, from: from, to: from.addingTimeInterval(86_400))
        XCTAssertEqual(transport.query("userIds"), id)
        XCTAssertEqual(transport.query("from"), "2026-12-22T22:00:00.000Z")
        XCTAssertEqual(shared.assignedColor, "#e91e63")
        XCTAssertEqual(shared.timeline.stays.first?.locationName, "Home")
        XCTAssertEqual(shared.pathSegments.first?.count, 2)
    }

    func testAFriendWhoDoesntShareTheirTimelineIsAnError() async {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/timeline/multi-user": { _ in jsonResult(["requestingUserId": "me", "timelines": []]) }
        ])
        do {
            _ = try await testClient(transport).friendTimeline(friendId, from: Date(), to: Date())
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual(error as? APIError, .http(status: 403, code: "FRIEND_TIMELINE_NOT_SHARED"))
        }
    }

    func testTheLatestPointIsNilWithoutPoints() async throws {
        let empty = RouteRecorder(["GET /geopulse/api/v1/gps/points/latest": { _ in HTTPResult(status: 200) }])
        let none = try await testClient(empty).latestPoint()
        XCTAssertNil(none)
        let one = RouteRecorder([
            "GET /geopulse/api/v1/gps/points/latest": { _ in
                jsonResult(["id": 1, "timestamp": "2026-12-23T08:00:00Z", "coordinates": ["lat": 51.5, "lng": -0.12]])
            }
        ])
        let point = try await testClient(one).latestPoint()
        XCTAssertEqual(point?.coordinates.lng, -0.12)
    }
}
