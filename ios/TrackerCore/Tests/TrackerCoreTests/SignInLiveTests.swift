import XCTest

@testable import TrackerCore

/// Native sign-in and registration against a running GeoPulse with password registration on. Creates an account
/// (`ios-signin-live-…@example.com`) each run:
///
///   GEOPULSE_LIVE_URL=http://localhost:8080 swift test --filter SignInLiveTests
final class SignInLiveTests: XCTestCase {
    private final class Store: SessionTokenStore, @unchecked Sendable {
        private let lock = NSLock()
        private var tokens: SessionTokens?
        func load() -> SessionTokens? { lock.withLock { tokens } }
        @discardableResult
        func save(_ tokens: SessionTokens?) -> Bool {
            lock.withLock { self.tokens = tokens }
            return true
        }
    }

    func testRegisterSignInAndProviderStartAgainstARealServer() async throws {
        guard let text = ProcessInfo.processInfo.environment["GEOPULSE_LIVE_URL"], let server = URL(string: text) else {
            throw XCTSkip("set GEOPULSE_LIVE_URL to run")
        }
        let client = GeoPulseClient(serverURL: server, transport: URLSessionTransport(session: .shared), tokenStore: Store())

        let options = try await client.signInOptions()
        guard options.passwordRegistrationEnabled, options.passwordLoginEnabled else {
            throw XCTSkip("the server has password registration or sign-in off")
        }

        let email = "ios-signin-live-\(Int(Date().timeIntervalSince1970))@example.com"
        let form = RegistrationForm(
            email: email, fullName: "iOS Sign-In Test", password: "live-secret-1",
            confirmPassword: "live-secret-1")
        XCTAssertEqual(form.problems, [:])
        try await client.register(
            email: form.trimmedEmail, password: form.password, fullName: form.trimmedName,
            timezone: "Europe/Kyiv", language: AccountLanguage.code(preferred: ["uk-UA"]))

        do {
            try await client.register(email: email, password: "live-secret-1", fullName: "Again", timezone: nil, language: nil)
            XCTFail("the same email registered twice")
        } catch {
            XCTAssertEqual(SignInMessages.text(for: error), "An account with this email already exists. Sign in instead.")
        }

        do {
            _ = try await client.passwordSession(email: email, password: "wrong-password")
            XCTFail("a wrong password signed in")
        } catch {
            XCTAssertEqual(SignInMessages.text(for: error), "Wrong email or password.")
        }

        let session = try await client.passwordSession(email: email, password: "live-secret-1")
        XCTAssertEqual(session.user.email, email)
        XCTAssertNotNil(session.user.id)

        // What AccountModel does next: the upload token, then the session for everything else.
        let token = try await client.createIngestToken(name: "GeoPulse iPhone app (live test)", using: session.tokens)
        let info = await client.tokenInfo(ingestToken: token.secret, deviceId: "ios-live-test")
        XCTAssertEqual(info?.userId, session.user.id)
        let stored = await client.adopt(session.tokens)
        XCTAssertTrue(stored)
        let profile = try await client.me()
        XCTAssertEqual(profile.email, email)
        XCTAssertEqual(profile.timezone, "Europe/Kyiv")
        await client.revokeToken(id: token.id, using: session.tokens)
        await client.signOut()

        if options.oidcLoginEnabled, let provider = try await client.oidcProviders().first {
            let page = try await client.oidcAuthorization(provider: provider.name)
            let query = URLComponents(url: page, resolvingAgainstBaseURL: false)?.queryItems ?? []
            XCTAssertNotNil(query.first { $0.name == "state" }?.value, "the provider page carries GeoPulse's state")
            XCTAssertTrue(
                query.first { $0.name == "redirect_uri" }?.value?.hasSuffix("/oidc/callback") == true,
                "the provider returns to the web app, which hands over to /app/mobile")
        }
    }
}
