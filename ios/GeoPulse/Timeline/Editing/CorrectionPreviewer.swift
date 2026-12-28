import SwiftUI
import TrackerCore

/// What saving a correction does: sends the previewed request with its token (a `CorrectionPreviewState.saveBody`).
typealias CorrectionSaver = (Data) async throws -> Void

/// The server's preview of a correction form, for every edit that is previewed before it is saved (corrections,
/// missing activities, trip splits, routes). The form passes the request of its inputs on every change
/// (`update`); the state (`CorrectionPreviewState`) binds the preview, Save and the saved request to those exact
/// inputs.
@MainActor
final class CorrectionPreviewer: ObservableObject {
    @Published private(set) var state = CorrectionPreviewState()
    @Published private(set) var saving = false
    @Published var saveError: String?
    private var pending: Task<Void, Never>?
    private let delay: Duration
    private let account: AccountModel

    /// `delay`: how long the inputs settle before the preview is asked for. The app's account unless given.
    init(delay: Duration = .milliseconds(350), account: AccountModel? = nil) {
        self.delay = delay
        self.account = account ?? .shared
    }

    var preview: CorrectionPreview? { state.preview }
    var error: String? { state.error }
    var loading: Bool { state.loading }
    var canSave: Bool { state.saveBody != nil && !saving }

    /// The request of the current inputs, nil while they are incomplete. A change drops the preview at once; the new
    /// one is asked for after a moment.
    func update(_ request: CorrectionRequest?) {
        guard state.inputsChanged(to: request) else { return }
        pending?.cancel()
        guard let request else { return }
        fetch(request, after: delay)
    }

    /// Saves the previewed request; on failure (the timeline moved on) shows why and previews the same inputs again.
    func save(with onSave: @escaping CorrectionSaver, then done: @escaping () -> Void = {}) {
        guard let body = state.saveBody, !saving else { return }
        saving = true
        Task {
            defer { saving = false }
            do {
                try await onSave(body)
                done()
            } catch {
                saveError = error.localizedDescription
                if let request = state.previewAgain() { fetch(request, after: .zero) }
            }
        }
    }

    private func fetch(_ request: CorrectionRequest, after delay: Duration) {
        pending?.cancel()
        pending = Task {
            if delay > .zero { try? await Task.sleep(for: delay) }
            guard !Task.isCancelled else { return }
            do {
                guard let preview = try await account.request({ try await $0.previewCorrection(request) })
                else { return }
                state.received(preview, for: request)
            } catch is CancellationError {
            } catch {
                state.failed(error.localizedDescription, for: request)
            }
        }
    }
}

/// "After This Change": the preview's events and warnings.
struct PreviewSection: View {
    @ObservedObject var previewer: CorrectionPreviewer
    let calendar: Calendar
    /// Why there is nothing to preview yet, or nil when the inputs are complete.
    let waiting: String?
    /// Also the server's notes (INFO), not only its warnings.
    var showsNotes = false

    var body: some View {
        Section {
            if let waiting {
                Text(waiting).foregroundStyle(Color(.secondaryLabel))
            } else if let error = previewer.error {
                Label(error, systemImage: "exclamationmark.triangle").foregroundStyle(.orange)
            } else if let preview = previewer.preview {
                ForEach(Array(preview.events.enumerated()), id: \.offset) { _, event in
                    PreviewEventRow(event: event, calendar: calendar)
                }
                ForEach(
                    Array((preview.warnings ?? []).filter { showsNotes || $0.severity != "INFO" }.enumerated()),
                    id: \.offset
                ) { _, warning in
                    Label(warning.message ?? "Check this change.", systemImage: "exclamationmark.triangle")
                        .font(.footnote).foregroundStyle(.orange)
                }
            } else {
                ProgressView().frame(maxWidth: .infinity)
            }
        } header: {
            Text("After This Change")
        }
    }
}

extension View {
    /// The "Couldn't save" alert of a previewed form.
    func correctionSaveAlert(_ previewer: CorrectionPreviewer, title: String = "Couldn't save") -> some View {
        alert(title, isPresented: Binding(get: { previewer.saveError != nil }, set: { if !$0 { previewer.saveError = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(previewer.saveError ?? "")
        }
    }
}
