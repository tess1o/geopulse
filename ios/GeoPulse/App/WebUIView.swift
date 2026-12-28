import SwiftUI
import WebKit

/// The existing GeoPulse web UI, full screen over the tabs (Settings → GeoPulse Web, or a page marked ↗). It signs in on its own (cookie
/// session); the upload token never enters it. Native screens open a page here through `AppRouter.openWeb`.
struct WebUIView: View {
    @EnvironmentObject private var router: AppRouter

    var body: some View {
        NavigationStack {
            Group {
                if let url = AppConfig.serverURL {
                    GeoPulseWebView(url: url.appendingPathComponent("app/timeline"), router: router)
                        .ignoresSafeArea(edges: .bottom)
                        .id(url)  // another server: a fresh web view, not the old server's page
                } else {
                    ContentUnavailableView("No server", systemImage: "globe")
                }
            }
            .navigationTitle("GeoPulse")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { router.webShown = false }
                }
            }
        }
    }
}

private struct GeoPulseWebView: UIViewRepresentable {
    let url: URL
    @ObservedObject var router: AppRouter

    func makeCoordinator() -> Coordinator { Coordinator(origin: url) }

    func makeUIView(context: Context) -> WKWebView {
        let configuration = WKWebViewConfiguration()
        configuration.websiteDataStore = .default()
        let webView = WKWebView(frame: .zero, configuration: configuration)
        webView.navigationDelegate = context.coordinator
        webView.allowsBackForwardNavigationGestures = true
        if let path = router.pendingWebPath, let target = URL(string: (AppConfig.serverURL?.absoluteString ?? "") + path) {
            webView.load(URLRequest(url: target))
            DispatchQueue.main.async { router.pendingWebPath = nil }
        } else {
            webView.load(URLRequest(url: url))
        }
        return webView
    }

    func updateUIView(_ webView: WKWebView, context: Context) {
        guard let path = router.pendingWebPath, let server = AppConfig.serverURL,
            let target = URL(string: server.absoluteString + path)
        else { return }
        webView.load(URLRequest(url: target))
        DispatchQueue.main.async { router.pendingWebPath = nil }
    }

    final class Coordinator: NSObject, WKNavigationDelegate {
        private let origin: URL

        init(origin: URL) {
            self.origin = origin
        }

        /// Stay on the GeoPulse server (and OIDC sign-in redirects); open other links in Safari.
        func webView(
            _ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction,
            decisionHandler: @escaping @MainActor (WKNavigationActionPolicy) -> Void
        ) {
            guard let target = navigationAction.request.url else { return decisionHandler(.allow) }
            let userTapped = navigationAction.navigationType == .linkActivated
            if userTapped, target.host() != origin.host(), ["http", "https"].contains(target.scheme ?? "") {
                UIApplication.shared.open(target)
                return decisionHandler(.cancel)
            }
            decisionHandler(.allow)
        }

        /// iOS may kill the WebContent process to free memory: reload instead of showing a blank page.
        func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
            webView.reload()
        }
    }
}
