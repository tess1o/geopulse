import XCTest

@testable import TrackerCore

private final class StoredSession: SessionTokenStore, @unchecked Sendable {
    let tokens: SessionTokens
    init(_ tokens: SessionTokens) { self.tokens = tokens }
    func load() -> SessionTokens? { tokens }
    @discardableResult func save(_ tokens: SessionTokens?) -> Bool { true }
}

/// Answers by percent-encoded path and remembers the requests.
private final class Recorder: UploadTransport, @unchecked Sendable {
    typealias Route = @Sendable (URLRequest) throws -> HTTPResult
    private let lock = NSLock()
    private let routes: [String: Route]
    private(set) var requests: [URLRequest] = []

    init(_ routes: [String: Route]) { self.routes = routes }

    func send(_ request: URLRequest) async throws -> HTTPResult {
        let path = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.percentEncodedPath
        let route: Route? = lock.withLock {
            requests.append(request)
            return routes[path]
        }
        guard let route else { return HTTPResult(status: 404) }
        return try route(request)
    }

    func query(_ name: String) -> String? {
        lock.withLock { requests.last }.flatMap { URLComponents(url: $0.url!, resolvingAgainstBaseURL: false) }?
            .queryItems?.first { $0.name == name }?.value
    }
}

private func json(_ object: Any) -> HTTPResult {
    HTTPResult(status: 200, body: try! JSONSerialization.data(withJSONObject: object))
}

private func date(_ text: String) -> Date { GeoPulseClient.parseInstant(text)! }

final class PlacesTests: XCTestCase {
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func client(_ transport: Recorder, server: String = "https://geo.example.com") -> GeoPulseClient {
        let store = StoredSession(SessionTokens(accessToken: "a1", refreshToken: "r1", expiresAt: t0.addingTimeInterval(600)))
        return GeoPulseClient(serverURL: URL(string: server)!, transport: transport, tokenStore: store, now: { self.t0 })
    }

    func testANameWithASlashStaysOnePathSegment() {
        let server = URL(string: "https://geo.example.com/geopulse")!
        XCTAssertEqual(
            GeoPulseClient.url("api/v1/location-analytics/cities/\(GeoPulseClient.segment("Biel/Bienne"))", on: server)
                .absoluteString, "https://geo.example.com/geopulse/api/v1/location-analytics/cities/Biel%2FBienne")
        XCTAssertEqual(
            GeoPulseClient.url("api/v1/location-analytics/countries/\(GeoPulseClient.segment("Côte d'Ivoire"))", on: server)
                .absoluteString, "https://geo.example.com/geopulse/api/v1/location-analytics/countries/C%C3%B4te%20d'Ivoire")
        XCTAssertEqual(
            GeoPulseClient.url("api/v1/favorites/7", on: URL(string: "https://geo.example.com/")!).absoluteString,
            "https://geo.example.com/api/v1/favorites/7")
    }

    func testDecodesAFavoriteAreaWithItsHistoryAndStays() async throws {
        let transport = Recorder([
            "/api/v1/places/favorite/312": { _ in
                json([
                    "type": "favorite", "id": 312, "locationName": "Tower of London", "canEdit": true, "city": "London",
                    "country": "United Kingdom",
                    "geometry": [
                        "type": "area", "latitude": 51.508, "longitude": -0.07575, "northEast": [51.5095, -0.0725],
                        "southWest": [51.5065, -0.079],
                        "coordinates": [[51.5095, -0.079], [51.5095, -0.0725], [51.5065, -0.0725], [51.5065, -0.079]]
                    ],
                    "statistics": [
                        "totalVisits": 2, "visitsThisWeek": 0, "totalDuration": 7200, "averageDuration": 3600,
                        "minDuration": 1800, "maxDuration": 5400, "firstVisit": "2026-03-16T08:00:00Z",
                        "lastVisit": "2026-03-18T08:00:00.123456Z", "visitPatterns": NSNull()
                    ],
                    "relatedFavorite": NSNull(),
                    "history": [
                        "id": "h-1", "revision": 4, "gaps": [],
                        "versions": [
                            [
                                "id": 312, "type": "AREA", "name": "Tower of London", "status": "ACTIVE",
                                "validFrom": NSNull(), "validUntil": NSNull(), "latitude": 51.508, "longitude": -0.07575,
                                "geometry": [
                                    "type": "Polygon",
                                    "coordinates": [[[-0.079, 51.5095], [-0.0725, 51.5095], [-0.0725, 51.5065]]]
                                ]
                            ]
                        ]
                    ],
                    "locationTimezone": ["timezone": "Europe/London", "status": "RESOLVED", "countryCode": "GB"]
                ])
            },
            "/api/v1/places/favorite/312/visits": { _ in
                json([
                    "items": [
                        [
                            "id": 190810, "timestamp": "2026-03-18T08:00:00Z", "stayDuration": 3360, "latitude": 51.5,
                            "longitude": -0.07, "locationName": "Tower of London", "city": NSNull()
                        ]
                    ],
                    "page": 0, "size": 50, "totalElements": 51, "totalPages": 2
                ])
            }
        ])
        let api = client(transport)
        let place = try await api.placeDetails(PlaceRef(kind: .favorite, id: 312), locationTimezones: true)
        XCTAssertEqual(transport.query("includeLocationTimezones"), "true")
        XCTAssertEqual(place.ref, PlaceRef(kind: .favorite, id: 312))
        XCTAssertEqual(place.statistics?.totalVisits, 2)
        XCTAssertNil(place.statistics?.visitPatterns)
        XCTAssertEqual(place.locationTimezone?.zone?.identifier, "Europe/London")
        XCTAssertEqual(place.geometry?.ring.count, 5, "the drawn outline, closed")
        XCTAssertEqual(place.geometry?.ring.first?.latitude, 51.5095)
        XCTAssertEqual(place.version?.name, "Tower of London")
        let favorite = try XCTUnwrap(place.version?.favorite(historyId: "h-1", revision: 4))
        XCTAssertEqual(favorite.historyRevision, 4)
        guard case let .area(rings) = favorite.shape else { return XCTFail("an area") }
        XCTAssertEqual(rings.first?.first?.latitude, 51.5095, "GeoJSON is [lon, lat]")

        let visits = try await api.placeVisits(PlaceRef(kind: .favorite, id: 312), page: 0, order: .longest)
        XCTAssertEqual(transport.query("sortBy"), "stayDuration")
        XCTAssertEqual(transport.query("sortDirection"), "desc")
        XCTAssertTrue(visits.hasMore)
        XCTAssertEqual(visits.items.first?.end, date("2026-03-18T08:56:00Z"))
    }

    func testDecodesCitiesAndCountries() async throws {
        let stats: [String: Any] = ["totalVisits": 17, "totalDuration": 102360, "uniquePlaces": 11]
        let transport = Recorder([
            "/api/v1/location-analytics/cities/Biel%2FBienne": { _ in
                json([
                    "cityName": "Biel/Bienne", "country": "Switzerland", "statistics": stats,
                    "topPlaces": [
                        [
                            "type": "geocoding", "id": 16769, "name": "RBS", "visitCount": 3, "totalDuration": 23400,
                            "latitude": 51.5, "longitude": -0.08
                        ]
                    ]
                ])
            },
            "/api/v1/location-analytics/countries/United%20Kingdom": { _ in
                json([
                    "countryName": "United Kingdom", "statistics": stats,
                    "cities": [["cityName": "London", "visitCount": 17, "totalDuration": 102360, "uniquePlaces": 11]],
                    "topPlaces": []
                ])
            },
            "/api/v1/location-analytics/countries/United%20Kingdom/visits": { _ in
                json(["items": [], "page": 0, "size": 50, "totalElements": 0, "totalPages": 0])
            }
        ])
        let api = client(transport)
        let city = try await api.cityDetails("Biel/Bienne")
        XCTAssertEqual(city.topPlaces?.first?.ref, PlaceRef(kind: .geocoding, id: 16769))
        XCTAssertEqual(city.statistics?.uniquePlaces, 11)
        let country = try await api.countryDetails("United Kingdom")
        XCTAssertEqual(country.cities?.first?.id, "London")
        let visits = try await api.countryVisits("United Kingdom", page: 0, order: .oldest)
        XCTAssertEqual(transport.query("sortDirection"), "asc")
        XCTAssertFalse(visits.hasMore)
    }

    func testHistoryChangesSendTheRevisionAndDecodeTheNewHistory() async throws {
        let history: [String: Any] = [
            "id": "h-1", "revision": 5, "gaps": [],
            "versions": [
                [
                    "id": 2, "type": "POINT", "name": "Bakery", "status": "ACTIVE",
                    "validFrom": "2027-01-15T08:00:00Z", "latitude": 1, "longitude": 2
                ]
            ]
        ]
        let transport = Recorder([
            "/api/v1/favorites/bulk-apply": { request in
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual((body["historyRevisions"] as? [String: Any])?["h-1"] as? Int, 4)
                if let ids = body["deleteIds"] as? [Int], !ids.isEmpty {
                    XCTAssertEqual(ids, [1, 2])
                    return json(["jobId": "j-del", "queued": false, "histories": [["id": "h-1", "revision": 5, "versions": []]]])
                }
                let operation = try XCTUnwrap((body["operations"] as? [[String: Any]])?.first)
                XCTAssertEqual(operation["type"] as? String, "PERIOD")
                XCTAssertEqual(operation["favoriteId"] as? Int, 2)
                XCTAssertEqual(operation["validFrom"] as? String, "2027-01-15T08:00:00.000Z")
                XCTAssertTrue(operation["validUntil"] is NSNull, "an open end is sent as null")
                return json(["jobId": "j-1", "queued": false, "histories": [history]])
            },
            "/api/v1/favorites/2/undo-change": { request in
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual(body["expectedRevision"] as? Int, 4)
                return json(["queued": true])
            },
            "/api/v1/favorites/1/resume": { request in
                let body = try JSONSerialization.jsonObject(with: request.httpBody!) as! [String: Any]
                XCTAssertEqual(body["at"] as? String, "2027-01-15T08:00:00.000Z")
                return json(["jobId": "j-2"])
            }
        ])
        let api = client(transport)
        let old = FavoriteVersion(id: 1, name: "Café", validUntil: t0)
        let new = FavoriteVersion(id: 2, name: "Bakery", validFrom: t0.addingTimeInterval(-60))
        let loaded = FavoriteHistory(id: "h-1", revision: 4, versions: [old, new])
        var after = new
        after.validFrom = t0
        let result = try await api.setFavoritePeriods([.init(before: new, after: after)], historyId: "h-1", expectedRevision: 4)
        XCTAssertEqual(result.histories?.first?.versions.first?.name, "Bakery")
        let deleted = try await api.deleteFavoriteHistory(loaded)
        XCTAssertEqual(deleted.histories?.first?.versions, [])
        let undone = try await api.undoFavoriteChange(id: 2, expectedRevision: 4)
        XCTAssertEqual(undone.queued, true)
        let resumed = try await api.resumeFavorite(old, at: t0, expectedRevision: 4)
        XCTAssertEqual(resumed.jobId, "j-2")
    }
}

final class FavoriteHistoryRulesTests: XCTestCase {
    private let day: TimeInterval = 86_400
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    private func at(_ days: Double) -> Date { t0.addingTimeInterval(days * day) }

    /// Café until day 10, Bakery 10…20, a gap, Shop from 30 on.
    private var history: FavoriteHistory {
        FavoriteHistory(
            id: "h", revision: 1,
            versions: [
                FavoriteVersion(id: 3, name: "Shop", validFrom: at(30)),
                FavoriteVersion(id: 1, name: "Café", validUntil: at(10)),
                FavoriteVersion(id: 2, name: "Bakery", validFrom: at(10), validUntil: at(20))
            ])
    }

    func testOrdersVersionsWithTheGapBetweenThem() {
        XCTAssertEqual(history.ordered.map(\.id), [1, 2, 3])
        XCTAssertEqual(history.rows.count, 4)
        XCTAssertEqual(history.rows[2], .gap(from: at(20), until: at(30)))
        let bakery = history.versions[2]
        XCTAssertEqual(history.predecessor(of: bakery)?.name, "Café")
        XCTAssertNil(history.successor(of: bakery), "a gap follows")
        XCTAssertTrue(history.canApplyAgain(bakery))
        XCTAssertFalse(history.canApplyAgain(history.versions[1]), "replaced by the Bakery")
        XCTAssertEqual(FavoriteHistoryRules.status(of: bakery, at: at(25)), .past)
        XCTAssertEqual(FavoriteHistoryRules.status(of: bakery, at: at(5)), .scheduled)
        XCTAssertEqual(FavoriteHistoryRules.status(of: bakery, at: at(15)), .active)
    }

    func testAnEarlierStartMovesTheSharedDateOfThePreviousVersion() {
        let plan = FavoriteHistoryRules.planPeriod(of: history.versions[2], in: history, from: at(8), until: at(20))
        XCTAssertTrue(plan.isValid)
        XCTAssertEqual(plan.changes.map(\.after.id), [2, 1])
        XCTAssertEqual(plan.changes[1].after.validUntil, at(8))
        XCTAssertEqual(FavoriteHistoryRules.rebuild(for: plan.changes), .from(at(8)))
    }

    func testALaterStartMovesThePreviousVersionOrLeavesAGap() {
        let bakery = history.versions[2]
        let moving = FavoriteHistoryRules.planPeriod(of: bakery, in: history, from: at(12), until: at(20))
        XCTAssertEqual(moving.changes.map(\.after.id), [2, 1], "the Café applies until the Bakery starts")
        let gap = FavoriteHistoryRules.planPeriod(of: bakery, in: history, from: at(12), until: at(20), movePrevious: false)
        XCTAssertEqual(gap.changes.map(\.after.id), [2], "the Café keeps its end: a gap opens")
        XCTAssertTrue(gap.isValid)
    }

    func testAPeriodNeedsTimeAndMayNotOverlapItsNeighbours() {
        let bakery = history.versions[2]
        let backwards = FavoriteHistoryRules.planPeriod(of: bakery, in: history, from: at(15), until: at(14))
        XCTAssertEqual(backwards.endProblem, .order)
        XCTAssertFalse(backwards.isValid)
        let open = FavoriteHistoryRules.planPeriod(of: bakery, in: history, from: nil, until: at(20))
        XCTAssertEqual(open.startProblem, .sharedClear(neighbor: "Café"), "an open start would overlap the Café")
        let shop = history.versions[0]
        let swallow = FavoriteHistoryRules.planPeriod(of: shop, in: history, from: at(22), until: nil)
        XCTAssertTrue(swallow.isValid, "a gap before: the start moves freely")
        XCTAssertNil(swallow.previous)
        let cafe = history.versions[1]
        let empty = FavoriteHistoryRules.planPeriod(of: cafe, in: history, from: nil, until: at(20))
        XCTAssertEqual(empty.endProblem, .emptyNeighbor(neighbor: "Bakery"))
        let unchanged = FavoriteHistoryRules.planPeriod(of: bakery, in: history, from: at(10), until: at(20))
        XCTAssertFalse(unchanged.isValid, "nothing to save")
        XCTAssertEqual(FavoriteHistoryRules.rebuild(for: unchanged.changes), .nothing)
        XCTAssertEqual(
            FavoriteHistoryRules.rebuild(
                for: FavoriteHistoryRules.planPeriod(
                    of: cafe, in: history, from: at(-5),
                    until: at(10)
                ).changes), .all)
    }
}

final class PlacePhotoQueryTests: XCTestCase {
    private func decode<T: Decodable>(_ object: Any) throws -> T {
        try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: object))
    }

    func testAPointPlaceSearchesAroundItDuringItsStays() throws {
        let details: PlaceDetails = try decode([
            "type": "favorite", "id": 311, "locationName": "British Museum", "city": "London", "country": " ",
            "geometry": ["type": "point", "latitude": 51.5194, "longitude": -0.1268],
            "statistics": [
                "totalVisits": 3, "totalDuration": 10080, "maxDuration": 3360,
                "firstVisit": "2026-03-16T08:00:00Z", "lastVisit": "2026-03-18T08:00:00Z"
            ]
        ])
        let window = (start: Optional(GeoPulseClient.parseInstant("2026-03-16T07:50:00Z")!), end: Optional<Date>.none)
        let query = try XCTUnwrap(PhotoQuery.place(details, window: window))
        XCTAssertEqual(query.from, GeoPulseClient.parseInstant("2026-03-16T07:50:00Z"), "the window wins")
        XCTAssertEqual(query.to, GeoPulseClient.parseInstant("2026-03-18T08:56:00Z"), "the last stay's end")
        XCTAssertEqual(query.radiusMeters, 100)
        XCTAssertEqual(query.city, "London")
        XCTAssertNil(query.country, "a blank country is left out")
        XCTAssertNil(query.area)
    }

    func testAnAreaKeepsOnlyPhotosInsideIt() throws {
        let details: PlaceDetails = try decode([
            "type": "favorite", "id": 312, "locationName": "Tower of London",
            "geometry": [
                "type": "area", "latitude": 51.508, "longitude": -0.0757,
                "northEast": [51.5095, -0.0725], "southWest": [51.5065, -0.079]
            ],
            "statistics": [
                "totalVisits": 1, "totalDuration": 60, "firstVisit": "2026-03-16T08:00:00Z",
                "lastVisit": "2026-03-16T08:00:00Z"
            ]
        ])
        let query = try XCTUnwrap(PhotoQuery.place(details, window: nil))
        XCTAssertNil(query.radiusMeters, "an area isn't a radius")
        let t = Date(timeIntervalSince1970: 1_800_000_000)
        let kept = query.keep([
            ImmichPhoto(id: "in-old", takenAt: t, latitude: 51.508, longitude: -0.075),
            ImmichPhoto(id: "out", takenAt: t, latitude: 51.52, longitude: -0.075),
            ImmichPhoto(id: "nowhere", takenAt: t),
            ImmichPhoto(id: "in-new", takenAt: t + 60, latitude: 51.507, longitude: -0.078)
        ])
        XCTAssertEqual(kept.map(\.id), ["in-new", "in-old"], "inside only, newest first")
    }

    func testACitySearchesByNameUntilTheLastStayEnds() throws {
        let statistics: PlaceStatistics = try decode([
            "totalVisits": 17, "totalDuration": 102360, "maxDuration": 7800,
            "firstVisit": "2026-03-03T08:40:00Z", "lastVisit": "2026-03-18T12:07:00Z"
        ])
        let geometry: PlaceGeometry = try decode(["type": "point", "latitude": 51.51, "longitude": -0.11])
        let query = try XCTUnwrap(PhotoQuery.area(city: "London", country: "United Kingdom", statistics: statistics, geometry: geometry))
        XCTAssertEqual(query.to, GeoPulseClient.parseInstant("2026-03-18T14:17:00Z"))
        XCTAssertNil(query.radiusMeters)
        let names = query.items.map(\.name)
        XCTAssertEqual(names, ["from", "to", "latitude", "longitude", "city", "country"])
        XCTAssertNil(PhotoQuery.area(city: nil, country: nil, statistics: statistics, geometry: geometry))
    }
}

final class FavoriteHistoryPrecisionTests: XCTestCase {
    private func history(_ versions: [[String: Any]]) throws -> FavoriteHistory {
        try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: ["id": "h", "revision": 1, "versions": versions]))
    }

    func testUnchangedBoundsAreSentExactlyAsTheServerSentThem() throws {
        let loaded = try history([
            ["id": 1, "name": "Café", "validUntil": "2026-03-16T12:00:00.123456Z"],
            ["id": 2, "name": "Bakery", "validFrom": "2026-03-16T12:00:00.123456Z", "validUntil": "2026-03-20T00:00:00Z"]
        ])
        let bakery = loaded.versions[1]
        // Only the end moves; the shared start stays as it came, microseconds included.
        let plan = FavoriteHistoryRules.planPeriod(
            of: bakery, in: loaded, from: bakery.validFrom,
            until: GeoPulseClient.parseInstant("2026-03-21T00:00:00Z"))
        let operations = GeoPulseClient.periodOperations(plan.changes)
        XCTAssertEqual(operations.count, 1)
        XCTAssertEqual(operations[0]["validFrom"] as? String, "2026-03-16T12:00:00.123456Z")
        XCTAssertEqual(operations[0]["validUntil"] as? String, "2026-03-21T00:00:00.000Z")
    }

    func testAPeriodMayNotReachAcrossAGapIntoAnotherVersion() throws {
        let loaded = try history([
            ["id": 1, "name": "Café", "validUntil": "2026-03-10T00:00:00Z"],
            ["id": 2, "name": "Bakery", "validFrom": "2026-03-10T00:00:00Z", "validUntil": "2026-03-15T00:00:00Z"],
            ["id": 3, "name": "Shop", "validFrom": "2026-03-20T00:00:00Z"]
        ])
        let bakery = loaded.versions[1]
        let plan = FavoriteHistoryRules.planPeriod(
            of: bakery, in: loaded, from: bakery.validFrom,
            until: GeoPulseClient.parseInstant("2026-03-25T00:00:00Z"))
        XCTAssertEqual(plan.endProblem, .overlap(neighbor: "Shop"), "past the gap, into the Shop")
        XCTAssertFalse(plan.isValid)
        let fine = FavoriteHistoryRules.planPeriod(
            of: bakery, in: loaded, from: bakery.validFrom,
            until: GeoPulseClient.parseInstant("2026-03-20T00:00:00Z"))
        XCTAssertTrue(fine.isValid, "up to where the Shop starts")
    }
}
