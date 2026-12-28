import XCTest

@testable import TrackerCore

#if canImport(ImageIO)
import CoreGraphics
import ImageIO
import UniformTypeIdentifiers
#endif

/// `GET /api/v1/users/me` of the local dev backend (2026-12-23).
let devProfileJSON = """
    {"userId":"30eccb09-aac8-4d9a-8c62-a1f3611eaa3b","fullName":null,"role":"USER","demoMode":false,"canViewAdmin":false,\
    "adminReadOnly":false,"email":"ios-ui-review@example.com","timezone":"Europe/London","avatar":null,"hasPassword":true,\
    "createdAt":"2026-12-22T16:32:57.513309Z","uiPreferences":{"distanceUnit":"KILOMETERS","temperatureUnit":"CELSIUS",\
    "dateFormat":"DMY","timeFormat":"24h","language":"en","timeDisplayMode":"profile"},"timelineDisplay":{"preferences":\
    {"mapRenderMode":"VECTOR","pathSimplificationEnabled":true,"pathSimplificationTolerance":15.0,"pathMaxPoints":0,\
    "pathAdaptiveSimplification":true,"showCurrentLocationTelemetry":true,"showUnknownActivity":true,\
    "enable3dBuildingsByDefault":false,"mapMatchingEnabled":true,"mapMatchingExcludedMovementTypes":[],"colorScheme":"DEFAULT",\
    "pathColorMode":"SINGLE","pathOutlineEnabled":false,"pathWidth":4,"showMapScale":true},"capabilities":\
    {"mapMatchingAvailable":true,"panoramaxAvailable":true,"panoramaxEndpoint":"https://api.panoramax.xyz/api"}}}
    """

func object(_ data: Data) throws -> [String: Any] {
    try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [String: Any])
}

final class ProfileSettingsTests: XCTestCase {
    private func devProfile() throws -> UserProfile {
        try GeoPulseClient.decode(Data(devProfileJSON.utf8))
    }

    func testDecodesTheProfileFieldsThePageEdits() throws {
        let profile = try devProfile()
        XCTAssertEqual(profile.userId, "30eccb09-aac8-4d9a-8c62-a1f3611eaa3b")
        XCTAssertNil(profile.avatar)
        XCTAssertEqual(profile.hasPassword, true)
        XCTAssertEqual(profile.demoMode, false)
        XCTAssertEqual(profile.uiPreferences?.language, "en")
        XCTAssertNil(profile.uiPreferences?.defaultRedirectUrl)
        let preferences = try XCTUnwrap(profile.preferences)
        XCTAssertEqual(preferences.pathSimplificationTolerance, 15)
        XCTAssertEqual(preferences.pathMaxPoints, 0)
        XCTAssertEqual(preferences.showUnknownActivity, true)
        XCTAssertEqual(preferences.showMapScale, true)
    }

    // MARK: General

    func testGeneralSendsEveryPreferenceAndLeavesAnUnchangedAvatarAlone() throws {
        let original = GeneralSettings(profile: try devProfile())
        XCTAssertEqual(original.fullName, "")
        XCTAssertEqual(original.homePage, "")
        var edited = original
        edited.timezone = "Europe/Kyiv"
        edited.distanceUnit = "MILES"
        XCTAssertTrue(edited.differs(from: original))
        XCTAssertTrue(edited.changesDisplay(from: original))

        let body = try object(edited.request(original: original))
        // The server always writes the name: an account without one keeps none.
        XCTAssertTrue(body["fullName"] is NSNull)
        XCTAssertNil(body["avatar"], "null leaves the avatar as it is")
        XCTAssertEqual(body["timezone"] as? String, "Europe/Kyiv")
        let ui = try XCTUnwrap(body["uiPreferences"] as? [String: Any])
        XCTAssertEqual(ui["distanceUnit"] as? String, "MILES")
        XCTAssertEqual(ui["dateFormat"] as? String, "DMY")
        XCTAssertEqual(ui["language"] as? String, "en")
        XCTAssertEqual(ui["defaultRedirectUrl"] as? String, "", "an empty string keeps the web's default")
    }

    func testGeneralSendsAChosenAvatarOrTheUploadedPath() throws {
        let original = GeneralSettings(profile: try devProfile())
        var edited = original
        edited.avatar = "/avatars/avatar7.png"
        XCTAssertEqual(try object(edited.request(original: original))["avatar"] as? String, "/avatars/avatar7.png")
        let uploaded = "/api/v1/users/30eccb09-aac8-4d9a-8c62-a1f3611eaa3b/avatar"
        XCTAssertEqual(try object(original.request(original: original, avatarPath: uploaded))["avatar"] as? String, uploaded)
    }

    func testANameOnceSetIsRequiredAndTrimmed() throws {
        var profile = try devProfile()
        profile.fullName = "Sasha"
        let original = GeneralSettings(profile: profile)
        var edited = original
        edited.fullName = "  "
        XCTAssertEqual(edited.problems(comparedTo: original)[.fullName], "Full name is required")
        edited.fullName = "S"
        XCTAssertEqual(edited.problems(comparedTo: original)[.fullName], "Full name must be at least 2 characters")
        edited.fullName = "  Sasha K  "
        XCTAssertTrue(edited.problems(comparedTo: original).isEmpty)
        XCTAssertEqual(try object(edited.request(original: original))["fullName"] as? String, "Sasha K")
        // Without a name before, none is fine.
        let unnamed = GeneralSettings(profile: try devProfile())
        XCTAssertTrue(unnamed.problems(comparedTo: unnamed).isEmpty)
    }

    func testHomePageListedCustomAndChecked() throws {
        var profile = try devProfile()
        profile.uiPreferences?.defaultRedirectUrl = "/app/dashboard"
        XCTAssertEqual(GeneralSettings(profile: profile).homePage, "/app/dashboard")
        profile.uiPreferences?.defaultRedirectUrl = "/app/trips"
        let custom = GeneralSettings(profile: profile)
        XCTAssertEqual(custom.homePage, GeneralSettings.customHomePage)
        XCTAssertEqual(custom.customPath, "/app/trips")
        XCTAssertEqual(custom.effectiveHomePage, "/app/trips")

        var edited = custom
        for (path, problem) in [
            ("", "Custom URL is required"), ("https://evil.example", "URL must be an internal path starting with /"),
            ("//evil.example", "URL must be an internal path starting with /"),
            ("/app/../admin", "Invalid URL format")
        ] {
            edited.customPath = path
            XCTAssertEqual(edited.problems(comparedTo: custom)[.customPath], problem, path)
        }
        // A custom path that is a listed page is the same setting.
        var listed = GeneralSettings(profile: try devProfile())
        listed.homePage = "/app/timeline"
        var typed = listed
        typed.homePage = GeneralSettings.customHomePage
        typed.customPath = "/app/timeline"
        XCTAssertFalse(typed.differs(from: listed))
    }

    func testDateExamplesFollowTheFormats() {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        let date = Date(timeIntervalSince1970: 1_798_070_400)  // 2026-12-24
        XCTAssertEqual(GeneralSettings.dateExample("DMY", date: date, calendar: calendar), "24/12/2026")
        XCTAssertEqual(GeneralSettings.dateExample("DMY_DOT", date: date, calendar: calendar), "24.12.2026")
        XCTAssertEqual(GeneralSettings.dateExample("MDY", date: date, calendar: calendar), "12/24/2026")
        XCTAssertEqual(GeneralSettings.dateExample("YMD", date: date, calendar: calendar), "2026-12-24")
    }

    // MARK: Timezones

    func testTimezonesHaveOffsetsAndSearchByCityWords() {
        XCTAssertEqual(TimeZoneChoice.offsetLabel(0), "GMT")
        XCTAssertEqual(TimeZoneChoice.offsetLabel(7200), "GMT+2")
        XCTAssertEqual(TimeZoneChoice.offsetLabel(19_800), "GMT+5:30")
        XCTAssertEqual(TimeZoneChoice.offsetLabel(-12_600), "GMT-3:30")
        let all = TimeZoneChoice.all(at: Date(timeIntervalSince1970: 1_798_070_400))
        XCTAssertTrue(all.contains { $0.id == "UTC" })
        XCTAssertEqual(all.map(\.id), all.map(\.id).sorted())
        XCTAssertEqual(TimeZoneChoice.matching("new york", in: all).map(\.id), ["America/New_York"])
        XCTAssertEqual(all.first { $0.id == "America/Argentina/Buenos_Aires" }?.city, "Buenos Aires")
        XCTAssertTrue(TimeZoneChoice.matching("europe gmt+2", in: all).contains { $0.id == "Europe/Kyiv" })
        XCTAssertEqual(TimeZoneChoice.matching("", in: all).count, all.count)
    }

    // MARK: Avatar

    func testAvatarPaths() {
        XCTAssertEqual(Avatar.builtIn.count, 20)
        XCTAssertEqual(Avatar.builtInNumber("/avatars/avatar20.png"), 20)
        XCTAssertNil(Avatar.builtInNumber("/avatars/avatar21.png"))
        XCTAssertNil(Avatar.builtInNumber("/api/v1/users/30eccb09-aac8-4d9a-8c62-a1f3611eaa3b/avatar"))
        XCTAssertTrue(Avatar.isUploaded("/api/v1/users/30eccb09-aac8-4d9a-8c62-a1f3611eaa3b/avatar"))
        XCTAssertFalse(Avatar.isUploaded("/api/v1/users/../avatar"))
        XCTAssertFalse(Avatar.isUploaded("/avatars/avatar1.png"))
    }

    #if canImport(ImageIO)
    /// A wide PNG: red on the left third, green in the middle, blue on the right.
    private func stripes(width: Int, height: Int) throws -> Data {
        let context = try XCTUnwrap(
            CGContext(
                data: nil, width: width, height: height, bitsPerComponent: 8, bytesPerRow: 0,
                space: CGColorSpace(name: CGColorSpace.sRGB)!,
                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        for (index, color) in [
            CGColor(red: 1, green: 0, blue: 0, alpha: 1), CGColor(red: 0, green: 1, blue: 0, alpha: 1),
            CGColor(red: 0, green: 0, blue: 1, alpha: 1)
        ].enumerated() {
            context.setFillColor(color)
            context.fill(CGRect(x: index * width / 3, y: 0, width: width / 3 + 1, height: height))
        }
        let image = try XCTUnwrap(context.makeImage())
        let data = NSMutableData()
        let destination = try XCTUnwrap(CGImageDestinationCreateWithData(data, UTType.png.identifier as CFString, 1, nil))
        CGImageDestinationAddImage(destination, image, nil)
        XCTAssertTrue(CGImageDestinationFinalize(destination))
        return data as Data
    }

    func testAvatarIsTheMiddleSquareAt96PixelsAsJPEG() throws {
        let jpeg = try Avatar.prepare(try stripes(width: 900, height: 300))
        XCTAssertEqual(Array(jpeg.prefix(3)), [0xFF, 0xD8, 0xFF], "the server checks the JPEG signature")
        XCTAssertLessThanOrEqual(jpeg.count, Avatar.maxBytes)
        let source = try XCTUnwrap(CGImageSourceCreateWithData(jpeg as CFData, nil))
        let image = try XCTUnwrap(CGImageSourceCreateImageAtIndex(source, 0, nil))
        XCTAssertEqual(image.width, 96)
        XCTAssertEqual(image.height, 96)
        // The middle third (green) fills the square: its corners are green, not red or blue.
        let context = try XCTUnwrap(
            CGContext(
                data: nil, width: 96, height: 96, bitsPerComponent: 8, bytesPerRow: 96 * 4,
                space: CGColorSpace(name: CGColorSpace.sRGB)!,
                bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        context.draw(image, in: CGRect(x: 0, y: 0, width: 96, height: 96))
        let pixels = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
        for offset in [(2 * 96 + 2) * 4, (2 * 96 + 93) * 4] {
            XCTAssertLessThan(pixels[offset], 60, "red")
            XCTAssertGreaterThan(pixels[offset + 1], 190, "green")
            XCTAssertLessThan(pixels[offset + 2], 60, "blue")
        }
    }

    func testAnUnreadableImageIsRefused() {
        XCTAssertThrowsError(try Avatar.prepare(Data("not an image".utf8))) { error in
            XCTAssertEqual(error as? Avatar.Failure, .unreadable)
        }
    }
    #endif

    func testMultipartBodyHasTheFileField() {
        let body = String(decoding: Avatar.multipart(Data("JPEG".utf8), boundary: "B"), as: UTF8.self)
        XCTAssertEqual(
            body,
            "--B\r\nContent-Disposition: form-data; name=\"file\"; filename=\"avatar.jpg\"\r\n"
                + "Content-Type: image/jpeg\r\n\r\nJPEG\r\n--B--\r\n")
    }

    func testUploadAvatarSendsMultipartAndReturnsThePath() async throws {
        let path = "/api/v1/users/30eccb09-aac8-4d9a-8c62-a1f3611eaa3b/avatar"
        let transport = RouteRecorder(["PUT /geopulse/api/v1/users/me/avatar": { _ in jsonResult(["avatar": path]) }])
        let uploaded = try await testClient(transport).uploadAvatar(jpeg: Data([0xFF, 0xD8, 0xFF]))
        XCTAssertEqual(uploaded, path)
        let request = try XCTUnwrap(transport.last)
        let type = try XCTUnwrap(request.value(forHTTPHeaderField: "Content-Type"))
        XCTAssertTrue(type.hasPrefix("multipart/form-data; boundary=GeoPulse-"), type)
        XCTAssertTrue(String(decoding: request.httpBody ?? Data(), as: UTF8.self).contains("name=\"file\""))
    }

    func testOnlyAnUploadedAvatarIsFetchedWithTheSession() async throws {
        let path = "/api/v1/users/30eccb09-aac8-4d9a-8c62-a1f3611eaa3b/avatar"
        let transport = RouteRecorder(["GET /geopulse" + path: { _ in HTTPResult(status: 200, body: Data([1, 2, 3])) }])
        let client = testClient(transport)
        let image = try await client.avatarImage(path: path)
        XCTAssertEqual(image, Data([1, 2, 3]))
        do {
            _ = try await client.avatarImage(path: "/api/v1/gps/points")
            XCTFail("only avatar paths")
        } catch {}
        XCTAssertEqual(transport.requests.count, 1)
    }

    // MARK: Password

    func testPasswordChecksAndBody() throws {
        var change = PasswordChange(hasPassword: true)
        XCTAssertEqual(change.problems[.current], "Current password is required")
        change.current = "old-secret"
        change.new = "short"
        change.confirmation = "other"
        XCTAssertEqual(change.problems[.new], "Password must be at least 6 characters")
        XCTAssertEqual(change.problems[.confirmation], "Passwords do not match")
        change.new = "long-enough"
        change.confirmation = "long-enough"
        XCTAssertTrue(change.problems.isEmpty)
        let body = try object(change.request())
        XCTAssertEqual(body["oldPassword"] as? String, "old-secret")
        XCTAssertEqual(body["newPassword"] as? String, "long-enough")

        // An account from single sign-on sets its first password without a current one.
        var first = PasswordChange(hasPassword: false)
        first.new = "long-enough"
        first.confirmation = "long-enough"
        XCTAssertTrue(first.problems.isEmpty)
        XCTAssertTrue(try object(first.request())["oldPassword"] is NSNull)
    }

    func testAWrongPasswordSaysSo() async throws {
        // The dev backend's answer to a wrong current password.
        let refusal =
            #"{"type":"urn:geopulse:error:INVALID_PASSWORD","status":400,"title":"Bad Request","detail":"Invalid password","instance":"/users/me/password","code":"INVALID_PASSWORD"}"#
        let transport = RouteRecorder([
            "PUT /geopulse/api/v1/users/me/password": { _ in
                HTTPResult(status: 400, body: Data(refusal.utf8))
            }
        ])
        var change = PasswordChange(hasPassword: true)
        change.current = "wrong-one"
        change.new = "something-new"
        do {
            try await testClient(transport).changePassword(change)
            XCTFail("refused")
        } catch {
            XCTAssertEqual(error as? APIError, .http(status: 400, code: "INVALID_PASSWORD", detail: "Invalid password"))
            XCTAssertEqual(PasswordChange.message(for: error), "The current password is incorrect.")
        }
    }

    // MARK: Errors

    func testAValidationErrorSaysWhichValueIsWrong() {
        // The dev backend's answer to `{"pathWidth":40}`.
        let refusal =
            #"{"type":"urn:geopulse:error:VALIDATION_FAILED","status":400,"title":"Bad Request","instance":"/preferences/timeline-display","violations":[{"field":"pathWidth","in":"body","code":"MAX","parameters":{"max":10},"detail":{"key":"validation.max","parameters":{"max":10},"fallback":"Path width cannot exceed 10 pixels"}}],"code":"VALIDATION_FAILED"}"#
        let error = GeoPulseClient.httpError(HTTPResult(status: 400, body: Data(refusal.utf8)))
        XCTAssertEqual(error.localizedDescription, "Path width cannot exceed 10 pixels")
        XCTAssertEqual(GeoPulseClient.httpError(HTTPResult(status: 502)).localizedDescription, "HTTP 502")
    }

    // MARK: Timeline & Map

    func testTimelineDisplaySendsOnlyItsOwnFields() throws {
        let profile = try devProfile()
        var form = TimelineDisplayForm(profile.timelineDisplay)
        XCTAssertTrue(form.mapMatchingAvailable)
        XCTAssertTrue(form.mapMatchingEnabled)
        form.mapMatchingExcludedMovementTypes = ["CAR", "walk"]
        form.pathMaxPoints = 200
        let body = try object(form.request())
        XCTAssertEqual(body["mapMatchingExcludedMovementTypes"] as? [String], ["WALK", "CAR"], "the web's order")
        XCTAssertEqual(body["pathMaxPoints"] as? Int, 200)
        XCTAssertEqual(body["defaultDateRangePreset"] as? String, "")
        XCTAssertNil(body["colorScheme"], "Appearance's fields stay as they are")
        XCTAssertNil(body["pathWidth"])
        XCTAssertEqual(Set(body.keys).count, 13)
    }

    func testRoadMatchingIsNeverSentOnWhereTheServerCantDoIt() throws {
        var profile = try devProfile()
        profile.timelineDisplay?.capabilities?.mapMatchingAvailable = false
        let form = TimelineDisplayForm(profile.timelineDisplay)
        XCTAssertTrue(form.mapMatchingEnabled)
        XCTAssertEqual(try object(form.request())["mapMatchingEnabled"] as? Bool, false)
    }

    func testMapSourceURLsAreCheckedLikeTheWeb() {
        XCTAssertNil(TimelineDisplayForm.tileUrlProblem(""))
        XCTAssertNil(TimelineDisplayForm.tileUrlProblem("https://tile.openstreetmap.org/{z}/{x}/{y}.png"))
        XCTAssertEqual(TimelineDisplayForm.tileUrlProblem("https://tile.example.com/{z}/{x}.png"), "The URL must contain {z}, {x} and {y}")
        XCTAssertEqual(TimelineDisplayForm.tileUrlProblem("ftp://tiles/{z}/{x}/{y}"), "The URL must start with http:// or https://")
        XCTAssertNil(TimelineDisplayForm.styleUrlProblem("https://tiles.openfreemap.org/styles/bright"))
        XCTAssertNil(TimelineDisplayForm.styleUrlProblem("https://example.com/map.json"))
        XCTAssertEqual(TimelineDisplayForm.styleUrlProblem("https://example.com/map"), "The URL should point to a style JSON")
        XCTAssertEqual(TimelineDisplayForm.styleUrlProblem("https://example.com/../styles/x.json"), "Invalid URL format")
    }

    func testTimelineDisplayResetsToTheServerDefaults() throws {
        var form = TimelineDisplayForm(try devProfile().timelineDisplay)
        form.pathSimplificationTolerance = 40
        form.mapRenderMode = "RASTER"
        let defaults = form.defaults()
        XCTAssertEqual(defaults.pathSimplificationTolerance, 15)
        XCTAssertEqual(defaults.mapRenderMode, "VECTOR")
        XCTAssertFalse(defaults.mapMatchingEnabled)
        XCTAssertTrue(defaults.mapMatchingAvailable)
    }

    func testUpdateTimelineDisplayAnswersTheMergedPreferences() async throws {
        let answer =
            #"{"preferences":{"mapRenderMode":"RASTER","pathWidth":6,"colorScheme":"HIGH_CONTRAST"},"capabilities":{"mapMatchingAvailable":false}}"#
        let transport = RouteRecorder([
            "PUT /geopulse/api/v1/preferences/timeline-display": { _ in
                HTTPResult(status: 200, body: Data(answer.utf8))
            }
        ])
        let saved = try await testClient(transport).updateTimelineDisplay(try AppearanceForm.defaults.request())
        XCTAssertEqual(saved.preferences?.mapRenderMode, "RASTER")
        XCTAssertEqual(saved.preferences?.pathWidth, 6)
        XCTAssertEqual(transport.last?.httpMethod, "PUT")
    }

    // MARK: Appearance

    func testAppearanceStartsFromTheProfileAndSendsEveryField() throws {
        let form = AppearanceForm(try devProfile().preferences)
        XCTAssertEqual(form, AppearanceForm.defaults)
        let body = try object(form.request())
        XCTAssertEqual(body["colorScheme"] as? String, "DEFAULT")
        XCTAssertEqual(body["defaultPathColor"] as? String, "", "empty follows the scheme")
        XCTAssertEqual(body["pathColorMode"] as? String, "SINGLE")
        XCTAssertEqual(body["pathWidth"] as? Int, 4)
        XCTAssertEqual(body["showMapScale"] as? Bool, true)
        XCTAssertEqual(body.count, 10)
    }

    func testChoosingASchemeClearsOverridesLikeTheWeb() {
        var form = AppearanceForm.defaults
        form.defaultPathColor = "#123456"
        form.speedBandPalette = "OFF"
        XCTAssertTrue(form.isCustomized)
        form.choose(scheme: "HIGH_CONTRAST")
        XCTAssertFalse(form.isCustomized)
        XCTAssertTrue(form.pathOutlineEnabled)
        XCTAssertEqual(form.pathWidth, 6)
        XCTAssertEqual(form.resolved.activePathColor, "#ddaa33")
        XCTAssertEqual(form.speedBandSwatches("OFF"), ["#ddaa33"])
        XCTAssertEqual(form.speedBandSwatches("DEFAULT"), ["#ef4444", "#f59e0b", "#22c55e"])

        var plain = AppearanceForm.defaults
        plain.choose(scheme: "DEFAULT")
        XCTAssertFalse(plain.pathOutlineEnabled, "only color vision presets turn the outline on")
    }

    func testHexColorsAreNormalized() {
        XCTAssertEqual(AppearanceForm.hex("#ABCDEF"), "#abcdef")
        XCTAssertEqual(AppearanceForm.hex("abcdef"), "#abcdef")
        XCTAssertEqual(AppearanceForm.hex("#abc"), "")
        XCTAssertEqual(AppearanceForm.hex(nil), "")
    }

    func testAnAccountDeletionIsConfirmedWithThePasswordOrTheEmail() throws {
        var withPassword = AccountDeletion(hasPassword: true, email: "me@example.com")
        XCTAssertFalse(withPassword.isConfirmed)
        withPassword.confirmation = " secret "
        XCTAssertTrue(withPassword.isConfirmed)
        XCTAssertEqual(
            try JSONSerialization.jsonObject(with: withPassword.request()) as? [String: String], ["password": " secret "])

        var singleSignOn = AccountDeletion(hasPassword: false, email: "me@example.com")
        singleSignOn.confirmation = "you@example.com"
        XCTAssertFalse(singleSignOn.isConfirmed)
        singleSignOn.confirmation = " Me@example.com "
        XCTAssertTrue(singleSignOn.isConfirmed)
        XCTAssertEqual(
            try JSONSerialization.jsonObject(with: singleSignOn.request()) as? [String: String], ["email": "Me@example.com"])
        XCTAssertFalse(AccountDeletion(hasPassword: false, email: "").isConfirmed, "the email isn't known")
    }
}
