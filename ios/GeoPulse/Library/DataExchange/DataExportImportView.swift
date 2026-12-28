import SwiftUI
import TrackerCore
import UIKit
import UniformTypeIdentifiers

// MARK: - Page

/// Export & Import, like the web's Data Export & Import page: export your data as a file in the background and
/// download it, or import a file (GeoPulse, OwnTracks, Google Timeline, GPX, GeoJSON, CSV) or your Immich photos.
struct DataExportImportView: View {
    enum Part: String, Hashable {
        case export, `import`
    }

    @EnvironmentObject private var account: AccountModel
    @ObservedObject private var model = DataExchangeModel.shared
    @State private var part: Part

    init(part: Part = .export) {
        #if DEBUG
        // Screenshots: `-debugStatusPage importData` opens the Import part.
        if UserDefaults.standard.string(forKey: "debugStatusPage") == "importData" {
            _part = State(initialValue: .import)
            return
        }
        #endif
        _part = State(initialValue: part)
    }

    var body: some View {
        LoadingState(failure: model.loadFailure, loaded: model.loaded, retry: model.load) {
            VStack(spacing: 0) {
                Picker("Section", selection: $part) {
                    Text("Export").tag(Part.export)
                    Text("Import").tag(Part.import)
                }
                .pickerStyle(.segmented)
                .padding(.horizontal)
                .padding(.bottom, 8)
                switch part {
                case .export: ExportForm(model: model)
                case .import: ImportForm(model: model)
                }
            }
            .background(Color(.systemGroupedBackground))
        }
        .navigationTitle("Export & Import")
        .navigationBarTitleDisplayMode(.inline)
        .task(id: account.identity) {
            await model.load()
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(2))
                if model.anyRunning { await model.poll() }
            }
        }
    }
}

/// "Exporting and importing are off in demo mode…".
private struct DemoNotice: View {
    let text: String
    var body: some View {
        Section {
            Label(text, systemImage: "lock.fill").font(.footnote).foregroundStyle(.secondary)
        }
    }
}

/// A Form row with a title, a spinner while `busy`, disabled with `disabled`.
private struct FormActionButton: View {
    let title: String
    let systemImage: String
    var busy = false
    var role: ButtonRole?
    let action: () -> Void

    var body: some View {
        Button(role: role, action: action) {
            HStack {
                Label(title, systemImage: systemImage)
                Spacer()
                if busy { ProgressView() }
            }
        }
        .disabled(busy)
    }
}

/// The data types of a GeoPulse export or import, as toggles, with Select All.
private struct DataTypesSection: View {
    @Binding var selection: Set<DataType>
    let importing: Bool
    let disabled: Bool

    var body: some View {
        Section {
            ForEach(DataType.allCases) { type in
                Toggle(
                    isOn: Binding(
                        get: { selection.contains(type) },
                        set: { on in if on { selection.insert(type) } else { selection.remove(type) } })
                ) {
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(type.label)
                            Text(type.description(importing: importing)).font(.footnote).foregroundStyle(.secondary)
                        }
                    } icon: {
                        Image(systemName: type.symbol)
                    }
                }
            }
        } header: {
            HStack {
                Text(importing ? "Data Types to Import" : "Data Types")
                Spacer()
                Button(selection.count == DataType.allCases.count ? "Deselect All" : "Select All") {
                    selection = selection.count == DataType.allCases.count ? [] : Set(DataType.allCases)
                }
                .font(.footnote)
                .textCase(nil)
            }
        } footer: {
            Text("Stays and trips aren't in the file: GeoPulse regenerates the timeline from your GPS data after an import.")
        }
        .disabled(disabled)
    }
}

/// From and To days, with the quick ranges.
private struct DayRangeRows: View {
    @Binding var start: Date
    @Binding var end: Date
    var presets = true

    var body: some View {
        if presets {
            Menu {
                ForEach(DayRange.Preset.allCases) { preset in
                    Button(preset.label) {
                        let days = preset.days(now: .now, in: Formatting.calendar)
                        start = days.start
                        end = days.end
                    }
                }
            } label: {
                Label("Quick Ranges", systemImage: "calendar")
            }
        }
        DatePicker("From", selection: $start, in: ...max(end, start), displayedComponents: .date)
        DatePicker("To", selection: $end, in: start..., displayedComponents: .date)
    }
}

// MARK: - Export

private struct ExportForm: View {
    @ObservedObject var model: DataExchangeModel
    @EnvironmentObject private var account: AccountModel
    @State private var draft: ExportDraft
    @State private var starting = false
    @State private var downloading: String?
    @State private var sharing: URL?
    @State private var deleting: ExportJob?
    @State private var failure: String?

    init(model: DataExchangeModel) {
        self.model = model
        let days = DayRange.Preset.last30Days.days(now: .now, in: Formatting.calendar)
        _draft = State(initialValue: ExportDraft(startDay: days.start, endDay: days.end))
    }

    private var readOnly: Bool { account.profile?.demoMode == true }
    private var locked: Bool { readOnly || model.exportRunning }
    private var problem: String? { draft.problem(in: Formatting.calendar) }

    var body: some View {
        Form {
            if readOnly { DemoNotice(text: "Exporting is off in demo mode: the demo dataset is reset regularly and can't be exported.") }
            if let job = model.currentExport { currentSection(job) }

            Section {
                Picker("Format", selection: $draft.format) {
                    ForEach(DataExportFormat.allCases) { format in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(format.label)
                            Text(format.description).font(.footnote).foregroundStyle(.secondary)
                        }
                        .tag(format)
                    }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            } header: {
                Text("Format")
            }
            .disabled(locked)

            formatOptions

            Section("Date Range") {
                DayRangeRows(start: $draft.startDay, end: $draft.endDay)
            }
            .disabled(locked)

            Section {
                FormActionButton(title: "Start Export", systemImage: "square.and.arrow.up", busy: starting) {
                    Task { await start() }
                }
                .disabled(locked || problem != nil)
            } footer: {
                if let problem {
                    Text(problem).foregroundStyle(.red)
                } else if model.exportRunning {
                    Text("An export is running. Start the next one when it is done.")
                } else {
                    Text("GeoPulse prepares the file in the background. It keeps it for a limited time: download it before it expires.")
                }
            }

            historySection
        }
        .environment(\.timeZone, Formatting.calendar.timeZone)
        .refreshable { await model.load() }
        .shareSheet($sharing)
        .alert(
            "Delete Export?", isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }),
            presenting: deleting
        ) { job in
            Button("Delete", role: .destructive) { Task { await delete(job) } }
            Button("Cancel", role: .cancel) {}
        } message: { _ in
            Text("The export and its file are deleted from the server.")
        }
        .saveFailure($failure, title: "Couldn't Complete")
    }

    @ViewBuilder private var formatOptions: some View {
        switch draft.format {
        case .geopulse:
            DataTypesSection(selection: $draft.dataTypes, importing: false, disabled: locked)
        case .owntracks:
            Section("OwnTracks File") {
                Picker("Layout", selection: $draft.owntracksLayout) {
                    ForEach(OwnTracksExportLayout.allCases) { layout in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(layout.label)
                            Text(layout.description).font(.footnote).foregroundStyle(.secondary)
                        }
                        .tag(layout)
                    }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            }
            .disabled(locked)
        case .gpx:
            Section {
                Picker("Package", selection: $draft.gpxLayout) {
                    ForEach(GpxExportLayout.allCases) { Text($0.label).tag($0) }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            } header: {
                Text("GPX File")
            } footer: {
                Text(
                    draft.gpxLayout == .single
                        ? "One GPX file with all tracks (raw GPS and timeline trips) and waypoints (timeline stays)."
                        : "Several GPX files in a ZIP archive.")
            }
            .disabled(locked)
        case .csv:
            Section {
                EmptyView()
            } footer: {
                Text(
                    "Every GPS point in the range, with the columns timestamp (ISO-8601, UTC), latitude, longitude, accuracy (m), velocity (km/h), altitude (m), battery (%), device_id and source_type."
                )
            }
        case .geojson:
            EmptyView()
        }
    }

    private func currentSection(_ job: ExportJob) -> some View {
        Section {
            ExportJobDetails(job: job, downloaded: model.isDownloaded(job), detailed: true)
            if job.isRunning {
                ProgressView(value: Double(min(max(job.progress ?? 0, 0), 100)), total: 100)
                if let text = job.progressMessage?.fallback, !text.isEmpty {
                    Text(text).font(.footnote).foregroundStyle(.secondary)
                }
            } else if job.canDownload(at: .now) {
                FormActionButton(title: "Download", systemImage: "square.and.arrow.down", busy: downloading == job.id) {
                    Task { await download(job) }
                }
                .disabled(readOnly)
            } else if job.isFailed {
                FieldProblem(text: job.failureText)
            }
            if !job.isRunning {
                Button("Delete Export", systemImage: "trash", role: .destructive) { deleting = job }
                    .disabled(readOnly)
            }
        } header: {
            Text(job.isRunning ? "Export in Progress" : "Current Export")
        } footer: {
            if job.isRunning {
                Text("You can leave this page while the export runs. GeoPulse notifies you when it is ready.")
            } else if job.canDownload(at: .now), let expires = job.expiresAt {
                Text(
                    "Available until \(AdminFormat.dateTime(expires)). Download opens the share sheet: Save to Files keeps it on the iPhone."
                )
            }
        }
    }

    private var historySection: some View {
        Section {
            if model.exportJobs.isEmpty {
                Text("No exports yet.").foregroundStyle(.secondary)
            }
            ForEach(model.exportJobs) { job in
                Button {
                    if job.canDownload(at: .now) && !readOnly { Task { await download(job) } }
                } label: {
                    HStack {
                        ExportJobDetails(job: job, downloaded: model.isDownloaded(job), detailed: false)
                        Spacer(minLength: 4)
                        if downloading == job.id {
                            ProgressView()
                        } else if job.canDownload(at: .now) {
                            Image(systemName: "square.and.arrow.down").foregroundStyle(Color.accentColor)
                        }
                    }
                }
                .buttonStyle(.plain)
                .swipeActions(allowsFullSwipe: false) {
                    if !job.isRunning && !readOnly {
                        Button("Delete", systemImage: "trash", role: .destructive) { deleting = job }
                    }
                }
                .contextMenu {
                    if job.canDownload(at: .now) && !readOnly {
                        Button("Download", systemImage: "square.and.arrow.down") { Task { await download(job) } }
                    }
                    if !job.isRunning && !readOnly {
                        Button("Delete", systemImage: "trash", role: .destructive) { deleting = job }
                    }
                }
            }
        } header: {
            Text("Recent Exports")
        } footer: {
            if !model.exportJobs.isEmpty { Text("Tap an export to download it; swipe to delete it.") }
        }
    }

    private func start() async {
        starting = true
        defer { starting = false }
        do {
            try await model.startExport(draft, calendar: Formatting.calendar)
        } catch {
            failure = error.localizedDescription
        }
    }

    private func download(_ job: ExportJob) async {
        guard downloading == nil else { return }
        downloading = job.id
        defer { downloading = nil }
        do {
            sharing = try await model.download(job)
        } catch {
            failure = error.localizedDescription
        }
    }

    private func delete(_ job: ExportJob) async {
        do {
            try await model.delete(export: job)
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// An export's format, status, range, size and age.
private struct ExportJobDetails: View {
    let job: ExportJob
    let downloaded: Bool
    let detailed: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 6) {
                Text(DataExportFormat.label(job.format)).font(.body.weight(.medium))
                JobStatusBadge(text: statusText, color: statusColor)
            }
            Text(rangeText).font(.footnote).foregroundStyle(.secondary)
            if detailed, job.format == DataExportFormat.geopulse.rawValue, let types = job.dataTypes, !types.isEmpty {
                Text(types.map(DataType.label).joined(separator: ", ")).font(.footnote).foregroundStyle(.secondary)
            }
            Text(detailLine).font(.footnote).foregroundStyle(.secondary)
        }
        .accessibilityElement(children: .combine)
    }

    private var statusText: String {
        if job.isCompleted && job.isExpired(at: .now) { return "Expired" }
        if job.isCompleted && downloaded { return "Downloaded" }
        return job.statusLabel
    }

    private var statusColor: Color {
        if job.isFailed { return .red }
        if job.isRunning { return .blue }
        if job.isExpired(at: .now) { return .gray }
        return .green
    }

    private var rangeText: String {
        guard let start = job.startTime, let end = job.endTime else { return "All time" }
        return Formatting.range(from: start, to: end, in: Formatting.calendar)
    }

    private var detailLine: String {
        var parts = ["Created \(AdminFormat.dateTime(job.createdAt))"]
        if let size = job.fileSizeBytes, size > 0 { parts.append(AdminFormat.bytes(size)) }
        return parts.joined(separator: " · ")
    }
}

private struct JobStatusBadge: View {
    let text: String
    let color: Color

    var body: some View {
        Text(text)
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .foregroundStyle(color)
            .background(color.opacity(0.15), in: Capsule())
    }
}

// MARK: - Import

private struct ImportForm: View {
    /// The web's import formats; Immich photos need no file.
    enum Choice: Hashable {
        case file(DataImportFormat)
        case immich

        var label: String {
            switch self {
            case let .file(format): return format.label
            case .immich: return "Immich Photos"
            }
        }

        var description: String {
            switch self {
            case let .file(format): return format.description
            case .immich: return "Adds stays where your Immich photos were taken."
            }
        }

        static let all: [Choice] = DataImportFormat.allCases.map(Choice.file) + [.immich]
    }

    @ObservedObject var model: DataExchangeModel
    @EnvironmentObject private var account: AccountModel
    @EnvironmentObject private var router: AppRouter
    @State private var choice: Choice = .file(.geopulse)
    @State private var draft: ImportDraft
    @State private var picking = false
    @State private var confirmingReplace = false
    @State private var sharing: URL?
    @State private var gettingTemplate = false
    @State private var failure: String?

    init(model: DataExchangeModel) {
        self.model = model
        let days = DayRange.Preset.last30Days.days(now: .now, in: Formatting.calendar)
        _draft = State(initialValue: ImportDraft(startDay: days.start, endDay: days.end))
    }

    private var readOnly: Bool { account.profile?.demoMode == true }
    private var locked: Bool { readOnly || model.importBusy }
    private var problem: String? {
        if model.pickedFile == nil { return nil }
        return draft.problem(in: Formatting.calendar)
    }

    var body: some View {
        Form {
            if readOnly { DemoNotice(text: "Importing is off in demo mode: it would change the shared demo dataset.") }
            if let upload = model.upload { uploadSection(upload) }
            if let job = model.currentImport { ImportJobSection(job: job, timeline: model.importTimeline) }

            Section {
                Picker("Format", selection: $choice) {
                    ForEach(Choice.all, id: \.self) { choice in
                        VStack(alignment: .leading, spacing: 2) {
                            Text(choice.label)
                            Text(choice.description).font(.footnote).foregroundStyle(.secondary)
                        }
                        .tag(choice)
                    }
                }
                .pickerStyle(.inline)
                .labelsHidden()
            } header: {
                Text("Format")
            }
            .disabled(locked)

            switch choice {
            case .immich:
                ImmichImportSections(model: model, locked: locked)
            case let .file(format):
                fileSections(format)
            }

            historySection
        }
        .environment(\.timeZone, Formatting.calendar.timeZone)
        .refreshable { await model.load() }
        .onChange(of: choice) { _, new in
            guard case let .file(format) = new else { return }
            draft.format = format
            // A file picked for one format is usually not one of another's (a .csv after switching to GPX).
            if let file = model.pickedFile, !format.accepts(fileName: file.name) { model.releasePickedFile() }
        }
        .fileImporter(isPresented: $picking, allowedContentTypes: Self.contentTypes(draft.format)) { result in
            do {
                try model.pick(try result.get(), for: draft.format)
            } catch {
                failure = error.localizedDescription
            }
        }
        .confirmationDialog("Replace Existing Data?", isPresented: $confirmingReplace, titleVisibility: .visible) {
            Button("Replace and Import", role: .destructive) { Task { await start() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text(Self.replaceWarning)
        }
        .shareSheet($sharing)
        .saveFailure($failure, title: "Couldn't Import")
    }

    private static let replaceWarning =
        "This permanently deletes the existing GPS and timeline data in the imported date range, and all your favorites when the file has favorites. The timeline is then regenerated in full."

    /// The file types the picker offers: the format's extensions (also types iOS only knows by their extension).
    static func contentTypes(_ format: DataImportFormat) -> [UTType] {
        let types = format.fileExtensions.compactMap { UTType(filenameExtension: $0) }
        return types.isEmpty ? [.data] : types
    }

    @ViewBuilder private func fileSections(_ format: DataImportFormat) -> some View {
        Section {
            if let file = model.pickedFile {
                LabeledContent {
                    Text(AdminFormat.bytes(file.size))
                } label: {
                    Label(file.name, systemImage: "doc.fill").lineLimit(2)
                }
                Button("Choose Another File…", systemImage: "folder") { picking = true }
                Button("Remove File", systemImage: "xmark.circle", role: .destructive) { model.releasePickedFile() }
            } else {
                Button("Choose File…", systemImage: "folder") { picking = true }
            }
            if format == .csv {
                FormActionButton(title: "Get CSV Template", systemImage: "tablecells", busy: gettingTemplate) {
                    Task { await template() }
                }
            }
        } header: {
            Text("File")
        } footer: {
            if format == .csv {
                Text(
                    "Only \(format.filesText). Columns: timestamp, latitude and longitude (required), accuracy, velocity, altitude, battery, device_id, source_type. UTF-8 with a header row, a period as the decimal separator, timestamps in UTC ending with Z; leave optional fields empty."
                )
            } else {
                Text("Only \(format.filesText).")
            }
        }
        .disabled(locked)

        if format.supportsDataTypes {
            DataTypesSection(selection: $draft.dataTypes, importing: true, disabled: locked)
        }

        Section {
            Toggle("Only Data Within a Date Range", isOn: $draft.limitToRange)
            if draft.limitToRange { DayRangeRows(start: $draft.startDay, end: $draft.endDay, presets: false) }
            Toggle("Replace Existing Data", isOn: $draft.replaceExisting)
        } header: {
            Text("Options")
        } footer: {
            if draft.replaceExisting {
                Text(Self.replaceWarning).foregroundStyle(.red)
            } else {
                Text(
                    "The import adds to your data. Replacing deletes the existing GPS data in the imported date range first (and all favorites, when the file has favorites)."
                )
            }
        }
        .disabled(locked)

        Section {
            FormActionButton(title: "Start Import", systemImage: "square.and.arrow.down", busy: model.upload != nil) {
                if draft.replaceExisting { confirmingReplace = true } else { Task { await start() } }
            }
            .disabled(locked || model.pickedFile == nil || problem != nil)
        } footer: {
            if let problem {
                Text(problem).foregroundStyle(.red)
            } else if model.currentImport?.isRunning == true {
                Text("An import is running. Start the next one when it is done.")
            } else {
                Text("Importing can take several minutes, depending on the file. You can leave this page once the upload is done.")
            }
        }
    }

    private func uploadSection(_ upload: DataExchangeModel.Upload) -> some View {
        Section {
            LabeledContent {
                Text(AdminFormat.bytes(upload.size))
            } label: {
                Text(upload.fileName).lineLimit(2)
            }
            if let progress = upload.progress {
                ProgressView(value: progress) {
                    Text("Uploading… \(progress.formatted(.percent.precision(.fractionLength(0))))").font(.footnote)
                }
            } else {
                HStack(spacing: 8) {
                    ProgressView()
                    Text("Uploading…").font(.footnote).foregroundStyle(.secondary)
                }
            }
        } header: {
            Text("Uploading File")
        } footer: {
            Text("Keep GeoPulse open until the upload is done. Large files can take several minutes, depending on your network.")
        }
    }

    private var historySection: some View {
        Section("Import History") {
            if model.importJobs.isEmpty {
                Text("No imports yet.").foregroundStyle(.secondary)
            }
            ForEach(model.importJobs) { job in
                VStack(alignment: .leading, spacing: 3) {
                    HStack(spacing: 6) {
                        Text(job.uploadedFileName ?? "Import").font(.body.weight(.medium)).lineLimit(1)
                        JobStatusBadge(text: job.statusLabel, color: job.status == "failed" ? .red : job.isRunning ? .blue : .green)
                    }
                    Text(
                        [
                            AdminFormat.dateTime(job.createdAt),
                            (job.fileSizeBytes ?? 0) > 0 ? AdminFormat.bytes(job.fileSizeBytes ?? 0) : nil
                        ]
                        .compactMap { $0 }.joined(separator: " · ")
                    )
                    .font(.footnote).foregroundStyle(.secondary)
                    if job.status == "failed" {
                        Text(job.failureText).font(.footnote).foregroundStyle(.red)
                    }
                }
                .accessibilityElement(children: .combine)
            }
        }
    }

    private func start() async {
        do {
            try await model.startImport(draft, calendar: Formatting.calendar)
        } catch {
            failure = error.localizedDescription
        }
    }

    private func template() async {
        gettingTemplate = true
        defer { gettingTemplate = false }
        do {
            sharing = try await model.csvTemplate()
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// The running or last import: its phase and progress, the timeline rebuild it waits for, and how it ended.
private struct ImportJobSection: View {
    let job: ImportJob
    let timeline: TimelineJob?
    @EnvironmentObject private var router: AppRouter

    var body: some View {
        Section {
            if let name = job.uploadedFileName {
                LabeledContent("File") { Text(name).lineLimit(2) }
            }
            if job.isRunning {
                ProgressView(value: Double(min(max(job.progress ?? 0, 0), 100)), total: 100) {
                    Text(job.phaseText).font(.footnote)
                }
                if let timeline, !timeline.isFinished {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Timeline Generation").font(.footnote.weight(.semibold))
                        ProgressView(value: Double(min(max(timeline.progressPercentage ?? 0, 0), 100)), total: 100)
                        if let step = timeline.currentStep?.fallback, !step.isEmpty {
                            Text(step).font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                }
            } else if job.status == "completed" {
                Label("Import completed", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
                if let types = job.detectedDataTypes, !types.isEmpty {
                    LabeledContent("Data") {
                        Text(types.map(DataType.label).joined(separator: ", ")).multilineTextAlignment(.trailing)
                    }
                }
                Button("Show Timeline", systemImage: "map") { router.tab = .timeline }
            } else {
                FieldProblem(text: job.failureText)
            }
            if let coverage = job.coverageText {
                Text(coverage).font(.footnote).foregroundStyle(.secondary)
            }
        } header: {
            Text(job.isRunning ? "Import in Progress" : "Last Import")
        } footer: {
            if job.isRunning {
                Text("You can leave this page while the import runs. GeoPulse notifies you when it finishes.")
            }
        }
    }
}

// MARK: - Immich photos

/// Stays from Immich photos (ImmichPhotoImport.vue): choose the photos, preview the stays, import them, or remove the
/// ones imports added.
private struct ImmichImportSections: View {
    @ObservedObject var model: DataExchangeModel
    let locked: Bool
    @EnvironmentObject private var account: AccountModel
    @State private var enabled: Bool?
    @State private var albums: [ImmichAlbum] = []
    @State private var albumsFailure: String?
    @State private var draft: ImmichImportDraft
    @State private var preview: ImmichImportPreview?
    @State private var previewing = false
    @State private var importing = false
    @State private var confirmingRemove = false
    @State private var removing = false
    @State private var removed: String?
    @State private var failure: String?

    init(model: DataExchangeModel, locked: Bool) {
        self.model = model
        self.locked = locked
        let today = Formatting.calendar.startOfDay(for: .now)
        let yearAgo = Formatting.calendar.date(byAdding: .year, value: -1, to: today) ?? today
        _draft = State(initialValue: ImmichImportDraft(startDay: yearAgo, endDay: today))
    }

    private var problem: String? { draft.problem(in: Formatting.calendar) }

    var body: some View {
        Group {
            switch enabled {
            case nil:
                Section {
                    HStack {
                        Spacer()
                        ProgressView()
                        Spacer()
                    }
                }
            case false?:
                Section {
                    Text("Connect Immich in your profile to add stays from your photos.")
                    NavigationLink {
                        ImmichSettingsView()
                    } label: {
                        Label("Immich Settings", systemImage: "photo.on.rectangle")
                    }
                }
            case true?:
                content
            }
        }
        .task(id: account.identity) { await load() }
        .onChange(of: draft) { _, _ in preview = nil }
        .alert("Remove Immich Stays?", isPresented: $confirmingRemove) {
            Button("Remove", role: .destructive) { Task { await remove() } }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("All stays added from Immich photos are removed, and your timeline is regenerated.")
        }
        .alert("Immich Stays", isPresented: Binding(get: { removed != nil }, set: { if !$0 { removed = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(removed ?? "")
        }
        .saveFailure($failure, title: "Couldn't Complete")
    }

    @ViewBuilder private var content: some View {
        Section {
            NavigationLink {
                ImmichAlbumPicker(albums: albums, selection: $draft.albumIds)
            } label: {
                LabeledContent("Albums", value: albumsText)
            }
            Toggle("Only Photos Taken Within a Date Range", isOn: $draft.limitToRange)
            if draft.limitToRange { DayRangeRows(start: $draft.startDay, end: $draft.endDay, presets: false) }
        } header: {
            Text("Photos to Use")
        } footer: {
            if let albumsFailure {
                Text("Couldn't load the albums: \(albumsFailure)").foregroundStyle(.red)
            } else {
                Text(
                    "Adds stays on days that have no other GPS data. Photos taken close together become one stay, a single photo a short stay; the time between stays stays a gap. Only your own photos are used, not ones shared by partners."
                )
            }
        }
        .disabled(locked)

        Section {
            FormActionButton(title: "Preview", systemImage: "eye", busy: previewing) { Task { await loadPreview() } }
                .disabled(locked || problem != nil)
        } footer: {
            if let problem {
                Text(problem).foregroundStyle(.red)
            } else {
                Text("Nothing is saved until you import. Reading a large library can take a minute.")
            }
        }

        if let preview { previewSections(preview) }

        Section {
            FormActionButton(title: "Remove Immich Stays", systemImage: "trash", busy: removing, role: .destructive) {
                confirmingRemove = true
            }
            .disabled(locked)
        } header: {
            Text("Remove Photo Stays")
        } footer: {
            Text("Deletes every point Immich imports added and regenerates your timeline. Your tracked GPS data stays as it is.")
        }
    }

    @ViewBuilder private func previewSections(_ preview: ImmichImportPreview) -> some View {
        Section {
            LabeledContent("Photos Found", value: preview.photosFound.formatted())
            LabeledContent("Photos Used", value: preview.photosUsed.formatted())
            LabeledContent("Stays to Add", value: preview.stayCount.formatted())
            LabeledContent("Days Filled", value: preview.daysFilled.formatted())
        } header: {
            Text("Preview")
        } footer: {
            if let first = preview.firstDay, let last = preview.lastDay {
                Text("From \(Self.day(first)) to \(Self.day(last))")
            }
        }
        if let reasons = preview.skipped?.reasons, !reasons.isEmpty {
            Section("Photos Left Out") {
                ForEach(reasons, id: \.label) { reason in
                    LabeledContent(reason.label, value: reason.count.formatted())
                }
            }
        }
        if !preview.stays.isEmpty {
            Section("Stays to Add") {
                ForEach(preview.stays.prefix(20)) { stay in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(Formatting.dayAndTime(stay.startTime, in: Formatting.calendar))
                        Text(stay.photoCount == 1 ? "1 photo" : "\(stay.photoCount.formatted()) photos")
                            .font(.footnote).foregroundStyle(.secondary)
                    }
                    .contextMenu {
                        Button("Open in Maps", systemImage: "map") {
                            if let url = URL(string: "https://maps.apple.com/?ll=\(stay.latitude),\(stay.longitude)&q=Photo") {
                                UIApplication.shared.open(url)
                            }
                        }
                    }
                }
                if preview.stayCount > 20 {
                    Text("…and \((preview.stayCount - 20).formatted()) more").foregroundStyle(.secondary)
                }
            }
        }
        Section {
            FormActionButton(
                title: preview.stayCount == 1 ? "Import 1 Stay" : "Import \(preview.stayCount.formatted()) Stays",
                systemImage: "square.and.arrow.down", busy: importing
            ) {
                Task { await startImport() }
            }
            .disabled(locked || preview.stayCount == 0)
        } footer: {
            Text(
                preview.stayCount == 0
                    ? "None of these photos can be added: they have no location, or they were taken on days that already have GPS data."
                    : "Importing a period again replaces the stays an earlier Immich import added there.")
        }
    }

    private var albumsText: String {
        switch draft.albumIds.count {
        case 0: return "All My Photos"
        case 1: return albums.first { draft.albumIds.contains($0.id) }?.albumName ?? "1 Album"
        default: return "\(draft.albumIds.count) Albums"
        }
    }

    /// "2015-06-01" in the user's date format.
    private static func day(_ text: String) -> String {
        let parts = text.split(separator: "-").compactMap { Int($0) }
        guard parts.count == 3,
            let date = Formatting.calendar.date(from: DateComponents(year: parts[0], month: parts[1], day: parts[2], hour: 12))
        else { return text }
        return Formatting.day(date, in: Formatting.calendar)
    }

    private func load() async {
        guard let status = await model.immichStatus() else { return }
        enabled = status.enabled
        albums = status.albums
        albumsFailure = status.albumsFailure
    }

    private func loadPreview() async {
        previewing = true
        defer { previewing = false }
        do {
            let requested = draft
            let result = try await model.immichPreview(requested, calendar: Formatting.calendar)
            if requested == draft, let result { preview = result }
        } catch {
            failure = error.localizedDescription
        }
    }

    private func startImport() async {
        importing = true
        defer { importing = false }
        do {
            try await model.startImmichImport(draft, calendar: Formatting.calendar)
            preview = nil
        } catch {
            failure = error.localizedDescription
        }
    }

    private func remove() async {
        removing = true
        defer { removing = false }
        do {
            guard let message = try await model.removeImmichStays() else { return }
            preview = nil
            removed = message
        } catch {
            failure = error.localizedDescription
        }
    }
}

/// The Immich albums to take photos from; none chosen means all of the user's photos.
private struct ImmichAlbumPicker: View {
    let albums: [ImmichAlbum]
    @Binding var selection: Set<String>

    var body: some View {
        List {
            Section {
                Button {
                    selection = []
                } label: {
                    HStack {
                        Text("All My Photos").foregroundStyle(Color(.label))
                        Spacer()
                        if selection.isEmpty { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
                    }
                }
            }
            Section {
                if albums.isEmpty { Text("No albums in Immich.").foregroundStyle(.secondary) }
                ForEach(albums) { album in
                    Button {
                        if selection.contains(album.id) { selection.remove(album.id) } else { selection.insert(album.id) }
                    } label: {
                        HStack {
                            Text(album.albumName).foregroundStyle(Color(.label))
                            Spacer()
                            if selection.contains(album.id) { Image(systemName: "checkmark").foregroundStyle(Color.accentColor) }
                        }
                    }
                }
            } footer: {
                Text("Photos in at least one of the chosen albums are used.")
            }
        }
        .navigationTitle("Albums")
        .navigationBarTitleDisplayMode(.inline)
    }
}
