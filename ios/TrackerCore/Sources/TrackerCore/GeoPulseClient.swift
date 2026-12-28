import Foundation

/// The UI session's tokens (`POST /api/v1/auth/mobile-sessions`). Used for reading data only: the
/// tracker uploads with its own API token, so losing this session never stops tracking.
public struct SessionTokens: Codable, Equatable, Sendable {
    public var accessToken: String
    public var refreshToken: String
    public var expiresAt: Date
    /// The server the session belongs to. A client for another server never uses it.
    public var serverURL: URL?

    public init(accessToken: String, refreshToken: String, expiresAt: Date, serverURL: URL? = nil) {
        self.accessToken = accessToken
        self.refreshToken = refreshToken
        self.expiresAt = expiresAt
        self.serverURL = serverURL
    }
}

public protocol SessionTokenStore: Sendable {
    func load() -> SessionTokens?
    /// Returns false when the tokens could not be stored.
    @discardableResult
    func save(_ tokens: SessionTokens?) -> Bool
}

/// A session from the mobile sign-in that is not stored yet (see `GeoPulseClient.adopt`).
public struct MobileSession: Equatable, Sendable {
    public var user: SignedInUser
    public var tokens: SessionTokens
}

/// A created API token: its id (to revoke it) and its secret (shown once).
public struct CreatedToken: Equatable, Sendable {
    public var id: String
    public var secret: String
}

/// `GET /api/v1/api-tokens/current`, asked with the token itself.
public struct APITokenInfo: Decodable, Equatable, Sendable {
    public var id: String
    public var userId: String?
    public var status: String?

    public var isActive: Bool { status?.uppercased() == "ACTIVE" }
}

public enum APIError: Error, Equatable, LocalizedError {
    /// No session, or the server ended it: sign in again.
    case signedOut
    /// `detail`: the server's own sentence for it (a problem's `detail`, or its first violation), when it sent one.
    case http(status: Int, code: String?, detail: String? = nil)
    case invalidResponse(String)
    case transport(String)

    public var errorDescription: String? {
        switch self {
        case .signedOut: return "Signed out. Sign in again to see your timeline."
        case let .http(status, code, detail):
            if let detail, !detail.isEmpty { return detail }
            return "HTTP \(status)" + (code.map { " (\($0))" } ?? "")
        case .invalidResponse(let detail): return "Unexpected answer from the server: \(detail)"
        case .transport(let detail): return detail
        }
    }
}

// MARK: - Models (only the fields the app uses)

public struct SignedInUser: Decodable, Equatable, Sendable {
    public var id: String?
    public var email: String?
    public var fullName: String?
    public var timezone: String?
}

// MARK: - Client

/// Talks to the GeoPulse REST API with the UI session.
///
/// Access tokens are refreshed shortly before they expire, and once more after a 401. Only one refresh
/// runs at a time: the server rotates refresh tokens and treats a reused one as theft, so two parallel
/// refreshes would sign the session out. Use one client per server for the whole app. A refused refresh
/// clears the session (`APIError.signedOut`). Every change of session (adopt, sign-out) bumps a
/// generation, and results of requests from an older generation are never written back.
public actor GeoPulseClient {
    public nonisolated let serverURL: URL
    private let transport: UploadTransport
    private let tokenStore: SessionTokenStore
    private let now: @Sendable () -> Date
    private var refreshing: Task<SessionTokens, Error>?
    private var generation = 0
    /// The newest tokens, also when the Keychain refused to store them (they still work in this process).
    private var current: SessionTokens?
    private var loaded = false

    public init(
        serverURL: URL, transport: UploadTransport, tokenStore: SessionTokenStore,
        now: @escaping @Sendable () -> Date = { Date() }
    ) {
        self.serverURL = serverURL
        self.transport = transport
        self.tokenStore = tokenStore
        self.now = now
    }

    public var isSignedIn: Bool { tokens() != nil }

    /// Exchanges the one-time code from the `/app/mobile` sign-in page for a session, without storing it:
    /// call `adopt` once the rest of the setup succeeded.
    public func exchangeMobileCode(_ code: String) async throws -> MobileSession {
        var request = jsonRequest("api/v1/auth/mobile-sessions", method: "POST")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["sessionCode": code])
        return try await session(from: request)
    }

    /// Signs in with email and password (`POST /api/v1/auth/api-sessions`), without storing the session:
    /// call `adopt` once the rest of the setup succeeded.
    public func passwordSession(email: String, password: String) async throws -> MobileSession {
        var request = jsonRequest("api/v1/auth/api-sessions", method: "POST")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["email": email, "password": password])
        return try await session(from: request)
    }

    /// What the server's sign-in page offers. Needs no session; also tells a GeoPulse server from another site.
    public func signInOptions() async throws -> SignInOptions {
        let result = try await send(jsonRequest("api/v1/auth/sessions/current", method: "GET"))
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        return try Self.decode(result.body)
    }

    /// Starts a sign-in with a provider: the provider's page to open. After it, GeoPulse's web app finishes the
    /// sign-in and opens `returnPath` (`app/mobile`, which hands a one-time code to the app's callback scheme).
    public func oidcAuthorization(provider: String, returnPath: String = "/app/mobile") async throws -> URL {
        var request = jsonRequest("api/v1/auth/oidc/login-authorizations/\(Self.segment(provider))", method: "POST")
        if var components = URLComponents(url: request.url!, resolvingAgainstBaseURL: false) {
            components.queryItems = [URLQueryItem(name: "redirectUri", value: returnPath)]
            request.url = components.url
        }
        request.httpBody = Data("{}".utf8)
        let result = try await send(request)
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        struct Authorization: Decodable { var authorizationUrl: String? }
        let authorization: Authorization = try Self.decode(result.body)
        guard let text = authorization.authorizationUrl, let url = URL(string: text), url.scheme?.hasPrefix("http") == true else {
            throw APIError.invalidResponse("the server returned no sign-in page for \(provider)")
        }
        return url
    }

    /// Creates an account with email and password (`POST /api/v1/registrations`). Signs nothing in.
    public func register(email: String, password: String, fullName: String, timezone: String?, language: String?) async throws {
        var body: [String: Any] = ["email": email, "password": password, "fullName": fullName]
        if let timezone { body["timezone"] = timezone }
        if let language { body["language"] = language }
        var request = jsonRequest("api/v1/registrations", method: "POST")
        request.httpBody = try JSONSerialization.data(withJSONObject: body)
        let result = try await send(request)
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
    }

    /// A session answer (code exchange or password sign-in): the user and the token pair.
    private func session(from request: URLRequest) async throws -> MobileSession {
        try session(from: try await send(request))
    }

    func session(from result: HTTPResult) throws -> MobileSession {
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }

        struct Exchange: Decodable {
            var id: String?
            var accessToken: String
            var refreshToken: String
            var expiresIn: Double?
            var email: String?
            var fullName: String?
            var timezone: String?
        }
        let exchange: Exchange = try Self.decode(result.body)
        return MobileSession(
            user: SignedInUser(id: exchange.id, email: exchange.email, fullName: exchange.fullName, timezone: exchange.timezone),
            tokens: SessionTokens(
                accessToken: exchange.accessToken, refreshToken: exchange.refreshToken,
                expiresAt: expiry(exchange.expiresIn), serverURL: serverURL))
    }

    /// Makes the session the active one and stores it. Returns false when the store refused it: the session then
    /// works in this process only, so the caller decides (sign-in signs it out again rather than lose it at launch).
    public func adopt(_ tokens: SessionTokens) -> Bool {
        generation += 1
        refreshing = nil
        var bound = tokens
        bound.serverURL = serverURL
        current = bound
        loaded = true
        return tokenStore.save(bound)
    }

    /// Lets go of the session without ending it and returns it: requests still running can't bring it back. For
    /// replacing it with another one; `adopt` takes it back when that fails.
    public func release() -> SessionTokens? {
        let released = tokens()
        generation += 1
        current = nil
        loaded = true
        refreshing = nil
        return released
    }

    /// Ends a session that isn't the active one: one that was issued but not needed, or one that was replaced.
    public func endSession(_ session: SessionTokens) async {
        _ = try? await send(
            request("api/v1/auth/sessions/current", method: "DELETE", query: [], body: nil, token: session.accessToken))
    }

    /// Creates a personal API token that can only send points, for the tracker, with a session that is
    /// not adopted yet.
    public func createIngestToken(name: String, using session: SessionTokens) async throws -> CreatedToken {
        let body = try JSONSerialization.data(withJSONObject: ["name": name, "scopes": ["gps:ingest"]])
        let result = try await send(
            request(
                "api/v1/api-tokens", method: "POST", query: [], body: body,
                token: session.accessToken))
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        struct Created: Decodable {
            struct Token: Decodable { var id: String }
            var token: String
            var apiToken: Token
        }
        let created: Created = try Self.decode(result.body)
        return CreatedToken(id: created.apiToken.id, secret: created.token)
    }

    /// Best effort: revokes a token this app created but could not keep.
    public func revokeToken(id: String, using session: SessionTokens) async {
        _ = try? await send(
            request(
                "api/v1/api-tokens/\(id)", method: "DELETE", query: [], body: nil,
                token: session.accessToken))
    }

    /// Who owns an upload token and whether it still works. Nil when the server refuses the token. The server notes
    /// `deviceId` as the phone that uses the token.
    public func tokenInfo(ingestToken: String, deviceId: String) async -> APITokenInfo? {
        var request = request(
            "api/v1/api-tokens/current", method: "GET", query: [], body: nil,
            token: ingestToken)
        request.setValue(deviceId, forHTTPHeaderField: "X-Device-Id")
        guard
            let result = try? await send(request),
            (200..<300).contains(result.status)
        else { return nil }
        return try? Self.decode(result.body)
    }

    static func encode<T: Encodable>(_ value: T) throws -> Data {
        let encoder = JSONEncoder()
        encoder.dateEncodingStrategy = .iso8601
        return try encoder.encode(value)
    }

    static func instant(_ date: Date) -> String {
        date.formatted(Date.ISO8601FormatStyle(includingFractionalSeconds: false))
    }

    static func addPeriod(_ body: inout [String: Any], _ from: Date?, _ until: Date?) {
        if let from { body["validFrom"] = instant(from) }
        if let until { body["validUntil"] = instant(until) }
    }

    /// Forgets the session first (so nothing in flight can bring it back), then ends it on the server.
    public func signOut() async {
        let tokens = self.tokens()
        generation += 1
        current = nil
        loaded = true
        refreshing = nil
        tokenStore.save(nil)
        if let tokens { await endSession(tokens) }
    }

    // MARK: - Plumbing

    /// The active session of this server: the in-memory copy, else the stored one if it belongs here. An empty read
    /// is not kept: before the first unlock the Keychain reads as empty, and the session shows up once it opens.
    /// `loaded` turns true with a session read, adopted or ended here.
    private func tokens() -> SessionTokens? {
        if !loaded, let stored = tokenStore.load(), stored.serverURL == nil || stored.serverURL == serverURL {
            loaded = true
            current = stored
        }
        return current
    }

    func authorizedJSON<T: Decodable>(
        _ path: String, method: String = "GET",
        query: [URLQueryItem] = [], body: Data? = nil
    ) async throws -> T {
        let result = try await authorized(path, method: method, query: query, body: body)
        return try Self.decode(result.body)
    }

    func authorized(
        _ path: String, method: String, query: [URLQueryItem], body: Data?,
        accept: String = "application/json", contentType: String = "application/json"
    ) async throws -> HTTPResult {
        let result = try await authorizedResult(
            path, method: method, query: query, body: body, accept: accept,
            contentType: contentType)
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        return result
    }

    /// Like `authorized`, but any answer other than a lost session comes back as it is (to read a refusal's details).
    func authorizedResult(
        _ path: String, method: String, query: [URLQueryItem], body: Data?,
        accept: String = "application/json", contentType: String = "application/json"
    ) async throws -> HTTPResult {
        try await withSession(status: \.status) { token in
            try await send(
                request(
                    path, method: method, query: query, body: body, token: token, accept: accept,
                    contentType: contentType))
        }
    }

    /// A GET whose answer goes to a temporary file (see `DownloadedFile`), with the session handled like any request.
    /// `refreshWithin`: a long download refreshes a session that ends sooner than that first.
    func authorizedDownload(_ path: String, accept: String, refreshWithin: TimeInterval = 300) async throws -> DownloadedFile {
        try await withSession(
            refreshWithin: refreshWithin, status: \.status,
            discard: { try? FileManager.default.removeItem(at: $0.file) },
            { token in
                var request = request(path, method: "GET", query: [], body: nil, token: token, accept: accept)
                request.setValue(nil, forHTTPHeaderField: "Content-Type")
                return try await transport.download(request)
            })
    }

    /// Runs `attempt` with the session's access token: refreshed first when it ends within `refreshWithin`, and once
    /// more after a 401 (expired early, e.g. the server restarted with new keys). A second 401 ends the session it
    /// used. `discard` frees an answer that is dropped for the retry.
    private func withSession<Answer>(
        refreshWithin: TimeInterval = 60, status: (Answer) -> Int,
        discard: (Answer) -> Void = { _ in },
        _ attempt: (String) async throws -> Answer
    ) async throws -> Answer {
        guard var tokens = tokens() else { throw APIError.signedOut }
        if tokens.expiresAt.timeIntervalSince(now()) < refreshWithin {
            tokens = try await refresh(using: tokens)
        }
        var answer = try await transportErrors { try await attempt(tokens.accessToken) }
        if status(answer) == 401 {
            discard(answer)
            tokens = try await refresh(using: tokens)
            answer = try await transportErrors { try await attempt(tokens.accessToken) }
        }
        if status(answer) == 401 {
            discard(answer)
            // Only clear the session this request used; a newer one stays.
            if self.tokens()?.refreshToken == tokens.refreshToken { clearSession() }
            throw APIError.signedOut
        }
        return answer
    }

    private func transportErrors<T>(_ operation: () async throws -> T) async throws -> T {
        do {
            return try await operation()
        } catch let error as APIError {
            throw error
        } catch {
            throw APIError.transport(error.localizedDescription)
        }
    }

    /// Single-flight refresh. `stale` is the token pair the caller saw; if it was rotated meanwhile, the
    /// newer pair is used instead of refreshing twice.
    private func refresh(using stale: SessionTokens) async throws -> SessionTokens {
        if let latest = tokens(), latest.refreshToken != stale.refreshToken {
            return latest
        }
        guard tokens() != nil else { throw APIError.signedOut }
        if let running = refreshing {
            return try await running.value
        }
        let startedGeneration = generation
        let task = Task { () throws -> SessionTokens in
            var request = jsonRequest("api/v1/auth/api-sessions/current/refresh", method: "POST")
            request.httpBody = try JSONSerialization.data(withJSONObject: ["refreshToken": stale.refreshToken])
            let result = try await send(request)
            // Signed out or replaced while refreshing: this result belongs to a session that is gone.
            guard generation == startedGeneration else { throw APIError.signedOut }
            if result.status == 400 || result.status == 401 || result.status == 403 {
                clearSession()
                throw APIError.signedOut
            }
            guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
            struct Refreshed: Decodable {
                var accessToken: String
                var refreshToken: String
                var expiresIn: Double?
            }
            let refreshed: Refreshed = try Self.decode(result.body)
            let tokens = SessionTokens(
                accessToken: refreshed.accessToken, refreshToken: refreshed.refreshToken,
                expiresAt: expiry(refreshed.expiresIn), serverURL: serverURL)
            // Keep it in memory even if the Keychain refuses it: the old refresh token no longer works.
            current = tokens
            tokenStore.save(tokens)
            return tokens
        }
        refreshing = task
        defer { if refreshing == task { refreshing = nil } }
        return try await task.value
    }

    private func clearSession() {
        generation += 1
        loaded = true
        current = nil
        tokenStore.save(nil)
    }

    func send(_ request: URLRequest) async throws -> HTTPResult {
        do {
            return try await transport.send(request)
        } catch {
            throw APIError.transport(error.localizedDescription)
        }
    }

    func jsonRequest(_ path: String, method: String) -> URLRequest {
        var request = URLRequest(url: Self.url(path, on: serverURL), timeoutInterval: 30)
        request.httpMethod = method
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        return request
    }

    private func request(
        _ path: String, method: String, query: [URLQueryItem], body: Data?, token: String,
        accept: String = "application/json", contentType: String = "application/json"
    ) -> URLRequest {
        var request = jsonRequest(path, method: method)
        request.setValue(accept, forHTTPHeaderField: "Accept")
        request.setValue(contentType, forHTTPHeaderField: "Content-Type")
        if !query.isEmpty, var components = URLComponents(url: request.url!, resolvingAgainstBaseURL: false) {
            components.queryItems = query
            request.url = components.url
        }
        request.httpBody = body
        request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization")
        return request
    }

    /// The server URL with `path` appended. A path already percent-encoded (names through `segment`) is taken as
    /// is, so an encoded "/" stays inside its segment; anything else is encoded here.
    static func url(_ path: String, on server: URL) -> URL {
        var allowed = CharacterSet.urlPathAllowed
        allowed.insert("%")
        guard path.unicodeScalars.allSatisfy(allowed.contains),
            var components = URLComponents(url: server, resolvingAgainstBaseURL: false)
        else {
            return server.appendingPathComponent(path)
        }
        let base =
            components.percentEncodedPath.hasSuffix("/")
            ? String(components.percentEncodedPath.dropLast())
            : components.percentEncodedPath
        components.percentEncodedPath = base + "/" + path
        return components.url ?? server.appendingPathComponent(path)
    }

    /// `expiresIn` is in seconds; a missing value assumes the server default of 30 minutes.
    private func expiry(_ expiresIn: Double?) -> Date {
        now().addingTimeInterval(expiresIn ?? 1_800)
    }

    static func range(_ from: Date, _ to: Date) -> [URLQueryItem] {
        // Fractional seconds: "just before midnight" must not be truncated to a whole second.
        let format = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        return [
            URLQueryItem(name: "from", value: from.formatted(format)),
            URLQueryItem(name: "to", value: to.formatted(format))
        ]
    }

    static func httpError(_ result: HTTPResult) -> APIError {
        let json = try? JSONSerialization.jsonObject(with: result.body) as? [String: Any]
        return .http(status: result.status, code: json?["code"] as? String, detail: problemDetail(json))
    }

    /// The sentence of a problem response: its first violation's message (a validation error names the field
    /// there, "Path width cannot exceed 10 pixels"), else its `detail`.
    static func problemDetail(_ json: [String: Any]?) -> String? {
        if let violation = (json?["violations"] as? [[String: Any]])?.first {
            if let text = (violation["detail"] as? [String: Any])?["fallback"] as? String, !text.isEmpty { return text }
            if let text = violation["detail"] as? String, !text.isEmpty { return text }
            if let text = violation["message"] as? String, !text.isEmpty { return text }
        }
        if let text = json?["detail"] as? String, !text.isEmpty { return text }
        return nil
    }

    static func decode<T: Decodable>(_ data: Data) throws -> T {
        let decoder = JSONDecoder()
        decoder.dateDecodingStrategy = .custom { decoder in
            let container = try decoder.singleValueContainer()
            if let seconds = try? container.decode(Double.self) { return Date(timeIntervalSince1970: seconds) }
            let text = try container.decode(String.self)
            guard let date = parseInstant(text) else {
                throw DecodingError.dataCorruptedError(in: container, debugDescription: "Not an ISO-8601 instant: \(text)")
            }
            return date
        }
        do {
            return try decoder.decode(T.self, from: data)
        } catch {
            throw APIError.invalidResponse(String(describing: error))
        }
    }

    /// Java `Instant`s come with 0, 3, 6 or 9 fraction digits; Foundation parses at most milliseconds.
    public static func parseInstant(_ text: String) -> Date? {
        var value = text
        if let dot = value.firstIndex(of: "."),
            let zone = value[dot...].firstIndex(where: { $0 == "Z" || $0 == "+" || $0 == "-" })
        {
            let fraction = value[value.index(after: dot)..<zone]
            value =
                String(value[..<dot]) + "." + String(fraction.prefix(3)).padding(toLength: 3, withPad: "0", startingAt: 0)
                + String(value[zone...])
        }
        if let date = try? Date(value, strategy: Date.ISO8601FormatStyle(includingFractionalSeconds: true)) {
            return date
        }
        return try? Date(value, strategy: Date.ISO8601FormatStyle())
    }
}
