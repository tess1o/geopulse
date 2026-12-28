import XCTest

@testable import TrackerCore

final class DataExchangeTests: XCTestCase {
    private var kyiv: Calendar {
        var calendar = Calendar(identifier: .gregorian)
        calendar.timeZone = TimeZone(identifier: "Europe/Kyiv")!
        return calendar
    }

    private func day(_ text: String) -> Date {
        let parts = text.split(separator: "-").map { Int($0)! }
        return kyiv.date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2], hour: 15))!
    }

    private func json(_ data: Data) -> [String: Any] {
        (try? JSONSerialization.jsonObject(with: data)) as? [String: Any] ?? [:]
    }

    // MARK: Export

    func testExportRequestCoversWholeDaysInTheProfileTimeZoneAndOnlyTheFormatsOptions() throws {
        var draft = ExportDraft(startDay: day("2026-03-01"), endDay: day("2026-03-31"))
        draft.dataTypes = [.favorites, .rawgps]
        var body = json(try draft.request(in: kyiv))
        XCTAssertEqual(body["format"] as? String, "geopulse")
        XCTAssertEqual(body["startTime"] as? String, "2026-02-28T22:00:00.000Z", "Midnight in Kyiv (UTC+2)")
        XCTAssertEqual(body["endTime"] as? String, "2026-03-31T20:59:59.999Z", "End of day in Kyiv (UTC+3, summer time)")
        XCTAssertEqual(body["dataTypes"] as? [String], ["rawgps", "favorites"], "In the web's order")
        XCTAssertNil(body["gpxLayout"])

        draft.format = .gpx
        draft.gpxLayout = .zipPerDay
        body = json(try draft.request(in: kyiv))
        XCTAssertEqual(body["gpxLayout"] as? String, "zip-per-day")
        XCTAssertNil(body["dataTypes"], "Only the GeoPulse format chooses data types")

        draft.format = .owntracks
        draft.owntracksLayout = .array
        body = json(try draft.request(in: kyiv))
        XCTAssertEqual(body["owntracksLayout"] as? String, "array")
        XCTAssertNil(body["gpxLayout"])

        draft.format = .csv
        XCTAssertEqual(Set(json(try draft.request(in: kyiv)).keys), ["format", "startTime", "endTime"])
    }

    func testExportProblems() {
        var draft = ExportDraft(startDay: day("2026-03-02"), endDay: day("2026-03-01"))
        XCTAssertNotNil(draft.problem(in: kyiv))
        draft.endDay = day("2026-03-02")
        XCTAssertNil(draft.problem(in: kyiv), "One day is a valid range")
        draft.dataTypes = []
        XCTAssertNotNil(draft.problem(in: kyiv))
        draft.format = .geojson
        XCTAssertNil(draft.problem(in: kyiv), "Other formats always export raw GPS points")
    }

    func testPresetsEndToday() {
        let now = day("2026-12-24")
        let allTime = DayRange.Preset.allTime.days(now: now, in: kyiv)
        XCTAssertEqual(kyiv.dateComponents([.year, .month, .day], from: allTime.start), DateComponents(year: 2000, month: 1, day: 1))
        XCTAssertEqual(allTime.end, kyiv.startOfDay(for: now))
        let month = DayRange.Preset.last30Days.days(now: now, in: kyiv)
        XCTAssertEqual(kyiv.dateComponents([.day], from: month.start, to: month.end).day, 30)
    }

    func testExportJobsDecodeAndTheRestoredJobIsRunningElseDownloadable() throws {
        let now = GeoPulseClient.parseInstant("2026-12-24T12:00:00Z")!
        let jobs: [ExportJob] = try GeoPulseClient.decode(
            Data(
                """
                [
                  {"exportJobId": "e1", "format": "gpx", "status": "completed", "progress": 100,
                   "createdAt": "2026-12-24T09:00:00.123456Z", "completedAt": "2026-12-24T09:01:00Z",
                   "downloadUrl": "/api/v1/exports/e1/content", "expiresAt": "2026-12-25T09:00:00Z",
                   "dataTypes": ["rawgps"], "startTime": "2026-11-24T00:00:00Z", "endTime": "2026-12-24T00:00:00Z",
                   "fileSizeBytes": 1048576},
                  {"exportJobId": "e2", "format": "geopulse", "status": "failed", "createdAt": "2026-12-24T11:00:00Z",
                   "error": {"key": "export.error.failed", "fallback": "Disk full"}},
                  {"exportJobId": "e3", "format": "debug", "status": "completed", "createdAt": "2026-12-23T08:00:00Z",
                   "expiresAt": "2026-12-24T08:00:00Z"}
                ]
                """.utf8))
        XCTAssertEqual(jobs[0].fileSizeBytes, 1_048_576)
        XCTAssertTrue(jobs[0].canDownload(at: now))
        XCTAssertEqual(jobs[1].failureText, "Disk full")
        XCTAssertTrue(jobs[2].isExpired(at: now))
        XCTAssertEqual(DataExportFormat.label(jobs[2].format), "Debug Export")
        XCTAssertEqual(ExportJob.restorable(jobs, now: now)?.id, "e1", "Failed and expired jobs are not restored")

        var running = jobs[1]
        running.exportJobId = "e4"
        running.status = "processing"
        running.createdAt = GeoPulseClient.parseInstant("2026-12-20T00:00:00Z")
        XCTAssertEqual(ExportJob.restorable(jobs + [running], now: now)?.id, "e4", "A running job wins, even an older one")
    }

    func testExportClientRoutes() async throws {
        let job: [String: Any] = ["exportJobId": "e1", "format": "csv", "status": "processing", "progress": 10]
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/exports": { _ in jsonResult(["items": [job], "page": 0, "size": 10, "hasNext": false]) },
            "POST /geopulse/api/v1/exports": { _ in jsonResult(job) },
            "GET /geopulse/api/v1/exports/e1": { _ in jsonResult(job.merging(["status": "completed"]) { $1 }) },
            "DELETE /geopulse/api/v1/exports/e1": { _ in HTTPResult(status: 204) },
            "GET /geopulse/api/v1/exports/csv-template": { request in
                XCTAssertTrue(request.value(forHTTPHeaderField: "Accept")?.hasPrefix("text/csv") == true)
                return HTTPResult(status: 200, body: Data("timestamp,latitude\n".utf8))
            }
        ])
        let client = testClient(transport)
        let listed = try await client.exportJobs()
        XCTAssertEqual(listed.map(\.id), ["e1"])
        XCTAssertEqual(transport.query("size"), "10")
        let started = try await client.startExport(
            try ExportDraft(startDay: day("2026-01-01"), endDay: day("2026-01-02")).request(in: kyiv))
        XCTAssertTrue(started.isRunning)
        XCTAssertEqual(transport.body()?["format"] as? String, "geopulse")
        let status = try await client.exportJob(id: "e1")
        XCTAssertTrue(status.isCompleted)
        try await client.deleteExport(id: "e1")
        XCTAssertEqual(transport.last?.httpMethod, "DELETE")
        let template = try await client.csvImportTemplate()
        XCTAssertEqual(String(decoding: template, as: UTF8.self), "timestamp,latitude\n")
    }

    func testAnExportDownloadsToAFileWithTheServersName() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/exports/e1/content": { request in
                XCTAssertEqual(request.value(forHTTPHeaderField: "Authorization"), "Bearer a1")
                XCTAssertNil(request.value(forHTTPHeaderField: "Content-Type"))
                return HTTPResult(
                    status: 200, body: Data("PK-zip".utf8),
                    headers: [
                        "Content-Type": "application/zip",
                        "Content-Disposition": "attachment; filename=\"geopulse-2026.zip\""
                    ])
            }
        ])
        let download = try await testClient(transport).downloadExport(id: "e1")
        defer { try? FileManager.default.removeItem(at: download.file) }
        XCTAssertEqual(download.name, "geopulse-2026.zip")
        XCTAssertEqual(try Data(contentsOf: download.file), Data("PK-zip".utf8))
    }

    func testADownloadRefusedEarlyRefreshesOnceAndRetries() async throws {
        let attempts = Locked(0)
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/exports/e1/content": { request in
                attempts.mutate { $0 += 1 }
                guard request.value(forHTTPHeaderField: "Authorization") == "Bearer new" else { return HTTPResult(status: 401) }
                return HTTPResult(status: 200, body: Data("csv".utf8), headers: ["Content-Type": "text/csv"])
            },
            "POST /geopulse/api/v1/auth/api-sessions/current/refresh": { _ in
                jsonResult(["accessToken": "new", "refreshToken": "r2", "expiresIn": 1800])
            }
        ])
        let download = try await testClient(transport).downloadExport(id: "e1")
        defer { try? FileManager.default.removeItem(at: download.file) }
        XCTAssertEqual(attempts.value, 2, "the server restarted with new keys: one refresh, one retry")
        XCTAssertEqual(download.name, "geopulse-export", "no file name from the server")
    }

    func testARefusedDownloadReadsItsProblemAndAWebPageIsNoExport() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/exports/gone/content": { _ in
                jsonResult(["code": "EXPORT_EXPIRED", "detail": "The export has expired"], status: 410)
            },
            "GET /geopulse/api/v1/exports/proxy/content": { _ in
                HTTPResult(status: 200, body: Data("<html>Sign in</html>".utf8), headers: ["content-type": "text/html; charset=utf-8"])
            }
        ])
        let client = testClient(transport)
        do {
            _ = try await client.downloadExport(id: "gone")
            XCTFail("an expired export downloaded")
        } catch {
            XCTAssertEqual(error as? APIError, .http(status: 410, code: "EXPORT_EXPIRED", detail: "The export has expired"))
        }
        do {
            _ = try await client.downloadExport(id: "proxy")
            XCTFail("a proxy's sign-in page counted as the export")
        } catch {
            XCTAssertEqual(error as? APIError, .invalidResponse("the server answered with a web page instead of the export"))
        }
    }

    func testADownloadRefreshesASessionThatEndsSoon() async throws {
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let store = RefreshableSession(SessionTokens(accessToken: "old", refreshToken: "r1", expiresAt: now.addingTimeInterval(120)))
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/auth/api-sessions/current/refresh": { _ in
                jsonResult(["accessToken": "new", "refreshToken": "r2", "expiresIn": 1800])
            },
            "GET /geopulse/api/v1/exports/e1/content": { request in
                XCTAssertEqual(
                    request.value(forHTTPHeaderField: "Authorization"), "Bearer new",
                    "A download can outlast a session that ends in 2 minutes")
                return HTTPResult(status: 200, body: Data("x".utf8))
            }
        ])
        let client = GeoPulseClient(
            serverURL: URL(string: "https://geo.example.com/geopulse")!, transport: transport,
            tokenStore: store, now: { now })
        let download = try await client.downloadExport(id: "e1")
        try? FileManager.default.removeItem(at: download.file)
    }

    // MARK: Import

    func testImportOptions() throws {
        var draft = ImportDraft(startDay: day("2026-06-01"), endDay: day("2026-06-30"))
        var options = json(try draft.options(in: kyiv))
        XCTAssertEqual(options["importFormat"] as? String, "geopulse")
        XCTAssertEqual(options["clearDataBeforeImport"] as? Bool, false)
        XCTAssertEqual((options["dataTypes"] as? [String])?.count, DataType.allCases.count)
        XCTAssertNil(options["startTime"])

        draft.format = .googleTimeline
        draft.limitToRange = true
        draft.replaceExisting = true
        options = json(try draft.options(in: kyiv))
        XCTAssertEqual(options["importFormat"] as? String, "google-timeline")
        XCTAssertNil(options["dataTypes"])
        XCTAssertEqual(options["clearDataBeforeImport"] as? Bool, true)
        XCTAssertEqual(options["startTime"] as? String, "2026-05-31T21:00:00.000Z")
        XCTAssertEqual(options["endTime"] as? String, "2026-06-30T20:59:59.999Z")

        draft.endDay = day("2026-05-01")
        XCTAssertNotNil(draft.problem(in: kyiv))
        draft.limitToRange = false
        XCTAssertNil(draft.problem(in: kyiv))
        draft.format = .geopulse
        draft.dataTypes = []
        XCTAssertNotNil(draft.problem(in: kyiv))
    }

    func testImportFormatsAcceptTheServersExtensions() {
        XCTAssertTrue(DataImportFormat.gpx.accepts(fileName: "Tracks.ZIP"))
        XCTAssertTrue(DataImportFormat.geojson.accepts(fileName: "a.geojson"))
        XCTAssertFalse(DataImportFormat.geopulse.accepts(fileName: "export.json"))
        XCTAssertFalse(DataImportFormat.csv.accepts(fileName: "points"))
        XCTAssertEqual(DataImportFormat.gpx.filesText, "GPX files (.gpx, .zip)")
    }

    func testImportJobDecodesPhasesAndCoverage() throws {
        let job: ImportJob = try GeoPulseClient.decode(
            Data(
                """
                {"importJobId": "i1", "status": "processing", "phase": "timeline_generation", "uploadedFileName": "a.json",
                 "fileSizeBytes": 2048, "progress": 96, "createdAt": "2026-12-24T09:00:00Z",
                 "timelineJobId": "7f1c2a3e-0000-4000-8000-000000000001"}
                """.utf8))
        XCTAssertTrue(job.isRunning)
        XCTAssertEqual(job.phaseText, "Generating the timeline…")
        XCTAssertNil(job.coverageText, "Only a finished import has a coverage note")

        let done: ImportJob = try GeoPulseClient.decode(
            Data(
                """
                {"importJobId": "i1", "status": "failed", "phase": "failed", "fileSizeBytes": 0, "progress": 40,
                 "error": {"key": "imports.failed", "parameters": {"progress": 40}, "fallback": "Bad JSON"},
                 "progressMessage": {"key": "imports.phase.failed", "fallback": "Import failed"}, "coverageUpdate": "updating"}
                """.utf8))
        XCTAssertEqual(done.failureText, "Bad JSON")
        XCTAssertEqual(done.phaseText, "Import failed")
        XCTAssertEqual(done.coverageText, "The GPS points this import saved are being added to coverage in the background.")
    }

    func testSmallFileIsUploadedInOneMultipartRequest() async throws {
        let file = try temporaryFile("points.json", Data(#"{"locations":[]}"#.utf8))
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/imports": { request in
                XCTAssertTrue(request.value(forHTTPHeaderField: "Content-Type")?.hasPrefix("multipart/form-data; boundary=") == true)
                return jsonResult(["importJobId": "i1", "status": "validating", "fileSizeBytes": 16, "progress": 0])
            }
        ])
        var draft = ImportDraft(startDay: day("2026-01-01"), endDay: day("2026-01-01"))
        draft.format = .owntracks
        let upload = ImportUpload(file: file, format: .owntracks, options: try draft.options(in: kyiv))
        let job = try await upload.run(with: testClient(transport))
        XCTAssertEqual(job.id, "i1")
        let body = String(decoding: transport.last?.httpBody ?? Data(), as: UTF8.self)
        XCTAssertTrue(body.contains(#"name="file"; filename="points.json""#))
        XCTAssertTrue(body.contains(#"{"locations":[]}"#))
        XCTAssertTrue(body.contains("name=\"format\"\r\n\r\nowntracks\r\n"))
        XCTAssertTrue(
            body.contains("name=\"options\"\r\nContent-Type: application/json\r\n\r\n{\"clearDataBeforeImport\":false"),
            "The options part is JSON, as the server's @PartType expects")
    }

    func testLargeFileIsUploadedInTheServersChunks() async throws {
        let content = Data((0..<25).map { UInt8($0) })
        let file = try temporaryFile("takeout.json", content)
        let parts = Locked<[Int: Data]>([:])
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/import-uploads": { _ in
                jsonResult(["uploadId": "u1", "totalChunks": 3, "chunkSizeBytes": 10, "expiresAt": "2026-12-25T00:00:00Z"])
            },
            "PUT /geopulse/api/v1/import-uploads/u1/parts/0": { Self.storePart(0, $0, in: parts) },
            "PUT /geopulse/api/v1/import-uploads/u1/parts/1": { Self.storePart(1, $0, in: parts) },
            "PUT /geopulse/api/v1/import-uploads/u1/parts/2": { Self.storePart(2, $0, in: parts) },
            "POST /geopulse/api/v1/import-uploads/u1/completion": { _ in
                jsonResult(["importJobId": "i2", "status": "validating", "fileSizeBytes": 25, "progress": 0])
            }
        ])
        let progress = Locked<[Double]>([])
        let upload = ImportUpload(
            file: file, format: .googleTimeline,
            options: try ImportDraft(startDay: day("2026-01-01"), endDay: day("2026-01-01")).options(in: kyiv),
            chunkThreshold: 20)
        let job = try await upload.run(with: testClient(transport)) { value in progress.mutate { $0.append(value) } }
        XCTAssertEqual(job.id, "i2")
        let start = transport.requests.first { $0.url?.path.hasSuffix("/import-uploads") == true }
        let startBody = json(start?.httpBody ?? Data())
        XCTAssertEqual(startBody["fileName"] as? String, "takeout.json")
        XCTAssertEqual(startBody["fileSize"] as? Int, 25)
        XCTAssertEqual(startBody["importFormat"] as? String, "google-timeline")
        XCTAssertEqual(
            (startBody["options"] as? [String: Any])?["importFormat"] as? String, "geopulse",
            "The draft's options go along as they are")
        XCTAssertEqual(parts.value[0], content.subdata(in: 0..<10))
        XCTAssertEqual(parts.value[1], content.subdata(in: 10..<20))
        XCTAssertEqual(parts.value[2], content.subdata(in: 20..<25))
        XCTAssertEqual(progress.value.last, 1)
        XCTAssertEqual(progress.value.count, 3)
    }

    func testAChunkThatFailsBrieflyIsRetriedAndARefusalAbortsTheUpload() async throws {
        let file = try temporaryFile("big.csv", Data(repeating: 65, count: 12))
        let attempts = Locked(0)
        let transport = RouteRecorder([
            "POST /geopulse/api/v1/import-uploads": { _ in
                jsonResult(["uploadId": "u1", "totalChunks": 2, "chunkSizeBytes": 6])
            },
            "PUT /geopulse/api/v1/import-uploads/u1/parts/0": { _ in
                attempts.mutate { $0 += 1 }
                return attempts.value == 1 ? HTTPResult(status: 503) : jsonResult(["chunkIndex": 0, "complete": false])
            },
            "PUT /geopulse/api/v1/import-uploads/u1/parts/1": { _ in jsonResult(["code": "INVALID_CHUNK"], status: 400) },
            "DELETE /geopulse/api/v1/import-uploads/u1": { _ in HTTPResult(status: 204) }
        ])
        let upload = ImportUpload(file: file, format: .csv, options: Data("{}".utf8), chunkThreshold: 10)
        do {
            _ = try await upload.run(with: testClient(transport))
            XCTFail("A refused chunk fails the upload")
        } catch let APIError.http(status, code, _) {
            XCTAssertEqual(status, 400)
            XCTAssertEqual(code, "INVALID_CHUNK")
        }
        XCTAssertEqual(attempts.value, 2, "The 503 was retried once")
        XCTAssertEqual(transport.requests.filter { $0.url?.path.hasSuffix("/parts/1") == true }.count, 1, "A 400 is not retried")
        XCTAssertEqual(transport.last?.httpMethod, "DELETE", "The server's parts are freed")
    }

    // MARK: Immich

    func testImmichImportRoutes() async throws {
        let transport = RouteRecorder([
            "GET /geopulse/api/v1/integrations/immich/timeline-imports/preview": { _ in
                jsonResult([
                    "photosFound": 12, "photosUsed": 9, "stayCount": 4, "daysFilled": 3,
                    "firstDay": "2015-06-01", "lastDay": "2015-06-03",
                    "skipped": [
                        "notAnImage": 1, "notOwned": 0, "archivedOrHidden": 0, "noTime": 0,
                        "noLocation": 2, "dayHasTracking": 0
                    ],
                    "stays": [
                        [
                            "startTime": "2015-06-01T10:00:00Z", "endTime": "2015-06-01T10:20:00Z",
                            "latitude": 50.45, "longitude": 30.52, "photoCount": 5, "photoId": "a1"
                        ]
                    ]
                ])
            },
            "POST /geopulse/api/v1/integrations/immich/timeline-imports": { _ in
                jsonResult(["importJobId": "i3", "status": "processing", "fileSizeBytes": 0, "progress": 0])
            },
            "DELETE /geopulse/api/v1/gps/points/sources/IMMICH": { _ in
                jsonResult([
                    "deletedCount": 40, "timelineJobId": "t1", "timelineRegenerationScheduled": true,
                    "coverageRebuildScheduled": true
                ])
            }
        ])
        let client = testClient(transport)
        var draft = ImmichImportDraft(startDay: day("2015-06-01"), endDay: day("2015-06-30"))
        draft.albumIds = ["b", "a"]
        let preview = try await client.immichImportPreview(draft, calendar: kyiv)
        XCTAssertEqual(preview.stayCount, 4)
        XCTAssertEqual(preview.stays.first?.photoCount, 5)
        XCTAssertEqual(preview.skipped?.reasons.map(\.label), ["Without a location", "Videos"])
        let items = URLComponents(url: transport.last!.url!, resolvingAgainstBaseURL: false)!.queryItems!
        XCTAssertEqual(items.filter { $0.name == "albumIds" }.map(\.value), ["a", "b"], "Repeated, not albumIds[]")
        XCTAssertFalse(items.contains { $0.name == "startTime" }, "No range unless asked for")

        draft.limitToRange = true
        let job = try await client.startImmichImport(draft, calendar: kyiv)
        XCTAssertEqual(job.id, "i3")
        XCTAssertEqual(transport.body()?["albumIds"] as? [String], ["a", "b"])
        XCTAssertEqual(transport.body()?["startTime"] as? String, "2015-05-31T21:00:00.000Z")

        let removed = try await client.removeImmichPoints()
        XCTAssertEqual(removed.deletedCount, 40)
        XCTAssertEqual(removed.timelineJobId, "t1")
    }

    // MARK: Helpers

    private static func storePart(_ index: Int, _ request: URLRequest, in parts: Locked<[Int: Data]>) -> HTTPResult {
        let body = request.httpBody ?? Data()
        // The chunk's bytes sit between the part's blank line and the closing boundary.
        let start = body.range(of: Data("\r\n\r\n".utf8))!.upperBound
        let end = body.range(of: Data("\r\n--".utf8), in: start..<body.endIndex)!.lowerBound
        parts.mutate { $0[index] = body.subdata(in: start..<end) }
        XCTAssertTrue(String(decoding: body.prefix(start), as: UTF8.self).contains(#"name="chunk"; filename="chunk_\#(index)""#))
        return jsonResult(["chunkIndex": index, "complete": false])
    }

    private func temporaryFile(_ name: String, _ data: Data) throws -> URL {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        let url = folder.appendingPathComponent(name)
        try data.write(to: url)
        addTeardownBlock { try? FileManager.default.removeItem(at: folder) }
        return url
    }
}

private final class RefreshableSession: SessionTokenStore, @unchecked Sendable {
    let tokens: SessionTokens
    init(_ tokens: SessionTokens) { self.tokens = tokens }
    func load() -> SessionTokens? { tokens }
    @discardableResult func save(_ tokens: SessionTokens?) -> Bool { true }
}

final class Locked<Value>: @unchecked Sendable {
    private let lock = NSLock()
    private var stored: Value

    init(_ value: Value) { stored = value }

    var value: Value { lock.withLock { stored } }

    func mutate(_ change: (inout Value) -> Void) { lock.withLock { change(&stored) } }
}
