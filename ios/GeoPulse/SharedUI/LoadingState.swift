import SwiftUI
import TrackerCore

/// A page that loads first: a spinner, then the content or what went wrong with Try Again.
struct LoadingState<Content: View>: View {
    let failure: String?
    let loaded: Bool
    let retry: () async -> Void
    @ViewBuilder var content: () -> Content

    var body: some View {
        if loaded {
            content()
        } else if let failure {
            ContentUnavailableView {
                Label("Couldn't Load", systemImage: "exclamationmark.triangle")
            } description: {
                Text(failure)
            } actions: {
                Button("Try Again") { Task { await retry() } }
            }
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}
