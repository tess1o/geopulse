import XCTest

@testable import TrackerCore

final class PublicSharedLinkTests: XCTestCase {
    private static let id = "5b1c0a1e-0000-4000-8000-000000000001"
    private static let endpoint = "/team%20geo/api/v1/public/share-links/\(id)"

    func testParsesShareModesAndKeepsTheReverseProxyPrefix() throws {
        let link = try parse("https://share.example.org:8443/team%20geo/shared-timeline/\(Self.id)?embed=timeline&utm_source=mail#ignored")
        XCTAssertEqual(link.server.absoluteString, "https://share.example.org:8443/team%20geo")
        XCTAssertEqual(link.type, .timeline)
        XCTAssertEqual(link.variant, .timeline)
        XCTAssertEqual(try parse("https://example.org/shared/\(Self.id)/").variant, .full)
        for invalid in [
            "https://example.org/shared/unknown",
            "https://example.org/shared/\(Self.id)?embed=timeline",
            "https://example.org/shared/\(Self.id)?embed=map&embed=timeline",
            "https://user:password@example.org/shared/\(Self.id)",
            "https://example.org/prefix/%2e%2e/shared/\(Self.id)",
            "https://example.org/shared-timeline/\(Self.id)/other"
        ] {
            XCTAssertNil(PublicSharedLink(try XCTUnwrap(URL(string: invalid))), invalid)
        }
    }

    func testProtectedLiveLocationUsesOnlyShareCredentials() async throws {
        let link = try parse("https://share.example.org/team%20geo/shared/\(Self.id)?embed=map")
        let transport = RouteRecorder([
            "GET \(Self.endpoint)": { request in
                XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))
                XCTAssertFalse(request.httpShouldHandleCookies)
                return jsonResult(Self.info(type: "LIVE_LOCATION", protected: true))
            },
            "POST \(Self.endpoint)/access-tokens": { request in
                XCTAssertNil(request.value(forHTTPHeaderField: "Authorization"))
                let body = try JSONSerialization.jsonObject(with: XCTUnwrap(request.httpBody)) as? [String: String]
                XCTAssertEqual(body, ["password": "my-share-password"])
                return jsonResult(["access_token": "public-share", "expires_in": 1_800])
            },
            "GET \(Self.endpoint)/location": { request in
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer public-share")
                return jsonResult(["current": Self.point, "history": [Self.point]])
            }
        ])
        let client = PublicSharedLinkClient(link: link, transport: transport)
        let info = try await client.info()
        XCTAssertTrue(info.hasPassword)
        let access = try await client.unlock(password: "my-share-password")
        let content = try await client.content(for: info, access: access)
        XCTAssertEqual(content.current?.latitude, 49.84)
        XCTAssertTrue(content.path.isEmpty, "Hide history when the owner disabled it")

        let unencrypted = try parse("http://share.example.org/team%20geo/shared/\(Self.id)")
        let other = PublicSharedLinkClient(link: unencrypted, transport: transport)
        let requestCount = transport.requests.count
        do {
            _ = try await other.unlock(password: "my-share-password")
            XCTFail("A password must not be sent over HTTP")
        } catch PublicSharedLinkClient.Problem.securePasswordRequired {}
        do {
            _ = try await other.content(for: info, access: access)
            XCTFail("A share token must remain bound to its link")
        } catch APIError.invalidResponse {}
        XCTAssertEqual(transport.requests.count, requestCount)
    }

    func testTimelineOnlyAvoidsMapRequestsAndFetchesSharedAttachments() async throws {
        let link = try parse("https://share.example.org/team%20geo/shared-timeline/\(Self.id)?embed=timeline")
        let transport = RouteRecorder([
            "GET \(Self.endpoint)": { _ in jsonResult(Self.info(type: "TIMELINE", protected: false)) },
            "POST \(Self.endpoint)/access-tokens": { request in
                XCTAssertEqual(request.httpBody, Data("{}".utf8))
                return jsonResult(["access_token": "shared-timeline", "expires_in": 7_200])
            },
            "GET \(Self.endpoint)/timeline": { request in
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer shared-timeline")
                return jsonResult(["stays": [], "trips": []])
            },
            "GET \(Self.endpoint)/notes": { _ in jsonResult(["notes": [["id": 15, "title": "Shared note"]]]) },
            "GET \(Self.endpoint)/photos": { _ in
                jsonResult([
                    "photos": [
                        [
                            "id": "photo1", "takenAt": "2026-01-04T12:00:00Z",
                            "thumbnailUrl": "https://elsewhere.example/image"
                        ]
                    ]
                ])
            },
            "GET \(Self.endpoint)/photos/photo1/thumbnail": { request in
                XCTAssertEqual(request.url?.host, "share.example.org")
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer shared-timeline")
                return HTTPResult(status: 200, body: Data([1, 2, 3]))
            }
        ])
        let client = PublicSharedLinkClient(link: link, transport: transport)
        let info = try await client.info()
        let access = try await client.unlock()
        let content = try await client.content(for: info, access: access)
        XCTAssertNotNil(content.timeline)
        XCTAssertTrue(content.path.isEmpty)
        XCTAssertNil(content.current)
        let notes = try await client.notes(access: access)
        let photos = try await client.photos(access: access)
        let data = try await client.photoData(id: XCTUnwrap(photos.first?.id), preview: false, access: access)
        XCTAssertEqual(notes.first?.title, "Shared note")
        XCTAssertEqual(data, Data([1, 2, 3]))
        XCTAssertEqual(transport.requests.count, 6)
    }

    func testFullTimelineLoadsItsPathAndToleratesAnUnavailableCurrentLocation() async throws {
        let link = try parse("https://share.example.org/team%20geo/shared-timeline/\(Self.id)")
        let transport = RouteRecorder([
            "GET \(Self.endpoint)": { _ in jsonResult(Self.info(type: "TIMELINE", protected: false)) },
            "POST \(Self.endpoint)/access-tokens": { _ in jsonResult(["access_token": "public", "expires_in": 7_200]) },
            "GET \(Self.endpoint)/timeline": { _ in jsonResult(["stays": [], "trips": []]) },
            "GET \(Self.endpoint)/path": { _ in jsonResult(["points": [Self.point], "segments": NSNull()]) },
            "GET \(Self.endpoint)/current-location": { _ in jsonResult(["code": "SHARED_LOCATION_NOT_FOUND"], status: 404) }
        ])
        let client = PublicSharedLinkClient(link: link, transport: transport)
        let info = try await client.info()
        let access = try await client.unlock()
        let content = try await client.content(for: info, access: access)
        XCTAssertEqual(content.path.first?.first?.latitude, 49.84)
        XCTAssertNil(content.current)
    }

    private func parse(_ text: String) throws -> PublicSharedLink {
        try XCTUnwrap(PublicSharedLink(XCTUnwrap(URL(string: text))))
    }

    private static func info(type: String, protected: Bool) -> [String: Any] {
        [
            "id": id, "name": "Shared trip", "shared_by": "GeoPulse user", "share_type": type, "has_password": protected,
            "show_history": false, "show_current_location": true, "show_notes": true, "show_photos": true
        ]
    }

    private static var point: [String: Any] {
        ["latitude": 49.84, "longitude": 24.03, "timestamp": "2026-01-04T12:00:00Z"]
    }
}
