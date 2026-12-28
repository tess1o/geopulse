import TrackerCore
import XCTest

@testable import GeoPulse

/// Connecting from the web UI: what is asked, what changes, and what stays when it ends early.
@MainActor
final class ConnectionFlowTests: XCTestCase {
    private let claims = "/api/v1/auth/app-connections/claims"
    private let sessions = "/api/v1/auth/app-connections/sessions"
    private let code = "k3J9xQ2mP7_abc-DEF012345678901234"

    private func flow(_ account: TestAccount, code: String?) -> ConnectionFlow {
        ConnectionFlow(link: ConnectLink(server: TestAccount.server, code: code), account: account.model, pollInterval: .milliseconds(1))
    }

    /// The server allows the phone after it asked `polls` times.
    private func allow(_ account: TestAccount, as user: String, afterPolls polls: Int = 2) {
        account.allowSignIn(as: user)
        account.backend.on("GET", "/api/v1/users/me", json: TestAccount.profile(user))
        account.backend.on("POST", claims, json: ["confirmationNumber": "482913", "expiresAt": "2026-12-28T12:00:00Z"])
        let backend = account.backend
        let path = sessions
        let session: [String: any Sendable] = [
            "id": user, "accessToken": "\(user)-access", "refreshToken": "\(user)-refresh", "expiresIn": 1_800,
            "email": "\(user)@example.com"
        ]
        backend.on("POST", sessions) { _ in backend.count("POST", path) > polls ? json(session) : HTTPResult(status: 202) }
    }

    private func noBrowser(_ page: URL) async throws -> URL { throw URLError(.cancelled) }

    private func wait(_ flow: ConnectionFlow, until done: (ConnectionFlow.Step) -> Bool) async {
        for _ in 0..<2_000 where !done(flow.step) { try? await Task.sleep(for: .milliseconds(1)) }
        XCTAssertTrue(done(flow.step), "stuck at \(flow.step)")
    }

    private func endedSessions(_ account: TestAccount) -> [String?] {
        account.backend.requests.filter { $0.httpMethod == "DELETE" && $0.url?.path == "/api/v1/auth/sessions/current" }
            .map { $0.value(forHTTPHeaderField: "Authorization") }
    }

    private func newPhone() -> TestAccount {
        let account = TestAccount(signedInAs: nil)
        account.configuredServer = nil
        return account
    }

    func testAScannedCodeAsksShowsTheNumberAndConnects() async {
        let account = newPhone()
        allow(account, as: "user-b", afterPolls: 30)
        let flow = flow(account, code: code)
        XCTAssertEqual(flow.step, .review)
        XCTAssertFalse(flow.startsInBrowser)
        XCTAssertEqual(account.backend.requests.count, 0, "nothing is sent before Connect")

        flow.connect(authenticate: noBrowser)
        await wait(flow) { $0 == .confirming(number: "482 913") }
        await wait(flow) { $0 == .connected(email: "user-b@example.com") }

        XCTAssertTrue(account.model.isSignedIn)
        XCTAssertEqual(account.connections, ["user-b-upload"])
        let checkIn = account.backend.requests.last { $0.url?.path == "/api/v1/api-tokens/current" }
        XCTAssertEqual(checkIn?.value(forHTTPHeaderField: "X-Device-Id"), "ios-test", "the web UI finds the phone by it")
        XCTAssertEqual(checkIn?.value(forHTTPHeaderField: "Authorization"), "Bearer user-b-upload")
    }

    func testTheSameConnectionChangesNothing() async {
        let account = TestAccount()
        account.uploadToken = "upload"
        allow(account, as: "user-a")
        account.backend.on("GET", "/api/v1/api-tokens/current", json: ["id": "t", "userId": "user-a", "status": "ACTIVE"])
        let before = account.model.identity
        let flow = flow(account, code: code)

        flow.connect(authenticate: noBrowser)
        await wait(flow) { $0 == .alreadyConnected(email: "user-a@example.com") }

        XCTAssertEqual(account.model.identity, before)
        XCTAssertEqual(account.connections, [])
        XCTAssertEqual(endedSessions(account), ["Bearer user-a-access"], "the session made only to find out is ended")
    }

    func testAnotherAccountWaitsForSwitch() async {
        let account = TestAccount()
        allow(account, as: "user-b")
        let before = account.model.identity
        let flow = flow(account, code: code)
        let replacing = ConnectionFlow.Step.replacing(
            CurrentConnection(server: TestAccount.server, email: "user-a@example.com"), email: "user-b@example.com")

        flow.connect(authenticate: noBrowser)
        await wait(flow) { $0 == replacing }
        XCTAssertEqual(account.model.identity, before, "nothing changes before Switch")
        XCTAssertEqual(account.connections, [])

        flow.replace()
        await wait(flow) { $0 == .connected(email: "user-b@example.com") }

        XCTAssertEqual(account.userId, "user-b")
        XCTAssertEqual(account.connections, ["user-b-upload"])
        XCTAssertEqual(endedSessions(account), ["Bearer a-access"], "the replaced session ends on its server")
    }

    func testClosingInsteadOfSwitchingKeepsTheConnection() async {
        let account = TestAccount()
        allow(account, as: "user-b")
        let before = account.model.identity
        let flow = flow(account, code: code)
        flow.connect(authenticate: noBrowser)
        await wait(flow) { if case .replacing = $0 { true } else { false } }

        flow.close()
        for _ in 0..<500 where endedSessions(account).isEmpty { try? await Task.sleep(for: .milliseconds(1)) }

        XCTAssertEqual(endedSessions(account), ["Bearer user-b-access"])
        XCTAssertEqual(account.model.identity, before)
        XCTAssertEqual(account.store.load()?.accessToken, "a-access")
        XCTAssertEqual(account.connections, [])
    }

    func testAnUploadOnlyPhoneOfAnUnknownOwnerAsksBeforeReplacingItsToken() async {
        let account = TestAccount(signedInAs: nil)
        account.uploadToken = "pasted"
        allow(account, as: "user-b")
        let flow = flow(account, code: code)

        flow.connect(authenticate: noBrowser)

        await wait(flow) {
            $0 == .replacing(CurrentConnection(server: TestAccount.server, email: nil), email: "user-b@example.com")
        }
    }

    func testAUsedCodeSaysSo() async {
        let account = newPhone()
        account.backend.on("POST", claims, json: ["code": "APP_CONNECTION_INVALID", "detail": "x"], status: 410)
        let flow = flow(account, code: code)

        flow.connect(authenticate: noBrowser)

        await wait(flow) { $0 == .failed("This code was already used or has expired. Make a new QR code in GeoPulse.") }
    }

    func testWithoutACodeThePhonesBrowserSignsIn() async {
        let account = newPhone()
        allow(account, as: "user-b", afterPolls: 0)
        let flow = flow(account, code: nil)
        XCTAssertTrue(flow.startsInBrowser)

        flow.connect { page in
            let state = URLComponents(url: page, resolvingAgainstBaseURL: false)?.queryItems?.first { $0.name == "state" }?.value
            return URL(string: "geopulse://connect/callback?code=browser-code&state=\(state ?? "")")!
        }

        await wait(flow) { $0 == .connected(email: "user-b@example.com") }
        XCTAssertEqual(account.backend.count("POST", claims), 0)
    }

    func testClosingTheBrowserGoesBackToTheQuestion() async {
        let account = newPhone()
        let flow = flow(account, code: nil)

        flow.connect { _ in throw BrowserAuthorization.CallbackError.cancelled }

        await wait(flow) { $0 == .review }
        XCTAssertEqual(account.backend.requests.count, 0)
    }

    func testAPhoneConnectedElsewhereAsksBeforeOpeningTheBrowser() {
        let account = TestAccount()
        account.configuredServer = URL(string: "https://old.example.com")!
        account.uploadToken = "upload"

        XCTAssertFalse(flow(account, code: nil).startsInBrowser)
    }
}
