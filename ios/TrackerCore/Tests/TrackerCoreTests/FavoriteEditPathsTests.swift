import XCTest

@testable import TrackerCore

/// The Timeline, a place page, Favorites and a favorite's periods edit details the same way: one `FavoriteChange`.
final class FavoriteEditPathsTests: XCTestCase {
    private let server = URL(string: "https://geo.example.com/geopulse")!

    private func favorite() -> FavoritePlace {
        var place = FavoritePlace(id: 7, name: "Old Café", latitude: 51.5, longitude: -0.12)
        place.historyRevision = 3
        return place
    }

    /// Records the body of each favorites request.
    private func recorder(_ bodies: Locked<[String: [String: Any]]>) -> RouteRecorder {
        let route: RouteRecorder.Route = { request in
            let body = (try JSONSerialization.jsonObject(with: request.httpBody ?? Data())) as? [String: Any] ?? [:]
            bodies.mutate { $0[request.url!.path] = body }
            return jsonResult(["jobId": "j"])
        }
        return RouteRecorder(["/geopulse/api/v1/favorites/7": route, "/geopulse/api/v1/favorites/7/split": route])
    }

    func testAnEditFromADateKeepsItsMillisecondsAndItsRevisionOnEveryPath() async throws {
        let from = Date(timeIntervalSince1970: 1_800_000_000.5)
        let bodies = Locked<[String: [String: Any]]>([:])
        let client = testClient(recorder(bodies))
        let details = FavoriteDetails(name: "New Café", city: nil, country: "UK")

        let change = try XCTUnwrap(FavoriteChange.details(details, of: favorite(), scope: .from(from)))
        _ = try await client.apply(change)

        let split = try XCTUnwrap(bodies.value["/geopulse/api/v1/favorites/7/split"])
        XCTAssertEqual(
            split["effectiveFrom"] as? String, "2027-01-15T08:00:00.500Z",
            "a stay that starts mid-second must not move to the second before")
        XCTAssertEqual(split["expectedRevision"] as? Int, 3)
        XCTAssertEqual(split["name"] as? String, "New Café")
    }

    func testTheScopeChoosesTheChange() throws {
        let details = FavoriteDetails(name: "N", city: nil, country: nil)
        XCTAssertEqual(FavoriteChange.details(details, of: favorite(), scope: .everywhere), .edit(favorite(), details))
        XCTAssertEqual(
            FavoriteChange.details(details, of: favorite(), scope: .from(.distantPast)),
            .split(favorite(), from: .distantPast, details))
        XCTAssertNil(
            FavoriteChange.details(details, of: favorite(), scope: .onlyStay),
            "a stay-only rename is a timeline correction, not a favorite change")
    }
}
