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
            serverURL: { Self.server },
            sessionTokens: store,
            transport: backend,
            uploadToken: { nil },
            accountUserId: { [unowned self] in userId },
            rememberAccount: { [unowned self] id, _ in userId = id },
            setTokenOwner: { _ in },
            updateConnection: { [unowned self] _, token in
                connections.append(token)
                return true
            },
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
