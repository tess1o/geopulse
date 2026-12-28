import XCTest

@testable import TrackerCore

/// `GET /api/v1/favorites` of the local dev backend (2026-12-23).
private let devFavoritesJSON = """
    {"points":[{"id":311,"longitude":-0.12681556,"latitude":51.51939778,"name":"British Museum","userId":"30eccb09-aac8-4d9a-8c62-a1f3611eaa3b",\
    "type":"POINT","city":"London","country":"United Kingdom","validFrom":null,"validUntil":null,"historyId":"8543ad00-7a17-49ad-aaa9-4f44686e8ada",\
    "historyRevision":0,"status":"ACTIVE","predecessorId":null,"successorId":null}],"areas":[{"id":312,"name":"Tower of London",\
    "userId":"30eccb09-aac8-4d9a-8c62-a1f3611eaa3b","type":"AREA","northEastLat":51.5095,"northEastLon":-0.0725,"southWestLat":51.5065,\
    "southWestLon":-0.079,"city":"London","country":"United Kingdom","geometry":{"type":"Polygon","coordinates":[[[-0.079,51.5095],\
    [-0.0725,51.5095],[-0.0725,51.5065],[-0.079,51.5065],[-0.079,51.5095]]]},"latitude":51.508,"longitude":-0.07575,"validFrom":null,\
    "validUntil":null,"historyId":"adad90b1-2b39-4cc3-b952-05ffc03a573d","historyRevision":0,"status":"ACTIVE","predecessorId":null,"successorId":null}]}
    """

private let day: TimeInterval = 86_400
private let now = Date(timeIntervalSince1970: 1_798_070_400)  // 2026-12-24

final class FavoritesManagementTests: XCTestCase {
    private func devFavorites() throws -> [FavoritePlace] {
        let locations: FavoriteLocations = try GeoPulseClient.decode(Data(devFavoritesJSON.utf8))
        return locations.places
    }

    /// A bakery that became a café on `now - 10 days`, and a gym that opens in 5 days.
    private func history() -> [FavoritePlace] {
        [
            FavoritePlace(
                id: 1, name: "Bakery", city: "Lviv", latitude: 49.84, longitude: 24.03, validUntil: now - 10 * day,
                historyId: "h1", historyRevision: 3),
            FavoritePlace(
                id: 2, name: "Café Rynok", city: "Lviv", latitude: 49.84, longitude: 24.03, validFrom: now - 10 * day,
                historyId: "h1", historyRevision: 3),
            FavoritePlace(
                id: 3, name: "Gym", latitude: 50.45, longitude: 30.52, validFrom: now + 5 * day, historyId: "h2", historyRevision: 1)
        ]
    }

    // MARK: List

    func testGroupsOnePlacePerHistoryWithTheWebsFilters() throws {
        let favorites = try devFavorites()
        XCTAssertEqual(favorites.map(\.isArea), [false, true])
        XCTAssertEqual(favorites[1].areaShape?.corners.count, 4, "the closing corner isn't a corner")

        let groups = FavoritesList.groups(favorites + history(), now: now)
        XCTAssertEqual(
            groups.map(\.representative.name), ["British Museum", "Café Rynok", "Tower of London"],
            "active now, by name; the gym only opens later")
        let cafe = try XCTUnwrap(groups.first { $0.id == "h1" })
        XCTAssertEqual(cafe.versions.map(\.name), ["Bakery", "Café Rynok"], "oldest first")
        XCTAssertEqual(cafe.shown.map(\.name), ["Café Rynok"])

        XCTAssertEqual(FavoritesList.groups(history(), status: .scheduled, now: now).map(\.representative.name), ["Gym"])
        XCTAssertEqual(FavoritesList.groups(history(), status: .past, now: now).map(\.representative.name), ["Bakery"])
        XCTAssertEqual(
            FavoritesList.groups(history(), status: .all, now: now).first { $0.id == "h1" }?.representative.name,
            "Café Rynok", "the version that applies now stands for the place")
        XCTAssertEqual(FavoritesList.groups(favorites, kind: .areas, now: now).map(\.representative.name), ["Tower of London"])
        // Found by any of its names, or a city.
        XCTAssertEqual(FavoritesList.groups(history(), search: "bakery", now: now).map(\.id), ["h1"])
        XCTAssertEqual(FavoritesList.groups(favorites, search: "LONDON", now: now).count, 2)
    }

    func testRepresentativeIsActiveThenScheduledThenLatestPast() {
        // Ordered by start, like the web's representativeOf: the latest started past period stands for the place.
        let past = FavoritePlace(id: 1, name: "Old", latitude: 0, longitude: 0, validFrom: now - 8 * day, validUntil: now - day)
        let older = FavoritePlace(id: 2, name: "Older", latitude: 0, longitude: 0, validFrom: now - 20 * day, validUntil: now - 9 * day)
        let soon = FavoritePlace(id: 3, name: "Soon", latitude: 0, longitude: 0, validFrom: now + day)
        XCTAssertEqual(FavoritesList.representative([older, past], now: now)?.name, "Old")
        XCTAssertEqual(FavoritesList.representative([past, soon], now: now)?.name, "Soon")
    }

    // MARK: Areas

    func testAreaShapeIsSentAsAClosedLongitudeLatitudeRing() throws {
        let shape = AreaShape.rectangle(north: 51.51, east: -0.07, south: 51.50, west: -0.08)
        let coordinates = try XCTUnwrap(shape.geometry["coordinates"] as? [[[Double]]])
        XCTAssertEqual(coordinates[0].count, 5)
        XCTAssertEqual(coordinates[0].first, [-0.08, 51.51], "longitude first")
        XCTAssertEqual(coordinates[0].first, coordinates[0].last)
        XCTAssertEqual(shape.geometry["type"] as? String, "Polygon")
        XCTAssertNil(shape.problem)
        let box = shape.bounds
        XCTAssertEqual(box.north, 51.51)
        XCTAssertEqual(box.west, -0.08)
    }

    func testTheSameShapeFromAnotherCornerOrDirectionIsUnchanged() {
        let square = AreaShape(corners: [
            .init(latitude: 0, longitude: 0), .init(latitude: 0, longitude: 1),
            .init(latitude: 1, longitude: 1), .init(latitude: 1, longitude: 0)
        ])
        let rotated = AreaShape(corners: Array(square.corners[2...] + square.corners[..<2]))
        let reversed = AreaShape(corners: square.corners.reversed())
        XCTAssertEqual(square.key, rotated.key)
        XCTAssertEqual(square.key, reversed.key)
        XCTAssertNotEqual(square.key, AreaShape.rectangle(north: 2, east: 1, south: 0, west: 0).key)
    }

    func testPolygonsAreCheckedLikeTheServer() {
        let two = AreaShape(corners: [.init(latitude: 0, longitude: 0), .init(latitude: 1, longitude: 1)])
        XCTAssertEqual(two.problem, "Use between 3 and 500 corners.")
        // A bow tie: its edges cross.
        let bowTie = AreaShape(corners: [
            .init(latitude: 0, longitude: 0), .init(latitude: 1, longitude: 1),
            .init(latitude: 1, longitude: 0), .init(latitude: 0, longitude: 1)
        ])
        XCTAssertEqual(bowTie.problem, "Edges must not cross or overlap; the shape must have positive area.")
        let flat = AreaShape(corners: [
            .init(latitude: 0, longitude: 0), .init(latitude: 0, longitude: 1),
            .init(latitude: 0, longitude: 2)
        ])
        XCTAssertNotNil(flat.problem, "no area")
        let triangle = AreaShape(corners: [
            .init(latitude: 0, longitude: 0), .init(latitude: 0, longitude: 1),
            .init(latitude: 1, longitude: 0)
        ])
        XCTAssertNil(triangle.problem)
        let wide = AreaShape(corners: [
            .init(latitude: 0, longitude: 179), .init(latitude: 0, longitude: -179),
            .init(latitude: 1, longitude: -179)
        ])
        XCTAssertEqual(wide.problem, "Shapes crossing the antimeridian are not supported.")
    }

    // MARK: Saving at once

    func testAnAreaIsAddedWithItsGeometry() async throws {
        let transport = RouteRecorder(["POST /geopulse/api/v1/favorites/areas": { _ in jsonResult(["jobId": "j1"]) }])
        let shape = AreaShape(corners: [
            .init(latitude: 0, longitude: 0), .init(latitude: 0, longitude: 1), .init(latitude: 1, longitude: 0)
        ])
        let result = try await testClient(transport).apply(.addArea(name: "Park", shape: shape, validFrom: now, validUntil: nil))
        XCTAssertEqual(result.jobId, "j1")
        let body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["name"] as? String, "Park")
        XCTAssertNotNil(body["geometry"])
        XCTAssertNil(body["northEastLat"], "geometry or bounds, never both")
        XCTAssertEqual(body["validFrom"] as? String, "2026-12-24T00:00:00Z")
        XCTAssertNil(body["validUntil"])
    }

    func testAnEditSendsThePositionOnlyWhenThePointMoved() async throws {
        let favorite = try devFavorites()[0]
        let transport = RouteRecorder(["PUT /geopulse/api/v1/favorites/311": { _ in jsonResult([:] as [String: Any]) }])
        let client = testClient(transport)
        _ = try await client.apply(
            .edit(
                favorite,
                FavoriteDetails(
                    name: "The British Museum", city: "London", country: nil,
                    position: .init(latitude: favorite.latitude, longitude: favorite.longitude))))
        var body = try XCTUnwrap(transport.body())
        XCTAssertNil(body["latitude"], "the same position isn't a move")
        XCTAssertTrue(body["country"] is NSNull, "a cleared country clears it")
        XCTAssertEqual(body["expectedRevision"] as? Int, 0)
        _ = try await client.apply(
            .edit(
                favorite,
                FavoriteDetails(
                    name: "British Museum", city: "London", country: "United Kingdom",
                    position: .init(latitude: 51.52, longitude: -0.127))))
        body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["latitude"] as? Double, 51.52)
        XCTAssertEqual(body["longitude"] as? Double, -0.127)
    }

    func testARedrawnAreaIsSentAsGeometryAndAnUnchangedOneIsNot() throws {
        let area = try devFavorites()[1]
        let same = try XCTUnwrap(area.areaShape)
        XCTAssertNil(FavoriteDetails(name: "Tower", city: nil, country: nil, shape: same).body(changing: area)["geometry"])
        let bigger = AreaShape.rectangle(north: 51.51, east: -0.07, south: 51.50, west: -0.08)
        XCTAssertNotNil(FavoriteDetails(name: "Tower", city: nil, country: nil, shape: bigger).body(changing: area)["geometry"])
        XCTAssertTrue(FavoriteDetails(name: "Tower", city: nil, country: nil, shape: bigger).moves(area))
    }

    // MARK: The queue

    func testTheQueueSavesEverythingInOneBulkApply() throws {
        let favorites = try devFavorites() + history()
        var queue = FavoriteQueue()
        try queue.add(
            .addPoint(name: "Bakery Two", position: .init(latitude: 49.8, longitude: 24.0), validFrom: nil, validUntil: nil),
            favorites: favorites)
        try queue.add(
            .addArea(name: "Park", shape: .rectangle(north: 1, east: 1, south: 0, west: 0), validFrom: nil, validUntil: now),
            favorites: favorites)
        try queue.add(.edit(favorites[0], FavoriteDetails(name: "British Museum", city: "London", country: "UK")), favorites: favorites)
        try queue.add(.split(favorites[3], from: now, FavoriteDetails(name: "Café Two", city: "Lviv", country: nil)), favorites: favorites)
        try queue.add(.delete(favorites[1]), favorites: favorites)
        XCTAssertEqual(queue.count, 5)
        XCTAssertTrue(queue.counts == (points: 1, areas: 1, edits: 2, removals: 1))

        let body = try object(queue.request(favorites: favorites))
        XCTAssertEqual((body["points"] as? [[String: Any]])?.first?["lat"] as? Double, 49.8)
        XCTAssertEqual((body["areas"] as? [[String: Any]])?.first?["validUntil"] as? String, "2026-12-24T00:00:00Z")
        let update = try XCTUnwrap((body["updates"] as? [[String: Any]])?.first)
        XCTAssertEqual(update["favoriteId"] as? Int, 311)
        XCTAssertEqual((update["changes"] as? [String: Any])?["country"] as? String, "UK")
        let split = try XCTUnwrap((body["operations"] as? [[String: Any]])?.first)
        XCTAssertEqual(split["type"] as? String, "SPLIT")
        XCTAssertEqual(split["favoriteId"] as? Int, 2)
        XCTAssertEqual(split["name"] as? String, "Café Two")
        XCTAssertNotNil(split["at"])
        XCTAssertEqual(body["deleteIds"] as? [Int], [312])
        XCTAssertEqual(
            body["historyRevisions"] as? [String: Int],
            ["8543ad00-7a17-49ad-aaa9-4f44686e8ada": 0, "adad90b1-2b39-4cc3-b952-05ffc03a573d": 0, "h1": 3])
    }

    func testOneDateOrLocationChangePerPlaceAndNoEditOfARemoval() throws {
        let favorites = history()
        var queue = FavoriteQueue()
        try queue.add(.split(favorites[1], from: now, FavoriteDetails(name: "Café Two", city: nil, country: nil)), favorites: favorites)
        XCTAssertThrowsError(try queue.add(.delete(favorites[0]), favorites: favorites)) {
            XCTAssertEqual($0 as? FavoriteQueue.Refusal, .structuralPending)
        }
        // A rename moves nothing: it may wait next to it.
        XCTAssertNoThrow(
            try queue.add(
                .edit(favorites[0], FavoriteDetails(name: "Old Bakery", city: "Lviv", country: nil)),
                favorites: favorites))
        XCTAssertThrowsError(
            try queue.add(
                .edit(
                    favorites[0],
                    FavoriteDetails(
                        name: "Old Bakery", city: "Lviv", country: nil,
                        position: .init(latitude: 49.9, longitude: 24.0))),
                favorites: favorites)
        ) {
            XCTAssertEqual($0 as? FavoriteQueue.Refusal, .structuralPending, "a move is a second structural change")
        }

        var other = FavoriteQueue()
        try other.add(.delete(favorites[2]), favorites: favorites)
        XCTAssertThrowsError(
            try other.add(
                .edit(favorites[2], FavoriteDetails(name: "Gym 2", city: nil, country: nil)),
                favorites: favorites)
        ) {
            XCTAssertEqual($0 as? FavoriteQueue.Refusal, .pendingRemoval)
        }
        var renamed = FavoriteQueue()
        try renamed.add(.edit(favorites[2], FavoriteDetails(name: "Gym 2", city: nil, country: nil)), favorites: favorites)
        XCTAssertThrowsError(try renamed.add(.delete(favorites[2]), favorites: favorites)) {
            XCTAssertEqual($0 as? FavoriteQueue.Refusal, .dropUpdate)
        }
    }

    func testAnotherEditOfTheSameVersionReplacesTheFirst() throws {
        let favorites = history()
        var queue = FavoriteQueue()
        try queue.add(.edit(favorites[2], FavoriteDetails(name: "Gym A", city: nil, country: nil)), favorites: favorites)
        try queue.add(.edit(favorites[2], FavoriteDetails(name: "Gym B", city: "Kyiv", country: nil)), favorites: favorites)
        XCTAssertEqual(queue.count, 1)
        let shown = queue.applied(to: favorites)
        XCTAssertEqual(shown.first { $0.id == 3 }?.name, "Gym B", "the list shows waiting edits")
        XCTAssertEqual(shown.first { $0.id == 3 }?.city, "Kyiv")
    }

    func testWaitingRemovalsAreHiddenFromTheList() throws {
        let favorites = history()
        var queue = FavoriteQueue()
        try queue.add(.delete(favorites[2]), favorites: favorites)
        XCTAssertEqual(queue.applied(to: favorites).map(\.id), [1, 2])
        queue.remove("delete-3")
        XCTAssertTrue(queue.isEmpty)
        XCTAssertEqual(queue.applied(to: favorites).count, 3)
    }

    func testARefusalMarksTheChangeItNamesAndAsksForAReview() throws {
        let favorites = history()
        var queue = FavoriteQueue()
        try queue.add(.edit(favorites[2], FavoriteDetails(name: "Gym 2", city: nil, country: nil)), favorites: favorites)
        try queue.add(.split(favorites[1], from: now, FavoriteDetails(name: "Café Two", city: nil, country: nil)), favorites: favorites)
        let splitId = queue.items[1].id
        let refusal =
            #"{"status":409,"code":"FAVORITE_HISTORY_CHANGED","detail":"The favorite history changed","parameters":{"operationIndex":0,"historyId":"h1"}}"#
        let error = queue.refused(HTTPResult(status: 409, body: Data(refusal.utf8)), favorites: favorites)
        XCTAssertEqual(error, .http(status: 409, code: "FAVORITE_HISTORY_CHANGED", detail: "The favorite history changed"))
        XCTAssertEqual(Array(queue.failures.keys), [splitId])
        XCTAssertTrue(queue.needsReview)
        XCTAssertFalse(queue.canSave(favorites: favorites))

        // Reloaded: the café now has revision 4.
        var fresh = favorites
        fresh[0].historyRevision = 4
        fresh[1].historyRevision = 4
        queue.review(favorites: fresh)
        XCTAssertTrue(queue.canSave(favorites: fresh))
        XCTAssertEqual((try object(queue.request(favorites: fresh))["historyRevisions"] as? [String: Int])?["h1"], 4)
    }

    func testAChangeOfAVersionThatIsGoneCantBeSaved() throws {
        let favorites = history()
        var queue = FavoriteQueue()
        try queue.add(.split(favorites[1], from: now, FavoriteDetails(name: "Café Two", city: nil, country: nil)), favorites: favorites)
        let gone = Array(favorites.filter { $0.id != 2 })
        XCTAssertEqual(
            queue.problem(queue.items[0], favorites: gone),
            "This period no longer exists. Remove this waiting change; it can't be applied.")
        XCTAssertFalse(queue.canSave(favorites: gone))
        var empty = FavoriteQueue()
        XCTAssertThrowsError(
            try empty.add(
                .split(favorites[1], from: now, FavoriteDetails(name: "X", city: nil, country: nil)),
                favorites: gone)
        ) {
            XCTAssertEqual($0 as? FavoriteQueue.Refusal, .invalidTarget)
        }
    }

    func testADatesChangeNoLongerFitsWhenADateItKeptChangedElsewhere() throws {
        let favorites = history()
        let history = FavoriteHistory(
            id: "h1", revision: 3,
            versions: [
                FavoriteVersion(id: 1, name: "Bakery", validUntil: now - 10 * day),
                FavoriteVersion(id: 2, name: "Café Rynok", validFrom: now - 10 * day)
            ])
        let plan = FavoriteHistoryRules.planPeriod(of: history.versions[1], in: history, from: now - 8 * day, until: nil)
        var queue = FavoriteQueue()
        try queue.add(.periods(plan.changes, historyId: "h1", revision: 3), favorites: favorites)
        XCTAssertNil(queue.problem(queue.items[0], favorites: favorites))
        let body = try object(queue.request(favorites: favorites))
        XCTAssertEqual(
            (body["operations"] as? [[String: Any]])?.map { $0["type"] as? String }, ["PERIOD", "PERIOD"],
            "the café and the bakery whose end follows")
        // Elsewhere, the café got an end the plan kept open.
        var fresh = favorites
        fresh[1].validUntil = now + day
        XCTAssertNotNil(queue.problem(queue.items[0], favorites: fresh))
    }

    func testRowsShowWhatAChangeDoes() throws {
        let favorites = history()
        var queue = FavoriteQueue()
        try queue.add(.split(favorites[1], from: now, FavoriteDetails(name: "Café Two", city: nil, country: nil)), favorites: favorites)
        let rows = queue.rows(queue.items[0], favorites: favorites)
        XCTAssertEqual(rows.count, 2)
        XCTAssertEqual(rows[0].after?.validUntil, now, "the café ends")
        XCTAssertEqual(rows[1].after?.name, "Café Two")
        XCTAssertEqual(rows[1].after?.validFrom, now)

        let version = FavoriteVersion(id: 2, name: "Café Rynok", validFrom: now - 10 * day)
        var undo = FavoriteQueue()
        try undo.add(.undo(version, historyId: "h1", revision: 3), favorites: favorites)
        let undoRows = undo.rows(undo.items[0], favorites: favorites)
        XCTAssertNil(undoRows[0].after, "the café goes")
        XCTAssertEqual(undoRows[1].after?.name, "Bakery")
        XCTAssertNil(undoRows[1].after?.validUntil, "the bakery covers its period")
    }

    func testSavingClearsTheQueueAndARefusalKeepsIt() async throws {
        let favorites = history()
        var queue = FavoriteQueue()
        try queue.add(.delete(favorites[2]), favorites: favorites)
        let ok = RouteRecorder(["POST /geopulse/api/v1/favorites/bulk-apply": { _ in jsonResult(["jobId": "j9"]) }])
        let result = try await testClient(ok).save(&queue, favorites: favorites)
        XCTAssertEqual(result.jobId, "j9")
        XCTAssertTrue(queue.isEmpty)

        try queue.add(.delete(favorites[2]), favorites: favorites)
        let refused = RouteRecorder([
            "POST /geopulse/api/v1/favorites/bulk-apply": { _ in
                jsonResult(["status": 409, "code": "FAVORITE_HISTORY_CHANGED", "parameters": ["historyId": "h2"]], status: 409)
            }
        ])
        do {
            _ = try await testClient(refused).save(&queue, favorites: favorites)
            XCTFail("refused")
        } catch {
            XCTAssertEqual(queue.count, 1)
            XCTAssertTrue(queue.needsReview)
            XCTAssertEqual(Array(queue.failures.keys), ["delete-3"])
        }
    }

    // MARK: Adding from a search

    func testPlaceSearchOffersPlacesThatAreNotFavoritesYet() async throws {
        // `GET /trip-planning/searches?q=museum` of the local dev backend.
        let json =
            #"{"results":[{"sourceType":"favorite-point","title":"British Museum","subtitle":"London • United Kingdom","latitude":51.51939778,"longitude":-0.12681556,"favoriteId":311,"favoriteType":"point","geocodingId":null,"providerName":null,"validFrom":null,"validUntil":null,"favoriteStatus":"ACTIVE"},{"sourceType":"external-search","title":"Museum Tavern (Great Russell Street 49)","subtitle":"London • United Kingdom • Photon","latitude":51.5181793,"longitude":-0.125881,"favoriteId":null,"favoriteType":null,"geocodingId":null,"providerName":"Photon","validFrom":null,"validUntil":null,"favoriteStatus":null}],"externalStatus":"OK"}"#
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/trip-planning/searches": { _ in HTTPResult(status: 200, body: Data(json.utf8)) }
        ])
        let found = try await testClient(transport).searchPlacesToAdd("museum", near: .init(latitude: 51.5, longitude: 359.88))
        XCTAssertEqual(found.addable.map(\.title), ["Museum Tavern (Great Russell Street 49)"])
        XCTAssertEqual(transport.query("q"), "museum")
        XCTAssertEqual(Double(transport.query("longitude") ?? "") ?? 0, -0.12, accuracy: 1e-9, "longitude wrapped into -180…180")
    }

    // MARK: Several at once

    func testReGeocodingSelectedOrEveryFilteredFavorite() {
        let selected = FavoriteReconcile.request(provider: "Photon", scope: .selected([1, 2]))
        XCTAssertEqual(selected["favoriteIds"] as? [Int64], [1, 2])
        XCTAssertEqual(selected["reconcileAll"] as? Bool, false)
        let all = FavoriteReconcile.request(provider: "Nominatim", scope: .all(kind: .areas, search: " park "))
        XCTAssertEqual(all["reconcileAll"] as? Bool, true)
        XCTAssertEqual(all["filterByType"] as? String, "AREA")
        XCTAssertEqual(all["filterBySearchText"] as? String, "park")
    }

    func testBulkCityAndCountryForFavorites() throws {
        var edit = GeocodingBulkEdit()
        edit.changeCountry = true
        edit.country = " Ukraine "
        let body = edit.favoriteBody(ids: [1, 3])
        XCTAssertEqual(body["favoriteIds"] as? [Int64], [1, 3])
        XCTAssertNil(body["geocodingIds"])
        XCTAssertEqual(body["country"] as? String, "Ukraine")
        XCTAssertEqual(body["updateCity"] as? Bool, false)
        // Queued instead: each favorite keeps its name and city.
        let details = edit.details(for: history()[0])
        XCTAssertEqual(details.name, "Bakery")
        XCTAssertEqual(details.city, "Lviv")
        XCTAssertEqual(details.country, "Ukraine")
    }
}
