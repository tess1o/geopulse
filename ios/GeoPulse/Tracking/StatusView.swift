import CoreLocation
import SwiftUI
import TrackerCore

/// This iPhone's tracker (Library → Tracking): recording, the permissions it needs, the state machine, uploads and the
/// battery it costs.
struct TrackingStatusView: View {
    @EnvironmentObject private var tracker: TrackerController
    @State private var confirmingDelete = false
    @State private var showingDevicePoints = false
    @State private var changingServer = false

    var body: some View {
        TimelineView(.periodic(from: .now, by: 5)) { context in
            List {
                recordingSection
                sendLocationSection
                healthSection
                toolsSection
                trackerSection(now: context.date)
                uploadSection(now: context.date)
                batterySection
                if tracker.rejectedCount > 0 { rejectedSection }
                if tracker.parkedCount > 0 { parkedSection }
                connectionSection
            }
        }
        .sheet(isPresented: $changingServer) { SignInFlow(changingServer: true) }
        .navigationTitle("Tracking")
        .navigationBarTitleDisplayMode(.inline)
    }

    private var recordingSection: some View {
        Section {
            Toggle(
                "Recording",
                isOn: Binding(
                    get: { tracker.isRecording },
                    set: { $0 ? tracker.startRecording() : tracker.stopRecording() }))
            if let issue = tracker.captureIssue {
                Label(issue, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            }
        } footer: {
            Text(
                "Start recording with the app open. Closing the app from the app switcher stops tracking "
                    + "until you open it again. Tracking Settings → Tracking alerts tells you when that happens.")
        }
    }

    /// One precise point now, uploaded at once, whether recording is on or off.
    private var sendLocationSection: some View {
        Section {
            SendCurrentLocationButton()
        } footer: {
            Text("Records one precise point where you are now and uploads it at once, also when recording is off.")
        }
    }

    private var healthSection: some View {
        Section("Health") {
            check(
                "Location permission", tracker.authorization.label, ok: tracker.authorization == .authorizedAlways,
                hint: "Set to Always in Settings → GeoPulse → Location.")
            check(
                "Precise location", tracker.preciseLocation ? "on" : "off", ok: tracker.preciseLocation,
                hint: "Turn on Precise Location, or fixes are kilometers off.")
            check(
                "Background App Refresh", tracker.backgroundRefresh == .available ? "on" : "off",
                ok: tracker.backgroundRefresh == .available,
                hint: "Needed for upload retries, and iOS may not relaunch the app for location events without it.")
            check(
                "Low Power Mode", tracker.lowPowerMode ? "on" : "off", ok: !tracker.lowPowerMode,
                hint: tracker.settings.lowPowerBehavior == .batterySaver
                    ? "Recording uses the Battery saver values." : "Recording keeps your settings.")
        }
    }

    /// Above the diagnostics, which are long.
    private var toolsSection: some View {
        Section("Tools") {
            NavigationLink(value: TimelineRoute.trackingSettings) {
                LibraryRow("Tracking Settings", icon: "gearshape.fill", tint: .gray, subtitle: "Accuracy, intervals, uploads, alerts")
            }
            NavigationLink(value: TimelineRoute.log) {
                LibraryRow("Log", icon: "list.bullet.rectangle.fill", tint: .gray, subtitle: "Tracker events and diagnostics export")
            }
        }
    }

    private func trackerSection(now: Date) -> some View {
        Section("Tracker") {
            row("State", tracker.phase.label)
            if let fix = tracker.lastFix {
                row("Last fix", "\(age(fix.timestamp, now)) · ±\(Diagnostics.meters(fix.horizontalAccuracy))")
            }
            if let point = tracker.lastStored {
                row("Last stored point", "\(age(point.fix.timestamp, now)) · \(point.trigger.rawValue)")
            }
            if tracker.phase == .stationary, let next = tracker.nextHeartbeatAt {
                row("Next heartbeat", next > now ? "in \(duration(next.timeIntervalSince(now)))" : "due")
            }
            let stats = tracker.heartbeats
            row("Heartbeats today", "\(stats.taken) taken · \(stats.missed) missed")
            if let average = stats.averageDelay {
                row("Heartbeat delay", "avg \(duration(average)) · max \(duration(stats.maxDelay))")
            }
        }
    }

    private func uploadSection(now: Date) -> some View {
        let status = tracker.uploadStatus
        return Section("Upload") {
            row("Waiting to upload", "\(tracker.pendingCount)")
            if let success = status.lastSuccessAt {
                row("Last upload", age(success, now))
            }
            if let error = status.lastError {
                Label(error, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.orange)
            }
            if let retry = status.nextRetryAt, retry > now {
                row("Next retry", "in \(duration(retry.timeIntervalSince(now)))")
            }
            Button("Upload now") { tracker.uploadNow() }
                .disabled(tracker.pendingCount == 0)
            Button("Points on this phone") { showingDevicePoints = true }
                .sheet(isPresented: $showingDevicePoints) { TodayMapView() }
        }
    }

    /// The phone's drain while unplugged, from the app's own battery log (whole phone, not just GeoPulse).
    private var batterySection: some View {
        let drain = tracker.batteryDrain
        func rate(_ value: BatteryDrain.Rate) -> String {
            guard let perHour = value.perHour else { return "not enough data" }
            return String(format: "%.1f %%/h over %.1f h", perHour, value.hours)
        }
        return Section {
            if let level = tracker.batteryLevel { row("Level now", "\(Int(level)) %") }
            row("Overall", rate(drain.overall))
            row("While moving", rate(drain.moving))
            row("While stationary", rate(drain.stationary))
        } header: {
            Text("Battery (last 24 h, unplugged)")
        } footer: {
            Text(
                "The whole phone's drain, measured by GeoPulse. Compare days with similar use. "
                    + "iOS's daily energy reports for the app are in Log → Export.")
        }
    }

    /// Where this iPhone uploads to, and as whom. Changing the server signs in there (or takes a token for it).
    private var connectionSection: some View {
        Section {
            row("Server", AppConfig.serverURL.map { $0.host() ?? $0.absoluteString } ?? "–")
            row("Uploads as", uploader)
            LabeledContent("Device ID") {
                Text(AppConfig.deviceId).font(.footnote.monospaced()).textSelection(.enabled)
            }
            Button("Change Server…") { changingServer = true }
        } header: {
            Text("Connection")
        } footer: {
            Text("Points recorded for one server are never sent to another without asking.")
        }
    }

    /// The upload token's owner: the app's own token is created at sign-in; a pasted one has no known owner.
    private var uploader: String {
        guard let owner = AppConfig.tokenOwnerId else { return "a pasted API token" }
        return owner == AppConfig.accountUserId ? (AppConfig.accountEmail ?? "your account") : "another account"
    }

    /// Points the server refused while it took others: kept, and sent again only when asked.
    private var rejectedSection: some View {
        Section {
            Button("Try again") { tracker.retryRejectedPoints() }
        } header: {
            Text("\(tracker.rejectedCount) point\(tracker.rejectedCount == 1 ? "" : "s") refused by the server")
        } footer: {
            Text("They are kept on this iPhone. Trying again can help after a server update.")
        }
    }

    /// Points recorded for a previous server or token are never sent without asking.
    private var parkedSection: some View {
        Section {
            Button("Send to the current server") { tracker.sendParkedPoints() }
            Button("Delete them", role: .destructive) { confirmingDelete = true }
                .confirmationDialog(
                    "Delete \(tracker.parkedCount) points that were never uploaded?",
                    isPresented: $confirmingDelete, titleVisibility: .visible
                ) {
                    Button("Delete", role: .destructive) { tracker.deleteParkedPoints() }
                }
        } header: {
            Text("\(tracker.parkedCount) points from a previous connection")
        } footer: {
            Text("They were recorded while another server or token was set, and were not uploaded.")
        }
    }

    private func row(_ title: String, _ value: String) -> some View {
        LabeledContent(title, value: value)
    }

    private func check(_ title: String, _ value: String, ok: Bool, hint: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            LabeledContent {
                Text(value).foregroundStyle(ok ? Color.secondary : Color.orange)
            } label: {
                Label(title, systemImage: ok ? "checkmark.circle" : "exclamationmark.triangle")
            }
            if !ok {
                Text(hint).font(.footnote).foregroundStyle(.secondary)
            }
        }
    }

    private func age(_ date: Date, _ now: Date) -> String {
        let seconds = max(0, now.timeIntervalSince(date))
        return seconds < 5 ? "just now" : "\(duration(seconds)) ago"
    }

    private func duration(_ seconds: TimeInterval) -> String { DurationText.precise(seconds) }
}

extension TrackerPhase {
    var label: String {
        switch self {
        case .idle: return "Off"
        case .moving: return "Moving"
        case .stationary: return "Stationary"
        case .heartbeat: return "Taking a heartbeat fix"
        }
    }
}

/// "Send Current Location" (Tracking page and Library), with where the request is under it.
struct SendCurrentLocationButton: View {
    @EnvironmentObject private var tracker: TrackerController

    var body: some View {
        let state = tracker.currentLocation
        Button {
            tracker.sendCurrentLocation()
        } label: {
            HStack(spacing: 12) {
                Image(systemName: "location.circle.fill")
                    .font(.footnote.weight(.semibold))
                    .foregroundStyle(.white)
                    .frame(width: 29, height: 29)
                    .background(
                        Color.blue.opacity(tracker.isConfigured ? 1 : 0.4),
                        in: RoundedRectangle(cornerRadius: 7, style: .continuous))
                VStack(alignment: .leading, spacing: 2) {
                    Text("Send Current Location")
                        .foregroundStyle(tracker.isConfigured ? Color(.label) : Color(.tertiaryLabel))
                    if let summary = state.summary {
                        Text(summary).font(.footnote)
                            .foregroundStyle(state.isProblem ? Color.orange : Color(.secondaryLabel))
                    }
                }
                Spacer(minLength: 4)
                if state.isBusy { ProgressView() }
            }
        }
        .disabled(state.isBusy || !tracker.isConfigured)
    }
}

extension CurrentLocationState {
    var summary: String? {
        switch self {
        case .idle: return nil
        case .locating: return "Finding your location…"
        case .uploading(let accuracy): return "Uploading a point (±\(Diagnostics.meters(accuracy)))…"
        case let .sent(accuracy, at):
            return "Sent at \(at.formatted(date: .omitted, time: .shortened)) (±\(Diagnostics.meters(accuracy)))"
        case let .saved(accuracy, note): return "Saved on this iPhone (±\(Diagnostics.meters(accuracy))). \(note)"
        case .failed(let message): return message
        }
    }

    var isProblem: Bool {
        switch self {
        case .saved, .failed: return true
        default: return false
        }
    }
}
