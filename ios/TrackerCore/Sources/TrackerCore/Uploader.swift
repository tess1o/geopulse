import Foundation

/// Where and as whom to upload.
public struct UploadConfig: Equatable, Sendable {
    public var serverURL: URL
    /// A GeoPulse API token with the `gps:ingest` scope.
    public var token: String
    public var deviceId: String
    /// Changes whenever the server or the token changes. Points are only uploaded with the connection
    /// they were recorded for, so a new server never receives another server's history.
    public var connectionId: String

    public init(serverURL: URL, token: String, deviceId: String, connectionId: String) {
        self.serverURL = serverURL
        self.token = token
        self.deviceId = deviceId
        self.connectionId = connectionId
    }

    /// `POST /api/v1/gps/points` on the configured server, keeping any path prefix (reverse proxy).
    public var endpoint: URL {
        serverURL.appendingPathComponent("api/v1/gps/points")
    }
}

public struct HTTPResult: Sendable {
    public var status: Int
    public var retryAfter: TimeInterval?
    public var body: Data
    /// Only what downloads read (`Content-Type`, `Content-Disposition`); names as the server sent them.
    public var headers: [String: String]

    public init(status: Int, retryAfter: TimeInterval? = nil, body: Data = Data(), headers: [String: String] = [:]) {
        self.status = status
        self.retryAfter = retryAfter
        self.body = body
        self.headers = headers
    }

    public func header(_ name: String) -> String? {
        headers.first { $0.key.caseInsensitiveCompare(name) == .orderedSame }?.value
    }
}

/// An answer written to a temporary file (an export can be hundreds of megabytes). The caller owns `file`.
public struct DownloadedFile: Sendable {
    public var status: Int
    /// "application/zip", without parameters.
    public var mimeType: String?
    /// The file name the server suggests (`Content-Disposition`).
    public var suggestedFilename: String?
    public var file: URL

    public init(status: Int, mimeType: String?, suggestedFilename: String?, file: URL) {
        self.status = status
        self.mimeType = mimeType
        self.suggestedFilename = suggestedFilename
        self.file = file
    }

    /// The first bytes of the file, for reading a refusal's problem response without loading a large body.
    public func prefix(_ limit: Int = 64 * 1024) -> Data {
        guard let handle = try? FileHandle(forReadingFrom: file) else { return Data() }
        defer { try? handle.close() }
        return (try? handle.read(upToCount: limit)) ?? Data()
    }
}

public protocol UploadTransport: Sendable {
    func send(_ request: URLRequest) async throws -> HTTPResult
    /// Like `send`, but the body goes to a file.
    func download(_ request: URLRequest) async throws -> DownloadedFile
}

extension UploadTransport {
    /// Through `send` and memory: for transports that have nothing better (the tests' fakes).
    public func download(_ request: URLRequest) async throws -> DownloadedFile {
        let result = try await send(request)
        let file = try DownloadedFile.temporaryFile()
        try result.body.write(to: file)
        return DownloadedFile(
            status: result.status,
            mimeType: result.header("Content-Type").map(DownloadedFile.mimeType(of:)),
            suggestedFilename: result.header("Content-Disposition").flatMap(DownloadedFile.fileName(in:)),
            file: file)
    }
}

extension DownloadedFile {
    static func temporaryFile() throws -> URL {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("Downloads", isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        return folder.appendingPathComponent(UUID().uuidString)
    }

    static func mimeType(of contentType: String) -> String {
        contentType.split(separator: ";").first.map { $0.trimmingCharacters(in: .whitespaces).lowercased() } ?? contentType
    }

    /// `attachment; filename="geopulse-export.zip"` → "geopulse-export.zip".
    static func fileName(in disposition: String) -> String? {
        for part in disposition.split(separator: ";") {
            let pair = part.split(separator: "=", maxSplits: 1).map { $0.trimmingCharacters(in: .whitespaces) }
            guard pair.count == 2, pair[0].lowercased() == "filename" else { continue }
            let name = pair[1].trimmingCharacters(in: CharacterSet(charactersIn: "\""))
            return name.isEmpty ? nil : (name as NSString).lastPathComponent
        }
        return nil
    }
}

/// URLSession without redirects: a proxy that redirects to a login page must not look like a success.
public struct URLSessionTransport: UploadTransport {
    private let session: URLSession

    public init(session: URLSession) {
        self.session = session
    }

    public func send(_ request: URLRequest) async throws -> HTTPResult {
        let (data, response) = try await session.data(for: request, delegate: NoRedirects())
        guard let http = response as? HTTPURLResponse else { throw URLError(.badServerResponse) }
        let retryAfter = http.value(forHTTPHeaderField: "Retry-After").flatMap { Self.retryAfter($0, now: Date()) }
        return HTTPResult(status: http.statusCode, retryAfter: retryAfter, body: data)
    }

    public func download(_ request: URLRequest) async throws -> DownloadedFile {
        let (temporary, response) = try await session.download(for: request, delegate: NoRedirects())
        guard let http = response as? HTTPURLResponse else {
            try? FileManager.default.removeItem(at: temporary)
            throw URLError(.badServerResponse)
        }
        // URLSession may clean up its own file: keep it under a name of ours.
        let file = try DownloadedFile.temporaryFile()
        try FileManager.default.moveItem(at: temporary, to: file)
        return DownloadedFile(
            status: http.statusCode, mimeType: http.mimeType?.lowercased(),
            suggestedFilename: http.suggestedFilename, file: file)
    }

    /// `Retry-After` in seconds, or as an HTTP date (RFC 9110).
    public static func retryAfter(_ value: String, now: Date) -> TimeInterval? {
        let trimmed = value.trimmingCharacters(in: .whitespaces)
        if let seconds = TimeInterval(trimmed) { return seconds.isFinite && seconds >= 0 ? seconds : nil }
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.timeZone = TimeZone(identifier: "GMT")
        formatter.dateFormat = "EEE, dd MMM yyyy HH:mm:ss zzz"
        return formatter.date(from: trimmed).map { max(0, $0.timeIntervalSince(now)) }
    }

    private final class NoRedirects: NSObject, URLSessionTaskDelegate, @unchecked Sendable {
        func urlSession(
            _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
            newRequest request: URLRequest
        ) async -> URLRequest? {
            nil
        }
    }
}

public enum UploadOutcome: Equatable, Sendable {
    case success
    /// The token was refused: stop until the user fixes it.
    case authFailed
    /// The server refused the batch itself: split it.
    case rejected
    case retry(after: TimeInterval?, reason: String)

    /// Only GeoPulse's own success envelope counts as stored. A 200 from anything else (a proxy's login
    /// page, a catch-all web server) keeps the points pending.
    public static func classify(_ result: HTTPResult) -> UploadOutcome {
        switch result.status {
        case 200..<300:
            return isGeoPulseSuccess(result.body)
                ? .success
                : .retry(after: nil, reason: "HTTP \(result.status), but not a GeoPulse response")
        case 409 where problemCode(result.body) == "GPS_POINT_DUPLICATE":
            return .success
        case 401, 403:
            return .authFailed
        case 400, 413, 422:
            return .rejected
        case 300..<400:
            return .retry(after: nil, reason: "HTTP \(result.status) redirect: check the server URL")
        default:
            return .retry(after: result.retryAfter, reason: "HTTP \(result.status)")
        }
    }

    /// `{"status":"success", ...}` from `POST /api/v1/gps/points`.
    public static func isGeoPulseSuccess(_ body: Data) -> Bool {
        let json = try? JSONSerialization.jsonObject(with: body) as? [String: Any]
        return json?["status"] as? String == "success"
    }

    private static func problemCode(_ body: Data) -> String? {
        let json = try? JSONSerialization.jsonObject(with: body) as? [String: Any]
        return json?["code"] as? String
    }
}

public enum Backoff {
    /// 30 s, 60 s, 120 s … capped at 1 h, then ±20 % jitter (`jitter` in 0...1).
    public static func delay(attempt: Int, jitter: Double) -> TimeInterval {
        let base = min(3_600, 30 * pow(2, Double(max(0, attempt - 1))))
        return base * (0.8 + 0.4 * jitter)
    }
}

/// When an upload should run, given the user's upload setting.
public enum UploadSchedule {
    public static func shouldUpload(
        reason: UploadReason, pending: Int, lastSuccessAt: Date?, now: Date,
        settings: TrackerSettings
    ) -> Bool {
        guard pending > 0 else { return false }
        switch reason {
        case .manual, .foreground, .network, .stateChange, .background:
            return true
        case .heartbeat:
            return settings.uploadOnHeartbeat || settings.uploadMode == .immediately
        case .newPoint, .timer:
            switch settings.uploadMode {
            case .immediately:
                return true
            case .everyMinutes:
                guard let last = lastSuccessAt else { return true }
                return now.timeIntervalSince(last) >= TimeInterval(settings.uploadEveryMinutes) * 60
            case .everyPoints:
                return pending >= settings.uploadEveryPoints
            }
        }
    }

    /// When the timer should next look at the upload setting (only `everyMinutes` is time-based).
    public static func nextDue(pending: Int, lastSuccessAt: Date?, settings: TrackerSettings) -> Date? {
        guard pending > 0, settings.uploadMode == .everyMinutes, let last = lastSuccessAt else { return nil }
        return last.addingTimeInterval(TimeInterval(settings.uploadEveryMinutes) * 60)
    }
}

/// What the Status screen shows about uploads.
public struct UploadStatus: Equatable, Sendable {
    public var lastAttemptAt: Date?
    public var lastSuccessAt: Date?
    public var lastError: String?
    public var nextRetryAt: Date?
    /// Failed runs in a row; 0 after a success.
    public var consecutiveFailures = 0
    public var authBlocked = false
    public var uploadedTotal = 0

    public init() {}
}

public enum UploadRunResult: Equatable, Sendable {
    case notConfigured
    case skipped
    case busy
    case backingOff
    case blocked
    case uploaded(Int)
    case failed(String)
    /// The caller cancelled the run (e.g. its background time ran out). Not a failure: no backoff.
    case cancelled
}

/// Sends queued points to GeoPulse, one batch at a time.
///
/// One batch is in flight at most (the server's duplicate index is not safe against two concurrent
/// requests with the same points). Resending after a lost response is safe: the server skips
/// points it already has. A run belongs to the configuration it started with: once the configuration
/// changes, the run stops and its responses are ignored.
public actor Uploader {
    public static let maxBatchSize = 200

    private let store: PointStore
    private let transport: UploadTransport
    private let now: @Sendable () -> Date
    private let jitter: @Sendable () -> Double

    private var config: UploadConfig?
    private var generation = 0
    private var running = false
    private var rerunReason: UploadReason?
    /// The newest settings any caller passed; a running upload reads them for every batch.
    private var currentSettings = TrackerSettings.balanced
    private var batchLimit = Uploader.maxBatchSize
    private var failures = 0 { didSet { status.consecutiveFailures = failures } }
    /// The current backoff was asked for by the server (`Retry-After`): a network change doesn't cut it short.
    private var retryFromServer = false
    /// The connection whose token the server refused, saved so the block survives a relaunch.
    private var blockedConnection: String?
    public private(set) var status = UploadStatus()

    public init(
        store: PointStore, transport: UploadTransport,
        now: @escaping @Sendable () -> Date = { Date() },
        jitter: @escaping @Sendable () -> Double = { Double.random(in: 0...1) }
    ) {
        self.store = store
        self.transport = transport
        self.now = now
        self.jitter = jitter
        (failures, status.nextRetryAt, status.lastSuccessAt) = Self.persistedState(in: store)
        status.consecutiveFailures = failures
        retryFromServer = store.value(forKey: "upload.retryFromServer") != nil
        blockedConnection = store.value(forKey: "upload.authBlocked")
    }

    /// Reads the backoff and last success saved in the store again. Called after the first unlock,
    /// when the store could not be read at launch.
    public func loadPersistedState() {
        (failures, status.nextRetryAt, status.lastSuccessAt) = Self.persistedState(in: store)
        retryFromServer = store.value(forKey: "upload.retryFromServer") != nil
        blockedConnection = store.value(forKey: "upload.authBlocked")
        status.authBlocked = config != nil && blockedConnection == config?.connectionId
    }

    private static func persistedState(in store: PointStore) -> (Int, Date?, Date?) {
        func date(_ key: String) -> Date? {
            store.value(forKey: key).flatMap(Double.init).map(Date.init(timeIntervalSince1970:))
        }
        return (
            Int(store.value(forKey: "upload.failures") ?? "") ?? 0,
            date("upload.nextRetryAt"), date("upload.lastSuccessAt")
        )
    }

    /// New server or token: clears the auth block and the backoff and stops a running upload. The first
    /// call after a launch only sets the config, so a saved backoff and a refused token survive the relaunch.
    public func configure(_ newConfig: UploadConfig?) {
        guard newConfig != config else { return }
        if config != nil {
            status.lastError = nil
            setBackoff(failures: 0, retryAt: nil)
            batchLimit = Self.maxBatchSize
            blockedConnection = nil
            store.setValue(nil, forKey: "upload.authBlocked")
        }
        config = newConfig
        generation += 1
        status.authBlocked = newConfig != nil && blockedConnection == newConfig?.connectionId
        if status.authBlocked, status.lastError == nil {
            status.lastError = "The server refused the token earlier. Check it in Settings, or upload now to try again."
        }
        if running, rerunReason == nil { rerunReason = .manual }
    }

    /// Whether `upload(reason:settings:)` would send anything now. Cheap: no database writes, so callers can
    /// skip the background-task setup when nothing is due.
    public func isDue(reason: UploadReason, settings: TrackerSettings) -> Bool {
        guard let config else { return false }
        if running { return true }
        if status.authBlocked && reason != .manual { return false }
        let current = now()
        if let retryAt = status.nextRetryAt, current < retryAt, !bypassesBackoff(reason) { return false }
        let pending = store.pendingCount(connection: config.connectionId)
        let retryDue = failures > 0 && status.nextRetryAt.map { current >= $0 } == true
        return pending > 0
            && (retryDue
                || UploadSchedule.shouldUpload(
                    reason: reason, pending: pending, lastSuccessAt: status.lastSuccessAt, now: current, settings: settings))
    }

    /// A manual upload always tries; a network change tries at once unless the server asked to wait.
    private func bypassesBackoff(_ reason: UploadReason) -> Bool {
        reason == .manual || (reason == .network && !retryFromServer)
    }

    /// The next time the caller should call `upload(reason: .timer)`.
    public func nextWakeup(settings: TrackerSettings) -> Date? {
        guard let config, !running, !status.authBlocked else { return nil }
        let pending = store.pendingCount(connection: config.connectionId)
        guard pending > 0 else { return nil }
        let due = UploadSchedule.nextDue(pending: pending, lastSuccessAt: status.lastSuccessAt, settings: settings)
        switch (due, status.nextRetryAt) {
        case let (due?, retry?): return max(due, retry)
        case let (due?, nil): return due
        case let (nil, retry?): return retry
        case (nil, nil): return nil
        }
    }

    public func upload(reason: UploadReason, settings: TrackerSettings) async -> UploadRunResult {
        guard config != nil else { return .notConfigured }
        currentSettings = settings
        guard !running else {
            // Run once more when the current run ends, so this request isn't lost.
            if rerunReason == nil || reason == .manual { rerunReason = reason }
            return .busy
        }
        running = true
        defer { running = false }

        var result = await runOnce(reason: reason)
        while let again = rerunReason, !Task.isCancelled {
            rerunReason = nil
            result = await runOnce(reason: again)
        }
        rerunReason = nil
        return result
    }

    private func runOnce(reason: UploadReason) async -> UploadRunResult {
        guard let config else { return .notConfigured }
        let runGeneration = generation
        if status.authBlocked && reason != .manual { return .blocked }

        let current = now()
        let retryDue = failures > 0 && status.nextRetryAt.map { current >= $0 } == true
        if let retryAt = status.nextRetryAt, current < retryAt, !bypassesBackoff(reason) {
            return .backingOff
        }
        store.flushBuffer()
        let pending = store.pendingCount(connection: config.connectionId)
        // A due retry ignores the batching thresholds: it resends what failed before.
        guard pending > 0,
            retryDue
                || UploadSchedule.shouldUpload(
                    reason: reason, pending: pending, lastSuccessAt: status.lastSuccessAt, now: current,
                    settings: currentSettings)
        else { return .skipped }
        // Only one run is active, so no batch is legitimately in flight now: free any claim a failed
        // acknowledgement left behind.
        store.releaseAllBatches()

        var sent = 0
        while true {
            if Task.isCancelled { return .cancelled }
            guard generation == runGeneration else { return .uploaded(sent) }

            let batch = store.takeBatch(limit: batchLimit, connection: config.connectionId)
            guard !batch.points.isEmpty else { break }
            status.lastAttemptAt = now()

            let request: URLRequest
            do {
                request = try Self.makeRequest(
                    batch: batch, config: config,
                    allowCellular: currentSettings.allowCellular)
            } catch {
                store.releaseBatch(batchId: batch.id)
                return fail("Could not encode the batch: \(error.localizedDescription)", retryAfter: nil)
            }

            let response: HTTPResult
            do {
                response = try await transport.send(request)
            } catch {
                store.releaseBatch(batchId: batch.id)
                if Task.isCancelled || (error as? URLError)?.code == .cancelled || error is CancellationError {
                    return .cancelled
                }
                // An error of the old configuration must not set the new one's backoff.
                guard generation == runGeneration else { return .uploaded(sent) }
                let nsError = error as NSError
                return fail("\(error.localizedDescription) (\(nsError.domain) \(nsError.code))", retryAfter: nil)
            }
            // Cancelled while the response was on its way: leave the state alone, the points stay pending.
            if Task.isCancelled {
                store.releaseBatch(batchId: batch.id)
                return .cancelled
            }
            // The configuration changed while waiting: this response belongs to the old one.
            guard generation == runGeneration else {
                store.releaseBatch(batchId: batch.id)
                return .uploaded(sent)
            }

            switch UploadOutcome.classify(response) {
            case .success:
                let at = now()
                guard store.markUploaded(batchId: batch.id, at: at) else {
                    // The server has the points; resending them later is harmless (it skips duplicates).
                    store.releaseBatch(batchId: batch.id)
                    return fail("Uploaded, but the local database could not record it", retryAfter: nil)
                }
                sent += batch.points.count
                status.uploadedTotal += batch.points.count
                status.lastSuccessAt = at
                status.lastError = nil
                // Accepted again (e.g. a manual upload after the server restored the token): lift the block.
                if status.authBlocked || blockedConnection != nil {
                    status.authBlocked = false
                    blockedConnection = nil
                    store.setValue(nil, forKey: "upload.authBlocked")
                }
                store.setValue(String(at.timeIntervalSince1970), forKey: "upload.lastSuccessAt")
                setBackoff(failures: 0, retryAt: nil)
                batchLimit = Self.maxBatchSize
            case .authFailed:
                store.releaseBatch(batchId: batch.id)
                status.authBlocked = true
                blockedConnection = config.connectionId
                store.setValue(config.connectionId, forKey: "upload.authBlocked")
                status.lastError = "HTTP \(response.status): the token was refused. Check it in Settings."
                return .failed(status.lastError!)
            case .rejected:
                if batch.points.count == 1 {
                    store.markRejected(batchId: batch.id)
                    store.log("Server rejected a point (HTTP \(response.status)); kept on the device")
                } else {
                    store.releaseBatch(batchId: batch.id)
                    batchLimit = max(1, batch.points.count / 2)
                }
            case let .retry(after, message):
                store.releaseBatch(batchId: batch.id)
                return fail(message, retryAfter: after)
            }
        }
        return .uploaded(sent)
    }

    private func fail(_ message: String, retryAfter: TimeInterval?) -> UploadRunResult {
        let attempt = failures + 1
        let backoff = Backoff.delay(attempt: attempt, jitter: jitter())
        let delay = max(retryAfter ?? 0, backoff)
        status.lastError = message
        // Any server-directed wait holds off network-change retries until the whole backoff has passed.
        setBackoff(failures: attempt, retryAt: now().addingTimeInterval(delay), fromServer: (retryAfter ?? 0) > 0)
        return .failed(message)
    }

    private func setBackoff(failures newFailures: Int, retryAt: Date?, fromServer: Bool = false) {
        failures = newFailures
        retryFromServer = fromServer
        store.setValue(fromServer ? "1" : nil, forKey: "upload.retryFromServer")
        status.nextRetryAt = retryAt
        store.setValue(newFailures == 0 ? nil : String(newFailures), forKey: "upload.failures")
        store.setValue(retryAt.map { String($0.timeIntervalSince1970) }, forKey: "upload.nextRetryAt")
    }

    // MARK: - Request

    struct Payload: Encodable {
        struct Point: Encodable {
            struct Coordinates: Encodable {
                var lat: Double
                var lng: Double
            }
            var timestamp: String
            var coordinates: Coordinates
            var accuracy: Double
            var battery: Double?
            /// m/s; the server converts to km/h.
            var velocity: Double?
            var altitude: Double?
        }
        var points: [Point]
    }

    public static func makeRequest(batch: UploadBatch, config: UploadConfig, allowCellular: Bool) throws -> URLRequest {
        let format = Date.ISO8601FormatStyle(includingFractionalSeconds: true)
        let payload = Payload(
            points: batch.points.map { point in
                Payload.Point(
                    timestamp: point.fix.timestamp.formatted(format),
                    coordinates: .init(lat: point.fix.latitude, lng: point.fix.longitude),
                    accuracy: point.fix.horizontalAccuracy,
                    battery: point.battery,
                    velocity: point.fix.speed,
                    altitude: point.fix.altitude)
            })
        return ingestRequest(config: config, body: try JSONEncoder().encode(payload), timeout: 30, allowCellular: allowCellular)
    }

    /// `POST /api/v1/gps/points` with the upload token and the device id: the uploader's batches and the connection
    /// probe (`IngestProbe`) send the same request.
    static func ingestRequest(config: UploadConfig, body: Data, timeout: TimeInterval, allowCellular: Bool = true) -> URLRequest {
        var request = URLRequest(url: config.endpoint, timeoutInterval: timeout)
        request.httpMethod = "POST"
        request.allowsCellularAccess = allowCellular
        request.setValue("application/json", forHTTPHeaderField: "Content-Type")
        request.setValue("application/json", forHTTPHeaderField: "Accept")
        request.setValue("Bearer \(config.token)", forHTTPHeaderField: "Authorization")
        request.setValue(config.deviceId, forHTTPHeaderField: "X-Device-Id")
        request.httpBody = body
        return request
    }
}
