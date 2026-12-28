import SwiftUI
import TrackerCore

struct SettingsView: View {
    @EnvironmentObject private var tracker: TrackerController
    @ObservedObject private var alerts = TrackerController.shared.alerts
    @Environment(\.openURL) private var openURL
    @State private var askingForNotifications = false
    @State private var draft = TrackerSettings.balanced

    private let heartbeatChoices = [0, 1, 2, 5, 10, 15, 30, 60]
    private let maxIntervalChoices: [Double] = [0, 5, 10, 30, 60, 120, 300]

    /// Library → Tracking Settings: how this iPhone records and uploads. The account is in Library → Profile.
    var body: some View {
        Form {
            Section {
                Picker("Preset", selection: $draft.preset) {
                    Text("Battery saver").tag(Preset.batterySaver)
                    Text("Balanced").tag(Preset.balanced)
                    Text("Precise").tag(Preset.precise)
                    Text("Custom").tag(Preset.custom)
                }
            } footer: {
                Text("Changing any value below switches to Custom. Changes apply right away.")
            }

            Section("While moving") {
                Picker("Accuracy", selection: $draft.movingAccuracy) {
                    Text("Best").tag(AccuracyLevel.best)
                    Text("10 m").tag(AccuracyLevel.tenMeters)
                    Text("100 m").tag(AccuracyLevel.hundredMeters)
                }
                Stepper(
                    "Distance between points: \(Int(draft.movingDistanceMeters)) m",
                    value: $draft.movingDistanceMeters, in: 5...500, step: 5)
                Picker("Max time between points", selection: $draft.movingMaxIntervalSeconds) {
                    ForEach(maxIntervalChoices, id: \.self) { value in
                        Text(value == 0 ? "Off" : "\(Int(value)) s").tag(value)
                    }
                }
            }

            Section {
                Picker("Point every", selection: $draft.stationaryIntervalMinutes) {
                    ForEach(heartbeatChoices, id: \.self) { value in
                        Text(value == 0 ? "Off" : "\(value) min").tag(value)
                    }
                }
                if draft.stationaryIntervalMinutes > 0 {
                    Stepper(
                        "Accuracy target: \(Int(draft.heartbeatAccuracyTargetMeters)) m",
                        value: $draft.heartbeatAccuracyTargetMeters, in: 10...100, step: 5)
                    Stepper(
                        "Timeout: \(Int(draft.heartbeatTimeoutSeconds)) s",
                        value: $draft.heartbeatTimeoutSeconds, in: 10...60, step: 5)
                }
            } header: {
                Text("While stationary")
            } footer: {
                Text(
                    draft.stationaryIntervalMinutes > 0
                        ? "A target, not a guarantee: iOS decides when the app runs. Missed and late heartbeats "
                            + "are shown in Library → Tracking."
                        : "Off: location updates stop while stationary. The app sends your position when iOS wakes it "
                            + "(often every hour or so, not guaranteed) and when you leave. Lowest battery use.")
            }

            Section("Stationary detection") {
                Stepper(
                    "Radius: \(Int(draft.stationaryRadiusMeters)) m",
                    value: $draft.stationaryRadiusMeters, in: 50...500, step: 25)
                Stepper(
                    "After: \(Int(draft.stationaryTimeMinutes)) min",
                    value: $draft.stationaryTimeMinutes, in: 1...30, step: 1)
            }

            Section("Upload") {
                Picker("When", selection: $draft.uploadMode) {
                    Text("Immediately").tag(UploadMode.immediately)
                    Text("Every N minutes").tag(UploadMode.everyMinutes)
                    Text("Every N points").tag(UploadMode.everyPoints)
                }
                if draft.uploadMode == .everyMinutes {
                    Stepper("Every \(draft.uploadEveryMinutes) min", value: $draft.uploadEveryMinutes, in: 1...60)
                }
                if draft.uploadMode == .everyPoints {
                    Stepper(
                        "Every \(draft.uploadEveryPoints) points", value: $draft.uploadEveryPoints,
                        in: 1...500, step: 10)
                }
                Toggle("Upload after each heartbeat", isOn: $draft.uploadOnHeartbeat)
                Toggle("Use cellular data", isOn: $draft.allowCellular)
            }

            Section {
                Toggle(
                    "Tracking alerts",
                    isOn: Binding(
                        get: { alerts.isEnabled },
                        set: { on in
                            Task {
                                await alerts.setEnabled(on, recording: tracker.isRecording)
                                askingForNotifications = on && !alerts.isEnabled
                            }
                        }))
                if alerts.isEnabled, alerts.isAllowed == false {
                    Button("Notifications are off for GeoPulse. Open Settings") { openNotificationSettings() }
                }
            } header: {
                Text("Alerts")
            } footer: {
                Text(
                    "A notification when closing GeoPulse stops recording, when the server refuses this iPhone's uploads, "
                        + "and when the app hasn't run for 12 hours. "
                        + "A phone that lies still can also leave the app asleep that long.")
            }

            Section {
                Picker("In Low Power Mode", selection: $draft.lowPowerBehavior) {
                    Text("Keep these settings").tag(LowPowerBehavior.keepSettings)
                    Text("Switch to Battery saver").tag(LowPowerBehavior.batterySaver)
                }
                Toggle("Blue location indicator", isOn: $draft.showsBackgroundIndicator)
            } header: {
                Text("System")
            } footer: {
                if !draft.showsBackgroundIndicator {
                    Text("Without the indicator iOS may suspend tracking in the background (Apple DTS guidance).")
                        .foregroundStyle(.orange)
                }
            }
        }
        .navigationTitle("Tracking Settings")
        .task { await alerts.refreshPermission() }
        .alert("Notifications Are Off", isPresented: $askingForNotifications) {
            Button("Open Settings") { openNotificationSettings() }
            Button("Cancel", role: .cancel) {}
        } message: {
            Text("Allow notifications for GeoPulse in Settings, then turn Tracking alerts on again.")
        }
        .onAppear {
            draft = tracker.settings
            #if DEBUG
            // Screenshots: `-debugPreset precise` picks a preset like the picker does.
            if let name = UserDefaults.standard.string(forKey: "debugPreset"), let preset = Preset(rawValue: name) {
                DispatchQueue.main.asyncAfter(deadline: .now() + 1) { draft.preset = preset }
            }
            #endif
        }
        // One handler for every edit: two (one for the preset, one for the values) both saw the preset change and fought,
        // so a picked preset ended as Custom with half its values.
        .onChange(of: draft) { old, new in
            let settled = TrackerSettings.afterEdit(from: old, to: new)
            if settled != new { draft = settled }
            tracker.updateSettings(settled)
        }
    }

    private func openNotificationSettings() {
        if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
    }
}
