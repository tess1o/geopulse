import XCTest

@testable import TrackerCore

/// Against a real server, only when asked (the same variables as `ProfileLiveTests`). Queues changes, saves them in
/// one bulk-apply, then queues and saves their undoing, so the account ends with the favorites it had.
final class FavoritesLiveTests: XCTestCase {
    func testQueueSavesTogetherAndARefusalNamesItsPlace() async throws {
        let client = try await ProfileLiveTests.liveClient()
        let before = try await client.favorites()
        let target = try XCTUnwrap(before.first { !$0.isArea && $0.historyId != nil }, "needs a point favorite")
        addTeardownBlock { await Self.restore(target, with: client) }

        var queue = FavoriteQueue()
        try queue.add(
            .addPoint(
                name: "iOS Queue Test", position: .init(latitude: target.latitude + 0.01, longitude: target.longitude),
                validFrom: nil, validUntil: nil), favorites: before)
        try queue.add(
            .edit(target, FavoriteDetails(name: target.name + " (queued)", city: target.city, country: target.country)),
            favorites: before)
        _ = try await client.save(&queue, favorites: before)
        XCTAssertTrue(queue.isEmpty)

        let after = try await client.favorites()
        let added = try XCTUnwrap(after.first { $0.name == "iOS Queue Test" })
        let renamed = try XCTUnwrap(after.first { $0.id == target.id })
        XCTAssertEqual(renamed.name, target.name + " (queued)")

        // A change based on the revision from before the save: refused, and the queue says which place.
        var stale = FavoriteQueue()
        try stale.add(
            .edit(target, FavoriteDetails(name: target.name + " (stale)", city: target.city, country: target.country)),
            favorites: before)
        do {
            _ = try await client.save(&stale, favorites: before)
            XCTFail("a stale revision is refused")
        } catch {
            XCTAssertTrue(stale.needsReview)
            // The dev backend names the history (`parameters.historyId`); its change is marked.
            XCTAssertEqual(
                (error as? APIError).flatMap { if case let .http(_, code, _) = $0 { return code } else { return nil } },
                "FAVORITE_HISTORY_CHANGED")
            XCTAssertEqual(Array(stale.failures.keys), ["update-\(target.id)"])
        }

        var undo = FavoriteQueue()
        try undo.add(.delete(added), favorites: after)
        try undo.add(.edit(renamed, FavoriteDetails(name: target.name, city: target.city, country: target.country)), favorites: after)
        _ = try await client.save(&undo, favorites: after)
        let restored = try await client.favorites()
        XCTAssertEqual(restored.map(\.name).sorted(), before.map(\.name).sorted())
        XCTAssertEqual(restored.first { $0.id == target.id }?.city, target.city)
    }

    /// Removes the test's favorite and gives the target its name back, whatever the test got to.
    private static func restore(_ target: FavoritePlace, with client: GeoPulseClient) async {
        guard let now = try? await client.favorites() else { return }
        for added in now where added.name == "iOS Queue Test" {
            _ = try? await client.apply(.delete(added))
        }
        if let renamed = now.first(where: { $0.id == target.id }), renamed.name != target.name {
            _ = try? await client.apply(.edit(renamed, FavoriteDetails(name: target.name, city: target.city, country: target.country)))
        }
    }
}
