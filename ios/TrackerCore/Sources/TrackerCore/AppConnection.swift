import CryptoKit
import Foundation
import Security

/// What the web UI's "Connect iPhone" hands to the app: the server, and the one-time code of a scanned QR code. Without a
/// code the app signs in through the phone's browser. Only these two forms are taken:
/// - `geopulse://connect?server=<address>[&code=<code>]`, from the page's "Open in GeoPulse"
/// - `<address>/connect-ios#<code>`, the QR code itself (Scan QR Code)
public struct ConnectLink: Equatable, Sendable {
    public static let scheme = "geopulse"
    private static let page = "connect-ios"

    public var server: URL
    public var code: String?

    public init(server: URL, code: String?) {
        self.server = server
        self.code = code
    }

    public init?(_ url: URL) {
        guard let components = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return nil }
        if components.scheme?.lowercased() == Self.scheme {
            self.init(appLink: components)
        } else {
            self.init(page: components)
        }
    }

    /// The text of a scanned code.
    public init?(text: String) {
        guard let url = URL(string: text.trimmingCharacters(in: .whitespacesAndNewlines)) else { return nil }
        self.init(url)
    }

    private init?(appLink components: URLComponents) {
        guard components.host == "connect", components.path.isEmpty, components.fragment == nil else { return nil }
        let items = components.queryItems ?? []
        // A repeated or unknown name could show one server and use another.
        guard Set(items.map(\.name)).count == items.count, items.allSatisfy({ ["server", "code"].contains($0.name) }),
            let address = items.first(where: { $0.name == "server" })?.value, let server = Self.server(address)
        else { return nil }
        self.server = server
        if let item = items.first(where: { $0.name == "code" }) {
            guard let code = item.value, Self.isCode(code) else { return nil }
            self.code = code
        }
    }

    private init?(page components: URLComponents) {
        guard components.path.hasSuffix("/\(Self.page)"), components.query == nil,
            let code = components.fragment, Self.isCode(code)
        else { return nil }
        var base = components
        base.fragment = nil
        base.path = String(components.path.dropLast(Self.page.count + 1))
        guard let address = base.string, let server = Self.server(address) else { return nil }
        self.server = server
        self.code = code
    }

    /// A server address without anything that could disguise it: http or https, a host, no user, query or fragment.
    static func server(_ text: String) -> URL? {
        var address = text
        while address.hasSuffix("/") { address.removeLast() }
        guard let components = URLComponents(string: address), let scheme = components.scheme?.lowercased(),
            ["http", "https"].contains(scheme), let host = components.host, !host.isEmpty,
            components.user == nil, components.password == nil, components.query == nil, components.fragment == nil
        else { return nil }
        return components.url
    }

    private static func isCode(_ text: String) -> Bool {
        (16...64).contains(text.count) && text.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || $0 == "_") }
    }
}

/// The secret that ties a connection to this app (PKCE, S256): the server gets its hash first and the secret itself only
/// to hand out the session, so nobody else who saw the code can use it.
public struct ConnectionSecret: Equatable, Sendable {
    public let verifier: String

    public init() { verifier = Self.random() }

    init(verifier: String) { self.verifier = verifier }

    public var challenge: String { Self.base64URL(Data(SHA256.hash(data: Data(verifier.utf8)))) }

    /// 256 random bits, base64url.
    public static func random() -> String {
        var bytes = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess else {
            preconditionFailure("the system has no random bytes")
        }
        return base64URL(Data(bytes))
    }

    private static func base64URL(_ data: Data) -> String {
        data.base64EncodedString().replacingOccurrences(of: "+", with: "-")
            .replacingOccurrences(of: "/", with: "_").replacingOccurrences(of: "=", with: "")
    }
}

/// Signing in through the phone's browser: the consent page to open there, and the code its callback brings back.
public struct BrowserAuthorization: Equatable, Sendable {
    public enum CallbackError: Error, Equatable { case cancelled, invalid }

    public let secret: ConnectionSecret
    let state: String

    public init() { self.init(secret: ConnectionSecret(), state: ConnectionSecret.random()) }

    init(secret: ConnectionSecret, state: String) {
        self.secret = secret
        self.state = state
    }

    public func page(on server: URL) -> URL {
        var components = URLComponents(
            url: server.appendingPathComponent("app/connect-ios/authorize"), resolvingAgainstBaseURL: false)!
        components.queryItems = [
            URLQueryItem(name: "code_challenge", value: secret.challenge), URLQueryItem(name: "state", value: state)
        ]
        return components.url!
    }

    /// The code of `geopulse://connect/callback?code=…&state=…`, when it answers this very request.
    public func code(from callback: URL) throws -> String {
        guard let components = URLComponents(url: callback, resolvingAgainstBaseURL: false),
            components.scheme?.lowercased() == ConnectLink.scheme, components.host == "connect", components.path == "/callback"
        else { throw CallbackError.invalid }
        let items = components.queryItems ?? []
        func value(_ name: String) -> String? { items.first { $0.name == name }?.value }
        guard value("state") == state else { throw CallbackError.invalid }
        if value("error") != nil { throw CallbackError.cancelled }
        guard let code = value("code"), !code.isEmpty else { throw CallbackError.invalid }
        return code
    }
}

/// A claimed QR code: the number to compare with the web UI's, until the user allows this phone there.
public struct ConnectionClaim: Decodable, Equatable, Sendable {
    public var confirmationNumber: String

    /// "482 913"
    public var groupedNumber: String {
        guard confirmationNumber.count == 6 else { return confirmationNumber }
        return "\(confirmationNumber.prefix(3)) \(confirmationNumber.suffix(3))"
    }
}

extension GeoPulseClient {
    /// Ties a scanned code to this app. Repeating it with the same secret gives the same answer.
    public func claimConnection(code: String, secret: ConnectionSecret) async throws -> ConnectionClaim {
        var request = jsonRequest("api/v1/auth/app-connections/claims", method: "POST")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["code": code, "codeChallenge": secret.challenge])
        let result = try await send(request)
        guard (200..<300).contains(result.status) else { throw Self.httpError(result) }
        return try Self.decode(result.body)
    }

    /// The session of an allowed code, or nil while the user hasn't decided yet. Not stored: see `adopt`.
    public func connectionSession(code: String, secret: ConnectionSecret) async throws -> MobileSession? {
        var request = jsonRequest("api/v1/auth/app-connections/sessions", method: "POST")
        request.httpBody = try JSONSerialization.data(withJSONObject: ["code": code, "codeVerifier": secret.verifier])
        let result = try await send(request)
        if result.status == 202 { return nil }
        return try session(from: result)
    }
}
