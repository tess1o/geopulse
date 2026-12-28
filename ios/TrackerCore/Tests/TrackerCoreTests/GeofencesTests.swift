import XCTest

@testable import TrackerCore

final class GeofencesTests: XCTestCase {
    private static let me = "11111111-1111-1111-1111-111111111111"
    private static let friend = "22222222-2222-2222-2222-222222222222"

    // MARK: Rules

    func testRulesDecodeAndSaveTheWholeRule() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/geofences/rules": { _ in jsonResult([Self.rule]) },
            "POST /geopulse/api/v1/geofences/rules": { _ in jsonResult(Self.rule, status: 201) },
            "PATCH /geopulse/api/v1/geofences/rules/7": { _ in jsonResult(Self.rule) },
            "DELETE /geopulse/api/v1/geofences/rules/7": { _ in HTTPResult(status: 204) }
        ])
        let client = testClient(transport)
        let rules = try await client.geofenceRules()
        let rule = try XCTUnwrap(rules.first)
        XCTAssertEqual(rule.subjects.map(\.userId), [Self.me, Self.friend], "Subject ids are compared lowercased")
        XCTAssertEqual(rule.bounds, GeofenceBounds(south: 50.449, west: 30.521, north: 50.452, east: 30.526))
        XCTAssertEqual(rule.eventsSummary, "Enter / Leave")
        XCTAssertEqual(rule.leaveTemplateId, 4)
        XCTAssertNil(rule.enterTemplateId)

        // Pausing sends every field: a PATCH without the templates would reset them to the defaults.
        _ = try await client.setGeofenceRule(rule, status: .paused)
        let paused = try XCTUnwrap(transport.body())
        XCTAssertEqual(transport.last?.httpMethod, "PATCH")
        XCTAssertEqual(paused["status"] as? String, "PAUSED")
        XCTAssertEqual(paused["leaveTemplateId"] as? Int, 4)
        XCTAssertTrue(paused["enterTemplateId"] is NSNull)
        XCTAssertEqual(paused["subjectUserIds"] as? [String], [Self.me, Self.friend])
        XCTAssertEqual(paused["northEastLat"] as? Double, 50.452)
        XCTAssertEqual(paused["southWestLon"] as? Double, 30.521)
        XCTAssertEqual(paused["cooldownSeconds"] as? Int, 600)

        var draft = GeofenceRuleDraft(meId: Self.me.uppercased())
        XCTAssertEqual(draft.subjectIds, [Self.me])
        XCTAssertEqual(draft.problem, "Enter a name.")
        draft.name = "  Office "
        XCTAssertEqual(draft.problem, "Draw the area on the map.")
        draft.bounds = GeofenceBounds((50.4521234567, 30.5269999999), (50.449, 30.521))
        draft.monitorEnter = false
        draft.monitorLeave = false
        XCTAssertEqual(draft.problem, "Turn on Enter, Leave or both.")
        draft.monitorLeave = true
        draft.cooldown = "-5"
        XCTAssertEqual(draft.problems[.cooldown], "Enter a whole number of seconds.")
        draft.cooldown = "0"
        draft.toggle(subject: Self.me)
        XCTAssertEqual(draft.problem, "Choose at least one person to watch.")
        draft.toggle(subject: Self.friend.uppercased())
        XCTAssertNil(draft.problem)

        _ = try await client.createGeofenceRule(draft)
        let created = try XCTUnwrap(transport.body())
        XCTAssertEqual(transport.last?.httpMethod, "POST")
        XCTAssertEqual(created["name"] as? String, "Office")
        XCTAssertNil(created["status"], "The create request has no status")
        XCTAssertEqual(created["northEastLat"] as? Double, 50.452123, "Rounded to 6 decimals like the web")
        XCTAssertEqual(created["northEastLon"] as? Double, 30.527)
        XCTAssertEqual(created["monitorEnter"] as? Bool, false)
        XCTAssertEqual(created["subjectUserIds"] as? [String], [Self.friend])

        // A rule created paused is paused right after.
        draft.status = .paused
        _ = try await client.createGeofenceRule(draft)
        XCTAssertEqual(transport.requests.suffix(2).map(\.httpMethod), ["POST", "PATCH"])
        XCTAssertEqual(transport.body()?["status"] as? String, "PAUSED")

        try await client.deleteGeofenceRule(id: 7)
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
    }

    func testBoundsFromAnyTwoCorners() {
        let bounds = GeofenceBounds((51.5, -0.1), (51.49, -0.12))
        XCTAssertEqual(bounds, GeofenceBounds(south: 51.49, west: -0.12, north: 51.5, east: -0.1))
        XCTAssertEqual(bounds.size.height, 1113.2, accuracy: 0.1)
        XCTAssertEqual(bounds.size.width, 1386, accuracy: 2)
        XCTAssertTrue(bounds.contains(latitude: 51.495, longitude: -0.11))
        XCTAssertFalse(bounds.contains(latitude: 51.51, longitude: -0.11))
        XCTAssertEqual(bounds.corners.count, 4)
    }

    func testSubjectsAreMeFriendsWhoShareAndUnavailableOnesOfTheRule() throws {
        let rule: GeofenceRule = try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: Self.rule))
        let friends = [
            Friend(
                friendId: "33333333-3333-3333-3333-333333333333", email: "zed@example.com", fullName: "Zed",
                friendSharesLiveLocation: true),
            Friend(
                friendId: "44444444-4444-4444-4444-444444444444", email: "hidden@example.com", fullName: "Hidden",
                friendSharesLiveLocation: false),
            Friend(
                friendId: "55555555-5555-5555-5555-555555555555", email: "amy@example.com", fullName: " ",
                friendSharesLiveLocation: true)
        ]
        let options = GeofenceSubjectOption.options(meId: Self.me, meName: "Tess", friends: friends, keeping: rule)
        XCTAssertEqual(options.map(\.name), ["Tess", "amy@example.com", "Zed", "Peter"])
        XCTAssertEqual(options.map(\.unavailable), [false, false, false, true])
        XCTAssertTrue(options[0].isMe)
    }

    // MARK: Templates

    func testTemplateChoiceFollowsTheServer() throws {
        let templates: [GeofenceTemplate] = try GeoPulseClient.decode(
            JSONSerialization.data(withJSONObject: [
                Self.template, ["id": 5, "name": "Old", "enabled": false, "defaultForLeave": true, "sendInApp": true]
            ]))
        XCTAssertEqual(GeofenceTemplateChoice.automaticTitle(for: .enter, in: templates), "Default (Arrivals)")
        XCTAssertEqual(
            GeofenceTemplateChoice.automaticTitle(for: .leave, in: templates), "Event list only",
            "A disabled default isn't used")
        XCTAssertEqual(GeofenceTemplateChoice.title(5, for: .leave, in: templates), "Old (disabled)")
        let seeded: [GeofenceTemplate] = try GeoPulseClient.decode(
            JSONSerialization.data(withJSONObject: [
                ["id": 1, "name": "In-App Leave (Default)", "enabled": true, "defaultForLeave": true, "sendInApp": true]
            ]))
        XCTAssertEqual(
            GeofenceTemplateChoice.automaticTitle(for: .leave, in: seeded), "In-App Leave (Default)",
            "GeoPulse's own defaults already say they are the default")
        XCTAssertEqual(GeofenceTemplateChoice.title(99, for: .leave, in: templates), "Unknown template")
        XCTAssertEqual(
            GeofenceTemplateChoice.resolved(5, for: .enter, in: templates)?.name, "Arrivals",
            "A disabled choice falls back to the default")
        XCTAssertNil(GeofenceTemplateChoice.resolved(nil, for: .leave, in: templates))
        XCTAssertEqual(templates[0].routeSummary, "tgram://*** (+1 more)")
        XCTAssertEqual(templates[1].routeSummary, "In-app only")
    }

    func testTemplateChecksMatchTheWebAndServer() {
        var draft = GeofenceTemplateDraft(appriseEnabled: true)
        draft.name = "Alerts"
        XCTAssertNil(draft.problem(appriseEnabled: true))
        draft.sendInApp = false
        XCTAssertNotNil(draft.problems(appriseEnabled: true)[.channels])
        draft.enabled = false
        XCTAssertNil(draft.problem(appriseEnabled: true), "A disabled template needs no channel")
        draft.enabled = true
        draft.sendExternal = true
        XCTAssertEqual(draft.problems(appriseEnabled: true)[.destination], "Add at least one destination URL, or turn Apprise off.")
        draft.destination = "tgram://a/b, discord://c"
        XCTAssertEqual(
            draft.problems(appriseEnabled: true)[.destination],
            "Line 1 has more than one URL. Put each destination on its own line.")
        draft.destination = "tgram://a/b\n\n  not a url "
        XCTAssertEqual(draft.problems(appriseEnabled: true)[.destination], "Line 2 isn't a URL (scheme://…).")
        draft.destination = "tgram://a/b\ndiscord://c"
        XCTAssertNil(draft.problem(appriseEnabled: true))
        XCTAssertNotNil(draft.problem(appriseEnabled: false), "Without Apprise only the app can deliver")
        draft.routing = .keyTag
        XCTAssertEqual(draft.problems(appriseEnabled: true)[.configKey], "Enter the Apprise config key.")
        XCTAssertEqual(draft.testProblem, "Enter the Apprise config key first.")
        draft.configKey = "family"
        XCTAssertNil(draft.problem(appriseEnabled: true))

        draft.titleTemplate = "{{ subjectName }} {{eventVerb}} {{place}}"
        XCTAssertEqual(draft.problems(appriseEnabled: true)[.title], "The title uses unknown placeholders: place.")
        draft.titleTemplate = "{{subjectName}} {{eventVerb"
        XCTAssertEqual(draft.problems(appriseEnabled: true)[.title], "The title has a broken placeholder. Write it as {{name}}.")
        draft.titleTemplate = "{{ subjectName }} {{eventVerb}} {{geofenceName}}"
        XCTAssertNil(draft.problem(appriseEnabled: true))
        XCTAssertEqual(draft.preview(.leave, subject: "Tess", timestamp: "now").title, "Tess left Home")
        XCTAssertEqual(
            draft.preview(.enter, subject: "Tess", timestamp: "now").body, "Tess entered geofence 'Home' at now",
            "A blank message uses the server's wording")
        XCTAssertEqual(GeofenceTemplateDraft.render("{{lat}},{{lon}} {{unknown}}!", ["lat": "1", "lon": "2"]), "1,2 !")
    }

    func testTemplateRequestsKeepOnlyTheChosenRoute() async throws {
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/geofences/templates": { _ in jsonResult(Self.template, status: 201) },
            "PATCH /geopulse/api/v1/geofences/templates/3": { _ in jsonResult(Self.template) },
            "DELETE /geopulse/api/v1/geofences/templates/3": { _ in HTTPResult(status: 204) },
            "GET /geopulse/api/v1/geofences/templates": { _ in jsonResult([Self.template]) },
            "GET /geopulse/api/v1/geofences/templates/capabilities": { _ in
                jsonResult(["appriseEnabled": true, "appriseConfigured": false])
            },
            "POST /geopulse/api/v1/geofences/templates/connection-tests": { _ in
                jsonResult(["success": false, "statusCode": 424, "detail": "Bad token"])
            }
        ])
        let client = testClient(transport)
        let capabilities = try await client.geofenceDeliveryCapabilities()
        XCTAssertEqual(capabilities, GeofenceDeliveryCapabilities(appriseEnabled: true, appriseConfigured: false))
        let templates = try await client.geofenceTemplates()
        let template = try XCTUnwrap(templates.first)
        XCTAssertEqual(template.externalRoutingMode, .urls)

        var draft = GeofenceTemplateDraft(editing: template, appriseEnabled: true)
        XCTAssertTrue(draft.sendExternal)
        XCTAssertEqual(draft.name, "Arrivals")
        draft.routing = .keyTag
        draft.configKey = " family-key "
        draft.tag = " kids "
        _ = try await client.updateGeofenceTemplate(id: 3, draft, capabilities: capabilities)
        var body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["externalRoutingMode"] as? String, "KEY_TAG")
        XCTAssertEqual(body["appriseConfigKey"] as? String, "family-key")
        XCTAssertEqual(body["appriseTag"] as? String, "kids")
        XCTAssertEqual(body["destination"] as? String, "", "Only the chosen route is kept")

        // Apprise off while it isn't configured: an edit keeps the stored route for later.
        draft.sendExternal = false
        draft.routing = .urls
        _ = try await client.updateGeofenceTemplate(id: 3, draft, capabilities: capabilities)
        body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["destination"] as? String, "tgram://token/chat\ndiscord://hook")
        XCTAssertEqual(body["appriseConfigKey"] as? String, "family-key")

        // A new template without Apprise: nothing external.
        var new = GeofenceTemplateDraft(appriseEnabled: false)
        new.name = " In-app "
        new.destination = "tgram://ignored"
        new.defaultForEnter = true
        _ = try await client.createGeofenceTemplate(new, capabilities: GeofenceDeliveryCapabilities())
        body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["name"] as? String, "In-app")
        XCTAssertEqual(body["destination"] as? String, "")
        XCTAssertEqual(body["externalRoutingMode"] as? String, "URLS")
        XCTAssertEqual(body["defaultForEnter"] as? Bool, true)
        XCTAssertEqual(body["sendInApp"] as? Bool, true)

        var test = GeofenceTemplateDraft(appriseEnabled: true)
        test.destination = " tgram://a/b \n"
        test.bodyTemplate = "{{subjectName}} at {{timestamp}}"
        let result = try await client.testGeofenceTemplate(test, subject: "Tess", timestamp: "24 Mar 02:04")
        XCTAssertEqual(result, GeofenceTestResult(success: false, statusCode: 424, detail: "Bad token"))
        body = try XCTUnwrap(transport.body())
        XCTAssertEqual(body["destination"] as? String, "tgram://a/b")
        XCTAssertEqual(body["body"] as? String, "Tess at 24 Mar 02:04")
        XCTAssertEqual(body["title"] as? String, "Geofence Alert: Home")

        try await client.deleteGeofenceTemplate(id: 3)
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
    }

    // MARK: Events

    func testEventsFilterPageAndMarkSeen() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/geofences/events": { _ in
                jsonResult(["items": [Self.event], "page": 0, "size": 50, "totalElements": 51, "totalPages": 2])
            },
            "GET /geopulse/api/v1/geofences/events/unread-count": { _ in jsonResult(["count": 3]) },
            "PATCH /geopulse/api/v1/geofences/events/9/read-status": { _ in
                var seen = Self.event
                seen["seen"] = true
                seen["seenAt"] = "2027-01-15T08:31:00Z"
                return jsonResult(seen)
            },
            "PATCH /geopulse/api/v1/geofences/events/read-status": { _ in jsonResult(["updatedCount": 2]) }
        ])
        let client = testClient(transport)
        var filter = GeofenceEventFilter()
        filter.unreadOnly = true
        filter.period = .day
        filter.eventType = .leave
        filter.subjectId = Self.friend
        filter.newestFirst = false
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let page = try await client.geofenceEvents(filter, page: 1, size: 500, now: now)
        XCTAssertTrue(page.hasMore)
        XCTAssertEqual(page.totalElements, 51)
        XCTAssertEqual(transport.query("page"), "1")
        XCTAssertEqual(transport.query("size"), "200", "The server pages at most 200")
        XCTAssertEqual(transport.query("sortDirection"), "asc")
        XCTAssertEqual(transport.query("unreadOnly"), "true")
        XCTAssertEqual(transport.query("eventTypes"), "LEAVE")
        XCTAssertEqual(transport.query("subjectUserIds"), Self.friend)
        XCTAssertEqual(transport.query("from"), "2027-01-14T08:00:00Z")
        XCTAssertNil(transport.query("to"))

        let event = try XCTUnwrap(page.items.first)
        XCTAssertEqual(event.headline, "Peter left Office")
        XCTAssertEqual(event.deliveryStatus, .failed)
        XCTAssertFalse(event.seen)
        XCTAssertEqual(event.pointLat, 50.45)

        let unread = try await client.geofenceUnreadCount()
        XCTAssertEqual(unread, 3)
        let seen = try await client.markGeofenceEventSeen(id: 9)
        XCTAssertTrue(seen.seen)
        let updated = try await client.markAllGeofenceEventsSeen()
        XCTAssertEqual(updated, 2)

        _ = try await client.geofenceEvents(GeofenceEventFilter(), page: 0, now: now)
        XCTAssertNil(transport.query("from"))
        XCTAssertNil(transport.query("eventTypes"))
        XCTAssertEqual(transport.query("sortDirection"), "desc")
    }

    func testSearchOpensTheNativePage() {
        XCTAssertEqual(GlobalSearch.pages("geofences", access: .init(signedIn: true)).first?.target, .page(.app(.geofences)))
    }

    // MARK: Fixtures

    private static let rule: [String: Any] = [
        "id": 7, "name": "Office", "ownerUserId": me,
        "subjects": [["userId": me.uppercased(), "displayName": "Tess"], ["userId": friend, "displayName": "Peter"]],
        "northEastLat": 50.452, "northEastLon": 30.526, "southWestLat": 50.449, "southWestLon": 30.521,
        "monitorEnter": true, "monitorLeave": true, "cooldownSeconds": 600, "enterTemplateId": NSNull(), "leaveTemplateId": 4,
        "status": "ACTIVE", "createdAt": "2026-12-01T10:00:00Z", "updatedAt": "2026-12-02T10:00:00.123456Z"
    ]

    private static let template: [String: Any] = [
        "id": 3, "name": "Arrivals", "destination": "tgram://token/chat\ndiscord://hook", "externalRoutingMode": "URLS",
        "appriseConfigKey": NSNull(), "appriseTag": NSNull(), "titleTemplate": "{{subjectName}} {{eventVerb}} {{geofenceName}}",
        "bodyTemplate": "", "defaultForEnter": true, "defaultForLeave": false, "enabled": true, "sendInApp": true
    ]

    private static let event: [String: Any] = [
        "id": 9, "ruleId": 7, "ruleName": "Office", "subjectUserId": friend, "subjectDisplayName": "Peter",
        "eventType": "LEAVE", "occurredAt": "2027-01-15T08:30:00Z", "title": "Peter left Office", "message": "At 08:30",
        "deliveryStatus": "FAILED", "deliveryAttempts": 3, "lastDeliveryError": "Apprise returned 500",
        "pointId": 12345, "pointLat": 50.45, "pointLon": 30.52, "seenAt": NSNull(), "seen": false
    ]
}
