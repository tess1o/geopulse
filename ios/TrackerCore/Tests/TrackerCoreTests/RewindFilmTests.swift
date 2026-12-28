import XCTest

@testable import TrackerCore

final class RewindFilmTests: XCTestCase {
    private func replay(_ json: String) throws -> DigestReplay { try GeoPulseClient.decode(Data(json.utf8)) }
    private func places(_ count: Int) throws -> [UserStatistics.TopPlace] {
        try GeoPulseClient.decode(
            Data("[\((0..<count).map { #"{"name": "P\#($0)", "coordinates": [51.5, \#(Double($0) / 10)]}"# }.joined(separator: ","))]".utf8)
        )
    }

    private let threeTrips = """
        {"year": 2026, "month": 3, "trips": [
          {"kind": "TRIP", "id": 2, "startTime": "2026-03-10T09:00:00Z", "distanceMeters": 5000, "movementType": "WALK",
           "path": [{"latitude": 51.50, "longitude": -0.10}, {"latitude": 51.51, "longitude": -0.10}]},
          {"kind": "TRIP", "id": 1, "startTime": "2026-03-03T09:00:00Z", "path": [
           {"latitude": 51.50, "longitude": -0.20}, {"latitude": 51.50, "longitude": -0.19},
           {"latitude": 51.50, "longitude": -0.18, "breakBefore": true}, {"latitude": 51.50, "longitude": -0.17}]},
          {"kind": "JOURNEY", "id": 3, "startTime": "2026-03-15T09:00:00Z", "name": "Greenwich", "arrivalPathIndex": 1,
           "departurePathIndex": 2, "destination": {"name": "Greenwich", "latitude": 51.48, "longitude": 0.0, "nights": 0},
           "path": [{"latitude": 51.50, "longitude": -0.10}, {"latitude": 51.48, "longitude": 0.0},
                    {"latitude": 51.48, "longitude": 0.0}, {"latitude": 51.50, "longitude": -0.10}]}
        ]}
        """

    func testTheStoryPutsTripsInDateOrderWithTheWebsTimings() throws {
        let film = RewindFilm(replay: try replay(threeTrips), places: try places(3))
        XCTAssertEqual(film.scenes.map(\.kind), [.intro, .overview, .trip, .trip, .journey, .closing], "no places when there are trips")
        XCTAssertEqual(film.scenes.compactMap(\.trip), [1, 0, 2], "by start time")
        XCTAssertEqual(film.scenes[2].startMs, 6_000)
        XCTAssertEqual(film.scenes[2].durationMs, 1_500 + 3_500 + 800 + 1_200)
        XCTAssertEqual(film.scenes[4].durationMs, 1_500 + 3_000 + 4_000 + 1_800 + 800 + 1_200)
        XCTAssertEqual(film.totalMs, 6_000 + 7_000 * 2 + 12_300 + 4_000)
        XCTAssertEqual(film.scene(at: 0).index, 0)
        XCTAssertEqual(film.scene(at: 6_000).index, 2)
        XCTAssertEqual(film.scene(at: 9_500).progress, 0.5, accuracy: 0.0001)
        XCTAssertEqual(film.scene(at: 1_000_000).index, film.scenes.count - 1)
        XCTAssertEqual(film.nextStart(from: 100), 3_000)
        XCTAssertEqual(film.previousStart(from: 6_500), 3_000, "early in a scene: the one before")
        XCTAssertEqual(film.previousStart(from: 8_000), 6_000, "later: this one from its start")
    }

    func testWithoutTripsTheFilmShowsUpToFivePlaces() throws {
        let film = RewindFilm(replay: try replay(#"{"year": 2026, "trips": []}"#), places: try places(7))
        XCTAssertEqual(film.scenes.map(\.kind), [.intro, .overview, .place, .place, .place, .place, .place, .closing])
        XCTAssertEqual(film.scenes.compactMap(\.place), [0, 1, 2, 3, 4])
    }

    func testRoutesDrawWhileTheCameraFollows() throws {
        let film = RewindFilm(replay: try replay(threeTrips))
        let trip = film.scenes[2]
        XCTAssertEqual(RewindFilm.routeProgress(trip, at: 0.1).outbound, 0, "still flying there")
        XCTAssertEqual(RewindFilm.routeProgress(trip, at: (1_500 + 1_750) / 7_000).outbound, 0.5, accuracy: 0.0001, "half way, eased")
        XCTAssertEqual(RewindFilm.routeProgress(trip, at: 0.9).outbound, 1)
        let journey = film.scenes[4]
        let stay = RewindFilm.routeProgress(journey, at: (1_500 + 3_000 + 2_000) / 12_300)
        XCTAssertEqual(stay.outbound, 1, "arrived")
        XCTAssertEqual(stay.back, 0, "not left yet")
    }

    func testTheDrawnPathStopsAtTheCursorAndKeepsGaps() throws {
        let path = try replay(threeTrips).trips[1].path
        let half = RewindFilm.drawn(path, fraction: 0.5)
        XCTAssertEqual(half.cursor?.longitude ?? 0, -0.185, accuracy: 0.0001)
        XCTAssertEqual(half.segments.count, 1, "the part after the gap isn't drawn yet")
        let all = RewindFilm.drawn(path, fraction: 1)
        XCTAssertEqual(all.segments.count, 2, "split at the gap")
        XCTAssertEqual(all.cursor?.longitude, -0.17)
        let outbound = RewindFilm.drawn(try replay(threeTrips).trips[2].path, fraction: 1, from: 0, to: 1)
        XCTAssertEqual(outbound.cursor?.longitude, 0.0, "a journey's way there ends at the arrival index")
    }

    func testReplayAndPDFRequests() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/digests/yearly-replay": { _ in jsonResult(["year": 2026, "month": NSNull(), "trips": []]) },
            "GET /geopulse/api/v1/digests/pdf": { _ in HTTPResult(status: 200, body: Data("%PDF-1.7".utf8)) }
        ])
        let client = testClient(transport)
        let film = try await client.digestReplay(.year(2026))
        XCTAssertEqual(film.trips.count, 0)
        XCTAssertEqual(transport.query("year"), "2026")
        let pdf = try await client.digestPDF(.month(year: 2026, month: 3), includePhotos: true)
        XCTAssertEqual(transport.query("viewMode"), "monthly")
        XCTAssertEqual(transport.query("month"), "3")
        XCTAssertEqual(transport.query("includePhotos"), "true")
        XCTAssertEqual(transport.last?.value(forHTTPHeaderField: "Accept"), "application/pdf")
        XCTAssertEqual(String(decoding: pdf, as: UTF8.self), "%PDF-1.7")
    }
}
