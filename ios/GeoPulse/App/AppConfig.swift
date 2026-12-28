import Foundation
import Security
import TrackerCore

/// Server, token and device identity. The token lives in the Keychain; the rest in UserDefaults.
enum AppConfig {
    private static let defaults = UserDefaults.standard
    private static let keychainService = "geopulse.tracker"
    private static let tokenAccount = "ingest-token"
    private static let sessionAccount = "ui-session"

    /// Scheme of the server's `GEOPULSE_AUTH_MOBILE_DEEPLINK_URL` (default `app://auth/code/exchange`).
    static var signInCallbackScheme: String {
        get { defaults.string(forKey: "signInCallbackScheme") ?? "app" }
        set { defaults.set(newValue, forKey: "signInCallbackScheme") }
    }

    /// Who owns the upload token, and its id: it is only reused for the same user on the same server.
    static var tokenOwnerId: String? {
        get { defaults.string(forKey: "tokenOwnerId") }
        set { defaults.set(newValue, forKey: "tokenOwnerId") }
    }

    /// The signed-in user's id; with the server it identifies the account the Timeline shows.
    static var accountUserId: String? {
        get { defaults.string(forKey: "accountUserId") }
        set { defaults.set(newValue, forKey: "accountUserId") }
    }

    /// The signed-in user's email, shown in Settings.
    static var accountEmail: String? {
        get { defaults.string(forKey: "accountEmail") }
        set { defaults.set(newValue, forKey: "accountEmail") }
    }

    /// The UI session (for reading the timeline), kept next to the upload token in the Keychain.
    static let sessionTokens: SessionTokenStore = KeychainSessionStore()

    private struct KeychainSessionStore: SessionTokenStore {
        func load() -> SessionTokens? {
            readKeychain(account: sessionAccount).flatMap { try? JSONDecoder().decode(SessionTokens.self, from: Data($0.utf8)) }
        }

        @discardableResult
        func save(_ tokens: SessionTokens?) -> Bool {
            let text = tokens.flatMap { try? JSONEncoder().encode($0) }.flatMap { String(data: $0, encoding: .utf8) }
            return writeKeychain(account: sessionAccount, value: text)
        }
    }

    static var serverURL: URL? {
        get { defaults.string(forKey: "serverURL").flatMap(URL.init(string:)) }
        set { defaults.set(newValue?.absoluteString, forKey: "serverURL") }
    }

    static var token: String? {
        readKeychain(account: tokenAccount)
    }

    /// Stores the token and reads it back; false when the Keychain refused it.
    static func saveToken(_ value: String) -> Bool {
        writeKeychain(account: tokenAccount, value: value) && token == value
    }

    /// Stable per install; sent as `X-Device-Id`.
    static var deviceId: String {
        if let existing = defaults.string(forKey: "deviceId") { return existing }
        let created = "ios-" + UUID().uuidString.lowercased()
        defaults.set(created, forKey: "deviceId")
        return created
    }

    static var uploadConfig: UploadConfig? {
        guard let serverURL, let token, !token.isEmpty, let connectionId else { return nil }
        return UploadConfig(serverURL: serverURL, token: token, deviceId: deviceId, connectionId: connectionId)
    }

    /// Identifies the current server + token. Points recorded under one connection are never sent with another.
    static var connectionId: String? {
        defaults.string(forKey: "connectionId")
    }

    /// Installs from before connections existed: give the saved server + token an ID once.
    static func ensureConnectionId() {
        guard connectionId == nil, serverURL != nil, token != nil else { return }
        defaults.set(UUID().uuidString, forKey: "connectionId")
    }

    /// Saves server and token; a different server or token starts a new connection.
    static func saveConnection(serverURL newURL: URL, token newToken: String) -> Bool {
        let changed = serverURL != newURL || token != newToken || connectionId == nil
        guard saveToken(newToken) else { return false }
        serverURL = newURL
        if changed {
            defaults.set(UUID().uuidString, forKey: "connectionId")
        }
        return true
    }

    /// Forgets the upload token (its account was deleted). The server stays, to sign in there again.
    static func clearConnection() {
        _ = writeKeychain(account: tokenAccount, value: nil)
        defaults.removeObject(forKey: "connectionId")
        tokenOwnerId = nil
    }

    static var settings: TrackerSettings {
        get {
            guard let data = defaults.data(forKey: "settings"),
                let decoded = try? JSONDecoder().decode(TrackerSettings.self, from: data)
            else { return .balanced }
            return decoded.normalized
        }
        set { defaults.set(try? JSONEncoder().encode(newValue), forKey: "settings") }
    }

    /// Notifications when tracking stops unnoticed (`TrackingAlerts`).
    static var trackingAlertsEnabled: Bool {
        get { defaults.bool(forKey: "trackingAlertsEnabled") }
        set { defaults.set(newValue, forKey: "trackingAlertsEnabled") }
    }

    static var recordingEnabled: Bool {
        get { defaults.bool(forKey: "recordingEnabled") }
        set { defaults.set(newValue, forKey: "recordingEnabled") }
    }

    /// Accepts "geo.example.com" or a full URL; drops a trailing slash.
    static func normalizedServerURL(_ text: String) -> URL? {
        var trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return nil }
        if !trimmed.contains("://") { trimmed = "https://" + trimmed }
        while trimmed.hasSuffix("/") { trimmed.removeLast() }
        guard let url = URL(string: trimmed), url.host != nil else { return nil }
        return url
    }

    // MARK: - Keychain

    private static func baseQuery(account: String) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: keychainService,
            kSecAttrAccount as String: account
        ]
    }

    fileprivate static func readKeychain(account: String) -> String? {
        var query = baseQuery(account: account)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var result: AnyObject?
        guard SecItemCopyMatching(query as CFDictionary, &result) == errSecSuccess,
            let data = result as? Data
        else { return nil }
        return String(data: data, encoding: .utf8)
    }

    /// Updates in place, so a failed write never deletes the only copy (e.g. a just-rotated refresh token).
    fileprivate static func writeKeychain(account: String, value: String?) -> Bool {
        let query = baseQuery(account: account)
        guard let value, !value.isEmpty else {
            let status = SecItemDelete(query as CFDictionary)
            return status == errSecSuccess || status == errSecItemNotFound
        }
        let attributes: [String: Any] = [
            kSecValueData as String: Data(value.utf8),
            // Uploads run while the phone is locked.
            kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        ]
        let updated = SecItemUpdate(query as CFDictionary, attributes as CFDictionary)
        if updated == errSecSuccess { return true }
        guard updated == errSecItemNotFound else { return false }
        return SecItemAdd(query.merging(attributes) { $1 } as CFDictionary, nil) == errSecSuccess
    }
}
