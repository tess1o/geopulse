import XCTest

@testable import TrackerCore

private final class MemoryStore: SessionTokenStore, @unchecked Sendable {
    private let lock = NSLock()
    private var tokens: SessionTokens?
    func load() -> SessionTokens? { lock.withLock { tokens } }
    @discardableResult
    func save(_ tokens: SessionTokens?) -> Bool {
        lock.withLock { self.tokens = tokens }
        return true
    }
}

/// Answers by path and keeps the last request of each.
private final class Transport: UploadTransport, @unchecked Sendable {
    private let lock = NSLock()
    private let routes: [String: (URLRequest) -> HTTPResult]
    private var requests: [String: URLRequest] = [:]

    init(_ routes: [String: (URLRequest) -> HTTPResult]) { self.routes = routes }

    func last(_ path: String) -> URLRequest? { lock.withLock { requests[path] } }

    func send(_ request: URLRequest) async throws -> HTTPResult {
        let path = request.url!.path
        let route = lock.withLock { () -> ((URLRequest) -> HTTPResult)? in
            requests[path] = request
            return routes[path]
        }
        return route?(request) ?? HTTPResult(status: 404)
    }
}

private func json(_ object: Any, status: Int = 200) -> HTTPResult {
    HTTPResult(status: status, body: try! JSONSerialization.data(withJSONObject: object))
}

private func body(_ request: URLRequest?) -> [String: Any] {
    (try? JSONSerialization.jsonObject(with: request?.httpBody ?? Data())) as? [String: Any] ?? [:]
}

final class SignInTests: XCTestCase {
    private let server = URL(string: "https://geo.example.com/gp")!
    private let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    private func client(_ transport: Transport, _ store: MemoryStore = MemoryStore()) -> GeoPulseClient {
        GeoPulseClient(serverURL: server, transport: transport, tokenStore: store, now: { self.t0 })
    }

    func testPasswordSignInReturnsASessionThatIsOnlyStoredWhenAdopted() async throws {
        let transport = Transport([
            "/gp/api/v1/auth/api-sessions": { _ in
                json(["id": "user-1", "email": "me@example.com", "accessToken": "a1", "refreshToken": "r1", "expiresIn": 1800])
            }
        ])
        let store = MemoryStore()
        let api = client(transport, store)

        let session = try await api.passwordSession(email: "me@example.com", password: "secret")

        let sent = body(transport.last("/gp/api/v1/auth/api-sessions"))
        XCTAssertEqual(sent["email"] as? String, "me@example.com")
        XCTAssertEqual(sent["password"] as? String, "secret")
        XCTAssertEqual(session.user.id, "user-1")
        XCTAssertEqual(session.tokens.expiresAt, t0.addingTimeInterval(1800))
        XCTAssertNil(store.load(), "nothing stored until the setup finished")
        let stored = await api.adopt(session.tokens)
        XCTAssertTrue(stored)
        XCTAssertEqual(store.load()?.accessToken, "a1")
    }

    func testWrongPasswordSaysSo() async {
        let transport = Transport([
            "/gp/api/v1/auth/api-sessions": { _ in
                json(["code": "INVALID_CREDENTIALS", "detail": "Invalid email or password"], status: 401)
            }
        ])
        do {
            _ = try await client(transport).passwordSession(email: "me@example.com", password: "nope")
            XCTFail("expected an error")
        } catch {
            XCTAssertEqual(error as? APIError, .http(status: 401, code: "INVALID_CREDENTIALS", detail: "Invalid email or password"))
            XCTAssertEqual(SignInMessages.text(for: error), "Wrong email or password.")
        }
    }

    func testSignInOptionsDecodeAndRejectAnotherSite() async throws {
        let transport = Transport([
            "/gp/api/v1/auth/sessions/current": { _ in
                json([
                    "passwordLoginEnabled": false, "oidcLoginEnabled": true, "passwordRegistrationEnabled": false,
                    "oidcRegistrationEnabled": true, "adminLoginBypassEnabled": true, "demoModeEnabled": false,
                    "demoPersonas": []
                ])
            }
        ])
        let options = try await client(transport).signInOptions()
        XCTAssertEqual(
            options,
            SignInOptions(
                passwordLoginEnabled: false, oidcLoginEnabled: true,
                oidcRegistrationEnabled: true, adminLoginBypassEnabled: true))
        XCTAssertTrue(options.showsPasswordForm, "administrators can still use a password")
        XCTAssertTrue(options.allowsRegistration, "a first provider sign-in creates the account")

        let other = Transport(["/gp/api/v1/auth/sessions/current": { _ in json(["status": "ok"]) }])
        do {
            _ = try await client(other).signInOptions()
            XCTFail("another site's JSON is not sign-in options")
        } catch {
            XCTAssertEqual(
                SignInMessages.text(for: error),
                "This address doesn't answer like a GeoPulse server. Check it, including any path prefix.")
        }
    }

    func testRegistrationIsOnlyOfferedWhenItLeadsSomewhere() {
        XCTAssertFalse(SignInOptions(oidcRegistrationEnabled: true).allowsRegistration, "providers are off")
        XCTAssertTrue(SignInOptions(passwordRegistrationEnabled: true).allowsRegistration)
        XCTAssertFalse(SignInOptions(passwordLoginEnabled: false).showsPasswordForm)
    }

    func testProviderSignInAsksForTheMobileHandOver() async throws {
        let transport = Transport([
            "/gp/api/v1/auth/oidc/login-authorizations/my idp": { _ in
                json(["authorizationUrl": "https://idp.example.com/authorize?state=s1", "state": "s1"])
            }
        ])
        let url = try await client(transport).oidcAuthorization(provider: "my idp")

        XCTAssertEqual(url, URL(string: "https://idp.example.com/authorize?state=s1"))
        let request = transport.last("/gp/api/v1/auth/oidc/login-authorizations/my idp")
        XCTAssertEqual(request?.httpMethod, "POST")
        XCTAssertTrue(request!.url!.absoluteString.hasPrefix("https://geo.example.com/gp/api/v1/auth/oidc/login-authorizations/my%20idp?"))
        XCTAssertEqual(
            URLComponents(url: request!.url!, resolvingAgainstBaseURL: false)?.queryItems,
            [URLQueryItem(name: "redirectUri", value: "/app/mobile")])
    }

    func testRegistrationSendsTheFormAndReportsAConflict() async throws {
        let transport = Transport([
            "/gp/api/v1/registrations": { request in
                body(request)["email"] as? String == "taken@example.com"
                    ? json(["code": "USER_REGISTRATION_CONFLICT", "detail": "User already exists"], status: 409)
                    : json(["id": "user-2"], status: 201)
            }
        ])
        let api = client(transport)

        try await api.register(
            email: "new@example.com", password: "secret1", fullName: "Jane", timezone: "Europe/Kyiv",
            language: nil)
        let sent = body(transport.last("/gp/api/v1/registrations"))
        XCTAssertEqual(sent["fullName"] as? String, "Jane")
        XCTAssertEqual(sent["timezone"] as? String, "Europe/Kyiv")
        XCTAssertNil(sent["language"], "the server picks its default")

        do {
            try await api.register(email: "taken@example.com", password: "secret1", fullName: "Jane", timezone: nil, language: "en")
            XCTFail("expected a conflict")
        } catch {
            XCTAssertEqual(SignInMessages.text(for: error), "An account with this email already exists. Sign in instead.")
        }
    }

    func testRegistrationFormChecksLikeTheWeb() {
        var form = RegistrationForm(email: " jane@example ", fullName: "J", password: "12345", confirmPassword: "1234")
        XCTAssertEqual(Set(form.problems.keys), [.email, .fullName, .password, .confirmPassword])

        form = RegistrationForm(email: " jane@example.com ", fullName: " Jane ", password: "123456", confirmPassword: "123456")
        XCTAssertEqual(form.problems, [:])
        XCTAssertEqual(form.trimmedEmail, "jane@example.com")
        XCTAssertEqual(form.trimmedName, "Jane")

        XCTAssertFalse(RegistrationForm.looksLikeEmail("a b@example.com"))
        XCTAssertFalse(RegistrationForm.looksLikeEmail("@example.com"))
        XCTAssertFalse(RegistrationForm.looksLikeEmail("a@b."))
    }

    func testANewAccountGetsThePhonesLanguageWhenGeoPulseHasIt() {
        XCTAssertEqual(AccountLanguage.code(preferred: ["uk-UA", "en-US"]), "uk")
        XCTAssertEqual(AccountLanguage.code(preferred: ["fr-FR", "de_DE"]), "de")
        XCTAssertEqual(AccountLanguage.code(preferred: ["zh-Hans-CN"]), "zh")
        XCTAssertNil(AccountLanguage.code(preferred: ["fr-FR"]))
    }
}
