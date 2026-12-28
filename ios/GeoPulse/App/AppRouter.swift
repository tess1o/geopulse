import Foundation

/// Which tab is shown, what the Timeline should show next when another tab opens it, and the GeoPulse web UI
/// (full screen over the tabs, opened from Status).
@MainActor
final class AppRouter: ObservableObject {
    enum Tab: String, Hashable {
        case timeline, friends, trips, insights, library
    }

    /// Something another tab asks the Timeline to show.
    enum TimelineRequest: Equatable {
        /// A stay (its server id and start).
        case stay(Int64, Date)
        /// Whole days, from the first to the last (at most the Timeline's 31).
        case days(Date, Date)
    }

    static let shared = AppRouter()

    @Published var tab: Tab = .timeline
    #if DEBUG
    init() {
        // Screenshots: `-debugTab insights` (friends, trips, library; `dashboard` is the Insights tab too, `status` the Library).
        if let name = UserDefaults.standard.string(forKey: "debugTab") {
            tab = name == "dashboard" ? .insights : name == "status" ? .library : Tab(rawValue: name) ?? .timeline
        }
        webShown = UserDefaults.standard.string(forKey: "debugWeb") == "YES"
    }
    #endif
    /// Set by another tab; the Timeline shows it and clears it.
    @Published var timelineRequest: TimelineRequest?
    /// Counts connections made from the web UI (`ConnectPresenter`): an open sign-in sheet is done then.
    @Published var connections = 0
    /// The GeoPulse web UI is open.
    @Published var webShown = false
    /// A path like `/app/friends`; the web view loads it and clears it.
    @Published var pendingWebPath: String?

    func showOnTimeline(_ request: TimelineRequest) {
        timelineRequest = request
        tab = .timeline
    }

    func openWeb(_ path: String? = nil) {
        pendingWebPath = path
        webShown = true
    }
}
