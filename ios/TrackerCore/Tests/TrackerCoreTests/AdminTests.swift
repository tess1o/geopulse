import XCTest

@testable import TrackerCore

final class AdminTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)

    func testDashboardHealthMatchesTheWebRules() throws {
        let json: [String: Any] = [
            "totalUsers": 4, "activeUsers24h": 2, "totalGpsPoints": 1_250_000, "gpsActivity24h": 300,
            "weatherStatus": ["enabled": true, "providerHealth": ["status": "PROVIDER_QUOTA_EXCEEDED"]],
            "health": [
                "backup": ["scheduled": false, "latestBackupAt": "2027-01-10T08:00:00.123456Z", "healthMaxAgeDays": 3, "stale": true],
                "ingestion": ["latestReceivedAt": "2027-01-10T08:00:00Z", "pointsLast24h": 0],
                "geocoding": [
                    "status": "HEALTHY",
                    "providers": [
                        ["name": "photon", "displayName": "Photon", "primary": false, "fallback": false, "status": "UNKNOWN"],
                        [
                            "name": "nominatim", "displayName": "Nominatim", "primary": true, "fallback": false, "status": "HEALTHY",
                            "lastSuccessAt": "2027-01-15T07:00:00Z"
                        ]
                    ]
                ],
                "mapMatching": ["enabled": true, "configured": true, "status": ["worker": ["lastError": "timeout"]]],
                "security": ["warnings": ["SCHEDULED_BACKUPS_DISABLED"]]
            ]
        ]
        let dashboard: AdminDashboard = try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: json))
        XCTAssertEqual(dashboard.totalGpsPoints, 1_250_000)
        XCTAssertEqual(
            dashboard.warnings(now: now),
            [
                "Scheduled backups are disabled",
                "Latest backup is older than the configured 3-day limit",
                "GPS ingestion has been inactive for over 24 hours",
                "No reverse-geocoding fallback configured",
                "Map matching needs attention"
            ])
        let cards = dashboard.healthCards(now: now) { _ in "DATE" }
        XCTAssertEqual(cards.map(\.kind), AdminHealthCard.Kind.allCases)
        XCTAssertEqual(cards[0].status, "Stale")
        XCTAssertEqual(cards[0].detail, "Latest backup DATE (older than 3 days)")
        XCTAssertEqual(cards[2].providers.map(\.name), ["Nominatim", "Photon"], "The primary provider comes first")
        XCTAssertEqual(cards[2].providers.first?.role, "Primary")
        XCTAssertEqual(cards[2].detail, "No fallback provider.")
        XCTAssertEqual(cards[3].severity, .warning)
        XCTAssertEqual(cards[3].detail, "Provider Quota Exceeded")
        XCTAssertEqual(dashboard.mapMatchingBadge, "BLOCKED")
        XCTAssertEqual(cards[4].status, "Blocked")
        XCTAssertEqual(cards[5].status, "Action Needed")

        let empty: AdminDashboard = try GeoPulseClient.decode(
            Data(#"{"totalUsers":0,"activeUsers24h":0,"totalGpsPoints":0,"gpsActivity24h":0}"#.utf8))
        XCTAssertEqual(empty.warnings(now: now), [], "No health known, nothing to warn about")
        XCTAssertEqual(empty.healthCards { _ in "" }, [])
    }

    func testUsersListDetailsAndChanges() async throws {
        let user: [String: Any] = [
            "id": "u1", "email": "ann@example.com", "fullName": "Ann", "role": "USER", "active": false,
            "createdAt": "2026-01-01T00:00:00Z", "gpsPointsCount": 12,
            "deletion": ["status": "RUNNING", "phase": "GPS_POINTS", "deletedGpsPoints": 12000]
        ]
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/admin/users": { _ in
                jsonResult(["items": [user], "page": 0, "size": 25, "totalElements": 26, "totalPages": 2])
            },
            "GET /geopulse/api/v1/admin/users/u1": { _ in jsonResult(user.merging(["hasPassword": true, "timezone": "Europe/Kyiv"]) { $1 })
            },
            "PUT /geopulse/api/v1/admin/users/u1/status": { _ in HTTPResult(status: 200) },
            "PUT /geopulse/api/v1/admin/users/u1/role": { _ in HTTPResult(status: 200) },
            "POST /geopulse/api/v1/admin/users/u1/password-resets": { _ in jsonResult(["temporaryPassword": "Temp-123"]) },
            "DELETE /geopulse/api/v1/admin/users/u1": { _ in jsonResult(["status": "QUEUED", "phase": "WAITING"], status: 202) },
            "POST /geopulse/api/v1/admin/users/u1/deletion/retries": { _ in jsonResult(["status": "QUEUED"]) },
            "GET /geopulse/api/v1/admin/api-tokens": { _ in jsonResult(["items": [["id": "t1", "name": "HA", "status": "ACTIVE"]]]) },
            "DELETE /geopulse/api/v1/admin/api-tokens/t1": { _ in HTTPResult(status: 204) }
        ])
        let client = testClient(transport, now: now)
        let page = try await client.adminUsers(search: "  ann ", page: 0)
        XCTAssertEqual(transport.query("search"), "ann")
        XCTAssertEqual(transport.query("sortDirection"), "desc")
        XCTAssertTrue(page.hasMore)
        XCTAssertEqual(page.items.first?.active, false)
        XCTAssertEqual(page.items.first?.deletion?.progress, "Deleting GPS points · \(Int64(12000).formatted()) GPS points deleted")

        let details = try await client.adminUser(id: "u1")
        XCTAssertEqual(details.hasPassword, true)
        XCTAssertEqual(details.timezone, "Europe/Kyiv")

        try await client.setUserActive(id: "u1", active: true)
        XCTAssertEqual(transport.body()?["active"] as? Bool, true)
        try await client.setUserRole(id: "u1", role: "ADMIN")
        XCTAssertEqual(transport.body()?["role"] as? String, "ADMIN")
        let password = try await client.resetUserPassword(id: "u1")
        XCTAssertEqual(password, "Temp-123")
        let deletion = try await client.deleteUser(id: "u1")
        XCTAssertEqual(deletion.title, "Queued for deletion")
        _ = try await client.retryUserDeletion(id: "u1")

        let tokens = try await client.userAPITokens(userId: "u1")
        XCTAssertEqual(transport.query("userId"), "u1")
        XCTAssertEqual(tokens.items.first?.name, "HA")
        try await client.adminRevokeAPIToken(id: "t1")
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
    }

    func testLegacyIsActiveKeyIsRead() throws {
        let user: AdminUser = try GeoPulseClient.decode(Data(#"{"id":"u","email":"e","role":"ADMIN","isActive":false}"#.utf8))
        XCTAssertFalse(user.active)
        XCTAssertTrue(user.isAdmin)
    }

    func testInvitationsAndTheirLinks() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/admin/invitations": { _ in
                jsonResult([
                    "items": [
                        [
                            "id": "i1", "token": "tok", "status": "PENDING", "expiresAt": "2027-02-01T00:00:00Z",
                            "createdBy": ["email": "admin@example.com"]
                        ]
                    ], "totalPages": 1
                ])
            },
            "GET /geopulse/api/v1/admin/invitations/base-url": { _ in jsonResult(["baseUrl": ""]) },
            "POST /geopulse/api/v1/admin/invitations": { _ in
                jsonResult(
                    ["id": "i2", "token": "new", "baseUrl": "https://geo.example.org/", "expiresAt": "2027-02-01T00:00:00Z"], status: 201)
            },
            "DELETE /geopulse/api/v1/admin/invitations/i1": { _ in HTTPResult(status: 204) }
        ])
        let client = testClient(transport, now: now)
        let page = try await client.invitations(status: .pending)
        XCTAssertEqual(transport.query("status"), "PENDING")
        XCTAssertEqual(page.items.first?.createdBy?.email, "admin@example.com")
        let base = try await client.invitationBaseURL()
        XCTAssertNil(base, "An empty base URL means the server's own address")

        let created = try await client.createInvitation(expiresAt: Date(timeIntervalSince1970: 1_800_086_400))
        XCTAssertEqual(transport.body()?["expiresAt"] as? String, "2027-01-16T08:00:00Z")
        XCTAssertEqual(
            AdminInvitation.link(token: created.token, baseURL: created.baseUrl, server: client.serverURL)?.absoluteString,
            "https://geo.example.org/register/invite/new")
        XCTAssertEqual(
            AdminInvitation.link(token: "a/b", baseURL: nil, server: client.serverURL)?.absoluteString,
            "https://geo.example.com/register/invite/a%2Fb", "The web is served from the server's origin")
        _ = try await client.createInvitation(expiresAt: nil)
        XCTAssertEqual(transport.body()?.isEmpty, true)
        try await client.revokeInvitation(id: "i1")
    }

    func testOidcProviderFormAndCalls() async throws {
        let provider: [String: Any] = [
            "name": "keycloak", "displayName": "Keycloak", "enabled": true, "clientId": "geo",
            "hasClientSecret": true, "discoveryUrl": "https://id.example.org/.well-known/openid-configuration",
            "scopes": "openid profile email", "source": "DATABASE", "hasEnvironmentConfig": true
        ]
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/admin/oidc-providers": { _ in jsonResult([provider]) },
            "POST /geopulse/api/v1/admin/oidc-providers": { _ in jsonResult(provider, status: 201) },
            "PUT /geopulse/api/v1/admin/oidc-providers/keycloak": { _ in jsonResult(provider) },
            "DELETE /geopulse/api/v1/admin/oidc-providers/keycloak": { _ in HTTPResult(status: 204) },
            "POST /geopulse/api/v1/admin/oidc-providers/keycloak/connection-tests": { _ in
                jsonResult([
                    "success": false, "code": "OIDC_PROVIDER_CONNECTION_FAILED", "detail": "Failed to connect to OIDC provider",
                    "errorType": "IOException", "errorDetails": "connection refused"
                ])
            }
        ])
        let client = testClient(transport, now: now)
        let providers = try await client.adminOidcProviders()
        XCTAssertEqual(providers.first?.revertsToEnvironment, true)

        var draft = OidcProviderDraft()
        draft.name = "Key Cloak"
        draft.displayName = "Keycloak"
        draft.clientId = "geo"
        draft.discoveryUrl = "https://id.example.org/.well-known/openid-configuration"
        XCTAssertNotNil(draft.problem, "Spaces and capitals are not allowed in a name")
        draft.name = "keycloak"
        XCTAssertEqual(draft.problem, "Enter the client secret.")
        draft.clientSecret = "s3cret"
        XCTAssertNil(draft.problem)
        _ = try await client.createOidcProvider(draft)
        XCTAssertEqual(transport.body()?["name"] as? String, "keycloak")
        XCTAssertEqual(transport.body()?["clientSecret"] as? String, "s3cret")

        let stored: AdminOidcProvider = try GeoPulseClient.decode(JSONSerialization.data(withJSONObject: provider))
        var edit = OidcProviderDraft(editing: stored)
        XCTAssertNil(edit.problem, "Editing keeps the stored secret")
        edit.displayName = "Company SSO"
        _ = try await client.updateOidcProvider(name: "keycloak", edit)
        XCTAssertNil(transport.body()?["clientSecret"])
        XCTAssertNil(transport.body()?["name"])
        XCTAssertEqual(transport.body()?["displayName"] as? String, "Company SSO")

        _ = try await client.setOidcProviderEnabled(stored, enabled: false)
        XCTAssertEqual(transport.body()?["enabled"] as? Bool, false)
        XCTAssertEqual(transport.body()?["clientId"] as? String, "geo")

        let test = try await client.testOidcProvider(name: "keycloak")
        XCTAssertFalse(test.success)
        XCTAssertEqual(test.errorDetails, "connection refused")
        try await client.deleteOidcProvider(name: "keycloak")
    }

    func testAuditLogFiltersAndDetails() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/admin/audit-logs": { _ in
                jsonResult([
                    "items": [
                        [
                            "id": 7, "timestamp": "2027-01-15T08:00:00Z", "adminEmail": "Admin@Example.com",
                            "actionType": "OIDC_PROVIDER_UPDATED",
                            "targetType": "OIDC_PROVIDER", "targetId": "keycloak", "details": ["oldState": ["enabled": true], "count": 3]
                        ]
                    ], "totalPages": 1
                ])
            }
        ])
        let client = testClient(transport, now: now)
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "UTC")!
        var filter = AuditLogFilter(actionType: "SETTING_CHANGED", from: now, to: now)
        let page = try await client.auditLogs(filter, calendar: calendar)
        XCTAssertEqual(transport.query("actionType"), "SETTING_CHANGED")
        XCTAssertNil(transport.query("targetType"))
        XCTAssertEqual(transport.query("from"), "1799971200000", "From the start of the day")
        XCTAssertEqual(transport.query("to"), "1800057599999", "Through the end of the day")
        let entry = try XCTUnwrap(page.items.first)
        XCTAssertEqual(entry.actionTitle, "OIDC Provider Updated")
        XCTAssertEqual(entry.details?["count"]?.description, "3")
        XCTAssertEqual(entry.details?["oldState"]?.description, "{enabled: true}")
        filter.adminEmail = "admin@"
        XCTAssertTrue(filter.matches(entry))
        filter.adminEmail = "someone"
        XCTAssertFalse(filter.matches(entry))
    }

    func testRegenerationCampaigns() async throws {
        let campaign: [String: Any] = [
            "id": "c1", "campaignKey": "admin-1", "status": "ACTIVE", "source": "ADMIN",
            "totalUsers": 4, "pendingUsers": 1, "runningUsers": 1, "completedUsers": 1,
            "failedUsers": 1, "skippedUsers": 0, "affectedFrom": "2027-01-01T00:00:00Z"
        ]
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/admin/timeline-regeneration-campaigns": { _ in jsonResult([campaign]) },
            "GET /geopulse/api/v1/admin/timeline-regeneration-campaigns/c1": { _ in
                jsonResult([
                    "campaign": campaign, "inProgressUsers": [],
                    "failedUsers": [
                        ["id": 1, "email": "ann@example.com", "status": "FAILED", "attempts": 3, "lastError": "boom"]
                    ]
                ])
            },
            "POST /geopulse/api/v1/admin/timeline-regeneration-campaigns/preview": { _ in jsonResult(["affectedUsers": 3]) },
            "POST /geopulse/api/v1/admin/timeline-regeneration-campaigns": { _ in jsonResult(campaign, status: 201) },
            "POST /geopulse/api/v1/admin/timeline-regeneration-campaigns/c1/retry-failed": { _ in jsonResult(campaign) }
        ])
        let client = testClient(transport, now: now)
        let list = try await client.regenerationCampaigns()
        XCTAssertEqual(list.first?.processed, 2)
        XCTAssertEqual(list.first?.fraction, 0.5)
        let details = try await client.regenerationCampaign(id: "c1")
        XCTAssertEqual(details.failedUsers?.first?.lastError, "boom")

        var draft = RegenerationCampaignDraft(now: now)
        XCTAssertEqual(draft.campaignKey, "admin-20270115080000")
        let preview = try await client.previewRegenerationCampaign(affectedFrom: draft.affectedFrom)
        XCTAssertEqual(preview.affectedUsers, 3)
        XCTAssertEqual(transport.body()?["affectedFrom"] as? String, "2027-01-08T08:00:00Z")
        XCTAssertNotNil(draft.problem)
        do {
            _ = try await client.createRegenerationCampaign(draft)
            XCTFail("A campaign needs a reason")
        } catch {}
        draft.reason = "  Fixed stays  "
        _ = try await client.createRegenerationCampaign(draft)
        XCTAssertEqual(transport.body()?["reason"] as? String, "Fixed stays")
        _ = try await client.retryRegenerationCampaign(id: "c1")
    }

    func testSettingsKindsLabelsAndSaving() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/admin/settings/categories/system": { _ in
                jsonResult([
                    [
                        "key": "system.timeline.view.item-limit", "value": "500", "valueType": "INTEGER", "category": "system",
                        "description": "Max items", "isDefault": true, "defaultValue": "500"
                    ],
                    [
                        "key": "system.notifications.apprise.enabled", "value": "true", "valueType": "BOOLEAN", "category": "system",
                        "isDefault": false
                    ],
                    [
                        "key": "system.notifications.apprise.auth-token", "value": "********", "valueType": "ENCRYPTED",
                        "category": "system",
                        "isDefault": false
                    ]
                ])
            },
            "POST /geopulse/api/v1/admin/settings/bulk": { _ in HTTPResult(status: 204) },
            "DELETE /geopulse/api/v1/admin/settings/keys/weather.enabled": { _ in jsonResult(["defaultValue": "false"]) },
            "POST /geopulse/api/v1/admin/settings/weather/connection-tests": { _ in
                jsonResult([
                    "success": true, "statusCode": 200, "message": "Weather provider reachable", "provider": "Open-Meteo",
                    "forecast": ["success": true], "archive": ["success": false, "message": "quota"]
                ])
            },
            "POST /geopulse/api/v1/admin/settings/panoramax/connection-tests": { _ in
                jsonResult(["success": false, "endpoint": "https://api.panoramax.xyz/api", "detail": "HTTP 503"], status: 502)
            }
        ])
        let client = testClient(transport, now: now)
        let settings = try await client.adminSettings(category: "system")
        XCTAssertEqual(AdminSettingsSection.notifications.settings(settings).count, 2)
        XCTAssertEqual(AdminSettingsSection.system.settings(settings).map(\.key), ["system.timeline.view.item-limit"])
        let groups = AdminSettingsSection.notifications.groups(AdminSettingsSection.notifications.settings(settings))
        XCTAssertEqual(groups.map(\.title), ["Apprise"])
        XCTAssertEqual(settings[0].kind(), .integer)
        XCTAssertEqual(settings[0].problem(with: "12x"), "Enter a whole number.")
        XCTAssertEqual(settings[1].title, "Enable Apprise Notifications")
        XCTAssertEqual(settings[2].kind(), .secret)
        XCTAssertTrue(settings[2].hasStoredSecret)

        let fallback = AdminSetting(key: "geocoding.fallback-provider", value: "")
        guard case .choice(let choices) = fallback.kind(customGeocoders: ["my-photon"]) else { return XCTFail("A provider is chosen") }
        XCTAssertEqual(choices.first?.title, "None")
        XCTAssertEqual(choices.last?.value, "my-photon")
        XCTAssertEqual(AdminSetting(key: "auth.oidc.some-new.thing", value: nil).title, "Oidc Some New Thing")

        try await client.updateAdminSettings([("weather.enabled", "true"), ("weather.open-meteo.enabled", "true")])
        let sent = transport.body()?["settings"] as? [[String: String]]
        XCTAssertEqual(sent?.map { $0["key"] }, ["weather.enabled", "weather.open-meteo.enabled"])
        let reset = try await client.resetAdminSetting(key: "weather.enabled")
        XCTAssertEqual(reset, "false")

        let weather = try await client.testConnection(.weather)
        XCTAssertTrue(weather.success)
        XCTAssertEqual(
            weather.lines,
            [
                "Weather provider reachable", "Open-Meteo", "HTTP 200",
                "Forecast: OK", "Archive: failed — quota"
            ])
        let panoramax = try await client.testConnection(.panoramax)
        XCTAssertFalse(panoramax.success, "A failed test with an error status still shows its details")
        XCTAssertEqual(panoramax.lines, ["HTTP 503", "https://api.panoramax.xyz/api"])
    }

    func testBackups() async throws {
        let config: [String: Any] = [
            "passwordConfigured": false, "scheduledEnabled": false, "scheduledCron": "0 0 3 * * ?",
            "localPath": "/backups", "retentionCount": 7, "operationTimeoutMinutes": 60,
            "healthMaxAgeDays": 2, "healthAppriseEnabled": false, "healthAppriseRoutingMode": "URLS"
        ]
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/admin/backups/config": { _ in jsonResult(config) },
            "PUT /geopulse/api/v1/admin/backups/config": { _ in jsonResult(config) },
            "PUT /geopulse/api/v1/admin/backups/password": { _ in jsonResult(config.merging(["passwordConfigured": true]) { $1 }) },
            "GET /geopulse/api/v1/admin/backups/status": { _ in
                jsonResult([
                    "backupRunning": false, "restoreRunning": false, "status": "completed", "operation": "scheduled",
                    "fileName": "geopulse-1.gpbackup"
                ])
            },
            "GET /geopulse/api/v1/admin/backups/files": { _ in
                jsonResult([["fileName": "geopulse 1.gpbackup", "sizeBytes": 2048, "lastModifiedAt": "2027-01-15T03:00:00Z"]])
            },
            "POST /geopulse/api/v1/admin/backups/run-now": { _ in jsonResult(["fileName": "geopulse-2.gpbackup", "sizeBytes": 4096]) },
            "DELETE /geopulse/api/v1/admin/backups/files/geopulse%201.gpbackup": { _ in HTTPResult(status: 204) },
            "POST /geopulse/api/v1/admin/backups/restore/local": { _ in HTTPResult(status: 202) }
        ])
        let client = testClient(transport, now: now)
        var loaded = try await client.backupConfig()
        XCTAssertEqual(loaded.localPath, "/backups")
        loaded.scheduledEnabled = true
        XCTAssertEqual(loaded.problem, "Set a backup password before turning on scheduled backups.")
        XCTAssertEqual(BackupPassword.problem("short", confirmation: "short"), "Use 12 to 1024 characters.")
        XCTAssertEqual(BackupPassword.problem("long-enough-pass", confirmation: "other-long-pass"), "The passwords don't match.")
        let withPassword = try await client.setBackupPassword("long-enough-pass")
        XCTAssertTrue(withPassword.passwordConfigured)
        loaded.passwordConfigured = true
        _ = try await client.updateBackupConfig(loaded)
        XCTAssertEqual(transport.body()?["scheduledEnabled"] as? Bool, true)
        XCTAssertNil(transport.body()?["password"], "Saving the schedule keeps the stored password")

        let status = try await client.backupStatus()
        XCTAssertEqual(status.lastResult?.text, "The last backup completed — geopulse-1.gpbackup")
        let files = try await client.backupFiles()
        XCTAssertEqual(files.first?.sizeBytes, 2048)
        let created = try await client.runBackupNow()
        XCTAssertEqual(created.fileName, "geopulse-2.gpbackup")
        try await client.deleteBackupFile("geopulse 1.gpbackup")
        try await client.restoreBackupFile("geopulse 1.gpbackup", password: "long-enough-pass")
        XCTAssertEqual(transport.body()?["fileName"] as? String, "geopulse 1.gpbackup")
    }

    func testProfileAdminFlags() throws {
        let admin: UserProfile = try GeoPulseClient.decode(Data(#"{"role":"ADMIN","canViewAdmin":true,"adminReadOnly":false}"#.utf8))
        XCTAssertTrue(admin.showsAdmin)
        XCTAssertFalse(admin.adminIsReadOnly)
        let demo: UserProfile = try GeoPulseClient.decode(Data(#"{"role":"USER","canViewAdmin":true,"adminReadOnly":true}"#.utf8))
        XCTAssertTrue(demo.showsAdmin)
        XCTAssertTrue(demo.adminIsReadOnly)
        let user: UserProfile = try GeoPulseClient.decode(Data(#"{"role":"USER"}"#.utf8))
        XCTAssertFalse(user.showsAdmin)
    }
}

final class UserDeletionFollowerTests: XCTestCase {
    private final class Polls: @unchecked Sendable {
        private let lock = NSLock()
        private var answers: [() throws -> UserDeletion]
        private(set) var seen: [String] = []
        init(_ answers: [() throws -> UserDeletion]) { self.answers = answers }
        func next() throws -> UserDeletion { try lock.withLock { answers.removeFirst() }() }
        func saw(_ deletion: UserDeletion) { lock.withLock { seen.append(deletion.status) } }
    }

    func testAFailedPollIsTriedAgainUntilTheDeletionEnds() async {
        let polls = Polls([
            { UserDeletion(status: "RUNNING") }, { throw APIError.transport("offline") },
            { UserDeletion(status: "COMPLETED") }
        ])
        let follower = UserDeletionFollower(poll: { try polls.next() }, sleep: { _ in })
        let last = await follower.follow(UserDeletion(status: "QUEUED")) { polls.saw($0) }
        XCTAssertEqual(last?.status, "COMPLETED")
        XCTAssertEqual(polls.seen, ["RUNNING", "COMPLETED"])
    }

    func testAFailureOrALostSessionEndsIt() async {
        let failed = Polls([{ UserDeletion(status: "FAILED", lastError: "disk") }])
        let result = await UserDeletionFollower(poll: { try failed.next() }, sleep: { _ in })
            .follow(UserDeletion(status: "RUNNING")) { _ in }
        XCTAssertEqual(result?.lastError, "disk")

        let signedOut = Polls([{ throw APIError.signedOut }])
        let none = await UserDeletionFollower(poll: { try signedOut.next() }, sleep: { _ in })
            .follow(UserDeletion(status: "RUNNING")) { _ in }
        XCTAssertNil(none)
        let finished = await UserDeletionFollower(
            poll: {
                XCTFail("polled a finished deletion")
                return UserDeletion(status: "X")
            },
            sleep: { _ in }
        ).follow(UserDeletion(status: "COMPLETED")) { _ in }
        XCTAssertEqual(finished?.status, "COMPLETED")
    }
}
