import XCTest

@testable import TrackerCore

final class ConnectedAppsTests: XCTestCase {
    // MARK: Notifications

    func testNotificationSettingsRoundTripTheServerDocument() throws {
        // `GET /notifications/preferences` of the local dev backend.
        let json =
            #"{"gpsHealthEnabled":false,"gpsSilenceMinutes":60,"gpsHealth":{"inAppEnabled":true,"appriseEnabled":false,"routingMode":"URLS","destination":null,"appriseConfigKey":null,"appriseTag":null},"rewindEnabled":false,"rewind":{"inAppEnabled":true,"appriseEnabled":false,"routingMode":"URLS","destination":null,"appriseConfigKey":null,"appriseTag":null},"whatsNewEnabled":true}"#
        var settings: NotificationSettings = try GeoPulseClient.decode(Data(json.utf8))
        XCTAssertEqual(settings, NotificationSettings())
        settings.gpsHealthEnabled = true
        settings.gpsSilenceMinutes = 120
        settings.gpsHealth.appriseEnabled = true
        settings.gpsHealth.destination = "tgram://token/chat"
        let body = try object(GeoPulseClient.encode(settings))
        XCTAssertEqual(body["gpsSilenceMinutes"] as? Int, 120)
        let channel = try XCTUnwrap(body["gpsHealth"] as? [String: Any])
        XCTAssertEqual(channel["routingMode"] as? String, "URLS")
        XCTAssertEqual(channel["destination"] as? String, "tgram://token/chat")
        XCTAssertEqual(body["whatsNewEnabled"] as? Bool, true)
    }

    func testAMissingSilenceThresholdIsAnHour() throws {
        let settings: NotificationSettings = try GeoPulseClient.decode(Data(#"{"gpsSilenceMinutes":0}"#.utf8))
        XCTAssertEqual(settings.gpsSilenceMinutes, 60)
        XCTAssertTrue(settings.whatsNewEnabled)
    }

    func testSilenceTexts() {
        XCTAssertEqual(NotificationSettings.silenceText(1), "1 minute")
        XCTAssertEqual(NotificationSettings.silenceText(90), "90 minutes")
        XCTAssertEqual(NotificationSettings.silenceText(120), "2 hours")
        XCTAssertEqual(NotificationSettings.silenceText(10_080), "7 days")
        XCTAssertEqual(NotificationSettings.silenceChoices(including: 45).filter { $0 == 45 }.count, 1)
        XCTAssertEqual(NotificationSettings.silenceChoices(including: 60), NotificationSettings.silenceChoices(including: 60).sorted())
    }

    // MARK: Immich

    func testImmichKeepsTheStoredKeyWithTheMask() throws {
        // `GET /integrations/immich` of the local dev backend.
        let settings: ImmichSettings = try GeoPulseClient.decode(
            Data(#"{"serverUrl":"http://127.0.0.1:2283","enabled":true,"apiKey":"********"}"#.utf8))
        var form = ImmichForm(settings)
        XCTAssertTrue(form.keyStored)
        XCTAssertEqual(form.apiKey, "", "the mask never lands in the field")
        XCTAssertTrue(form.problems.isEmpty)
        XCTAssertEqual(try object(form.request())["apiKey"] as? String, "********")
        XCTAssertTrue(try object(form.testRequest())["apiKey"] is NSNull, "the server tests the stored key")
        form.apiKey = " new-key "
        XCTAssertEqual(try object(form.request())["apiKey"] as? String, "new-key")
        form.enabled = false
        XCTAssertEqual(try object(form.request())["enabled"] as? Bool, false)
    }

    func testImmichNeedsAURLAndAKeyToSave() {
        var form = ImmichForm(nil)
        form.enabled = true
        XCTAssertEqual(form.problems[.serverUrl], "Server URL is required when the integration is on")
        XCTAssertEqual(form.problems[.apiKey], "API key is required when the integration is on")
        form.serverUrl = "photos.example.com"
        XCTAssertEqual(form.problems[.serverUrl], "Enter a valid URL, like https://photos.example.com")
        form.serverUrl = "https://photos.example.com"
        form.apiKey = "k"
        XCTAssertTrue(form.problems.isEmpty)
        XCTAssertTrue(form.canTest)
        // The server refuses a save without both, even switched off.
        let off = ImmichForm(nil)
        XCTAssertNotNil(off.problems[.serverUrl])
    }

    func testConnectionTestMessages() throws {
        // The dev backend's answers.
        let timeout: ConnectionTestResult = try GeoPulseClient.decode(
            Data(
                #"{"success":false,"status":"CONNECTION_TIMEOUT","details":"Unable to connect to the server. Please check the URL and network connection"}"#
                    .utf8))
        XCTAssertFalse(timeout.succeeded)
        XCTAssertEqual(timeout.message, "The connection timed out.")
        XCTAssertEqual(timeout.detail, "Unable to connect to the server. Please check the URL and network connection")
        let connected: ConnectionTestResult = try GeoPulseClient.decode(
            Data(#"{"success":true,"status":"CONNECTED","totalAssets":12345}"#.utf8))
        XCTAssertEqual(connected.message, "Connected.")
        XCTAssertEqual(connected.detail, "12,345 photos and videos")
    }

    // MARK: Memos

    func testMemosNotSetUpAnswers204() async throws {
        let transport = RouteRecorder(["GET /geopulse/api/v1/integrations/memos": { _ in HTTPResult(status: 204) }])
        let config = try await testClient(transport).memosConfig()
        XCTAssertNil(config)
        let form = MemosForm(config)
        XCTAssertFalse(form.enabled)
        XCTAssertEqual(form.defaultSaveDestination, "GEOPULSE")
        XCTAssertEqual(form.defaultVisibility, "PRIVATE")
        XCTAssertTrue(form.searchCacheEnabled)
        XCTAssertTrue(form.problems.isEmpty, "off needs nothing")
        let body = try object(form.request())
        XCTAssertTrue(body["serverUrl"] is NSNull)
        XCTAssertTrue(body["apiKey"] is NSNull)
    }

    func testMemosTagsAreNormalizedLikeTheWeb() throws {
        XCTAssertEqual(MemosForm.tags([" #travel", "##travel", "", "food", " food "]), ["travel", "food"])
        var form = MemosForm(
            MemosConfig(
                serverUrl: "https://memos.example.com", apiKey: secretMask, enabled: true,
                includeTags: ["#a"], excludeTags: []))
        XCTAssertEqual(form.includeTags, ["a"])
        form.excludeTags = ["#private", "private"]
        let body = try object(form.request())
        XCTAssertEqual(body["excludeTags"] as? [String], ["private"])
        XCTAssertEqual(body["apiKey"] as? String, secretMask)
    }

    // MARK: AI

    func testAISettingsFromTheServerAndTheirBody() throws {
        // `GET /integrations/ai` of the local dev backend.
        let settings: AISettings = try GeoPulseClient.decode(
            Data(#"{"enabled":false,"openaiApiUrl":"https://api.openai.com/v1","openaiApiKeyConfigured":false,"apiKeyRequired":true}"#.utf8)
        )
        var form = AIForm(settings, defaultSystemMessage: "You are a location data analysis assistant.")
        XCTAssertEqual(form.systemMessage, "You are a location data analysis assistant.")
        XCTAssertFalse(form.modelMissing)
        form.enabled = true
        XCTAssertTrue(form.modelMissing, "turning it on needs a model")
        form.model = "gpt-6-luna"
        form.reasoningEffort = "none"
        let original = AIForm(settings, defaultSystemMessage: "You are a location data analysis assistant.")
        XCTAssertTrue(form.differs(from: original))
        var body = try object(form.request())
        XCTAssertEqual(body["openaiModel"] as? String, "gpt-6-luna")
        XCTAssertEqual(body["reasoningEffort"] as? String, "none")
        XCTAssertNil(body["openaiApiKey"], "no key typed: the stored one stays")
        form.apiKey = "sk-new"
        body = try object(form.request())
        XCTAssertEqual(body["openaiApiKey"] as? String, "sk-new")
        form.apiKeyRequired = false
        XCTAssertNil(try object(form.request())["openaiApiKey"], "a key isn't sent to a server that needs none")
        form.systemMessage = "  "
        XCTAssertTrue(try object(form.request())["customSystemMessage"] is NSNull, "empty brings the default back")
    }

    func testAITestListsModels() async throws {
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/integrations/ai/connection-tests": { _ in
                jsonResult(["gpt-6-luna", "gpt-6-mini"])
            }
        ])
        let models = try await testClient(transport).testAI(AIForm(nil))
        XCTAssertEqual(models, ["gpt-6-luna", "gpt-6-mini"])
        let body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["openaiApiUrl"] as? String, "https://api.openai.com/v1")
        XCTAssertEqual(body["isApiKeyNeeded"] as? Bool, true)
    }

    // MARK: MCP

    func testMCPAddressIsOnTheServersOrigin() {
        XCTAssertEqual(
            MCPSetup.serverURL(for: URL(string: "https://geo.example.com/geopulse")!)?.absoluteString,
            "https://geo.example.com/mcp")
        XCTAssertEqual(MCPSetup.serverURL(for: URL(string: "http://localhost:8080")!)?.absoluteString, "http://localhost:8080/mcp")
    }

    func testMCPSnippetsLikeTheWeb() throws {
        let url = "https://geo.example.com/mcp"
        XCTAssertEqual(
            MCPSetup.snippet(.claudeCode, serverURL: url, token: nil),
            #"claude mcp add --transport http geopulse https://geo.example.com/mcp --header "Authorization: Bearer YOUR_API_TOKEN""#)
        XCTAssertEqual(
            MCPSetup.snippet(.other, serverURL: url, token: "gp_secret"),
            "URL:    https://geo.example.com/mcp\nHeader: Authorization: Bearer gp_secret")
        let desktop = try object(Data(MCPSetup.snippet(.claudeDesktop, serverURL: url, token: "gp_secret").utf8))
        let server = try XCTUnwrap((desktop["mcpServers"] as? [String: Any])?["geopulse"] as? [String: Any])
        XCTAssertEqual(server["args"] as? [String], ["-y", "mcp-remote@latest", url, "--header", "Authorization:${MCP_TOKEN}"])
        XCTAssertEqual((server["env"] as? [String: String])?["MCP_TOKEN"], "Bearer gp_secret")
        XCTAssertEqual(MCPSetup.tokenName(.claudeDesktop), "MCP (Claude Desktop)")
    }
}
