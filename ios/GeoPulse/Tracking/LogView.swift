import SwiftUI
import TrackerCore

struct LogView: View {
    @EnvironmentObject private var tracker: TrackerController
    @State private var events: [LogEvent] = []
    @State private var exportFiles: [URL] = []
    @State private var sharing = false
    @State private var exporting = false

    var body: some View {
        List(events) { event in
            VStack(alignment: .leading, spacing: 2) {
                Text(event.timestamp.formatted(date: .abbreviated, time: .standard))
                    .font(.caption).foregroundStyle(.secondary)
                Text(event.message).font(.callout)
            }
        }
        .navigationTitle("Log")
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                if exporting {
                    ProgressView()
                } else {
                    Menu {
                        Button("Diagnostics") { export(includePoints: false) }
                        Button("Diagnostics and GPS points") { export(includePoints: true) }
                    } label: {
                        Label("Export", systemImage: "square.and.arrow.up")
                    }
                }
            }
        }
        .sheet(isPresented: $sharing) { ActivitySheet(items: exportFiles) }
        .refreshable { reload() }
        .onAppear(perform: reload)
    }

    private func reload() {
        events = tracker.recentEvents()
    }

    /// The files are built only now: 30 days of points is too much work for every visit of this screen.
    private func export(includePoints: Bool) {
        exporting = true
        Task {
            exportFiles = await tracker.exportFiles(includePoints: includePoints)
            exporting = false
            sharing = !exportFiles.isEmpty
        }
    }
}

/// The system share sheet for several files.
private struct ActivitySheet: UIViewControllerRepresentable {
    let items: [URL]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}
