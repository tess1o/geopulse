import AuthenticationServices
import CoreLocation
import SwiftUI
import TrackerCore
import UIKit

/// Shows the connect sheet for a link from the web UI, over whatever is on screen (also over another sheet, whose
/// unsaved input stays).
@MainActor
enum ConnectPresenter {
    private static weak var shown: UIViewController?
    private static var shownLink: ConnectLink?

    static func open(_ url: URL) {
        // Anything else with the app's scheme, e.g. a sign-in answer nobody waits for, is not for the app.
        guard let link = ConnectLink(url) else {
            TrackerController.shared.log("Ignored a link that doesn't connect the app")
            return
        }
        open(link)
    }

    static func open(_ link: ConnectLink) {
        Task {
            if let shown {
                // Tapped twice: that code is already in use. Without a code it starts over, because iOS drops its
                // sign-in question without a word when the user leaves the app.
                guard shownLink != link || link.code == nil else { return }
                await dismiss(shown)
            }
            // At a cold start the link arrives before the first screen.
            for _ in 0..<50 {
                if let top = topController() {
                    present(link, over: top)
                    return
                }
                try? await Task.sleep(for: .milliseconds(100))
            }
        }
    }

    private static func present(_ link: ConnectLink, over top: UIViewController) {
        let flow = ConnectionFlow(link: link, account: .shared)
        let view = ConnectView(flow: flow) { connected in
            guard let shown else { return }
            Task {
                await dismiss(shown)
                if connected { AppRouter.shared.connections += 1 }
            }
        }
        .environmentObject(TrackerController.shared)
        let controller = UIHostingController(rootView: view)
        controller.isModalInPresentation = true
        shown = controller
        shownLink = link
        top.present(controller, animated: true)
    }

    private static func dismiss(_ controller: UIViewController) async {
        await withCheckedContinuation { done in
            guard let presenter = controller.presentingViewController else { return done.resume() }
            presenter.dismiss(animated: true) { done.resume() }
        }
        if shown === controller { shown = nil }
    }

    /// The controller a sheet can be shown over now; nil while there is none or one is moving.
    private static func topController() -> UIViewController? {
        let windows = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows)
        guard var top = (windows.first(where: \.isKeyWindow) ?? windows.first)?.rootViewController else { return nil }
        while let next = top.presentedViewController { top = next }
        return top.isBeingPresented || top.isBeingDismissed || top.viewIfLoaded?.window == nil ? nil : top
    }
}

/// Connecting this iPhone from the web UI: one question, one tap.
struct ConnectView: View {
    @StateObject private var flow: ConnectionFlow
    private let close: (_ connected: Bool) -> Void

    @EnvironmentObject private var tracker: TrackerController
    @Environment(\.webAuthenticationSession) private var webAuthenticationSession

    init(flow: ConnectionFlow, close: @escaping (_ connected: Bool) -> Void) {
        _flow = StateObject(wrappedValue: flow)
        self.close = close
    }

    private var server: String { Self.label(flow.link.server) }

    var body: some View {
        NavigationStack {
            Form { content }
                .navigationTitle(title)
                .navigationBarTitleDisplayMode(.inline)
                .toolbar {
                    if !isFinished {
                        ToolbarItem(placement: .cancellationAction) { Button("Cancel") { finish(connected: false) } }
                    }
                }
        }
        .onAppear { if flow.step == .review, flow.startsInBrowser { connect() } }
        .onDisappear { flow.close() }
    }

    private var title: String {
        switch flow.step {
        case .connected, .alreadyConnected: return "Connected"
        case .replacing: return "Switch Connection"
        default: return "Connect to GeoPulse"
        }
    }

    private var isFinished: Bool {
        switch flow.step {
        case .connected, .alreadyConnected: return true
        default: return false
        }
    }

    @ViewBuilder
    private var content: some View {
        switch flow.step {
        case .review: review
        case .working:
            Section {
                HStack {
                    Text("Connecting to \(server)…").foregroundStyle(.secondary)
                    Spacer()
                    ProgressView()
                }
            }
        case .confirming(let number): confirmation(number)
        case let .replacing(current, email): replacement(current, email)
        case .alreadyConnected(let email):
            Section {
                Label("This iPhone is already connected.", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
                connectionRows(server: flow.link.server, email: email)
            }
            doneSection(connected: false)
        case .connected(let email): connected(email)
        case .failed(let message):
            Section {
                Label(message, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            } footer: {
                Text("This iPhone's connection didn't change.")
            }
            // A code is used up by trying; signing in through the browser can be repeated.
            if flow.link.code == nil { Section { Button("Try Again") { connect() } } }
        }
    }

    @ViewBuilder
    private var review: some View {
        Section {
            LabeledContent("Server", value: server)
            if flow.link.server.scheme == "http" {
                Label(
                    "This address is not encrypted (HTTP). Others on the same network could read the sign-in and your data.",
                    systemImage: "lock.open.fill"
                )
                .foregroundStyle(.orange)
            }
        } footer: {
            Text("Connect only to a GeoPulse server you know: this iPhone will send its location there.")
        }
        if let current = flow.current {
            Section("This iPhone is now connected to") {
                connectionRows(server: current.server, email: current.email)
            }
        }
        Section {
            Button {
                connect()
            } label: {
                Text("Connect").fontWeight(.semibold).frame(maxWidth: .infinity)
            }
        }
    }

    private func confirmation(_ number: String) -> some View {
        Section {
            Text(number)
                .font(.system(size: 44, weight: .bold, design: .rounded).monospacedDigit())
                .frame(maxWidth: .infinity)
                .padding(.vertical, 12)
                .accessibilityLabel(number.map(String.init).joined(separator: " "))
            HStack {
                Text("Waiting for you to allow this iPhone…").foregroundStyle(.secondary)
                Spacer()
                ProgressView()
            }
        } footer: {
            Text("GeoPulse on your computer shows a number. When it is this one, choose Allow there.")
        }
    }

    @ViewBuilder
    private func replacement(_ current: CurrentConnection, _ email: String?) -> some View {
        Section("Now") { connectionRows(server: current.server, email: current.email) }
        Section {
            connectionRows(server: flow.link.server, email: email)
        } header: {
            Text("New")
        } footer: {
            Text(
                "New locations go to the new connection. Points recorded before that aren't uploaded yet stay on this iPhone "
                    + "until you send or delete them in Library → Tracking.")
        }
        Section {
            Button("Keep Current Connection") { finish(connected: false) }.fontWeight(.semibold)
            Button("Switch", role: .destructive) { flow.replace() }
        }
    }

    /// Connected; recording is the user's next step, never started by connecting.
    @ViewBuilder
    private func connected(_ email: String?) -> some View {
        Section {
            Label("This iPhone is connected.", systemImage: "checkmark.circle.fill").foregroundStyle(.green)
            connectionRows(server: flow.link.server, email: email)
        }
        Section {
            if tracker.isRecording {
                Label("Recording is on.", systemImage: "location.fill")
                if tracker.authorization != .authorizedAlways {
                    Text("For tracking in the background, set Location to Always in Settings → GeoPulse.")
                        .font(.footnote).foregroundStyle(.orange)
                }
            } else {
                Button {
                    tracker.startRecording()
                } label: {
                    Label("Start Recording", systemImage: "location.fill")
                }
            }
        } footer: {
            Text("Records this iPhone's location for your timeline. Change it any time in Library → Tracking.")
        }
        doneSection(connected: true)
    }

    private func doneSection(connected: Bool) -> some View {
        Section { Button("Done") { finish(connected: connected) }.fontWeight(.semibold) }
    }

    @ViewBuilder
    private func connectionRows(server: URL, email: String?) -> some View {
        LabeledContent("Server", value: Self.label(server))
        LabeledContent("Account", value: email ?? "API token only")
    }

    private func finish(connected: Bool) {
        flow.close()
        close(connected)
    }

    private func connect() {
        flow.connect { page in
            do {
                // Not ephemeral: the browser's GeoPulse sign-in is the point.
                return try await webAuthenticationSession.authenticate(using: page, callbackURLScheme: ConnectLink.scheme)
            } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
                throw BrowserAuthorization.CallbackError.cancelled
            }
        }
    }

    private static func label(_ url: URL) -> String {
        let text = url.absoluteString
        return text.hasPrefix("https://") ? String(text.dropFirst("https://".count)) : text
    }
}
