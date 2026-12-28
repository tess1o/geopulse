import XCTest

@testable import TrackerCore

final class AccessTokensTests: XCTestCase {
    /// Shaped like `ApiTokenResponse`.
    private let tokensJSON = """
        [{"id":"5b1c0a1e-0000-4000-8000-000000000001","userId":"30eccb09-aac8-4d9a-8c62-a1f3611eaa3b","userEmail":"ios-ui-review@example.com",\
        "name":"GeoPulse iPhone app","preview":"gp_ab12","createdAt":"2026-12-20T10:00:00.123456Z","expiresAt":null,"revokedAt":null,\
        "revokedBy":null,"lastUsedAt":"2026-12-23T08:00:00Z","lastUsedIp":"10.0.0.2","status":"ACTIVE","scopes":["gps:ingest"]},
        {"id":"5b1c0a1e-0000-4000-8000-000000000002","name":"Old backup","createdAt":"2026-11-01T10:00:00Z","status":"REVOKED",\
        "scopes":["read","export"]},
        {"id":"5b1c0a1e-0000-4000-8000-000000000003","name":"Dashboard","createdAt":"2026-12-22T10:00:00Z","status":"ACTIVE",\
        "expiresAt":"2027-03-01T00:00:00Z","scopes":["read"]}]
        """

    func testTokensDecodeAndSortActiveNewestFirst() throws {
        let tokens: [APIToken] = try GeoPulseClient.decode(Data(tokensJSON.utf8))
        XCTAssertEqual(APIToken.sorted(tokens).map(\.name), ["Dashboard", "GeoPulse iPhone app", "Old backup"])
        XCTAssertEqual(tokens[0].accessText, "Send Locations")
        XCTAssertEqual(tokens[1].accessText, "Backup")
        XCTAssertEqual(tokens[1].statusText, "Revoked")
        XCTAssertEqual(tokens[2].accessText, "Read Only")
        XCTAssertNotNil(tokens[2].expiresAt)
    }

    func testPresetsAndCustomScopes() {
        XCTAssertEqual(TokenAccess.preset(for: ["all"]), .full)
        XCTAssertEqual(TokenAccess.preset(for: ["gps:ingest", "read"]), .homeAssistant)
        XCTAssertEqual(TokenAccess.preset(for: ["read", "write"]), .custom)
        XCTAssertEqual(TokenAccess.custom.scopes(custom: ["import", "read"]), ["read", "import"], "the server's order")
        XCTAssertEqual(TokenAccess.toggle("write", on: true, in: []), ["write", "read"])
        XCTAssertEqual(TokenAccess.toggle("read", on: false, in: ["read", "write"]), ["write"])
    }

    func testNewTokenBodyHasScopesAndAnEditOnlyNameAndExpiry() throws {
        let now = Date(timeIntervalSince1970: 1_798_070_400)
        var draft = TokenDraft(now: now)
        XCTAssertEqual(draft.problem, "Token name is required")
        draft.name = "  Home Assistant  "
        draft.access = .homeAssistant
        var body = try object(draft.request())
        XCTAssertEqual(body["name"] as? String, "Home Assistant")
        XCTAssertEqual(body["scopes"] as? [String], ["read", "gps:ingest"])
        XCTAssertTrue(body["expiresAt"] is NSNull, "no expiry")
        draft.access = .custom
        draft.customScopes = []
        XCTAssertEqual(draft.problem, "Choose at least one permission")

        let tokens: [APIToken] = try GeoPulseClient.decode(Data(tokensJSON.utf8))
        var edit = TokenDraft(editing: tokens[2], now: now)
        XCTAssertTrue(edit.expires)
        edit.name = "Wall display"
        body = try object(edit.request())
        XCTAssertNil(body["scopes"], "scopes are fixed")
        XCTAssertEqual(body["expiresAt"] as? String, "2027-03-01T00:00:00Z")
        edit.expires = false
        XCTAssertTrue(try object(edit.request())["expiresAt"] is NSNull)
    }

    func testCreateAnswersTheSecretOnce() async throws {
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/api-tokens": { _ in
                jsonResult(
                    [
                        "apiToken": ["id": "t1", "name": "MCP (Claude Code)", "status": "ACTIVE", "scopes": ["read"]],
                        "token": "gp_secret"
                    ], status: 201)
            }
        ])
        var draft = TokenDraft()
        draft.name = "MCP (Claude Code)"
        let created = try await testClient(transport).createAPIToken(draft)
        XCTAssertEqual(created.token, "gp_secret")
        XCTAssertEqual(created.apiToken?.id, "t1")
        XCTAssertEqual(transport.body()?["scopes"] as? [String], ["read"])
    }

    func testSignInMethods() throws {
        // `GET /auth/oidc/providers` of the local dev backend.
        let providers: [OIDCProvider] = try GeoPulseClient.decode(
            Data(
                #"[{"name":"pocketid","displayName":"PocketID","icon":"https://1cdn.jsdelivr.net/gh/selfhst/icons@main/svg/authentik.svg"}]"#
                    .utf8))
        XCTAssertEqual(providers.first?.title, "PocketID")
        XCTAssertEqual(SignInMethods.iconURL(providers.first?.icon)?.host, "1cdn.jsdelivr.net")
        XCTAssertNil(SignInMethods.iconURL("pi pi-google"))
        let linked: [OIDCConnection] = try GeoPulseClient.decode(
            Data(
                #"[{"providerName":"pocketid","providerDisplayName":"PocketID","displayName":"Sasha","email":"sasha@example.com","linkedAt":"2026-12-01T10:00:00Z"}]"#
                    .utf8))
        XCTAssertEqual(linked.first?.account, "sasha@example.com")
        XCTAssertTrue(SignInMethods.linkable(providers, linked: linked).isEmpty)
        XCTAssertEqual(SignInMethods.linkable(providers, linked: []).map(\.name), ["pocketid"])
        XCTAssertFalse(SignInMethods.canUnlink(hasPassword: false, linkedCount: 1), "the only way to sign in")
        XCTAssertTrue(SignInMethods.canUnlink(hasPassword: true, linkedCount: 1))
        XCTAssertTrue(SignInMethods.canUnlink(hasPassword: false, linkedCount: 2))
    }

    func testLinkingStartsWithTheReturnPath() async throws {
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/auth/oidc/connections/pocketid/authorizations": { _ in
                jsonResult(["authorizationUrl": "https://id.example.com/authorize?state=s"])
            }
        ])
        let url = try await testClient(transport).startOIDCLink(provider: "pocketid", redirectPath: "/app/mobile")
        XCTAssertEqual(url.host, "id.example.com")
        XCTAssertEqual(transport.query("redirectUri"), "/app/mobile")
    }
}
