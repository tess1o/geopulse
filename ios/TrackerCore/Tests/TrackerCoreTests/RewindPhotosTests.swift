import XCTest

@testable import TrackerCore

/// The film's photos, like the web's photoMemoryCuration.test.js and useCinematicRewind.test.js.
final class RewindPhotosTests: XCTestCase {
    private func decode<T: Decodable>(_ json: String) throws -> T { try GeoPulseClient.decode(Data(json.utf8)) }
    private func date(_ text: String) -> Date { try! Date(text, strategy: .iso8601) }

    private func photo(
        _ id: String, _ takenAt: String, latitude: Double? = nil, longitude: Double? = nil,
        width: Int? = 1600, height: Int? = 1200, favorite: Bool = false, rating: Int? = nil
    ) -> ImmichPhoto {
        ImmichPhoto(
            id: id, takenAt: date(takenAt), latitude: latitude, longitude: longitude, width: width, height: height,
            isFavorite: favorite, rating: rating, thumbnailUrl: "/api/v1/integrations/immich/photos/\(id)/thumbnail",
            previewUrl: "/api/v1/integrations/immich/photos/\(id)/preview")
    }

    private func ids(_ photos: [ImmichPhoto]) -> [String] { photos.map(\.id) }

    // MARK: Quality

    func testFavoritesAndRatedPhotosComeFirstAndTinyOrExtremeOnesAreLeftOut() {
        let ordinary = photo("ordinary", "2026-08-01T12:00:00Z")
        let favorite = photo("favorite", "2026-08-01T14:00:00Z", favorite: true, rating: 3)
        XCTAssertGreaterThan(RewindPhotoCuration.quality(favorite)!, RewindPhotoCuration.quality(ordinary)!)
        XCTAssertNil(RewindPhotoCuration.quality(photo("tiny", "2026-08-02T13:00:00Z", width: 200, height: 150)))
        XCTAssertNil(RewindPhotoCuration.quality(photo("panorama", "2026-08-03T13:00:00Z", width: 3000, height: 500)))
        XCTAssertNotNil(RewindPhotoCuration.quality(photo("no-size", "2026-08-03T13:00:00Z", width: nil, height: nil)))
    }

    // MARK: Trips

    // Kraków → Sofia by car, 10 March 08:00–16:00 UTC.
    private lazy var sofiaTrip: DigestReplay.Trip = try! decode(
        """
        {"kind": "TRIP", "startTime": "2026-03-10T08:00:00Z", "endTime": "2026-03-10T16:00:00Z",
         "path": [{"latitude": 50.06, "longitude": 19.94}, {"latitude": 42.696, "longitude": 23.31}]}
        """)

    private func inSofia(_ id: String, _ takenAt: String, favorite: Bool = false) -> ImmichPhoto {
        photo(id, takenAt, latitude: 42.6962, longitude: 23.3101, favorite: favorite)
    }

    func testATripTakesTheVisitsPhotosFromTheNext48HoursNotOnlyTheDrive() {
        let photos = [
            inSofia("arrival-evening", "2026-03-10T17:40:00Z"),
            inSofia("next-morning", "2026-03-11T06:05:00Z"),
            inSofia("day-two-evening", "2026-03-11T20:05:00Z"),
            inSofia("too-late", "2026-03-12T17:00:00Z"),
            photo("back-in-krakow", "2026-03-11T10:00:00Z", latitude: 50.06, longitude: 19.94),
            photo("no-geotag-after", "2026-03-10T18:00:00Z"),
            inSofia("before-leaving", "2026-03-10T07:00:00Z")
        ]
        XCTAssertEqual(ids(RewindPhotoCuration.tripPhotos(sofiaTrip, from: photos)), ["arrival-evening", "next-morning", "day-two-evening"])
        let during = [photo("from-the-passenger-seat", "2026-03-10T11:00:00Z"), inSofia("arrival", "2026-03-10T17:00:00Z")]
        XCTAssertEqual(
            ids(RewindPhotoCuration.tripPhotos(sofiaTrip, from: during)), ["from-the-passenger-seat", "arrival"],
            "photos during the trip count, geotagged or not")
    }

    func testATripPicksFourSpreadOverTheTimeRatherThanOneBurst() {
        let burst = (0..<6).map { inSofia("burst-\($0)", "2026-03-10T16:3\($0):00Z") }
        let photos =
            burst + [
                inSofia("morning", "2026-03-11T06:00:00Z", favorite: true),
                inSofia("noon", "2026-03-11T12:00:00Z"), inSofia("evening", "2026-03-11T20:00:00Z")
            ]
        XCTAssertEqual(ids(RewindPhotoCuration.tripPhotos(sofiaTrip, from: photos)), ["burst-0", "morning", "noon", "evening"])
    }

    func testATripNeverTakesPhotosFromElsewhereInTheMonthOrOnesAnotherTripUsed() {
        let photos = [
            inSofia("day-before", "2026-03-09T12:00:00Z"), inSofia("weeks-later", "2026-03-25T12:00:00Z"),
            inSofia("used", "2026-03-10T17:00:00Z")
        ]
        XCTAssertEqual(RewindPhotoCuration.tripPhotos(sofiaTrip, from: photos, excluding: ["used"]), [])
    }

    func testADriveHomeDoesNotCollectTheNext48HoursAtHome() throws {
        var home = sofiaTrip
        home.destinationName = "Home"
        let during = photo("during", "2026-03-10T12:00:00Z")
        let atHome = inSofia("at-home", "2026-03-11T12:00:00Z")
        XCTAssertEqual(ids(RewindPhotoCuration.tripPhotos(home, from: [during, atHome], homeName: "Home")), ["during"])
        XCTAssertEqual(ids(RewindPhotoCuration.tripPhotos(home, from: [during, atHome])), ["during", "at-home"])
    }

    // MARK: Journeys

    private lazy var lvivJourney: DigestReplay.Trip = try! decode(
        """
        {"kind": "JOURNEY", "startTime": "2026-03-10T08:00:00Z", "endTime": "2026-03-16T16:00:00Z", "nightsAway": 5,
         "destination": {"name": "Lviv", "latitude": 49.84, "longitude": 24.03, "nights": 5,
                         "arrivalTime": "2026-03-10T18:00:00Z", "departureTime": "2026-03-16T08:00:00Z"},
         "path": [{"latitude": 50.45, "longitude": 30.52}, {"latitude": 49.84, "longitude": 24.03}]}
        """)

    func testAFiveNightJourneyShowsEightDestinationPhotosBeforeBetterTravelOnes() {
        let start = date("2026-03-11T00:00:00Z")
        let atDestination = (0..<8).map { index in
            ImmichPhoto(id: "stay-\(index)", takenAt: start.addingTimeInterval(Double(index) * 15 * 3600), width: 1600, height: 1200)
        }
        let outside = photo("outside", "2026-03-17T12:00:00Z", latitude: 49.84, longitude: 24.03, favorite: true)
        let travel = photo("outbound", "2026-03-10T12:00:00Z", favorite: true, rating: 5)
        XCTAssertEqual(RewindPhotoCuration.journeyLimit(lvivJourney), 8)
        XCTAssertEqual(ids(RewindPhotoCuration.journeyPhotos(lvivJourney, from: [outside, travel] + atDestination)), ids(atDestination))
        XCTAssertFalse(ids(RewindPhotoCuration.journeyPhotos(lvivJourney, from: atDestination, excluding: ["stay-3"])).contains("stay-3"))
    }

    func testAJourneyTakesGeotaggedDestinationPhotosOutsideTheStayAndTopsUpFromTheTravel() {
        let nearby = photo("nearby", "2026-03-10T12:00:00Z", latitude: 49.84, longitude: 24.03)
        let staying = photo("staying", "2026-03-12T12:00:00Z")
        let inbound = photo("inbound", "2026-03-16T12:00:00Z", favorite: true)
        let tiny = photo("tiny", "2026-03-13T12:00:00Z", width: 100, height: 100)
        XCTAssertEqual(
            ids(RewindPhotoCuration.journeyPhotos(lvivJourney, from: [inbound, nearby, tiny, staying])),
            ["nearby", "staying", "inbound"])
    }

    func testAJourneyWithoutADestinationSpreadsOverTheWholeWindow() {
        var trip = lvivJourney
        trip.destination = nil
        let photos = (0..<12).map { index in
            ImmichPhoto(
                id: "photo-\(index)", takenAt: trip.startTime.addingTimeInterval(Double(index) * 12 * 3600), width: 1600, height: 1200)
        }
        let selected = RewindPhotoCuration.journeyPhotos(trip, from: photos)
        XCTAssertEqual(selected.count, 8)
        XCTAssertEqual(selected.first, photos[0])
        XCTAssertGreaterThan(selected.last!.takenAt.timeIntervalSince(selected.first!.takenAt), 4 * 24 * 3600)
        XCTAssertEqual(selected.map(\.takenAt), selected.map(\.takenAt).sorted())
    }

    func testTheJourneyLimitGrowsWithTheNightsAway() throws {
        func journey(_ extra: String) throws -> DigestReplay.Trip {
            try decode(#"{"kind": "JOURNEY", "startTime": "2026-03-10T08:00:00Z", "path": []\#(extra)}"#)
        }
        XCTAssertEqual(RewindPhotoCuration.journeyLimit(try journey(#", "nightsAway": 1"#)), 5)
        XCTAssertEqual(
            RewindPhotoCuration.journeyLimit(
                try journey(#", "nightsAway": 20, "destination": {"latitude": 1, "longitude": 1, "nights": 2}"#)), 6)
        XCTAssertEqual(RewindPhotoCuration.journeyLimit(try journey(#", "nightsAway": -5"#)), 4)
        XCTAssertEqual(RewindPhotoCuration.journeyLimit(try journey("")), 4)
        XCTAssertEqual(
            RewindPhotoCuration.journeyPhotos(try journey(""), from: [photo("any", "2026-03-10T09:00:00Z")]), [],
            "no end: no window")
    }

    // MARK: Places

    private lazy var kyiv: UserStatistics.TopPlace = try! decode(#"{"name": "Kyiv", "coordinates": [50.45, 30.52]}"#)

    func testAPlaceTakesUpToFourPhotosWithin500mSpreadOverThePeriod() {
        func near(_ id: String, _ day: Int, latitude: Double? = 50.4510, longitude: Double? = 30.5210) -> ImmichPhoto {
            photo(id, String(format: "2026-08-%02dT12:00:00Z", day), latitude: latitude, longitude: longitude)
        }
        let photos =
            [1, 2, 3, 10, 11, 20, 28].map { near("day-\($0)", $0) } + [
                near("far", 5, latitude: 50.47), near("untagged", 6, latitude: nil, longitude: nil)
            ]
        let picked = ids(RewindPhotoCuration.placePhotos(kyiv, from: photos))
        XCTAssertEqual(picked.count, 4)
        XCTAssertFalse(picked.contains("far"))
        XCTAssertFalse(picked.contains("untagged"))
        XCTAssertEqual(picked.first, "day-1")
        XCTAssertEqual(picked.last, "day-28")
        XCTAssertEqual(RewindPhotoCuration.placePhotos(kyiv, from: [near("used", 1)], excluding: ["used"]), [])
    }

    // MARK: The film

    private func trip(_ month: Int, id: Int? = nil, start: String? = nil, end: String? = nil) -> String {
        let m = String(format: "%02d", month)
        return """
            {"kind": "TRIP", "id": \(id ?? month), "startTime": "\(start ?? "2026-\(m)-05T10:00:00Z")",
             "endTime": "\(end ?? "2026-\(m)-05T12:00:00Z")", "distanceMeters": 1000,
             "path": [{"latitude": \(month), "longitude": \(month)}, {"latitude": \(month + 1), "longitude": \(month + 1)}]}
            """
    }

    private func replay(_ trips: [String]) throws -> DigestReplay {
        try decode(#"{"year": 2026, "trips": [\#(trips.joined(separator: ","))]}"#)
    }

    private func during(_ id: String, _ month: Int, takenAt: String? = nil, latitude: Double? = nil, longitude: Double? = nil)
        -> ImmichPhoto
    {
        photo(
            id, takenAt ?? String(format: "2026-%02d-05T11:00:00Z", month), latitude: latitude, longitude: longitude, width: 1200,
            height: 800)
    }

    func testEveryTripIsFilmedWithItsOwnPhotosAndEachPhotoIsUsedOnce() throws {
        let replay = try replay([trip(5), trip(5, id: 60, start: "2026-05-05T13:00:00Z", end: "2026-05-05T14:00:00Z"), trip(3)])
        // Both May trips end at the same place: a photo taken there afterwards matches both; a late one neither.
        let shared = during("shared", 5, takenAt: "2026-05-05T15:00:00Z", latitude: 6, longitude: 6)
        let late = during("late", 5, takenAt: "2026-05-25T11:00:00Z")
        let film = RewindFilm(replay: replay, tripPhotos: [0: [shared, late], 1: [shared, late], 2: [during("march", 3)]])
        let trips = film.scenes.filter { $0.trip != nil }
        XCTAssertEqual(trips.compactMap(\.trip), [2, 0, 1], "date order")
        XCTAssertEqual(trips.map { ids($0.photos) }, [["march"], ["shared"], []])
    }

    func testATripWithPhotosGivesEachAtLeast1_6sWhileTheCameraFollows() throws {
        let photos = ["13", "15", "18", "21"].map {
            during("sofia-\($0)", 4, takenAt: "2026-04-05T\($0):00:00Z", latitude: 5, longitude: 5)
        }
        let film = RewindFilm(replay: try replay([trip(4), trip(6)]), tripPhotos: [0: photos, 1: photos])
        let (first, second) = (film.scenes[2], film.scenes[3])
        XCTAssertEqual(first.photos.count, 4)
        let phases = try XCTUnwrap(first.phases)
        XCTAssertGreaterThanOrEqual((phases.followEnd - phases.flightEnd) * first.durationMs / 4, 1_600 - 1)
        XCTAssertEqual(phases.flightEnd * first.durationMs, 1_500, accuracy: 0.001, "the flight in still takes 1.5 s")
        XCTAssertEqual(second.durationMs, 7_000, "a trip without photos keeps its length")
    }

    func testAJourneyShowsItsPhotosDuringALongerStay() throws {
        let lviv = """
            {"kind": "JOURNEY", "id": 8, "startTime": "2026-08-01T08:00:00Z", "endTime": "2026-08-06T09:00:00Z", "nightsAway": 5,
             "originName": "Home", "arrivalPathIndex": 0, "departurePathIndex": 1,
             "destination": {"name": "Lviv", "latitude": 49.84, "longitude": 24.03, "nights": 5,
                             "arrivalTime": "2026-08-01T12:00:00Z", "departureTime": "2026-08-06T05:00:00Z"},
             "path": [{"latitude": 8, "longitude": 8}, {"latitude": 9, "longitude": 9}]}
            """
        let atLviv = (0..<10).map { day in
            during(
                "lviv-\(day)", 8, takenAt: "2026-08-0\(2 + day / 2)T\(day % 2 == 1 ? "16" : "10"):00:00Z", latitude: 49.84, longitude: 24.03
            )
        }
        let film = RewindFilm(replay: try replay([lviv, trip(9)]), tripPhotos: [0: atLviv, 1: [during("sept", 9)]])
        let journey = film.scenes[2]
        let single = film.scenes[3]
        XCTAssertEqual(journey.kind, .journey)
        XCTAssertEqual(journey.photos.count, 8)
        XCTAssertTrue(journey.photos.allSatisfy { $0.id.hasPrefix("lviv") })
        let phases = try XCTUnwrap(journey.phases)
        let stayMs = (phases.stayEnd! - phases.outboundEnd!) * journey.durationMs
        XCTAssertGreaterThanOrEqual(stayMs * (1 - 0.15) / 8, 1_600 - 1)
        XCTAssertEqual(ids(single.photos), ["sept"])
    }

    func testAPlaceGetsItsOwnPhotosAndALittleMoreTime() throws {
        let places: [UserStatistics.TopPlace] = try decode(
            """
            [{"name": "Kyiv", "coordinates": [50.45, 30.52]}, {"name": "Invalid", "coordinates": [100, 30]},
             {"name": "Odesa", "coordinates": [46.48, 30.72]}]
            """)
        let atKyiv = during("kyiv", 4, latitude: 50.4502, longitude: 30.5201)
        let atLviv = during("lviv", 4, latitude: 49.8397, longitude: 24.0297)
        let film = RewindFilm(replay: try replay([]), places: places, periodPhotos: [atKyiv, atLviv])
        let scenes = film.scenes.filter { $0.kind == .place }
        XCTAssertEqual(scenes.compactMap(\.place), [0, 2], "places without a valid position are skipped")
        XCTAssertEqual(scenes.map { ids($0.photos) }, [["kyiv"], []])
        XCTAssertEqual(scenes.map(\.durationMs), [6_000, 4_000])
    }

    // MARK: The reel

    func testPhotosPlayOneAfterAnotherWhileTheyHaveTheScreen() throws {
        let photos = ["13", "15", "18", "21"].map { during("p-\($0)", 4, takenAt: "2026-04-05T\($0):00:00Z", latitude: 5, longitude: 5) }
        let film = RewindFilm(replay: try replay([trip(4)]), tripPhotos: [0: photos])
        let scene = film.scenes[2]
        let phases = try XCTUnwrap(scene.phases)
        let loaded = Set(photos.map(\.id))
        XCTAssertNil(RewindFilm.reel(scene, at: phases.flightEnd - 0.01, loaded: loaded), "still flying there")
        XCTAssertEqual(RewindFilm.reel(scene, at: phases.flightEnd, loaded: loaded)?.index, 0)
        let quarter = phases.flightEnd + (phases.followEnd - phases.flightEnd) * 0.3
        XCTAssertEqual(RewindFilm.reel(scene, at: quarter, loaded: loaded)?.index, 1)
        XCTAssertEqual(RewindFilm.reel(scene, at: 0.99, loaded: loaded)?.index, 3, "a trip's last photo stays on its finished route")
        XCTAssertEqual(RewindFilm.reel(scene, at: quarter, loaded: ["p-13"])?.photos.map(\.id), ["p-13"], "only loaded photos")
        XCTAssertNil(RewindFilm.reel(scene, at: quarter, loaded: []))
    }

    // MARK: Searching

    func testEachFilmedTripIsSearchedDuringItAndASingleTripAlsoForThe48HoursAfter() async throws {
        let journey = """
            {"kind": "JOURNEY", "startTime": "2026-04-01T08:00:00Z", "endTime": "2026-04-03T20:00:00Z",
             "destination": {"latitude": 1, "longitude": 1}, "path": [{"latitude": 1, "longitude": 1}]}
            """
        let noPath = #"{"kind": "TRIP", "startTime": "2026-04-09T08:00:00Z", "endTime": "2026-04-09T09:00:00Z", "path": []}"#
        let replay = try replay([trip(4), journey, noPath])
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/integrations/immich/photos/search": { request in
                let from = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.queryItems!.first { $0.name == "from" }!.value!
                return jsonResult(["photos": [["id": "at-\(from.prefix(10))", "takenAt": "2026-04-05T11:00:00Z"]], "totalCount": 1])
            }
        ])
        let found = try await testClient(transport).rewindTripPhotos(replay)
        XCTAssertEqual(Set(found.keys), [0, 1], "only the trips the film shows")
        XCTAssertEqual(found[0]?.map(\.id), ["at-2026-04-05"])
        let windows = transport.requests.map { request -> String in
            let items = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)!.queryItems!
            return "\(items.first { $0.name == "from" }!.value!)…\(items.first { $0.name == "to" }!.value!)"
        }.sorted()
        XCTAssertEqual(windows, ["2026-04-01T08:00:00.000Z…2026-04-03T20:00:00.000Z", "2026-04-05T10:00:00.000Z…2026-04-07T12:00:00.000Z"])
    }

    func testAFailedSearchIsTriedOnceMoreThenFails() async throws {
        let calls = Counter()
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/integrations/immich/photos/search": { _ in
                calls.increment() == 1 ? jsonResult(["error": "busy"], status: 503) : jsonResult(["photos": [], "totalCount": 0])
            }
        ])
        let found = try await testClient(transport).rewindTripPhotos(try replay([trip(4)]))
        XCTAssertEqual(found[0], [])
        XCTAssertEqual(calls.value, 2)

        let failing = RouteRecorder([
            "GET /geopulse/api/v1/integrations/immich/photos/search": { _ in jsonResult(["error": "down"], status: 503) }
        ])
        do {
            _ = try await testClient(failing).rewindTripPhotos(try replay([trip(4)]))
            XCTFail("two failures fail the search")
        } catch {}
        XCTAssertEqual(failing.requests.count, 2)
    }
}

private final class Counter: @unchecked Sendable {
    private let lock = NSLock()
    private var count = 0
    var value: Int { lock.withLock { count } }
    func increment() -> Int {
        lock.withLock {
            count += 1
            return count
        }
    }
}
