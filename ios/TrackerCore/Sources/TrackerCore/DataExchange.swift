import Foundation

// Export & Import (the web's DataExportImportPage: DataExportTab, DataImportTab, ImmichPhotoImport and the
// exportImport store): background export jobs to download, file imports (direct or in chunks), and stays from Immich
// photos.

/// What a GeoPulse export holds and a GeoPulse import restores (`ExportImportConstants.DataTypes`).
public enum DataType: String, CaseIterable, Identifiable, Sendable {
    case rawgps, favorites, reversegeocodinglocation, locationsources, userinfo, timelinelabels, timelineedits
    case tripworkspace, notificationtemplates, geofencing, notes, weathersamples, mapmatching

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .rawgps: return "Raw GPS Data"
        case .favorites: return "Favorite Locations"
        case .reversegeocodinglocation: return "Reverse Geocoding Data"
        case .locationsources: return "Location Sources"
        case .userinfo: return "User Information"
        case .timelinelabels: return "Timeline Labels"
        case .timelineedits: return "Timeline Edits"
        case .tripworkspace: return "Trip Plans"
        case .notificationtemplates: return "Notification Templates"
        case .geofencing: return "Geofences"
        case .notes: return "Timeline Notes"
        case .weathersamples: return "Weather Samples"
        case .mapmatching: return "Map Matching"
        }
    }

    public func description(importing: Bool = false) -> String {
        switch self {
        case .rawgps: return "All your location points with timestamps and accuracy"
        case .favorites: return "Your saved favorite places and areas"
        case .reversegeocodinglocation: return "Address information and place names for your locations"
        case .locationsources: return "Your configured GPS tracking apps and endpoints"
        case .userinfo: return "Your profile and preferences (excludes sensitive data)"
        case .timelinelabels: return "Timeline labels and their date ranges"
        case .timelineedits: return "Your reversible place, time, movement, and structural timeline changes"
        case .tripworkspace: return "Trips, plans, notes, and collaborators"
        case .notificationtemplates: return "Templates used by geofence notifications"
        case .geofencing: return "Geofence rules and monitored subjects"
        case .notes: return "GeoPulse notes attached to timeline places and dates"
        case .weathersamples: return "Fetched weather observations in the selected range"
        case .mapmatching:
            return importing
                ? "Restores completed matched route cache for timeline trips"
                : "Completed matched route cache for timeline trips"
        }
    }

    public var symbol: String {
        switch self {
        case .rawgps: return "location.fill"
        case .favorites: return "star.fill"
        case .reversegeocodinglocation: return "map.fill"
        case .locationsources: return "antenna.radiowaves.left.and.right"
        case .userinfo: return "person.fill"
        case .timelinelabels: return "tag.fill"
        case .timelineedits: return "pencil"
        case .tripworkspace: return "suitcase.fill"
        case .notificationtemplates: return "bell.fill"
        case .geofencing: return "square.dashed"
        case .notes: return "note.text"
        case .weathersamples: return "cloud.sun.fill"
        case .mapmatching: return "road.lanes"
        }
    }

    /// A data type of a job as the server names it (also older ones like `timelineoverrides`), for display.
    public static func label(_ name: String) -> String {
        if let type = DataType(rawValue: name) { return type.label }
        switch name {
        case "timelineoverrides": return "Timeline Overrides"
        case "statistics": return "Statistics"
        default: return name
        }
    }
}

// MARK: - Export

public enum DataExportFormat: String, CaseIterable, Identifiable, Sendable {
    case geopulse, owntracks, geojson, gpx, csv

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .geopulse: return "GeoPulse"
        case .owntracks: return "OwnTracks"
        case .geojson: return "GeoJSON"
        case .gpx: return "GPX"
        case .csv: return "CSV"
        }
    }

    public var description: String {
        switch self {
        case .geopulse: return "Native GeoPulse format with all data types. It can be imported back into GeoPulse."
        case .owntracks: return "Compatible with the OwnTracks format (GPS data only)."
        case .geojson: return "Standard GeoJSON for GIS tools (GPS data only)."
        case .gpx: return "GPS Exchange Format with tracks and waypoints, for GPXSee, QGIS or Garmin."
        case .csv: return "Comma-separated values for Excel and data analysis tools (GPS data only)."
        }
    }

    /// A job's format as the server names it (also `debug`).
    public static func label(_ name: String?) -> String {
        guard let name else { return "Export" }
        if name == "debug" { return "Debug Export" }
        return DataExportFormat(rawValue: name)?.label ?? name
    }
}

/// How a GPX export is packaged.
public enum GpxExportLayout: String, CaseIterable, Identifiable, Sendable {
    /// One GPX file with all tracks (raw GPS and timeline trips) and waypoints (stays).
    case single
    /// A ZIP with one GPX file per trip and stay.
    case zipPerTrip = "zip-per-trip"
    /// A ZIP with one GPX file per day.
    case zipPerDay = "zip-per-day"

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .single: return "Single GPX File"
        case .zipPerTrip: return "ZIP, One File per Trip or Stay"
        case .zipPerDay: return "ZIP, One File per Day"
        }
    }
}

/// The JSON shape of an OwnTracks export.
public enum OwnTracksExportLayout: String, CaseIterable, Identifiable, Sendable {
    /// `{count, locations}`, like the OwnTracks Recorder's `ocat`.
    case ocat
    /// A JSON array of location messages, like older GeoPulse exports.
    case array

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .ocat: return "Official Recorder Format"
        case .array: return "Legacy GeoPulse Array"
        }
    }

    public var description: String {
        switch self {
        case .ocat: return "A JSON object with count and locations, like OwnTracks ocat exports."
        case .array: return "A JSON array of location messages, like older GeoPulse OwnTracks exports."
        }
    }
}

/// The export form: `POST /api/v1/exports`.
public struct ExportDraft: Equatable, Sendable {
    public var format: DataExportFormat = .geopulse
    public var dataTypes: Set<DataType> = Set(DataType.allCases)
    public var gpxLayout: GpxExportLayout = .single
    public var owntracksLayout: OwnTracksExportLayout = .ocat
    /// Whole days, from the start of `startDay` to the end of `endDay` in `calendar`'s time zone.
    public var startDay: Date
    public var endDay: Date

    public init(startDay: Date, endDay: Date) {
        self.startDay = startDay
        self.endDay = endDay
    }

    /// Why it can't start, or nil.
    public func problem(in calendar: Calendar) -> String? {
        if calendar.startOfDay(for: startDay) > calendar.startOfDay(for: endDay) { return "The start date is after the end date." }
        if format == .geopulse && dataTypes.isEmpty { return "Choose at least one data type." }
        return nil
    }

    public func request(in calendar: Calendar) throws -> Data {
        let range = DayRange.instants(from: startDay, to: endDay, in: calendar)
        var body: [String: Any] = [
            "format": format.rawValue,
            "startTime": DayRange.instant(range.start),
            "endTime": DayRange.instant(range.end)
        ]
        switch format {
        case .geopulse: body["dataTypes"] = DataType.allCases.filter(dataTypes.contains).map(\.rawValue)
        case .gpx: body["gpxLayout"] = gpxLayout.rawValue
        case .owntracks: body["owntracksLayout"] = owntracksLayout.rawValue
        case .geojson, .csv: break
        }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }
}

/// An export job (`ExportJobResponse`).
public struct ExportJob: Decodable, Equatable, Identifiable, Sendable {
    public var exportJobId: String
    public var format: String?
    /// processing, validating, completed or failed.
    public var status: String
    public var progress: Int?
    public var progressMessage: ServerMessage?
    public var createdAt: Date?
    public var completedAt: Date?
    public var downloadUrl: String?
    public var expiresAt: Date?
    public var dataTypes: [String]?
    public var startTime: Date?
    public var endTime: Date?
    public var fileSizeBytes: Int64?
    public var error: ServerMessage?

    public var id: String { exportJobId }
    public var isRunning: Bool { status == "processing" || status == "validating" }
    public var isCompleted: Bool { status == "completed" }
    public var isFailed: Bool { status == "failed" }

    public func isExpired(at now: Date) -> Bool {
        guard let expiresAt else { return false }
        return expiresAt <= now
    }

    public func canDownload(at now: Date) -> Bool { isCompleted && !isExpired(at: now) }

    public var statusLabel: String { JobStatus.label(status) }

    public var failureText: String { error?.fallback.flatMap { $0.isEmpty ? nil : $0 } ?? "The export failed for an unknown reason." }

    /// The job the page shows after it opens (the web's `selectRestorableExportJob`): the newest one still running,
    /// else the newest completed one that can still be downloaded.
    public static func restorable(_ jobs: [ExportJob], now: Date) -> ExportJob? {
        let newestFirst = jobs.sorted { ($0.createdAt ?? .distantPast) > ($1.createdAt ?? .distantPast) }
        return newestFirst.first(where: \.isRunning) ?? newestFirst.first { $0.canDownload(at: now) }
    }
}

public enum JobStatus {
    public static func label(_ status: String) -> String {
        switch status {
        case "processing": return "Processing"
        case "validating": return "Validating"
        case "completed": return "Completed"
        case "failed": return "Failed"
        default: return status.capitalized
        }
    }
}

/// A page of jobs (`SliceResponse`).
struct JobSlice<Item: Decodable>: Decodable {
    var items: [Item]
}

// MARK: - Import

public enum DataImportFormat: String, CaseIterable, Identifiable, Sendable {
    case geopulse, owntracks
    case googleTimeline = "google-timeline"
    case gpx, geojson, csv

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .geopulse: return "GeoPulse"
        case .owntracks: return "OwnTracks"
        case .googleTimeline: return "Google Timeline"
        case .gpx: return "GPX"
        case .geojson: return "GeoJSON"
        case .csv: return "CSV"
        }
    }

    public var description: String {
        switch self {
        case .geopulse: return "A ZIP file from a GeoPulse export."
        case .owntracks: return "Adds the GPS points of an OwnTracks export to your timeline."
        case .googleTimeline: return "Adds the GPS points and activities of your Google Timeline or Takeout files."
        case .gpx: return "Adds the tracks and routes of a GPX file, or of a ZIP with several GPX files."
        case .geojson: return "Adds the GPS points of GeoJSON Point and LineString features."
        case .csv: return "Adds the GPS points of a CSV file. Get the template for its columns."
        }
    }

    /// The file name endings the server accepts (`ImportFormat`).
    public var fileExtensions: [String] {
        switch self {
        case .geopulse: return ["zip"]
        case .owntracks, .googleTimeline: return ["json"]
        case .gpx: return ["gpx", "zip"]
        case .geojson: return ["json", "geojson"]
        case .csv: return ["csv"]
        }
    }

    public var supportsDataTypes: Bool { self == .geopulse }

    public func accepts(fileName: String) -> Bool {
        fileExtensions.contains((fileName as NSString).pathExtension.lowercased())
    }

    /// "GPX files (.gpx, .zip)".
    public var filesText: String {
        "\(label) files (\(fileExtensions.map { ".\($0)" }.joined(separator: ", ")))"
    }
}

/// The import form's options (`ImportOptions`).
public struct ImportDraft: Equatable, Sendable {
    public var format: DataImportFormat = .geopulse
    public var dataTypes: Set<DataType> = Set(DataType.allCases)
    public var limitToRange = false
    public var startDay: Date
    public var endDay: Date
    public var replaceExisting = false

    public init(startDay: Date, endDay: Date) {
        self.startDay = startDay
        self.endDay = endDay
    }

    public func problem(in calendar: Calendar) -> String? {
        if format.supportsDataTypes && dataTypes.isEmpty { return "Choose at least one data type." }
        if limitToRange && calendar.startOfDay(for: startDay) > calendar.startOfDay(for: endDay) {
            return "The start date is after the end date."
        }
        return nil
    }

    /// The `options` part of the upload.
    public func options(in calendar: Calendar) throws -> Data {
        var body: [String: Any] = ["importFormat": format.rawValue, "clearDataBeforeImport": replaceExisting]
        if format.supportsDataTypes { body["dataTypes"] = DataType.allCases.filter(dataTypes.contains).map(\.rawValue) }
        if limitToRange {
            let range = DayRange.instants(from: startDay, to: endDay, in: calendar)
            body["startTime"] = DayRange.instant(range.start)
            body["endTime"] = DayRange.instant(range.end)
        }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }
}

/// An import job (`ImportJobResponse`).
public struct ImportJob: Decodable, Equatable, Identifiable, Sendable {
    public var importJobId: String
    /// validating, processing, completed or failed.
    public var status: String
    /// validating, importing, clearing_existing_data, timeline_generation, completed or failed.
    public var phase: String?
    public var uploadedFileName: String?
    public var fileSizeBytes: Int64?
    public var detectedDataTypes: [String]?
    public var progressMessage: ServerMessage?
    public var error: ServerMessage?
    public var progress: Int?
    public var createdAt: Date?
    public var completedAt: Date?
    public var timelineJobId: String?
    /// updating or off, once GPS points changed.
    public var coverageUpdate: String?

    public var id: String { importJobId }
    public var isRunning: Bool { status == "processing" || status == "validating" }
    public var isFinished: Bool { status == "completed" || status == "failed" }
    public var statusLabel: String { JobStatus.label(status) }

    /// What it is doing now: the server's sentence, else one for its phase.
    public var phaseText: String {
        if let text = progressMessage?.fallback, !text.isEmpty { return text }
        switch phase {
        case "validating": return "Validating the file…"
        case "clearing_existing_data": return "Removing the existing data it replaces…"
        case "timeline_generation": return "Generating the timeline…"
        case "completed": return "Completed"
        case "failed": return "Failed"
        default: return status == "validating" ? "Validating the file…" : "Importing…"
        }
    }

    public var failureText: String { error?.fallback.flatMap { $0.isEmpty ? nil : $0 } ?? "The import failed for an unknown reason." }

    /// The coverage note of a finished import.
    public var coverageText: String? {
        guard isFinished else { return nil }
        switch coverageUpdate {
        case "updating":
            return status == "failed"
                ? "The GPS points this import saved are being added to coverage in the background."
                : "Coverage is updating in the background."
        case "off": return "Coverage is off; it catches up with this import when you turn it on."
        default: return nil
        }
    }
}

/// A chunked upload session (`ChunkedUploadInitResponse`).
public struct ChunkedImportUpload: Decodable, Equatable, Sendable {
    public var uploadId: String
    public var totalChunks: Int
    public var chunkSizeBytes: Int64
}

/// Sends an import file: in one request up to `chunkThreshold` (80 MB, like the web), else in the server's chunks
/// (which a proxy like Cloudflare lets through), reading only one chunk at a time.
public struct ImportUpload: Sendable {
    public static let defaultChunkThreshold: Int64 = 80 * 1024 * 1024

    public var file: URL
    public var fileName: String
    public var format: DataImportFormat
    public var options: Data
    public var chunkThreshold: Int64

    public init(
        file: URL, fileName: String? = nil, format: DataImportFormat, options: Data,
        chunkThreshold: Int64 = ImportUpload.defaultChunkThreshold
    ) {
        self.file = file
        self.fileName = fileName ?? file.lastPathComponent
        self.format = format
        self.options = options
        self.chunkThreshold = chunkThreshold
    }

    /// `progress` gets 0…1 as chunks arrive (a direct upload reports only its end).
    public func run(with client: GeoPulseClient, progress: @Sendable (Double) async -> Void = { _ in }) async throws -> ImportJob {
        let size = try Self.size(of: file)
        guard size > 0 else { throw APIError.invalidResponse("The file is empty.") }
        if size <= chunkThreshold {
            let job = try await client.importFile(
                Data(contentsOf: file, options: .mappedIfSafe), fileName: fileName,
                format: format, options: options)
            await progress(1)
            return job
        }
        let session = try await client.startChunkedImport(fileName: fileName, fileSize: size, format: format, options: options)
        do {
            let handle = try FileHandle(forReadingFrom: file)
            defer { try? handle.close() }
            let chunkSize = max(1, session.chunkSizeBytes)
            for index in 0..<session.totalChunks {
                try Task.checkCancellation()
                try handle.seek(toOffset: UInt64(Int64(index) * chunkSize))
                let chunk = try handle.read(upToCount: Int(min(chunkSize, size - Int64(index) * chunkSize))) ?? Data()
                try await Self.retrying { try await client.uploadImportChunk(uploadId: session.uploadId, index: index, chunk) }
                await progress(Double(index + 1) / Double(max(1, session.totalChunks)))
            }
            return try await client.completeChunkedImport(uploadId: session.uploadId)
        } catch {
            await client.abortChunkedImport(uploadId: session.uploadId)
            throw error
        }
    }

    static func size(of file: URL) throws -> Int64 {
        let values = try file.resourceValues(forKeys: [.fileSizeKey])
        if let size = values.fileSize { return Int64(size) }
        let attributes = try FileManager.default.attributesOfItem(atPath: file.path)
        return (attributes[.size] as? NSNumber)?.int64Value ?? 0
    }

    /// Three tries, 1 s and 2 s apart, like the web; a refusal (4xx) or a lost session is not retried.
    static func retrying(_ attempt: () async throws -> Void) async throws {
        var delay: UInt64 = 1_000_000_000
        for remaining in (0..<3).reversed() {
            do {
                try await attempt()
                return
            } catch let error as APIError {
                switch error {
                case .signedOut: throw error
                case let .http(status, _, _) where (400..<500).contains(status) && status != 408 && status != 429: throw error
                default: if remaining == 0 { throw error }
                }
            }
            try await Task.sleep(nanoseconds: delay)
            delay *= 2
        }
    }
}

/// A `multipart/form-data` body.
public struct MultipartForm {
    public let boundary: String
    private var body = Data()

    public init(boundary: String = "GeoPulse-\(UUID().uuidString)") {
        self.boundary = boundary
    }

    public var contentType: String { "multipart/form-data; boundary=\(boundary)" }

    public mutating func field(_ name: String, _ value: String) {
        part(name: name, fileName: nil, contentType: nil, Data(value.utf8))
    }

    public mutating func json(_ name: String, _ value: Data) {
        part(name: name, fileName: nil, contentType: "application/json", value)
    }

    public mutating func file(_ name: String, fileName: String, contentType: String = "application/octet-stream", _ data: Data) {
        part(name: name, fileName: fileName, contentType: contentType, data)
    }

    public func data() -> Data {
        var result = body
        result.append(Data("--\(boundary)--\r\n".utf8))
        return result
    }

    private mutating func part(name: String, fileName: String?, contentType: String?, _ data: Data) {
        var header = "--\(boundary)\r\nContent-Disposition: form-data; name=\"\(Self.quoted(name))\""
        if let fileName { header += "; filename=\"\(Self.quoted(fileName))\"" }
        header += "\r\n"
        if let contentType { header += "Content-Type: \(contentType)\r\n" }
        header += "\r\n"
        body.append(Data(header.utf8))
        body.append(data)
        body.append(Data("\r\n".utf8))
    }

    /// Quotes and line breaks would end the header value early.
    private static func quoted(_ text: String) -> String {
        text.replacingOccurrences(of: "\"", with: "%22").replacingOccurrences(of: "\r", with: "%0D")
            .replacingOccurrences(of: "\n", with: "%0A")
    }
}

// MARK: - Immich photos

/// Which Immich photos an import uses (`ImmichTimelineImportRequest`).
public struct ImmichImportDraft: Equatable, Sendable {
    /// Empty: all of the user's own photos.
    public var albumIds: Set<String> = []
    public var limitToRange = false
    public var startDay: Date
    public var endDay: Date

    public init(startDay: Date, endDay: Date) {
        self.startDay = startDay
        self.endDay = endDay
    }

    public func problem(in calendar: Calendar) -> String? {
        limitToRange && calendar.startOfDay(for: startDay) > calendar.startOfDay(for: endDay)
            ? "The start date is after the end date." : nil
    }

    func range(in calendar: Calendar) -> (start: Date, end: Date)? {
        limitToRange ? DayRange.instants(from: startDay, to: endDay, in: calendar) : nil
    }

    func query(in calendar: Calendar) -> [URLQueryItem] {
        var items = albumIds.sorted().map { URLQueryItem(name: "albumIds", value: $0) }
        if let range = range(in: calendar) {
            items.append(URLQueryItem(name: "startTime", value: DayRange.instant(range.start)))
            items.append(URLQueryItem(name: "endTime", value: DayRange.instant(range.end)))
        }
        return items
    }

    func body(in calendar: Calendar) throws -> Data {
        var body: [String: Any] = ["albumIds": albumIds.sorted()]
        if let range = range(in: calendar) {
            body["startTime"] = DayRange.instant(range.start)
            body["endTime"] = DayRange.instant(range.end)
        }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }
}

/// What an Immich import would add (`ImmichTimelineImportPreview`).
public struct ImmichImportPreview: Decodable, Equatable, Sendable {
    public struct Skipped: Decodable, Equatable, Sendable {
        public var notAnImage = 0
        public var notOwned = 0
        public var archivedOrHidden = 0
        public var noTime = 0
        public var noLocation = 0
        public var dayHasTracking = 0

        /// The reasons with photos, in the web's order.
        public var reasons: [(label: String, count: Int)] {
            [
                ("On days that already have GPS data", dayHasTracking), ("Without a location", noLocation),
                ("Without a capture time", noTime), ("Shared by other Immich users", notOwned),
                ("Archived, hidden or in the trash", archivedOrHidden), ("Videos", notAnImage)
            ].filter { $0.1 > 0 }
        }
    }

    public struct Stay: Decodable, Equatable, Sendable, Identifiable {
        public var startTime: Date
        public var endTime: Date
        public var latitude: Double
        public var longitude: Double
        public var photoCount: Int
        public var photoId: String?

        public var id: String { "\(startTime.timeIntervalSince1970)-\(latitude)-\(longitude)" }
    }

    public var photosFound: Int
    public var photosUsed: Int
    public var skipped: Skipped?
    public var stayCount: Int
    public var daysFilled: Int
    /// Days (yyyy-MM-dd) in the user's time zone.
    public var firstDay: String?
    public var lastDay: String?
    /// At most 500; `stayCount` has the total.
    public var stays: [Stay]
}

// MARK: - Client

extension GeoPulseClient {
    // Export

    public func exportJobs() async throws -> [ExportJob] {
        let slice: JobSlice<ExportJob> = try await authorizedJSON(
            "api/v1/exports",
            query: [
                URLQueryItem(name: "page", value: "0"),
                URLQueryItem(name: "size", value: "10")
            ])
        return slice.items
    }

    public func startExport(_ request: Data) async throws -> ExportJob {
        try await authorizedJSON("api/v1/exports", method: "POST", body: request)
    }

    public func exportJob(id: String) async throws -> ExportJob {
        try await authorizedJSON("api/v1/exports/\(Self.segment(id))")
    }

    public func deleteExport(id: String) async throws {
        _ = try await authorized("api/v1/exports/\(Self.segment(id))", method: "DELETE", query: [], body: nil)
    }

    /// Downloads a completed export to a temporary file the caller owns, with the server's file name. A refusal comes
    /// back as its problem response; a web page in its place (a proxy's sign-in page) is an error too.
    public func downloadExport(id: String) async throws -> (file: URL, name: String) {
        let download = try await authorizedDownload(
            "api/v1/exports/\(Self.segment(id))/content",
            accept: "application/zip, application/json, application/gpx+xml, text/csv, application/problem+json")
        guard download.status == 200, download.mimeType != "text/html" else {
            defer { try? FileManager.default.removeItem(at: download.file) }
            guard download.status != 200 else {
                throw APIError.invalidResponse("the server answered with a web page instead of the export")
            }
            throw Self.httpError(HTTPResult(status: download.status, body: download.prefix()))
        }
        let name = download.suggestedFilename.flatMap { $0.isEmpty ? nil : $0 } ?? "geopulse-export"
        return (download.file, name)
    }

    /// The CSV import template.
    public func csvImportTemplate() async throws -> Data {
        try await authorized(
            "api/v1/exports/csv-template", method: "GET", query: [], body: nil,
            accept: "text/csv, application/problem+json"
        ).body
    }

    // Import

    public func importJobs() async throws -> [ImportJob] {
        let slice: JobSlice<ImportJob> = try await authorizedJSON(
            "api/v1/imports",
            query: [
                URLQueryItem(name: "page", value: "0"),
                URLQueryItem(name: "size", value: "10")
            ])
        return slice.items
    }

    public func importJob(id: String) async throws -> ImportJob {
        try await authorizedJSON("api/v1/imports/\(Self.segment(id))")
    }

    /// One request with the whole file (`POST /api/v1/imports`).
    public func importFile(_ data: Data, fileName: String, format: DataImportFormat, options: Data) async throws -> ImportJob {
        var form = MultipartForm()
        form.file("file", fileName: fileName, data)
        form.field("format", format.rawValue)
        form.json("options", options)
        let result = try await authorized(
            "api/v1/imports", method: "POST", query: [], body: form.data(),
            contentType: form.contentType)
        return try Self.decode(result.body)
    }

    public func startChunkedImport(
        fileName: String, fileSize: Int64, format: DataImportFormat,
        options: Data
    ) async throws -> ChunkedImportUpload {
        var body: [String: Any] = ["fileName": fileName, "fileSize": fileSize, "importFormat": format.rawValue]
        body["options"] = try JSONSerialization.jsonObject(with: options)
        return try await authorizedJSON(
            "api/v1/import-uploads", method: "POST",
            body: try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys]))
    }

    public func uploadImportChunk(uploadId: String, index: Int, _ chunk: Data) async throws {
        var form = MultipartForm()
        form.file("chunk", fileName: "chunk_\(index)", chunk)
        _ = try await authorized(
            "api/v1/import-uploads/\(Self.segment(uploadId))/parts/\(index)", method: "PUT",
            query: [], body: form.data(), contentType: form.contentType)
    }

    public func completeChunkedImport(uploadId: String) async throws -> ImportJob {
        try await authorizedJSON("api/v1/import-uploads/\(Self.segment(uploadId))/completion", method: "POST")
    }

    /// Frees the server's parts of an upload that won't be completed.
    public func abortChunkedImport(uploadId: String) async {
        _ = try? await authorizedResult(
            "api/v1/import-uploads/\(Self.segment(uploadId))", method: "DELETE", query: [],
            body: nil)
    }

    // Immich

    public func immichImportPreview(_ draft: ImmichImportDraft, calendar: Calendar) async throws -> ImmichImportPreview {
        try await authorizedJSON("api/v1/integrations/immich/timeline-imports/preview", query: draft.query(in: calendar))
    }

    public func startImmichImport(_ draft: ImmichImportDraft, calendar: Calendar) async throws -> ImportJob {
        try await authorizedJSON(
            "api/v1/integrations/immich/timeline-imports", method: "POST",
            body: try draft.body(in: calendar))
    }

    /// Deletes every point Immich imports added; GeoPulse rebuilds the timeline.
    public func removeImmichPoints() async throws -> GpsChange {
        try await authorizedJSON("api/v1/gps/points/sources/IMMICH", method: "DELETE")
    }
}
