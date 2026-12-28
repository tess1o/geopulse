import Combine
import SwiftUI
import TrackerCore
import UIKit

/// Export & Import's jobs, the upload in progress and the picked file. One for the app, so an upload goes on (and its
/// progress shows again) when the page is left and opened again.
///
/// Everything here belongs to one session (`AccountModel.identity`): when it changes, including signing out, the
/// state goes at once, and results that arrive later for the old session are dropped.
@MainActor
final class DataExchangeModel: ObservableObject {
    static let shared = DataExchangeModel()

    struct Upload: Equatable {
        var fileName: String
        var size: Int64
        /// 0…1 for a file sent in chunks; nil while one request sends it all.
        var progress: Double?
    }

    /// A file picked for import; it stays readable (security-scoped) until it is replaced, removed or sent.
    struct PickedFile: Equatable {
        let url: URL
        let name: String
        let size: Int64
        fileprivate let accessing: Bool

        fileprivate func release() {
            if accessing { url.stopAccessingSecurityScopedResource() }
        }
    }

    /// What Immich has for the import: nil while unknown, else whether it's set up and its albums.
    struct ImmichStatus {
        var enabled: Bool
        var albums: [ImmichAlbum] = []
        var albumsFailure: String?
    }

    @Published private(set) var exportJobs: [ExportJob] = []
    @Published private(set) var currentExport: ExportJob?
    @Published private(set) var importJobs: [ImportJob] = []
    @Published private(set) var currentImport: ImportJob?
    /// The timeline rebuild of the running import.
    @Published private(set) var importTimeline: TimelineJob?
    @Published private(set) var upload: Upload?
    @Published private(set) var pickedFile: PickedFile?
    @Published private(set) var loaded = false
    @Published private(set) var loadFailure: String?
    @Published private(set) var downloaded: [String]

    private static let downloadedKey = "exports.downloaded"
    private let account: AccountModel
    private let defaults: UserDefaults
    private let timeline: TimelineFollowing
    private var accountChanges: AnyCancellable?

    /// The app's account and Timeline unless given (the tests give their own).
    init(account: AccountModel? = nil, defaults: UserDefaults = .standard, timeline: TimelineFollowing? = nil) {
        let account = account ?? .shared
        self.account = account
        self.defaults = defaults
        self.timeline = timeline ?? TimelineModel.shared
        downloaded = defaults.stringArray(forKey: Self.downloadedKey) ?? []
        accountChanges = account.$identity.removeDuplicates().dropFirst().sink { [weak self] _ in self?.reset() }
    }

    var exportRunning: Bool { currentExport?.isRunning == true }
    var importBusy: Bool { upload != nil || currentImport?.isRunning == true }
    var anyRunning: Bool { exportRunning || currentImport?.isRunning == true }

    func load() async {
        do {
            guard
                let (newExports, newImports) = try await account.request({ client in
                    async let exports = client.exportJobs()
                    async let imports = client.importJobs()
                    return try await (exports, imports)
                })
            else { return }
            exportJobs = newExports
            if let current = currentExport, let fresh = newExports.first(where: { $0.id == current.id }) {
                currentExport = fresh
            } else {
                currentExport = ExportJob.restorable(newExports, now: .now)
            }
            importJobs = newImports
            if let running = newImports.first(where: \.isRunning) {
                currentImport = running
            } else if let current = currentImport {
                // Finished meanwhile: show how it ended (a restarted server no longer lists it).
                currentImport = newImports.first { $0.id == current.id }
            }
            loaded = true
            loadFailure = nil
        } catch {
            guard !Task.isCancelled else { return }
            if !loaded { loadFailure = error.localizedDescription }
        }
    }

    /// The running jobs' progress, every 2 seconds while the page is open (the web polls the same way).
    func poll() async {
        if let job = currentExport, job.isRunning,
            let fresh = try? await account.request({ try await $0.exportJob(id: job.id) })
        {
            replace(export: fresh)
        }
        if let job = currentImport, job.isRunning,
            let fresh = try? await account.request({ try await $0.importJob(id: job.id) })
        {
            replace(import: fresh)
            if fresh.isFinished {
                importTimeline = nil
                // The import rebuilt the timeline: the Timeline follows it (or just loads the days again).
                let timeline = timeline
                Task {
                    await timeline.followRebuild(
                        jobId: fresh.status == "completed" ? fresh.timelineJobId : nil,
                        scheduled: false)
                }
            } else if let timelineId = fresh.timelineJobId,
                let rebuild = try? await account.request({ try await $0.timelineJob(id: timelineId) })
            {
                importTimeline = rebuild
            }
        }
    }

    // Export

    func startExport(_ draft: ExportDraft, calendar: Calendar) async throws {
        let request = try draft.request(in: calendar)
        guard let job = try await account.request({ try await $0.startExport(request) }) else { return }
        replace(export: job)
        currentExport = job
    }

    func delete(export job: ExportJob) async throws {
        guard try await account.request({ try await $0.deleteExport(id: job.id) }) != nil else { return }
        exportJobs.removeAll { $0.id == job.id }
        if currentExport?.id == job.id { currentExport = nil }
    }

    /// Downloads a completed export to a temporary file with the server's file name, to share or save. Nil when the
    /// account changed meanwhile: the file is removed, it belongs to the other account.
    func download(_ job: ExportJob) async throws -> URL? {
        // Check first, like the web: a missing or expired export is a clear message, not an error file.
        guard let fresh = try await account.request({ try await $0.exportJob(id: job.id) }) else { return nil }
        replace(export: fresh)
        guard fresh.isCompleted else { throw APIError.invalidResponse("The export isn't ready yet.") }
        guard !fresh.isExpired(at: .now) else { throw DataExchangeError("This export has expired. Start a new one.") }
        var downloadedFile: URL?
        guard
            let download = try await account.request({ client in
                let result = try await client.downloadExport(id: job.id)
                downloadedFile = result.file
                return result
            })
        else {
            downloadedFile.map { try? FileManager.default.removeItem(at: $0) }
            return nil
        }
        let url = try Self.temporaryURL(named: download.name)
        try FileManager.default.moveItem(at: download.file, to: url)
        markDownloaded(job.id)
        return url
    }

    func csvTemplate() async throws -> URL? {
        guard let data = try await account.request({ try await $0.csvImportTemplate() }) else { return nil }
        let url = try Self.temporaryURL(named: "geopulse-gps-import-template.csv")
        try data.write(to: url, options: .atomic)
        return url
    }

    func isDownloaded(_ job: ExportJob) -> Bool { downloaded.contains(job.id) }

    private func markDownloaded(_ id: String) {
        guard !downloaded.contains(id) else { return }
        downloaded = Array(([id] + downloaded).prefix(50))
        defaults.set(downloaded, forKey: Self.downloadedKey)
    }

    // Import

    /// Takes a picked file; throws when it isn't one of the format's files.
    func pick(_ url: URL, for format: DataImportFormat) throws {
        guard format.accepts(fileName: url.lastPathComponent) else {
            throw DataExchangeError("\(url.lastPathComponent) is not a \(format.label) file. Supported: \(format.filesText).")
        }
        let accessing = url.startAccessingSecurityScopedResource()
        let size = (try? url.resourceValues(forKeys: [.fileSizeKey]).fileSize).flatMap { $0 }.map(Int64.init) ?? 0
        releasePickedFile()
        pickedFile = PickedFile(url: url, name: url.lastPathComponent, size: size, accessing: accessing)
    }

    func releasePickedFile() {
        pickedFile?.release()
        pickedFile = nil
    }

    /// Sends the picked file and follows the import it starts. The upload owns the file while it runs: a new pick or
    /// another account can't take it away mid-read. iOS gives the upload some time to finish when the app goes to the
    /// background; a large one needs the app open.
    func startImport(_ draft: ImportDraft, calendar: Calendar) async throws {
        guard let file = pickedFile else { return }
        let options = try draft.options(in: calendar)
        let chunked = file.size > ImportUpload.defaultChunkThreshold
        let session = account.identity
        pickedFile = nil
        upload = Upload(fileName: file.name, size: file.size, progress: chunked ? 0 : nil)
        var background = UIBackgroundTaskIdentifier.invalid
        background = UIApplication.shared.beginBackgroundTask(withName: "GeoPulse import upload") {
            UIApplication.shared.endBackgroundTask(background)
            background = .invalid
        }
        var sent = false
        defer {
            if account.isCurrent(session) { upload = nil }
            if !sent, account.isCurrent(session), pickedFile == nil {
                pickedFile = file  // failed: the file stays picked, to try again
            } else {
                file.release()
            }
            if background != .invalid { UIApplication.shared.endBackgroundTask(background) }
        }
        let job = try await account.request { client in
            try await ImportUpload(file: file.url, fileName: file.name, format: draft.format, options: options)
                .run(with: client) { [weak self] value in await self?.setUploadProgress(value, chunked: chunked, session: session) }
        }
        sent = true
        if let job { started(job) }
    }

    func startImmichImport(_ draft: ImmichImportDraft, calendar: Calendar) async throws {
        guard let job = try await account.request({ try await $0.startImmichImport(draft, calendar: calendar) }) else { return }
        started(job)
    }

    // Immich

    /// Whether Immich is set up, and its albums by name. Nil when the account changed meanwhile.
    func immichStatus() async -> ImmichStatus? {
        do {
            guard let enabled = try await account.request({ try await $0.immichEnabled() }) else { return nil }
            guard enabled else { return ImmichStatus(enabled: false) }
            do {
                guard let albums = try await account.request({ try await $0.immichAlbums() }) else { return nil }
                return ImmichStatus(
                    enabled: true,
                    albums: albums.sorted { $0.albumName.localizedCompare($1.albumName) == .orderedAscending })
            } catch {
                return ImmichStatus(enabled: true, albumsFailure: error.localizedDescription)
            }
        } catch {
            return ImmichStatus(enabled: false)
        }
    }

    func immichPreview(_ draft: ImmichImportDraft, calendar: Calendar) async throws -> ImmichImportPreview? {
        try await account.request { try await $0.immichImportPreview(draft, calendar: calendar) }
    }

    /// Deletes the stays Immich imports added; the Timeline follows the rebuild. Returns what to tell the user.
    func removeImmichStays() async throws -> String? {
        guard let change = try await account.request({ try await $0.removeImmichPoints() }) else { return nil }
        let count = change.deletedCount ?? 0
        if count > 0 {
            let timeline = timeline
            Task {
                await timeline.followRebuild(
                    jobId: change.timelineJobId,
                    scheduled: change.timelineRegenerationScheduled == true)
            }
        }
        return count == 0
            ? "There are no Immich stays to remove."
            : "\(count.formatted()) points removed. Your timeline is being regenerated."
    }

    private func started(_ job: ImportJob) {
        importTimeline = nil
        replace(import: job)
        currentImport = job
    }

    private func setUploadProgress(_ value: Double, chunked: Bool, session: String?) {
        if chunked, account.isCurrent(session) { upload?.progress = value }
    }

    // Plumbing

    private func replace(export job: ExportJob) {
        if let index = exportJobs.firstIndex(where: { $0.id == job.id }) { exportJobs[index] = job } else { exportJobs.insert(job, at: 0) }
        if currentExport?.id == job.id { currentExport = job }
    }

    private func replace(import job: ImportJob) {
        if let index = importJobs.firstIndex(where: { $0.id == job.id }) { importJobs[index] = job } else { importJobs.insert(job, at: 0) }
        if currentImport?.id == job.id { currentImport = job }
    }

    /// Another session (or none): nothing of the old one stays on the page.
    private func reset() {
        exportJobs = []
        currentExport = nil
        importJobs = []
        currentImport = nil
        importTimeline = nil
        upload = nil
        releasePickedFile()
        loaded = false
        loadFailure = nil
    }

    private static func temporaryURL(named name: String) throws -> URL {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent("Exports/\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        return folder.appendingPathComponent((name as NSString).lastPathComponent)
    }
}

struct DataExchangeError: LocalizedError {
    let errorDescription: String?
    init(_ message: String) { errorDescription = message }
}
