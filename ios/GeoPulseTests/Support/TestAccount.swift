import Foundation
import TrackerCore

@testable import GeoPulse

/// An `AccountModel` on a fake server, with the outside world recorded.
@MainActor
final class TestAccount {
    nonisolated static let server = URL(string: "https://geo.example.com")!

    let backend = FakeServer()
    let store: MemoryTokenStore
    var userId: String?
    private(set) var displays: [DisplayContext] = []
    private(set) var connections: [String] = []
    /// Whether the last new connection took over the waiting points of the one before.
    private(set) var tookOverPoints: Bool?
    /// Whose account the tracker uploads to, and whether it was told to forget it.
    var tokenOwner: String?
    private(set) var forgotUploads = false
    var configuredServer: URL? = TestAccount.server
    var uploadToken: String?
    /// The Keychain refuses a new upload token.
    var refusesConnection = false
    lazy var model = AccountModel(environment: environment)

    /// Signed in as `userId` from a stored session, like a launch after an earlier sign-in.
    init(signedInAs userId: String? = "user-a") {
        self.userId = userId
        store = MemoryTokenStore(userId == nil ? nil : Self.tokens("a"))
    }

    nonisolated static func tokens(_ name: String) -> SessionTokens {
        SessionTokens(
            accessToken: "\(name)-access", refreshToken: "\(name)-refresh",
            expiresAt: Date().addingTimeInterval(3_600), serverURL: server)
    }

    private var environment: AccountEnvironment {
        AccountEnvironment(
            serverURL: { [unowned self] in configuredServer },
            sessionTokens: store,
            transport: backend,
            uploadToken: { [unowned self] in uploadToken },
            deviceId: { "ios-test" },
            accountUserId: { [unowned self] in userId },
            accountEmail: { [unowned self] in userId.map { "\($0)@example.com" } },
            rememberAccount: { [unowned self] id, _ in userId = id },
            tokenOwner: { [unowned self] in tokenOwner },
            setTokenOwner: { _ in },
            updateConnection: { [unowned self] _, token, sameAccount in
                guard !refusesConnection else { return false }
                connections.append(token)
                tookOverPoints = sameAccount
                return true
            },
            forgetUploads: { [unowned self] in forgotUploads = true },
            log: { _ in },
            applyDisplay: { [unowned self] in displays.append($0) })
    }

    /// The routes of a password sign-in as `user`, which gets an upload token of its own.
    func allowSignIn(as user: String) {
        backend.on(
            "POST", "/api/v1/auth/api-sessions",
            json: [
                "id": user, "accessToken": "\(user)-access", "refreshToken": "\(user)-refresh",
                "expiresIn": 1_800, "email": "\(user)@example.com"
            ])
        backend.on("POST", "/api/v1/api-tokens", json: ["token": "\(user)-upload", "apiToken": ["id": "\(user)-token"]])
        backend.on("DELETE", "/api/v1/auth/sessions/current", json: [:])
    }

    nonisolated static func profile(_ user: String, locationTime: Bool = false, miles: Bool = false) -> [String: Any] {
        [
            "userId": user, "email": "\(user)@example.com",
            "uiPreferences": ["timeDisplayMode": locationTime ? "location" : "profile", "distanceUnit": miles ? "MILES" : "KILOMETERS"]
        ]
    }
}
