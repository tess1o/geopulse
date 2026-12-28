import Foundation
import TrackerCore

/// A session made for a connection from the web UI that the app doesn't use yet: `AccountModel.use` puts it to work,
/// `discard` ends it.
struct PendingConnection {
    let server: URL
    let session: MobileSession
    fileprivate let client: GeoPulseClient
}

/// Where this iPhone is connected now.
struct CurrentConnection: Equatable {
    var server: URL
    /// The signed-in account, or nil when only an API token sends locations.
    var email: String?
}

/// What a pending connection means for the one this iPhone has.
enum ConnectionChange: Equatable {
    /// The same server and account, and both the session and the upload token work: nothing to do.
    case none
    /// The first connection, or the same account signing in again.
    case connect
    /// Another server or account: only after the user agreed.
    case replace(CurrentConnection)
}

extension AccountModel {
    var currentConnection: CurrentConnection? {
        guard let server = environment.serverURL(), isSignedIn || environment.uploadToken() != nil else { return nil }
        return CurrentConnection(server: server, email: isSignedIn ? environment.accountEmail() : nil)
    }

    func claimConnection(server: URL, code: String, secret: ConnectionSecret) async throws -> ConnectionClaim {
        try await client(for: server).claimConnection(code: code, secret: secret)
    }

    /// Asks until the user decided in the web UI. A lost connection in between only delays the answer; the server ends
    /// the wait when the code expires.
    func waitForConnection(
        server: URL, code: String, secret: ConnectionSecret, every interval: Duration = .seconds(2)
    ) async throws -> PendingConnection {
        let client = client(for: server)
        while true {
            do {
                if let session = try await client.connectionSession(code: code, secret: secret) {
                    return PendingConnection(server: server, session: session, client: client)
                }
            } catch APIError.transport(_) {
                try Task.checkCancellation()
            }
            try await Task.sleep(for: interval)
        }
    }

    /// Signs in with the session of the phone's browser. `authenticate` shows the page (ASWebAuthenticationSession) and
    /// returns the callback.
    func authorizeInBrowser(server: URL, authenticate: (URL) async throws -> URL) async throws -> PendingConnection {
        let authorization = BrowserAuthorization()
        let code = try authorization.code(from: try await authenticate(authorization.page(on: server)))
        let client = client(for: server)
        guard let session = try await client.connectionSession(code: code, secret: authorization.secret) else {
            throw APIError.invalidResponse("the sign-in was not confirmed")
        }
        return PendingConnection(server: server, session: session, client: client)
    }

    func change(for pending: PendingConnection) async -> ConnectionChange {
        guard let current = currentConnection else { return .connect }
        let user = pending.session.user.id
        guard current.server == pending.server, let user else { return .replace(current) }
        if isSignedIn, environment.accountUserId() != user { return .replace(current) }
        if await canReuseUploadToken(server: pending.server, userId: user, client: pending.client) {
            return isSignedIn ? .none : .connect
        }
        // The token doesn't work or is someone else's. The same account just gets a new one.
        return environment.tokenOwner() == user ? .connect : .replace(current)
    }

    func use(_ pending: PendingConnection) async throws {
        try await complete(pending.session, server: pending.server, client: pending.client)
    }

    /// Ends a session that isn't needed. In a task of its own: a cancelled one couldn't send anything.
    func discard(_ pending: PendingConnection) async {
        await Task { await pending.client.endSession(pending.session.tokens) }.value
    }
}

/// Connecting from the web UI, step by step: `ConnectView` shows the step.
@MainActor
final class ConnectionFlow: ObservableObject {
    enum Step: Equatable {
        case review
        case working
        /// The user compares this number with the web UI's and allows the phone there.
        case confirming(number: String)
        case replacing(CurrentConnection, email: String?)
        case alreadyConnected(email: String?)
        case connected(email: String?)
        case failed(String)
    }

    let link: ConnectLink
    @Published private(set) var step: Step = .review
    private let account: AccountModel
    private let pollInterval: Duration
    private var pending: PendingConnection?
    private var task: Task<Void, Never>?
    /// The new connection is being put in place.
    private var finishing = false

    init(link: ConnectLink, account: AccountModel, pollInterval: Duration = .seconds(2)) {
        self.link = link
        self.account = account
        self.pollInterval = pollInterval
    }

    /// The connection the link would replace, as far as it's known before asking the server.
    var current: CurrentConnection? { account.currentConnection }

    /// Without a code the browser asks before anything happens, so a phone that isn't connected elsewhere needs no
    /// question of the app's own.
    var startsInBrowser: Bool {
        guard link.code == nil else { return false }
        guard let current else { return true }
        return current.server == link.server && current.email == nil
    }

    /// `authenticate`: shows the browser's consent page, for a link without a code.
    func connect(authenticate: @escaping (URL) async throws -> URL) {
        guard task == nil else { return }
        step = .working
        task = Task {
            do {
                let pending = try await session(authenticate)
                await decide(pending)
            } catch BrowserAuthorization.CallbackError.cancelled {
                step = .review
            } catch is CancellationError {
                // Closed.
            } catch {
                step = .failed(Self.message(for: error))
            }
            task = nil
        }
    }

    func replace() {
        guard case .replacing = step, let pending, task == nil else { return }
        self.pending = nil
        task = Task {
            await finish(pending)
            task = nil
        }
    }

    /// Closing: a session that waits for an answer ends, and the connection before stays.
    func close() {
        // A switch that already started runs to its end: it either replaces everything or changes nothing.
        guard !finishing else { return }
        task?.cancel()
        if let pending {
            self.pending = nil
            Task { await account.discard(pending) }
        }
    }

    private func session(_ authenticate: (URL) async throws -> URL) async throws -> PendingConnection {
        guard let code = link.code else {
            return try await account.authorizeInBrowser(server: link.server, authenticate: authenticate)
        }
        let secret = ConnectionSecret()
        let claim = try await account.claimConnection(server: link.server, code: code, secret: secret)
        try Task.checkCancellation()
        step = .confirming(number: claim.groupedNumber)
        return try await account.waitForConnection(server: link.server, code: code, secret: secret, every: pollInterval)
    }

    private func decide(_ pending: PendingConnection) async {
        step = .working
        let email = pending.session.user.email
        let change = await account.change(for: pending)
        guard !Task.isCancelled else { return await account.discard(pending) }
        switch change {
        case .none:
            await account.discard(pending)
            step = .alreadyConnected(email: email)
        case .connect:
            await finish(pending)
        case .replace(let current):
            self.pending = pending
            step = .replacing(current, email: email)
        }
    }

    private func finish(_ pending: PendingConnection) async {
        finishing = true
        step = .working
        defer { finishing = false }
        do {
            try await account.use(pending)
            step = .connected(email: pending.session.user.email)
        } catch {
            step = .failed(Self.message(for: error))
        }
    }

    private static func message(for error: Error) -> String {
        if error is BrowserAuthorization.CallbackError { return "The browser returned an unexpected answer. Try again." }
        return SignInMessages.text(for: error)
    }
}
