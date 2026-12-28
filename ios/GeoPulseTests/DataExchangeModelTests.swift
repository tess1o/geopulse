import TrackerCore
import XCTest

@testable import GeoPulse

/// Export & Import belongs to one session: what an ended session asked for never shows, and its files never reach
/// the share sheet.
@MainActor
final class DataExchangeModelTests: XCTestCase {
    private var defaults: UserDefaults!

    override func setUp() async throws {
        defaults = UserDefaults(suiteName: "DataExchangeModelTests")
        defaults.removePersistentDomain(forName: "DataExchangeModelTests")
    }

    private nonisolated static var export: [String: Any] {
        [
            "exportJobId": "e1", "status": "completed", "format": "geopulse",
            "expiresAt": "2099-01-01T00:00:00Z"
        ]
    }

    private func makeModel(_ account: TestAccount) -> DataExchangeModel {
        account.backend.on("DELETE", "/api/v1/auth/sessions/current", json: [:])
        return DataExchangeModel(account: account.model, defaults: defaults, timeline: FakeTimeline())
    }

    func testJobsThatArriveAfterSignOutAreNotShown() async {
        let account = TestAccount()
        let jobs = Gate()
        account.backend.on("GET", "/api/v1/exports") { _ in
            await jobs.pass()
            return json(["items": [Self.export]])
        }
        account.backend.on("GET", "/api/v1/imports", json: ["items": []])
        let model = makeModel(account)

        let loading = Task { await model.load() }
        await jobs.reached()
        await account.model.signOut()
        jobs.open()
        await loading.value

        XCTAssertEqual(model.exportJobs.map(\.id), [], "the signed-out account's exports are shown")
        XCTAssertFalse(model.loaded)
    }

    func testSigningOutClearsThePageAtOnce() async {
        let account = TestAccount()
        account.backend.on("GET", "/api/v1/exports", json: ["items": [Self.export]])
        account.backend.on("GET", "/api/v1/imports", json: ["items": []])
        let model = makeModel(account)
        await model.load()
        XCTAssertEqual(model.exportJobs.map(\.id), ["e1"])

        await account.model.signOut()

        XCTAssertEqual(model.exportJobs.map(\.id), [])
        XCTAssertNil(model.currentExport)
        XCTAssertFalse(model.loaded)
    }

    func testADownloadOfAnEndedSessionNeverReachesTheShareSheet() async throws {
        let account = TestAccount()
        let content = Gate()
        account.backend.on("GET", "/api/v1/exports/e1", json: Self.export)
        account.backend.on("GET", "/api/v1/exports/e1/content") { _ in
            await content.pass()
            return HTTPResult(status: 200, body: Data("PK".utf8), headers: ["Content-Type": "application/zip"])
        }
        let model = makeModel(account)
        let job = try await account.model.client!.exportJob(id: "e1")

        let downloading = Task { try await model.download(job) }
        await content.reached()
        await account.model.signOut()
        content.open()
        let shared = try await downloading.value

        XCTAssertNil(shared, "the signed-out account's export went to the share sheet")
        XCTAssertFalse(model.isDownloaded(job))
    }

    func testADownloadOfTheCurrentSessionIsSharedWithItsName() async throws {
        let account = TestAccount()
        account.backend.on("GET", "/api/v1/exports/e1", json: Self.export)
        account.backend.on("GET", "/api/v1/exports/e1/content") { _ in
            HTTPResult(
                status: 200, body: Data("PK".utf8),
                headers: ["Content-Type": "application/zip", "Content-Disposition": "attachment; filename=\"mine.zip\""])
        }
        let model = makeModel(account)
        let job = try await account.model.client!.exportJob(id: "e1")

        let shared = try await model.download(job)

        XCTAssertEqual(shared?.lastPathComponent, "mine.zip")
        XCTAssertTrue(model.isDownloaded(job))
    }

    func testAFailedUploadKeepsTheFilePickedToTryAgain() async throws {
        let account = TestAccount()
        account.backend.on("POST", "/api/v1/imports", json: ["code": "BROKEN"], status: 500)
        let model = makeModel(account)
        let file = FileManager.default.temporaryDirectory.appendingPathComponent("points.csv")
        try Data("timestamp,latitude,longitude\n".utf8).write(to: file)
        try model.pick(file, for: .csv)

        var draft = ImportDraft(startDay: Date(), endDay: Date())
        draft.format = .csv
        do {
            try await model.startImport(draft, calendar: .current)
            XCTFail("a refused upload succeeded")
        } catch {}

        XCTAssertEqual(model.pickedFile?.name, "points.csv")
        XCTAssertNil(model.upload)
    }
}
