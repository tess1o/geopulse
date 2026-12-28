import XCTest

@testable import TrackerCore

final class SharedLinksTests: XCTestCase {
    func testLinkRoutesAndTypeSpecificLimits() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/share-links": { request in
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer a1")
                return jsonResult([
                    "links": [Self.timeline, Self.live, Self.expired],
                    "active_count": 2, "max_links": 2, "base_url": "https://public.example.org/geo/"
                ])
            }
        ])
        let client = testClient(transport)
        let list = try await client.sharedLinks()
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let server = client.serverURL
        XCTAssertEqual(list.maxLinks, 2)
        XCTAssertEqual(list.activeCount(for: .liveLocation, at: now), 1)
        XCTAssertEqual(list.activeCount(for: .timeline, at: now), 1)
        XCTAssertEqual(
            list.publicURL(id: "live", type: .liveLocation, variant: .map, server: server)?.absoluteString,
            "https://public.example.org/geo/shared/live?embed=map")
        XCTAssertNil(list.publicURL(id: "live", type: .liveLocation, variant: .timeline, server: server))
        XCTAssertEqual(
            list.publicURL(id: "timeline", type: .timeline, variant: .full, server: server)?.absoluteString,
            "https://public.example.org/geo/shared-timeline/timeline")
        XCTAssertEqual(
            list.publicURL(id: "timeline", type: .timeline, variant: .timeline, server: server)?.query,
            "embed=timeline")
        let fallback: SharedLinks = try GeoPulseClient.decode(Data(#"{"links":[],"max_links":2,"base_url":null}"#.utf8))
        XCTAssertEqual(
            fallback.publicURL(id: "live", type: .liveLocation, variant: .full, server: server)?.path,
            "/geopulse/shared/live")
    }

    func testMutationsUseTheServerContract() async throws {
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/share-links": { _ in jsonResult(["id": "live"], status: 201) },
            "PUT /geopulse/api/v1/share-links/timeline": { _ in jsonResult(Self.timeline) },
            "DELETE /geopulse/api/v1/share-links/timeline": { _ in HTTPResult(status: 204) },
            "GET /geopulse/api/v1/integrations/immich/albums": { _ in jsonResult([["id": "album", "albumName": "Holiday"]]) }
        ])
        let client = testClient(transport)
        var draft = SharedLinkDraft(type: .liveLocation)
        draft.name = "  Weekend  "
        draft.showHistory = true
        draft.historyHours = "12"
        let created = try await client.createSharedLink(draft)
        XCTAssertEqual(created, "live")
        XCTAssertEqual(transport.body()?["name"] as? String, "Weekend")
        XCTAssertEqual(transport.body()?["history_hours"] as? Int, 12)
        XCTAssertNotNil(transport.body()?["expires_at"])
        XCTAssertNil(transport.body()?["start_date"])
        draft.historyHours = "2147483648"
        XCTAssertNotNil(draft.problem())

        var expiredTimeline = Self.timeline
        expiredTimeline["expires_at"] = "2025-06-01T00:00:00Z"
        let link: SharedLink = try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: expiredTimeline))
        var edit = SharedLinkDraft(type: .timeline, editing: link)
        XCTAssertNotNil(edit.problem(), "A protected link requires a password to save other changes")
        edit.password = "same-password"
        edit.expires = false
        let updated = try await client.updateSharedLink(id: link.id, edit)
        XCTAssertEqual(updated.id, "timeline")
        XCTAssertEqual(transport.body()?["password"] as? String, "same-password")
        XCTAssertNil(transport.body()?["expires_at"], "Omitting unchanged dates preserves even an expired link's expiration")
        XCTAssertEqual(transport.body()?["show_current_location"] as? Bool, true)
        XCTAssertEqual(transport.body()?["show_notes"] as? Bool, true)
        XCTAssertEqual(transport.body()?["immich_album_id"] as? String, "album")
        XCTAssertEqual(transport.body()?["map_render_mode"] as? String, "RASTER")
        XCTAssertEqual(transport.body()?["custom_map_tile_url"] as? String, "https://tiles.example.org/{z}/{x}/{y}.png")
        edit.hasPassword = false
        edit.showPhotos = false
        _ = try await client.updateSharedLink(id: link.id, edit)
        XCTAssertTrue(transport.body()?["password"] is NSNull)
        XCTAssertNil(transport.body()?["immich_album_id"])

        let albums = try await client.immichAlbums()
        XCTAssertEqual(albums.first?.albumName, "Holiday")
        try await client.deleteSharedLink(id: link.id)
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
    }

    private static let live: [String: Any] = [
        "id": "live", "name": "Location", "share_type": "LIVE_LOCATION", "is_active": true,
        "has_password": false, "show_history": true, "history_hours": 12, "expires_at": NSNull()
    ]
    private static let expired: [String: Any] = [
        "id": "expired", "name": "Old Link", "share_type": "LIVE_LOCATION", "is_active": true,
        "has_password": false, "show_history": false, "history_hours": 0, "expires_at": "2025-05-01T00:00:00Z"
    ]
    private static let timeline: [String: Any] = [
        "id": "timeline", "name": "Holiday", "share_type": "TIMELINE", "is_active": true,
        "has_password": true, "show_history": false, "history_hours": 0, "expires_at": "2028-01-01T00:00:00Z",
        "start_date": "2025-05-01T00:00:00Z", "end_date": "2025-05-07T23:59:59.999Z",
        "show_current_location": true, "show_notes": true, "show_photos": true, "immich_album_id": "album",
        "map_render_mode": "RASTER", "custom_map_tile_url": "https://tiles.example.org/{z}/{x}/{y}.png"
    ]
}
