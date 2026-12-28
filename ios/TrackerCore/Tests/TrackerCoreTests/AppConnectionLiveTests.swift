import XCTest

@testable import TrackerCore

/// Connecting from the web UI against a running GeoPulse with password registration on: the test plays the browser too.
/// Creates an account (`ios-connect-live-…@example.com`) each run:
///
///   GEOPULSE_LIVE_URL=http://localhost:8080 swift test --filter AppConnectionLiveTests
final class AppConnectionLiveTests: XCTestCase {
    private struct NoStore: SessionTokenStore {
        func load() -> SessionTokens? { nil }
        func save(_ tokens: SessionTokens?) -> Bool { true }
    }

    /// A signed-in browser: an ephemeral URLSession keeps its cookies.
    private struct Browser {
        let server: URL
        let session = URLSession(configuration: .ephemeral)

        @discardableResult
        func call(_ method: String, _ path: String, _ body: [String: String] = [:]) async throws -> [String: Any] {
            var request = URLRequest(url: server.appendingPathComponent("api/v1/\(path)"))
            request.httpMethod = method
            request.setValue("application/json", forHTTPHeaderField: "Content-Type")
            if method != "GET" { request.httpBody = try JSONSerialization.data(withJSONObject: body) }
            let (data, response) = try await session.data(for: request)
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            guard (200..<300).contains(status) else {
                throw APIError.http(status: status, code: nil, detail: String(data: data, encoding: .utf8))
            }
            return (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] ?? [:]
        }
    }

    func testBothWaysOfConnectingAgainstARealServer() async throws {
        guard let text = ProcessInfo.processInfo.environment["GEOPULSE_LIVE_URL"], let server = URL(string: text) else {
            throw XCTSkip("set GEOPULSE_LIVE_URL to run")
        }
        let client = GeoPulseClient(serverURL: server, transport: URLSessionTransport(session: .shared), tokenStore: NoStore())
        let email = "ios-connect-live-\(Int(Date().timeIntervalSince1970))@example.com"
        try await client.register(email: email, password: "live-secret-1", fullName: "iOS Connect", timezone: nil, language: nil)
        let browser = Browser(server: server)
        try await browser.call("POST", "auth/sessions", ["email": email, "password": "live-secret-1"])

        // From a computer: scan, compare, allow.
        let created = try await browser.call("POST", "auth/app-connections")
        let id = try XCTUnwrap(created["id"] as? String)
        let code = try XCTUnwrap(created["code"] as? String)
        XCTAssertEqual(ConnectLink(text: "\(text)/connect-ios#\(code)")?.code, code, "the app takes the server's codes")
        let secret = ConnectionSecret()
        let claim = try await client.claimConnection(code: code, secret: secret)
        let shown = try await browser.call("GET", "auth/app-connections/\(id)")
        XCTAssertEqual(shown["confirmationNumber"] as? String, claim.confirmationNumber)
        let early = try await client.connectionSession(code: code, secret: secret)
        XCTAssertNil(early, "not allowed yet")
        try await browser.call("POST", "auth/app-connections/\(id)/approval")
        let scanned = try await client.connectionSession(code: code, secret: secret)
        XCTAssertEqual(scanned?.user.email, email)

        // In the phone's browser.
        let authorization = BrowserAuthorization()
        let page = try XCTUnwrap(URLComponents(url: authorization.page(on: server), resolvingAgainstBaseURL: false))
        let challenge = try XCTUnwrap(page.queryItems?.first { $0.name == "code_challenge" }?.value)
        let granted = try await browser.call("POST", "auth/app-connections/authorizations", ["codeChallenge": challenge])
        let browserCode = try XCTUnwrap(granted["code"] as? String)
        let session = try await client.connectionSession(code: browserCode, secret: authorization.secret)

        // What the app does next with either session.
        let tokens = try XCTUnwrap(session?.tokens)
        let upload = try await client.createIngestToken(name: "GeoPulse iPhone app (live test)", using: tokens)
        let owner = await client.tokenInfo(ingestToken: upload.secret, deviceId: "ios-live-test")
        XCTAssertEqual(owner?.userId, session?.user.id)
    }
}
