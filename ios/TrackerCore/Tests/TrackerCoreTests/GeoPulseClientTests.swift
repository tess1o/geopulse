import XCTest

@testable import TrackerCore

private final class MemoryTokenStore: SessionTokenStore, @unchecked Sendable {
    private let lock = NSLock()
    private var tokens: SessionTokens?

    init(_ tokens: SessionTokens? = nil) { self.tokens = tokens }

    func load() -> SessionTokens? { lock.withLock { tokens } }
    @discardableResult
    func save(_ tokens: SessionTokens?) -> Bool {
        lock.withLock { self.tokens = tokens }
        return true
    }
}

/// Answers by path; counts requests per path.
private final class RoutingTransport: UploadTransport, @unchecked Sendable {
    typealias Route = @Sendable (URLRequest) async throws -> HTTPResult
    private let lock = NSLock()
    private var routes: [String: Route]
    private var calls: [String: Int] = [:]
    private var lastRequests: [String: URLRequest] = [:]

    init(_ routes: [String: Route]) { self.routes = routes }

    func count(_ path: String) -> Int { lock.withLock { calls[path] ?? 0 } }
    func last(_ path: String) -> URLRequest? { lock.withLock { lastRequests[path] } }

    func send(_ request: URLRequest) async throws -> HTTPResult {
        let path = request.url!.path
        let route: Route? = lock.withLock {
            calls[path, default: 0] += 1
            lastRequests[path] = request
            return routes[path]
        }
        guard let route else { return HTTPResult(status: 404) }
        return try await route(request)
    }
}

private func json(_ object: Any, status: Int = 200) -> HTTPResult {
    HTTPResult(status: status, body: try! JSONSerialization.data(withJSONObject: object))
}

final class GeoPulseClientTests: XCTestCase {
    private let server = URL(string: "https://geo.example.com")!
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func client(_ transport: RoutingTransport, _ store: MemoryTokenStore) -> GeoPulseClient {
        GeoPulseClient(serverURL: server, transport: transport, tokenStore: store, now: { self.t0 })
    }

    func testMobileCodeExchangeIsOnlyStoredWhenAdopted() async throws {
        let transport = RoutingTransport([
            "/api/v1/auth/mobile-sessions": { request in
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: String]
                XCTAssertEqual(body["sessionCode"], "abc")
                return json([
                    "id": "user-1", "accessToken": "a1", "refreshToken": "r1", "expiresIn": 1800,
                    "email": "me@example.com", "timezone": "Europe/Kyiv"
                ])
            }
        ])
        let store = MemoryTokenStore()
        let api = client(transport, store)
        let session = try await api.exchangeMobileCode("abc")

        XCTAssertEqual(session.user.id, "user-1")
        XCTAssertNil(store.load(), "nothing stored until the setup finished")
        let stored = await api.adopt(session.tokens)
        XCTAssertTrue(stored)
        XCTAssertEqual(
            store.load(),
            SessionTokens(
                accessToken: "a1", refreshToken: "r1",
                expiresAt: t0.addingTimeInterval(1800), serverURL: server))
    }

    func testASessionOfAnotherServerIsNeverUsed() async {
        let transport = RoutingTransport(["/api/v1/users/me": { _ in json(["email": "me@example.com"]) }])
        let store = MemoryTokenStore(
            SessionTokens(
                accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600),
                serverURL: URL(string: "https://other.example.com")!))
        do {
            _ = try await client(transport, store).me()
            XCTFail("expected signedOut")
        } catch {
            XCTAssertEqual(error as? APIError, .signedOut)
        }
        XCTAssertEqual(transport.count("/api/v1/users/me"), 0, "the other server's token is not sent here")
    }

    func testARefreshFinishingAfterSignOutDoesNotRestoreTheSession() async {
        let transport = RoutingTransport([
            "/api/v1/auth/api-sessions/current/refresh": { _ in
                try await Task.sleep(for: .milliseconds(200))
                return json(["accessToken": "a2", "refreshToken": "r2", "expiresIn": 1800])
            },
            "/api/v1/users/me": { _ in json(["email": "me@example.com"]) }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0))
        let api = client(transport, store)
        let request = Task { try await api.me() }
        try? await Task.sleep(for: .milliseconds(50))
        await api.signOut()

        _ = try? await request.value
        XCTAssertNil(store.load(), "the late refresh must not bring the session back")
        let signedIn = await api.isSignedIn
        XCTAssertFalse(signedIn)
    }

    func testCreatesAnIngestOnlyToken() async throws {
        let transport = RoutingTransport([
            "/api/v1/api-tokens": { request in
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer a1")
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual(body["scopes"] as? [String], ["gps:ingest"])
                XCTAssertNil(body["expiresAt"], "no expiry, so tracking never stops because of it")
                return json(["token": "gp_secret", "apiToken": ["id": "t1"]])
            }
        ])
        let session = SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600))
        let token = try await client(transport, MemoryTokenStore()).createIngestToken(name: "iPhone", using: session)
        XCTAssertEqual(token, CreatedToken(id: "t1", secret: "gp_secret"))
    }

    func testRefreshesBeforeAnExpiringTokenIsUsed() async throws {
        let transport = RoutingTransport([
            "/api/v1/auth/api-sessions/current/refresh": { _ in json(["accessToken": "a2", "refreshToken": "r2", "expiresIn": 1800]) },
            "/api/v1/users/me": { request in
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer a2")
                return json(["email": "me@example.com", "timezone": "UTC"])
            }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(30)))
        _ = try await client(transport, store).me()
        XCTAssertEqual(store.load()?.refreshToken, "r2", "the rotated refresh token is stored")
    }

    func testA401RefreshesOnceAndRetries() async throws {
        let transport = RoutingTransport([
            "/api/v1/auth/api-sessions/current/refresh": { _ in json(["accessToken": "a2", "refreshToken": "r2", "expiresIn": 1800]) },
            "/api/v1/users/me": { request in
                request.value(forHTTPHeaderField: "Authorization") == "Bearer a2"
                    ? json(["email": "me@example.com"]) : HTTPResult(status: 401)
            }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        let profile = try await client(transport, store).me()
        XCTAssertEqual(profile.email, "me@example.com")
        XCTAssertEqual(transport.count("/api/v1/users/me"), 2)
    }

    func testARefusedRefreshSignsOut() async {
        let transport = RoutingTransport([
            "/api/v1/auth/api-sessions/current/refresh": { _ in json(["code": "INVALID_REFRESH_TOKEN"], status: 400) }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0))
        do {
            _ = try await client(transport, store).me()
            XCTFail("expected signedOut")
        } catch {
            XCTAssertEqual(error as? APIError, .signedOut)
        }
        XCTAssertNil(store.load())
    }

    func testParallelRequestsShareOneRefresh() async throws {
        let transport = RoutingTransport([
            "/api/v1/auth/api-sessions/current/refresh": { _ in
                try await Task.sleep(for: .milliseconds(100))
                return json(["accessToken": "a2", "refreshToken": "r2", "expiresIn": 1800])
            },
            "/api/v1/users/me": { _ in json(["email": "me@example.com"]) }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0))
        let api = client(transport, store)
        async let first = api.me()
        async let second = api.me()
        async let third = api.me()
        _ = try await (first, second, third)
        XCTAssertEqual(
            transport.count("/api/v1/auth/api-sessions/current/refresh"), 1,
            "a second refresh would reuse r1 and the server would sign the session out")
    }

    func testDecodesTheTimelineAndJavaInstants() async throws {
        let transport = RoutingTransport([
            "/api/v1/timeline": { request in
                let query = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.queryItems!
                XCTAssertEqual(query.map(\.name), ["from", "to"])
                return json([
                    "stays": [
                        [
                            "id": 1, "timestamp": "2026-12-22T07:00:00.123456789Z", "locationName": "Home",
                            "stayDuration": 3600, "latitude": 49.84, "longitude": 24.03
                        ]
                    ],
                    "trips": [
                        [
                            "id": 2, "timestamp": "2026-12-22T08:00:00Z", "latitude": 49.84, "longitude": 24.03,
                            "endLatitude": 49.85, "endLongitude": 24.05, "tripDuration": 900, "distanceMeters": 4200,
                            "movementType": "CAR"
                        ]
                    ],
                    "dataGaps": []
                ])
            }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        let timeline = try await client(transport, store).timeline(from: t0, to: t0.addingTimeInterval(86_400))

        XCTAssertEqual(timeline.stays.first?.locationName, "Home")
        XCTAssertEqual(timeline.stays.first?.timestamp.timeIntervalSince1970 ?? 0, 1_797_922_800.123, accuracy: 0.001)
        XCTAssertEqual(timeline.trips.first?.movementType, "CAR")
        XCTAssertEqual(timeline.trips.first?.distanceMeters, 4200)
    }

    func testDecodesThePathSegments() async throws {
        let transport = RoutingTransport([
            "/api/v1/gps/points/path": { _ in
                json([
                    "pointCount": 3, "points": [],
                    "segments": [
                        [
                            ["latitude": 49.84, "longitude": 24.03, "timestamp": "2026-12-22T08:00:00Z", "accuracy": 5],
                            ["latitude": 49.85, "longitude": 24.03, "timestamp": "2026-12-22T08:01:00Z"]
                        ],
                        [["latitude": 49.86, "longitude": 24.04, "timestamp": "2026-12-22T09:00:00Z"]]
                    ]
                ])
            }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        let segments = try await client(transport, store).path(from: t0, to: t0.addingTimeInterval(86_400))
        XCTAssertEqual(segments.map(\.count), [2, 1], "a gap in recording splits the path")
        XCTAssertEqual(segments[0][1].latitude, 49.85)
    }

    func testDecodesRawPointsAndAsksForTheLimit() async throws {
        let transport = RoutingTransport([
            "/api/v1/gps/points/map": { request in
                let query = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.queryItems!
                XCTAssertEqual(query.first { $0.name == "limit" }?.value, "10000")
                return json([
                    "points": [
                        [
                            "id": 7, "timestamp": "2026-03-16T08:00:00Z", "latitude": 51.5, "longitude": -0.12,
                            "accuracy": 6.5, "velocity": 0.72, "sourceType": "MOBILE_APP"
                        ]
                    ],
                    "totalCount": 61, "returnedCount": 1, "limit": 1, "limited": true
                ])
            }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        let raw = try await client(transport, store).rawPoints(from: t0, to: t0.addingTimeInterval(86_400))
        XCTAssertEqual(raw.points.first?.accuracy, 6.5)
        XCTAssertEqual(raw.totalCount, 61)
        XCTAssertTrue(raw.limited)
    }

    func testDecodesFavoritePointsAndAreas() async throws {
        let transport = RoutingTransport([
            "/api/v1/favorites": { _ in
                json([
                    "points": [
                        [
                            "id": 311, "latitude": 51.519, "longitude": -0.126, "name": "Museum", "type": "POINT",
                            "validFrom": NSNull(), "validUntil": "2026-03-17T00:00:00Z"
                        ]
                    ],
                    "areas": [
                        [
                            "id": 312, "name": "Tower", "type": "AREA", "northEastLat": 51.5095, "northEastLon": -0.0725,
                            "southWestLat": 51.5065, "southWestLon": -0.079, "latitude": 51.508, "longitude": -0.07575,
                            "geometry": [
                                "type": "Polygon",
                                "coordinates": [
                                    [
                                        [-0.079, 51.5095], [-0.0725, 51.5095],
                                        [-0.0725, 51.5065], [-0.079, 51.5095]
                                    ]
                                ]
                            ]
                        ],
                        [
                            "id": 313, "name": "Box", "type": "AREA", "northEastLat": 2, "northEastLon": 2,
                            "southWestLat": 1, "southWestLon": 1
                        ]
                    ]
                ])
            }
        ])
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        let favorites = try await client(transport, store).favorites()

        XCTAssertEqual(favorites.map(\.id), [311, 312, 313])
        XCTAssertEqual(favorites[0].shape, .point)
        XCTAssertNotNil(favorites[0].validUntil)
        guard case let .area(rings) = favorites[1].shape else { return XCTFail("an area") }
        XCTAssertEqual(
            rings.first?.first, FavoritePlace.Coordinate(latitude: 51.5095, longitude: -0.079),
            "GeoJSON is [lon, lat]")
        guard case let .area(box) = favorites[2].shape else { return XCTFail("an area") }
        XCTAssertEqual(box.first?.count, 5, "without a drawn polygon the area is its bounding box")
        XCTAssertEqual(favorites[2].latitude, 1.5, "the label goes in the middle of the box")
    }

    func testOnlyFavoriteVersionsOfTheShownDaysAreShown() {
        let day = Date(timeIntervalSince1970: 1_773_619_200)  // 2026-03-16 00:00 UTC
        let next = day.addingTimeInterval(86_400)
        let old = FavoritePlace(id: 1, name: "Old", latitude: 0, longitude: 0, validUntil: day)
        let current = FavoritePlace(id: 2, name: "Current", latitude: 0, longitude: 0, validFrom: day)
        let later = FavoritePlace(id: 3, name: "Later", latitude: 0, longitude: 0, validFrom: next)
        let always = FavoritePlace(id: 4, name: "Always", latitude: 0, longitude: 0)
        let during = FavoritePlace(
            id: 5, name: "During", latitude: 0, longitude: 0,
            validFrom: day.addingTimeInterval(3_600), validUntil: day.addingTimeInterval(7_200))

        XCTAssertEqual(
            FavoritePlace.shown([old, current, later, always, during], from: day, to: next).map(\.id), [2, 4, 5],
            "validUntil is exclusive and validFrom inclusive, like the web's appliesAt")
    }

    func testParsesInstantsWithAnyFractionLength() {
        XCTAssertEqual(GeoPulseClient.parseInstant("2026-12-22T07:00:00Z")?.timeIntervalSince1970, 1_797_922_800)
        XCTAssertEqual(GeoPulseClient.parseInstant("2026-12-22T07:00:00.5Z")?.timeIntervalSince1970, 1_797_922_800.5)
        XCTAssertNotNil(GeoPulseClient.parseInstant("2026-12-22T07:00:00.123456+02:00"))
        XCTAssertNil(GeoPulseClient.parseInstant("yesterday"))
    }
}

final class ImmichClientTests: XCTestCase {
    private let server = URL(string: "https://geo.example.com")!
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func client(_ transport: RoutingTransport) -> GeoPulseClient {
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        return GeoPulseClient(serverURL: server, transport: transport, tokenStore: store, now: { self.t0 })
    }

    func testImmichIsOffWhenNotSetUpOrDisabled() async throws {
        let notSetUp = RoutingTransport(["/api/v1/integrations/immich": { _ in HTTPResult(status: 204) }])
        let disabled = RoutingTransport([
            "/api/v1/integrations/immich": { _ in
                json(["serverUrl": "http://immich", "enabled": false, "apiKey": "********"])
            }
        ])
        let enabled = RoutingTransport([
            "/api/v1/integrations/immich": { _ in
                json(["serverUrl": "http://immich", "enabled": true, "apiKey": "********"])
            }
        ])
        let notSetUpResult = try await client(notSetUp).immichEnabled()
        let disabledResult = try await client(disabled).immichEnabled()
        let enabledResult = try await client(enabled).immichEnabled()
        XCTAssertFalse(notSetUpResult, "204: not set up")
        XCTAssertFalse(disabledResult)
        XCTAssertTrue(enabledResult)
    }

    func testAPhotoWithoutATimeIsLeftOutInsteadOfFailingTheSearch() async throws {
        let transport = RoutingTransport([
            "/api/v1/integrations/immich/photos/search": { request in
                let query = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.queryItems!
                XCTAssertEqual(query.map(\.name), ["from", "to"])
                return json([
                    "photos": [
                        [
                            "id": "p1", "takenAt": "2026-03-16T10:30:00Z", "latitude": 51.5, "longitude": -0.07,
                            "thumbnailUrl": "/api/v1/integrations/immich/photos/p1/thumbnail"
                        ],
                        ["id": "p2", "takenAt": NSNull()]
                    ], "totalCount": 2
                ])
            }
        ])
        let photos = try await client(transport).photos(from: t0, to: t0.addingTimeInterval(86_400))
        XCTAssertEqual(photos.map(\.id), ["p1"])
        XCTAssertEqual(photos.first?.thumbnailUrl, "/api/v1/integrations/immich/photos/p1/thumbnail")
    }

    func testPhotoImagesAreOnlyFetchedFromImmichPhotoPaths() async throws {
        let transport = RoutingTransport([
            "/api/v1/integrations/immich/photos/p1/thumbnail": { request in
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer a1")
                return HTTPResult(status: 200, body: Data([0xFF, 0xD8]))
            }
        ])
        let api = client(transport)
        let data = try await api.photoData(path: "/api/v1/integrations/immich/photos/p1/thumbnail")
        XCTAssertEqual(data, Data([0xFF, 0xD8]))
        for path in [
            "/api/v1/users/me", "https://evil.example/api/v1/integrations/immich/photos/x",
            "/api/v1/integrations/immich/photos/../../users/me", "/api/v1/integrations/immich/photos/p1?x=1"
        ] {
            do {
                _ = try await api.photoData(path: path)
                XCTFail("the session must not be sent for \(path)")
            } catch {}
        }
        XCTAssertEqual(transport.count("/api/v1/users/me"), 0)
    }

    func testPhotosOfAnItemIncludeBothEnds() {
        let start = Date(timeIntervalSince1970: 1_000)
        let photos = [
            ImmichPhoto(id: "after", takenAt: start.addingTimeInterval(601)),
            ImmichPhoto(id: "end", takenAt: start.addingTimeInterval(600)),
            ImmichPhoto(id: "start", takenAt: start),
            ImmichPhoto(id: "before", takenAt: start.addingTimeInterval(-1))
        ]
        XCTAssertEqual(
            ImmichPhoto.taken(photos, from: start, to: start.addingTimeInterval(600)).map(\.id), ["start", "end"],
            "inclusive like the web's cards, oldest first")
        XCTAssertTrue(ImmichPhoto.taken(photos, from: start, to: start.addingTimeInterval(-5)).isEmpty)
    }

    func testPhotosCloseOnScreenShareAPin() {
        let groups = ScreenGrouping.groups([(0, 0), (30, 0), (100, 0), (60, 10), (101, 1)], within: 56)
        XCTAssertEqual(groups, [[0, 1], [2, 3, 4]], "each point joins the first group whose first point is near")
    }
}

final class NotesClientTests: XCTestCase {
    private let server = URL(string: "https://geo.example.com")!
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func client(_ transport: RoutingTransport) -> GeoPulseClient {
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        return GeoPulseClient(serverURL: server, transport: transport, tokenStore: store, now: { self.t0 })
    }

    func testSearchesNotesIncludingMemosAndDecodesThem() async throws {
        let transport = RoutingTransport([
            "/api/v1/notes/search": { request in
                let query = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.queryItems!
                XCTAssertEqual(query.first { $0.name == "includeExternal" }?.value, "true")
                return json([
                    "notes": [
                        [
                            "id": 1, "source": "GEOPULSE", "title": "View", "contentMarkdown": "**Nice**",
                            "eventTime": "2026-03-16T12:30:00Z",
                            "latitude": 51.5, "longitude": -0.07, "anchorType": "TIMESTAMP", "editable": true
                        ],
                        [
                            "source": "MEMOS", "externalId": "memos/42", "externalUrl": "https://memos/m/42", "contentMarkdown": "x",
                            "createdAt": "2026-03-16T13:00:00Z", "editable": false
                        ]
                    ]
                ])
            }
        ])
        let notes = try await client(transport).notes(from: t0, to: t0.addingTimeInterval(86_400))
        XCTAssertEqual(notes.map(\.id), ["GEOPULSE-1", "MEMOS-memos/42"])
        XCTAssertTrue(notes[0].canEdit)
        XCTAssertFalse(notes[1].canEdit, "Memos notes are changed in Memos")
        XCTAssertEqual(notes[1].time, GeoPulseClient.parseInstant("2026-03-16T13:00:00Z"), "no event time: created")
    }

    func testCreatesAndDeletesNotes() async throws {
        let transport = RoutingTransport([
            "/api/v1/notes": { request in
                XCTAssertEqual(request.httpMethod, "POST")
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual(body["anchorType"] as? String, "STAY")
                XCTAssertEqual(body["anchorId"] as? Int, 7)
                XCTAssertEqual(body["eventTime"] as? String, "2027-01-15T08:00:00Z")
                XCTAssertNil(body["visibility"], "nothing for Memos when saving to GeoPulse")
                return json(
                    ["id": 9, "source": "GEOPULSE", "contentMarkdown": "Hi", "anchorType": "STAY", "anchorId": 7],
                    status: 201)
            },
            "/api/v1/notes/9": { request in
                XCTAssertEqual(request.httpMethod, "DELETE")
                return HTTPResult(status: 204)
            },
            "/api/v1/integrations/memos": { _ in HTTPResult(status: 204) }
        ])
        let api = client(transport)
        let stay = TimelineEntry(
            id: "s", itemId: "s", serverId: 7, start: t0, end: t0.addingTimeInterval(600),
            visibleStart: t0, visibleEnd: t0.addingTimeInterval(600),
            kind: .stay(name: "Home", place: nil, latitude: 1, longitude: 2))
        let created = try await api.createNote(.attached(to: stay, title: nil, content: "Hi"))
        XCTAssertEqual(created.noteId, 9)
        try await api.deleteNote(id: 9)
        XCTAssertEqual(transport.count("/api/v1/notes/9"), 1)
        let memos = try await api.memosSettings()
        XCTAssertNil(memos, "204: Memos not set up")
    }

    func testNotesGoWithTheirStayOrTripOrTheirTime() {
        let start = t0
        func item(_ kind: TimelineEntry.Kind, id: Int64, duration: Double) -> TimelineEntry {
            TimelineEntry(
                id: "\(id)", itemId: "\(id)", serverId: id, start: start, end: start.addingTimeInterval(duration),
                visibleStart: start, visibleEnd: start.addingTimeInterval(duration), kind: kind)
        }
        let stay = item(.stay(name: "A", place: nil, latitude: 0, longitude: 0), id: 5, duration: 600)
        let trip = item(
            .trip(
                movement: "CAR", distanceMeters: 1, startLatitude: 0, startLongitude: 0, endLatitude: 0,
                endLongitude: 0), id: 5, duration: 600)
        let notes = [
            TimelineNote(noteId: 1, eventTime: start.addingTimeInterval(9_999), anchorType: "STAY", anchorId: 5),
            TimelineNote(noteId: 2, eventTime: start.addingTimeInterval(60), anchorType: "TIMESTAMP"),
            TimelineNote(noteId: 3, eventTime: start.addingTimeInterval(600), anchorType: "TIMESTAMP"),
            TimelineNote(noteId: 4, eventTime: start.addingTimeInterval(30), anchorType: "TRIP", anchorId: 5)
        ]
        let end = start.addingTimeInterval(600)
        XCTAssertEqual(
            TimelineNote.notes(notes, for: stay, from: start, to: end).map(\.noteId), [2, 1],
            "its own note whenever it was written, plus notes in its time; not the trip's note")
        XCTAssertEqual(
            TimelineNote.notes(notes, for: trip, from: start, to: end).map(\.noteId), [4, 2],
            "the end is excluded, the trip with the same id gets only TRIP notes")
        let instant = item(.gap(ongoing: false), id: 8, duration: 0)
        XCTAssertEqual(
            TimelineNote.notes([TimelineNote(noteId: 6, eventTime: start)], for: instant, from: start, to: start)
                .map(\.noteId), [6], "an item without duration takes notes at its start")
    }
}

final class FavoriteEditingTests: XCTestCase {
    private let server = URL(string: "https://geo.example.com")!
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func client(_ transport: RoutingTransport) -> GeoPulseClient {
        let store = MemoryTokenStore(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        return GeoPulseClient(serverURL: server, transport: transport, tokenStore: store, now: { self.t0 })
    }

    func testAddsFavoritesWithTheirPeriodAndReturnsTheRebuild() async throws {
        let transport = RoutingTransport([
            "/api/v1/favorites/points": { request in
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual(body["name"] as? String, "Home")
                XCTAssertEqual(body["lat"] as? Double, 51.5)
                XCTAssertEqual(body["validFrom"] as? String, "2027-01-15T08:00:00Z")
                XCTAssertNil(body["validUntil"], "open end")
                return json(["jobId": "j-1", "queued": false, "favoriteId": 9])
            },
            "/api/v1/favorites/areas": { request in
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertNotNil(body["geometry"], "an area is sent as its outline, a rectangle too")
                XCTAssertEqual(body["name"] as? String, "Park")
                return json(["jobId": "j-2", "queued": true])
            }
        ])
        let api = client(transport)
        let point = try await api.addFavoritePoint(name: "Home", latitude: 51.5, longitude: -0.1, validFrom: t0, validUntil: nil)
        XCTAssertEqual(point.jobId, "j-1")
        let rectangle = AreaShape(corners: [
            .init(latitude: 2, longitude: -1), .init(latitude: 2, longitude: 1),
            .init(latitude: 0, longitude: 1), .init(latitude: 0, longitude: -1)
        ])
        let area = try await api.apply(.addArea(name: "Park", shape: rectangle, validFrom: nil, validUntil: nil))
        XCTAssertEqual(area.queued, true)
    }

    func testEditsSplitsAndDeletesWithTheHistoryRevision() async throws {
        let transport = RoutingTransport([
            "/api/v1/favorites/7": { request in
                if request.httpMethod == "DELETE" {
                    XCTAssertEqual(request.url?.query, "expectedRevision=3")
                    return json(["jobId": "j-del"])
                }
                XCTAssertEqual(request.httpMethod, "PUT")
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual(body["expectedRevision"] as? Int, 3)
                XCTAssertTrue(body["city"] is NSNull, "a cleared city is sent as null")
                return json(["favoriteId": 7])
            },
            "/api/v1/favorites/7/split": { request in
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual(body["effectiveFrom"] as? String, "2027-01-15T08:00:00.000Z")
                XCTAssertEqual(body["name"] as? String, "New Café")
                return json(["jobId": "j-split"])
            }
        ])
        let api = client(transport)
        let favorite = FavoritePlace(id: 7, name: "Old", latitude: 51.5, longitude: -0.12, historyRevision: 3)
        _ = try await api.apply(.edit(favorite, FavoriteDetails(name: "Home", city: nil, country: "UK")))
        let split = try await api.apply(.split(favorite, from: t0, FavoriteDetails(name: "New Café", city: nil, country: nil)))
        XCTAssertEqual(split.jobId, "j-split")
        let deleted = try await api.deleteFavorite(id: 7, expectedRevision: 3)
        XCTAssertEqual(deleted.jobId, "j-del")
    }

    func testDecodesJobsAndWasIHere() async throws {
        let transport = RoutingTransport([
            "/api/v1/timeline/jobs/j-1": { _ in
                json([
                    "jobId": "j-1", "status": "RUNNING", "progressPercentage": 40,
                    "currentStep": ["key": "timeline.jobs.steps.stays", "fallback": "Detecting stays"]
                ])
            },
            "/api/v1/timeline/location-lookup": { _ in
                json([
                    "latitude": 51.5, "longitude": -0.12, "matchRadiusMeters": 100,
                    "favoriteMatches": [
                        [
                            "id": 311, "name": "British Museum", "type": "point", "relation": "nearby point",
                            "distanceMeters": 1.1
                        ]
                    ],
                    "visitMatches": [
                        [
                            "sourceType": "favorite", "favoriteId": 311, "name": "British Museum",
                            "visitCount": 3, "firstVisit": "2026-03-16T08:00:00Z", "lastVisit": "2026-03-18T08:00:00Z",
                            "visits": [["id": 190774, "timestamp": "2026-03-18T08:00:00Z", "stayDuration": 3360]]
                        ]
                    ]
                ])
            }
        ])
        let api = client(transport)
        let job = try await api.timelineJob(id: "j-1")
        XCTAssertFalse(job.isFinished)
        XCTAssertEqual(job.currentStep?.fallback, "Detecting stays")
        let lookup = try await api.locationLookup(latitude: 51.5, longitude: -0.12)
        XCTAssertEqual(lookup.favoriteMatches?.first?.name, "British Museum")
        XCTAssertEqual(lookup.visitMatches?.first?.visitCount, 3)
        XCTAssertEqual(lookup.visitMatches?.first?.id, "favorite-311")
    }

    func testAPlaceWithOtherPeriodsIsRecognised() {
        let old = FavoritePlace(id: 1, name: "Café", latitude: 0, longitude: 0, historyId: "h")
        let new = FavoritePlace(id: 2, name: "Bakery", latitude: 0, longitude: 0, historyId: "h")
        let alone = FavoritePlace(id: 3, name: "Home", latitude: 0, longitude: 0, historyId: "x")
        XCTAssertTrue(old.hasOtherPeriods(in: [old, new, alone]))
        XCTAssertFalse(alone.hasOtherPeriods(in: [old, new, alone]))
    }
}

/// The Keychain before the first unlock: nothing readable, then the stored session.
private final class LockedUntilUnlockStore: SessionTokenStore, @unchecked Sendable {
    private let lock = NSLock()
    private var unlocked = false
    private let tokens: SessionTokens

    init(_ tokens: SessionTokens) { self.tokens = tokens }

    func unlock() { lock.withLock { unlocked = true } }
    func load() -> SessionTokens? { lock.withLock { unlocked ? tokens : nil } }
    @discardableResult
    func save(_ tokens: SessionTokens?) -> Bool { false }
}

final class GeoPulseClientStoreTests: XCTestCase {
    func testASessionUnreadableAtLaunchIsPickedUpOnceTheKeychainOpens() async {
        let server = URL(string: "https://geo.example.com")!
        let store = LockedUntilUnlockStore(
            SessionTokens(
                accessToken: "a", refreshToken: "r",
                expiresAt: Date().addingTimeInterval(3_600), serverURL: server))
        let client = GeoPulseClient(serverURL: server, transport: RoutingTransport([:]), tokenStore: store)

        let beforeUnlock = await client.isSignedIn
        XCTAssertFalse(beforeUnlock)
        store.unlock()
        let afterUnlock = await client.isSignedIn
        XCTAssertTrue(afterUnlock, "the client kept the empty read from before the first unlock")
    }

    func testAdoptSaysWhenTheStoreRefusedTheSession() async {
        let server = URL(string: "https://geo.example.com")!
        let store = LockedUntilUnlockStore(SessionTokens(accessToken: "a", refreshToken: "r", expiresAt: .distantFuture))
        let client = GeoPulseClient(serverURL: server, transport: RoutingTransport([:]), tokenStore: store)

        let stored = await client.adopt(SessionTokens(accessToken: "b", refreshToken: "rb", expiresAt: .distantFuture))

        XCTAssertFalse(stored)
    }
}
