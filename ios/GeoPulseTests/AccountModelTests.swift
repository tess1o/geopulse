import TrackerCore
import XCTest

@testable import GeoPulse

/// Results of a session that ended never reach the screens, and only the client decides that a session is gone.
@MainActor
final class AccountModelTests: XCTestCase {
    func testAProfileThatArrivesAfterSignOutIsDropped() async throws {
        let account = TestAccount()
        let homeCountry = Gate()
        account.backend.on("GET", "/api/v1/users/me", json: TestAccount.profile("user-a", locationTime: true, miles: true))
        account.backend.on("GET", "/api/v1/location-timezones/status") { _ in
            await homeCountry.pass()
            return json(["profileCountryCode": "UA"])
        }
        account.backend.on("DELETE", "/api/v1/auth/sessions/current", json: [:])
        let model = account.model
        XCTAssertTrue(model.isSignedIn)

        let loading = Task { await model.loadProfile() }
        await homeCountry.reached()
        await model.signOut()
        homeCountry.open()
        await loading.value

        XCTAssertNil(model.profile, "the signed-out account's profile came back")
        XCTAssertEqual(account.displays, [], "the signed-out account's units and home country were applied")
    }

    func testAnEarlierSessionsProfileNeverReachesTheSameAccountSignedInAgain() async throws {
        let account = TestAccount()
        let profile = Gate()
        account.backend.on("GET", "/api/v1/users/me") { _ in
            await profile.pass()
            return json(TestAccount.profile("user-a", miles: true))
        }
        account.backend.on("DELETE", "/api/v1/auth/sessions/current", json: [:])
        let model = account.model
        let first = model.identity

        let loading = Task { await model.loadProfile() }
        await profile.reached()
        await model.signOut()
        account.store.save(TestAccount.tokens("a2"))
        model.reloadFromStore()
        XCTAssertTrue(model.isSignedIn)
        XCTAssertNotEqual(model.identity, first, "signing in again must start a new session")
        profile.open()
        await loading.value

        XCTAssertNil(model.profile, "the profile of the session before signing out reached the new one")
        XCTAssertEqual(account.displays, [])
    }

    func testARefusalOfAReplacedSessionKeepsTheNewSessionSignedIn() async throws {
        let account = TestAccount()
        account.allowSignIn(as: "user-b")
        account.backend.on("GET", "/api/v1/users/me", json: TestAccount.profile("user-b"))
        let model = account.model
        let first = model.identity

        try await model.signIn(server: TestAccount.server, email: "user-b@example.com", password: "secret")
        XCTAssertTrue(model.isSignedIn)
        XCTAssertEqual(model.profile?.userId, "user-b")

        // A request of user A's session was refused after B signed in.
        model.handle(APIError.signedOut, session: first)
        await settle()
        XCTAssertTrue(model.isSignedIn, "a late refusal of the replaced session signed the new one out")

        // A caller that doesn't know its session: the client still has B's session, so nothing ended.
        model.handle(APIError.signedOut)
        await settle()
        XCTAssertTrue(model.isSignedIn, "the client still has a session, but the account signed out")
        XCTAssertEqual(model.profile?.userId, "user-b")
    }

    func testALostSessionSignsOut() async throws {
        let account = TestAccount()
        account.backend.on("GET", "/api/v1/users/me") { _ in HTTPResult(status: 401) }
        account.backend.on("POST", "/api/v1/auth/api-sessions/current/refresh") { _ in HTTPResult(status: 401) }
        let model = account.model

        await model.loadProfile()
        await settle()

        XCTAssertFalse(model.isSignedIn)
        XCTAssertNil(model.identity)
    }

    func testAProfilePublishesItsDisplayContextOnce() async throws {
        let account = TestAccount()
        account.backend.on("GET", "/api/v1/users/me", json: TestAccount.profile("user-a", locationTime: true, miles: true))
        account.backend.on("GET", "/api/v1/location-timezones/status", json: ["profileCountryCode": "UA"])
        let model = account.model

        await model.loadProfile()

        XCTAssertEqual(model.profile?.userId, "user-a")
        XCTAssertEqual(account.displays.count, 1)
        XCTAssertEqual(account.displays.first?.homeCountry, "UA")
        XCTAssertEqual(account.displays.first?.preferences.miles, true)
    }

    func testASessionTheKeychainRefusesIsNotKeptAndTrackingKeepsItsToken() async throws {
        let account = TestAccount(signedInAs: nil)
        account.allowSignIn(as: "user-b")
        account.store.refusesSaves = true
        let model = account.model

        do {
            try await model.signIn(server: TestAccount.server, email: "user-b@example.com", password: "secret")
            XCTFail("signing in reported success with a session that is gone at the next launch")
        } catch {
            XCTAssertEqual(error as? APIError, .invalidResponse("the Keychain refused to store the session"))
        }

        XCTAssertFalse(model.isSignedIn)
        XCTAssertNil(model.identity)
        XCTAssertEqual(account.connections, ["user-b-upload"], "tracking uploads with the new account's token")
    }
}
