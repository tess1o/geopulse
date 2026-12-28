import XCTest

@testable import TrackerCore

private final class LiveSession: SessionTokenStore, @unchecked Sendable {
    private let lock = NSLock()
    private var tokens: SessionTokens?
    func load() -> SessionTokens? { lock.withLock { tokens } }
    @discardableResult func save(_ tokens: SessionTokens?) -> Bool {
        lock.withLock { self.tokens = tokens }
        return true
    }
}

/// Against a real server, only when asked, and one test at a time (they change one account; no `--parallel`):
///   GEOPULSE_LIVE_URL=http://localhost:8080 GEOPULSE_LIVE_EMAIL=… GEOPULSE_LIVE_PASSWORD=… swift test --filter ProfileLiveTests
/// Use a disposable account (the e2e stack in tests/ has one): every test puts back what it changed in its teardown,
/// also when it fails, but a crash can still leave a change behind.
/// Saves every profile section with the values it already has, so the account ends as it started, and checks that the
/// server takes the app's request bodies and changes nothing.
final class ProfileLiveTests: XCTestCase {
    static func liveClient() async throws -> GeoPulseClient {
        let environment = ProcessInfo.processInfo.environment
        guard let text = environment["GEOPULSE_LIVE_URL"], let server = URL(string: text),
            let email = environment["GEOPULSE_LIVE_EMAIL"], let password = environment["GEOPULSE_LIVE_PASSWORD"]
        else {
            throw XCTSkip("set GEOPULSE_LIVE_URL, GEOPULSE_LIVE_EMAIL and GEOPULSE_LIVE_PASSWORD to run")
        }
        // The app's own sign-in: the same request, the same session handling.
        let client = GeoPulseClient(serverURL: server, transport: URLSessionTransport(session: .shared), tokenStore: LiveSession())
        let session = try await client.passwordSession(email: email, password: password)
        let stored = await client.adopt(session.tokens)
        XCTAssertTrue(stored)
        return client
    }

    /// Puts the profile's general settings back as they were, also when a check failed half-way.
    static func restoreProfile(_ before: UserProfile, with client: GeoPulseClient) async {
        guard let now = try? await client.me(), now != before else { return }
        var restore = GeneralSettings(profile: before)
        restore.avatar = before.avatar ?? ""
        _ = try? await client.updateProfile(try restore.request(original: GeneralSettings(profile: now)))
        _ = try? await client.updateTimelineDisplay(try TimelineDisplayForm(before.timelineDisplay).request())
        _ = try? await client.updateTimelineDisplay(try AppearanceForm(before.preferences).request())
    }

    func testEverySectionSavesUnchanged() async throws {
        let client = try await Self.liveClient()
        let before = try await client.me()
        addTeardownBlock { await Self.restoreProfile(before, with: client) }

        let general = GeneralSettings(profile: before)
        let saved = try await client.updateProfile(try general.request(original: general))
        XCTAssertEqual(GeneralSettings(profile: saved), general)

        let display = try await client.updateTimelineDisplay(try TimelineDisplayForm(before.timelineDisplay).request())
        XCTAssertEqual(TimelineDisplayForm(display), TimelineDisplayForm(before.timelineDisplay))
        let appearance = try await client.updateTimelineDisplay(try AppearanceForm(before.preferences).request())
        XCTAssertEqual(AppearanceForm(appearance.preferences), AppearanceForm(before.preferences))

        let notifications = try await client.notificationSettings()
        let savedNotifications = try await client.updateNotificationSettings(notifications)
        XCTAssertEqual(savedNotifications, notifications)

        if let immich = try await client.immichSettings() {
            try await client.updateImmich(ImmichForm(immich))
            let again = try await client.immichSettings()
            XCTAssertEqual(again, immich, "the mask keeps the stored key")
        }
        let ai = try await client.aiSettings()
        let message = try await client.defaultAISystemMessage()
        XCTAssertFalse(message.isEmpty)
        XCTAssertNotNil(ai.apiKeyRequired)
        _ = try await client.locationTimeStatus()
        _ = try await client.apiTokens()
        _ = try await client.oidcProviders()
        _ = try await client.oidcConnections()

        let after = try await client.me()
        XCTAssertEqual(after.uiPreferences, before.uiPreferences)
        XCTAssertEqual(after.timezone, before.timezone)
        XCTAssertEqual(after.fullName, before.fullName)
        XCTAssertEqual(after.avatar, before.avatar)
        XCTAssertEqual(after.preferences, before.preferences)
    }

    #if canImport(ImageIO)
    /// Uploads a photo as the avatar, then puts back the avatar the account had.
    func testAvatarUploadAndRestore() async throws {
        let client = try await Self.liveClient()
        let before = try await client.me()
        addTeardownBlock { await Self.restoreProfile(before, with: client) }
        let photo = try Avatar.prepare(try XCTUnwrap(Data(base64Encoded: Self.redPixelPNG)))
        let path = try await client.uploadAvatar(jpeg: photo)
        XCTAssertTrue(Avatar.isUploaded(path), path)
        let uploaded = try await client.me()
        XCTAssertEqual(uploaded.avatar, path)
        let image = try await client.avatarImage(path: path)
        XCTAssertEqual(Array(image.prefix(3)), [0xFF, 0xD8, 0xFF])

        var restore = GeneralSettings(profile: uploaded)
        restore.avatar = before.avatar ?? ""
        let restored = try await client.updateProfile(try restore.request(original: GeneralSettings(profile: uploaded)))
        XCTAssertEqual(restored.avatar, before.avatar)
    }

    /// A 1×1 red PNG.
    private static let redPixelPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg=="
    #endif
}
