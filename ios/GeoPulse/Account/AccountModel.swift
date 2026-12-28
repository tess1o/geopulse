import Foundation
import TrackerCore

/// What the account reads and changes outside itself: the app's settings and Keychain, the tracker's upload
/// connection and the display context of every screen. `live` is the app's; the unit tests pass their own.
@MainActor
struct AccountEnvironment {
    var serverURL: () -> URL?
    var sessionTokens: SessionTokenStore
    var transport: UploadTransport
    /// The tracker's current upload token.
    var uploadToken: () -> String?
    var deviceId: () -> String
    var accountUserId: () -> String?
    var accountEmail: () -> String?
    var rememberAccount: (_ userId: String?, _ email: String?) -> Void
    var tokenOwner: () -> String?
    var setTokenOwner: (String?) -> Void
    /// Stores the server and upload token for the tracker; false when the Keychain refused it. `sameAccount`: the new
    /// token replaces one of the same user on the same server, so the points waiting for that one go with it.
    var updateConnection: (_ server: URL, _ token: String, _ sameAccount: Bool) -> Bool
    /// The account the tracker uploads to is gone: stops recording and removes its token and points.
    var forgetUploads: () -> Void
    var log: (String) -> Void
    var applyDisplay: (DisplayContext) -> Void

    static var live: AccountEnvironment {
        AccountEnvironment(
            serverURL: { AppConfig.serverURL },
            sessionTokens: AppConfig.sessionTokens,
            transport: URLSessionTransport(session: .shared),
            uploadToken: { AppConfig.token },
            deviceId: { AppConfig.deviceId },
            accountUserId: { AppConfig.accountUserId },
            accountEmail: { AppConfig.accountEmail },
            rememberAccount: { userId, email in
                AppConfig.accountUserId = userId
                AppConfig.accountEmail = email
            },
            tokenOwner: { AppConfig.tokenOwnerId },
            setTokenOwner: { AppConfig.tokenOwnerId = $0 },
            updateConnection: { TrackerController.shared.updateConnection(serverURL: $0, token: $1, sameAccount: $2) },
            forgetUploads: { TrackerController.shared.forgetDeletedAccount() },
            log: { TrackerController.shared.log($0) },
            applyDisplay: { Formatting.context = $0 })
    }
}

/// The signed-in GeoPulse account: the UI session used to read the timeline.
///
/// Signing in is native: email and password (`POST /api/v1/auth/api-sessions`), or a single sign-on provider's
/// page that ends on GeoPulse's `/app/mobile` hand-over. Registration creates the account, then signs in.
/// Afterwards the app makes sure it has an upload token (`gps:ingest` only) of the same user for the tracker.
/// The two are independent: when the session ends, the app asks to sign in again and tracking goes on.
///
/// `identity` names one session: server, user and a number that changes with every sign-in and sign-out. A request
/// keeps the identity it started under and drops its result when the identity changed meanwhile, so nothing of an
/// earlier session (another account's, or the same account's before signing in again) reaches the screens.
@MainActor
final class AccountModel: ObservableObject {
    static let shared = AccountModel(environment: .live)
    static let ingestTokenName = "GeoPulse iPhone app"

    @Published private(set) var isSignedIn = false
    @Published private(set) var profile: UserProfile?
    /// The current session (see the type's comment). Everything loaded for another identity goes.
    @Published private(set) var identity: String?

    let environment: AccountEnvironment
    private var activeClient: GeoPulseClient?
    private var sessionNumber = 0

    init(environment: AccountEnvironment) {
        self.environment = environment
        // Known at once from the stored session, so the first screen doesn't flash "signed out".
        reloadFromStore()
    }

    /// Picks up a stored session this model doesn't know yet: one stored after launch, or one that was
    /// unreadable at launch (before the first unlock). Never signs out.
    func reloadFromStore() {
        guard !isSignedIn, let server = environment.serverURL(), let tokens = environment.sessionTokens.load(),
            tokens.serverURL == nil || tokens.serverURL == server
        else { return }
        startSession(server: server, userId: environment.accountUserId())
    }

    /// The one client of the configured server. One client per server, so every request shares its
    /// single-flight refresh (two clients could refresh the same token, and the server signs out on reuse).
    var client: GeoPulseClient? {
        guard let server = environment.serverURL() else { return nil }
        if activeClient?.serverURL != server {
            activeClient = makeClient(server)
        }
        return activeClient
    }

    /// True while `identity` is still the session a request started under.
    func isCurrent(_ identity: String?) -> Bool {
        identity != nil && identity == self.identity
    }

    /// Runs `work` with the current session's client and returns its result, or nil when the session changed
    /// meanwhile (the result belongs to a session that is gone). Errors of the current session are passed to `handle`
    /// and thrown; an ended session's errors are dropped like its results.
    func request<Result>(_ work: (GeoPulseClient) async throws -> Result) async throws -> Result? {
        guard let session = identity, let client else { throw APIError.signedOut }
        do {
            let result = try await work(client)
            return isCurrent(session) ? result : nil
        } catch {
            guard isCurrent(session) else { return nil }
            handle(error, session: session)
            throw error
        }
    }

    /// What the server's sign-in page offers, and its single sign-on providers when it has them on.
    func signInOptions(server: URL) async throws -> SignInServer {
        let client = client(for: server)
        let options = try await client.signInOptions()
        let providers = options.oidcLoginEnabled ? ((try? await client.oidcProviders()) ?? []) : []
        return SignInServer(url: server, options: options, providers: providers)
    }

    /// Signs in with email and password.
    func signIn(server: URL, email: String, password: String) async throws {
        let client = client(for: server)
        try await complete(try await client.passwordSession(email: email, password: password), server: server, client: client)
    }

    /// Signs in with a single sign-on provider. `authenticate` shows the provider's page (ASWebAuthenticationSession)
    /// and returns the callback URL: after the provider, GeoPulse's `/app/mobile` hands a one-time code to the app.
    func signIn(server: URL, provider: String, authenticate: (URL, String) async throws -> URL) async throws {
        let client = client(for: server)
        let page = try await client.oidcAuthorization(provider: provider)
        let callback = try await authenticate(page, AppConfig.signInCallbackScheme)
        guard
            let code = URLComponents(url: callback, resolvingAgainstBaseURL: false)?
                .queryItems?.first(where: { $0.name == "code" })?.value, !code.isEmpty
        else {
            throw APIError.invalidResponse("the sign-in returned no code")
        }
        try await complete(try await client.exchangeMobileCode(code), server: server, client: client)
    }

    enum RegistrationOutcome {
        case signedIn
        /// The account exists, but signing in right after failed: the user signs in with it.
        case createdSignInFailed(Error)
    }

    /// Creates the account, then signs in with it.
    func register(server: URL, form: RegistrationForm) async throws -> RegistrationOutcome {
        let client = client(for: server)
        try await client.register(
            email: form.trimmedEmail, password: form.password, fullName: form.trimmedName,
            timezone: TimeZone.current.identifier,
            language: AccountLanguage.code(preferred: Locale.preferredLanguages))
        environment.log("Created the GeoPulse account \(form.trimmedEmail)")
        do {
            try await signIn(server: server, email: form.trimmedEmail, password: form.password)
            return .signedIn
        } catch {
            return .createdSignInFailed(error)
        }
    }

    /// The configured server's client, or a new one for another server (not kept until a sign-in succeeds).
    func client(for server: URL) -> GeoPulseClient {
        environment.serverURL() == server ? (self.client ?? makeClient(server)) : makeClient(server)
    }

    /// Settles the upload token, then makes the session the app's. Nothing is stored until the upload token is
    /// settled, so a failed setup leaves the old state.
    func complete(_ session: MobileSession, server: URL, client: GeoPulseClient) async throws {
        let reuseToken = await canReuseUploadToken(server: server, userId: session.user.id, client: client)
        var created: CreatedToken?
        if !reuseToken {
            do {
                created = try await client.createIngestToken(name: Self.ingestTokenName, using: session.tokens)
            } catch {
                await client.endSession(session.tokens)
                throw error
            }
        }

        // The server gave everything there is to get. From here the new connection replaces the old one as a whole, or
        // (the Keychain refused something) the old one stays as it was.
        let previous = self.client
        let replaced = await previous?.release()
        guard await client.adopt(session.tokens) else {
            await undo(session, created, of: client, backTo: previous, replaced)
            throw APIError.invalidResponse("the Keychain refused to store the session")
        }
        if let created {
            let sameAccount = environment.serverURL() == server && environment.tokenOwner() == session.user.id
            guard environment.updateConnection(server, created.secret, sameAccount) else {
                await undo(session, created, of: client, backTo: previous, replaced)
                throw APIError.invalidResponse("the Keychain refused to store the upload token")
            }
            environment.setTokenOwner(session.user.id)
            // Tells the server which phone uses the new token, so the web UI shows it as connected right away.
            _ = await client.tokenInfo(ingestToken: created.secret, deviceId: environment.deviceId())
            environment.log("Signed in; created the upload token \"\(Self.ingestTokenName)\"")
        } else {
            environment.log("Signed in; keeping the existing upload token")
        }

        activeClient = client
        environment.rememberAccount(session.user.id, session.user.email)
        startSession(server: server, userId: session.user.id)
        // Signed in over a session (another account, or another server): that one ends on its server.
        if let previous, let replaced { await previous.endSession(replaced) }
        await loadProfile()
    }

    /// Takes back a sign-in the Keychain refused: the session before it (if any) is the active one again, and the new
    /// session and token end on their server.
    private func undo(
        _ session: MobileSession, _ created: CreatedToken?, of client: GeoPulseClient, backTo previous: GeoPulseClient?,
        _ replaced: SessionTokens?
    ) async {
        _ = await client.release()
        if let previous, let replaced {
            _ = await previous.adopt(replaced)
        } else {
            environment.sessionTokens.save(nil)
        }
        if let created { await client.revokeToken(id: created.id, using: session.tokens) }
        await client.endSession(session.tokens)
        environment.log("Signed in, but the Keychain refused to store it; nothing changed")
    }

    /// The current upload token is kept only if it is for this server, still active, and owned by the
    /// user who just signed in (another account on the same server must not receive this phone's track).
    func canReuseUploadToken(server: URL, userId: String?, client: GeoPulseClient) async -> Bool {
        guard environment.serverURL() == server, let token = environment.uploadToken(), let userId else { return false }
        guard let info = await client.tokenInfo(ingestToken: token, deviceId: environment.deviceId()), info.isActive else { return false }
        if info.userId == userId {
            environment.setTokenOwner(userId)
            return true
        }
        return false
    }

    func signOut() async {
        let client = activeClient
        endSession()
        await client?.signOut()
        environment.log("Signed out of the timeline; tracking continues with the upload token")
    }

    /// Deletes the signed-in account on the server, then forgets it here. The tracker stops too when it uploads to that
    /// account; with another account's token it goes on.
    func deleteAccount(_ deletion: AccountDeletion) async throws {
        guard let client, let session = identity else { throw APIError.signedOut }
        let userId = environment.accountUserId()
        do {
            try await client.deleteAccount(deletion)
        } catch {
            handle(error, session: session)
            throw error
        }
        if let owner = environment.tokenOwner(), owner == userId { environment.forgetUploads() }
        environment.rememberAccount(nil, nil)
        if isCurrent(session) { endSession() }
        await client.signOut()
        environment.log("Deleted the GeoPulse account")
    }

    /// The server changed without a sign-in (token setup): the session belongs to the old server.
    func serverChanged() async {
        await signOut()
        activeClient = nil
    }

    /// Loads the profile and the display context with it. Both are published together, and only while the session
    /// that asked is still the current one.
    func loadProfile() async {
        guard let client, let session = identity else { return }
        do {
            let loaded = try await client.me()
            // Units, clock and dates follow the GeoPulse profile, not the phone's region.
            let preferences = DisplayPreferences(profile: loaded)
            let homeCountry = preferences.locationTime ? try? await client.homeCountry() : nil
            guard isCurrent(session) else { return }
            environment.applyDisplay(DisplayContext(preferences: preferences, homeCountry: homeCountry))
            profile = loaded
        } catch {
            handle(error, session: session)
        }
    }

    /// Call with any API error of the current session: a lost session flips the UI to "sign in again".
    func handle(_ error: Error) {
        handle(error, session: identity)
    }

    /// Call with an API error and the identity the request ran under. Only the client can say whether the session
    /// is really gone: a refusal that reaches the app after a newer session was adopted leaves that one signed in.
    func handle(_ error: Error, session: String?) {
        guard (error as? APIError) == .signedOut, isCurrent(session) else { return }
        let client = activeClient
        Task {
            if let client, await client.isSignedIn { return }
            guard isCurrent(session) else { return }
            endSession()
        }
    }

    private func startSession(server: URL, userId: String?) {
        sessionNumber += 1
        profile = nil
        isSignedIn = true
        identity = "\(server.absoluteString)|\(userId ?? "?")|\(sessionNumber)"
    }

    private func endSession() {
        sessionNumber += 1
        isSignedIn = false
        profile = nil
        identity = nil
    }

    private func makeClient(_ server: URL) -> GeoPulseClient {
        GeoPulseClient(serverURL: server, transport: environment.transport, tokenStore: environment.sessionTokens)
    }
}
