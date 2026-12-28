import XCTest

@testable import TrackerCore

final class AppConnectionTests: XCTestCase {
    private let code = "k3J9xQ2mP7_abc-DEF012345678901234"

    private func link(_ text: String) -> ConnectLink? { ConnectLink(text: text) }

    func testTheAppLinkCarriesTheServerAndTheCode() {
        XCTAssertEqual(
            link("geopulse://connect?server=https%3A%2F%2Fgeo.example.com%2Fgp&code=\(code)"),
            ConnectLink(server: URL(string: "https://geo.example.com/gp")!, code: code))
        XCTAssertEqual(
            link("geopulse://connect?server=http%3A%2F%2F192.168.1.5%3A5555"),
            ConnectLink(server: URL(string: "http://192.168.1.5:5555")!, code: nil))
    }

    func testTheScannedPageGivesTheSame() {
        XCTAssertEqual(
            link("https://geo.example.com/connect-ios#\(code)"),
            ConnectLink(server: URL(string: "https://geo.example.com")!, code: code))
        XCTAssertEqual(
            link(" http://192.168.1.5:5555/gp/connect-ios#\(code)\n"),
            ConnectLink(server: URL(string: "http://192.168.1.5:5555/gp")!, code: code))
    }

    func testOtherLinksAreRefused() {
        for text in [
            "", "hello", "https://geo.example.com", "https://geo.example.com/connect-ios", "https://geo.example.com/connect-ios#x",
            "https://geo.example.com/other#\(code)", "https://geo.example.com/connect-ios?a=1#\(code)",
            "https://geo.example.com@evil.example/connect-ios#\(code)", "ftp://geo.example.com/connect-ios#\(code)",
            "geopulse://connect", "geopulse://connect?server=", "geopulse://connect?server=geo.example.com",
            "geopulse://connect?server=javascript%3Aalert(1)", "geopulse://other?server=https%3A%2F%2Fgeo.example.com",
            "geopulse://connect?server=https%3A%2F%2Fa.example&server=https%3A%2F%2Fb.example",
            "geopulse://connect?server=https%3A%2F%2Fa.example&code=short",
            "geopulse://connect?server=https%3A%2F%2Fuser%3Apass%40a.example",
            "geopulse://connect?server=https%3A%2F%2Fa.example%3Fx%3D1",
            "geopulse://connect/callback?code=\(code)&state=x"
        ] {
            XCTAssertNil(link(text), text)
        }
    }

    /// The example of RFC 7636, appendix B.
    func testTheChallengeIsPKCE() {
        XCTAssertEqual(
            ConnectionSecret(verifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk").challenge,
            "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")
        XCTAssertEqual(ConnectionSecret().verifier.count, 43)
        XCTAssertNotEqual(ConnectionSecret().verifier, ConnectionSecret().verifier)
    }

    func testTheBrowserSignInTakesOnlyItsOwnAnswer() throws {
        let authorization = BrowserAuthorization(secret: ConnectionSecret(verifier: "v"), state: "mine")
        let page = try XCTUnwrap(
            URLComponents(url: authorization.page(on: URL(string: "https://geo.example.com/gp")!), resolvingAgainstBaseURL: false))
        XCTAssertEqual(page.path, "/gp/app/connect-ios/authorize")
        XCTAssertEqual(page.queryItems?.map(\.name), ["code_challenge", "state"])

        XCTAssertEqual(try authorization.code(from: URL(string: "geopulse://connect/callback?code=c1&state=mine")!), "c1")
        func failure(_ text: String) -> BrowserAuthorization.CallbackError? {
            do {
                _ = try authorization.code(from: URL(string: text)!)
                return nil
            } catch { return error as? BrowserAuthorization.CallbackError }
        }
        XCTAssertEqual(failure("geopulse://connect/callback?error=access_denied&state=mine"), .cancelled)
        XCTAssertEqual(failure("geopulse://connect/callback?code=c1&state=other"), .invalid)
        XCTAssertEqual(failure("geopulse://connect/callback?code=c1"), .invalid)
        XCTAssertEqual(failure("geopulse://connect?code=c1&state=mine"), .invalid)
    }

    func testClaimingAndWaitingForTheSession() async throws {
        let transport = ScriptedTransport()
        let client = GeoPulseClient(
            serverURL: URL(string: "https://geo.example.com")!, transport: transport, tokenStore: NoTokenStore())
        let secret = ConnectionSecret()

        transport.answer = HTTPResult(status: 200, body: Data(#"{"confirmationNumber":"482913","expiresAt":"2026-12-28T12:00:00Z"}"#.utf8))
        let claim = try await client.claimConnection(code: code, secret: secret)
        XCTAssertEqual(claim.groupedNumber, "482 913")
        XCTAssertEqual(transport.path, "/api/v1/auth/app-connections/claims")
        XCTAssertEqual(transport.sent, ["code": code, "codeChallenge": secret.challenge])

        transport.answer = HTTPResult(status: 202)
        let waiting = try await client.connectionSession(code: code, secret: secret)
        XCTAssertNil(waiting)

        transport.answer = HTTPResult(status: 200, body: Data(#"{"id":"u1","accessToken":"a","refreshToken":"r","expiresIn":60}"#.utf8))
        let session = try await client.connectionSession(code: code, secret: secret)
        XCTAssertEqual(session?.user.id, "u1")
        XCTAssertEqual(transport.sent, ["code": code, "codeVerifier": secret.verifier])

        transport.answer = HTTPResult(status: 403, body: Data(#"{"code":"APP_CONNECTION_DENIED","detail":"x"}"#.utf8))
        do {
            _ = try await client.connectionSession(code: code, secret: secret)
            XCTFail("a denied connection must throw")
        } catch {
            XCTAssertEqual(SignInMessages.text(for: error), "The connection was denied in GeoPulse.")
        }
    }
}

private struct NoTokenStore: SessionTokenStore {
    func load() -> SessionTokens? { nil }
    func save(_ tokens: SessionTokens?) -> Bool { true }
}

private final class ScriptedTransport: UploadTransport, @unchecked Sendable {
    var answer = HTTPResult(status: 500)
    private(set) var path: String?
    private(set) var sent: [String: String] = [:]

    func send(_ request: URLRequest) async throws -> HTTPResult {
        path = request.url?.path
        sent = (try? JSONSerialization.jsonObject(with: request.httpBody ?? Data())) as? [String: String] ?? [:]
        return answer
    }
}
