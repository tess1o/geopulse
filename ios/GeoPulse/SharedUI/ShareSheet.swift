import SwiftUI
import TrackerCore
import UIKit

/// The system share sheet for a file.
struct ShareSheet: UIViewControllerRepresentable {
    let url: URL

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: [url], applicationActivities: nil)
    }

    func updateUIViewController(_ controller: UIActivityViewController, context: Context) {}
}

/// A file for the share sheet (`shareSheet(_:)`): `.sheet(item:)` needs an Identifiable item, and the app doesn't make
/// every URL one.
struct SharedFile: Identifiable {
    let url: URL
    var id: String { url.absoluteString }
}

extension View {
    /// The share sheet for the file while `url` is set.
    func shareSheet(_ url: Binding<URL?>) -> some View {
        sheet(item: Binding(get: { url.wrappedValue.map(SharedFile.init) }, set: { url.wrappedValue = $0?.url })) { file in
            ShareSheet(url: file.url).presentationDetents([.medium, .large])
        }
    }
}
