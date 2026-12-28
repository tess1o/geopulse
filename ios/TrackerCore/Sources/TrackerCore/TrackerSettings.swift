import Foundation

public enum AccuracyLevel: String, Codable, CaseIterable, Sendable {
    case best
    case tenMeters
    case hundredMeters
}

public enum UploadMode: String, Codable, CaseIterable, Sendable {
    case immediately
    case everyMinutes
    case everyPoints
}

public enum LowPowerBehavior: String, Codable, CaseIterable, Sendable {
    case keepSettings
    case batterySaver
}

public enum Preset: String, Codable, CaseIterable, Sendable {
    case batterySaver
    case balanced
    case precise
    case custom
}

/// Everything the user can tune on the Settings screen.
public struct TrackerSettings: Codable, Equatable, Sendable {
    public var preset: Preset

    public var movingAccuracy: AccuracyLevel
    /// Store a moving point once it is at least this far from the last stored point.
    public var movingDistanceMeters: Double
    /// Store a moving point at least this often, even when the distance is not reached. 0 = off.
    public var movingMaxIntervalSeconds: Double

    /// Target interval of stationary heartbeats. 0 = off: standard updates stop while stationary.
    public var stationaryIntervalMinutes: Int
    /// A heartbeat ends early once a fix is at least this accurate.
    public var heartbeatAccuracyTargetMeters: Double
    /// A heartbeat ends after this long and keeps the best fix it got.
    public var heartbeatTimeoutSeconds: Double

    /// Fixes within this radius for `stationaryTimeMinutes` mean "stationary".
    public var stationaryRadiusMeters: Double
    public var stationaryTimeMinutes: Double

    public var uploadMode: UploadMode
    public var uploadEveryMinutes: Int
    public var uploadEveryPoints: Int
    /// Upload right after each heartbeat (the app is awake then anyway).
    public var uploadOnHeartbeat: Bool
    public var allowCellular: Bool

    public var lowPowerBehavior: LowPowerBehavior
    /// The blue location pill. Apple DTS names it as what keeps continuous background updates alive.
    public var showsBackgroundIndicator: Bool

    public static let balanced = TrackerSettings(
        preset: .balanced,
        movingAccuracy: .tenMeters, movingDistanceMeters: 25, movingMaxIntervalSeconds: 30,
        // 100 m: indoors a Wi-Fi fix (about 65 m) is a heartbeat, so most of them need no GPS burst.
        stationaryIntervalMinutes: 5, heartbeatAccuracyTargetMeters: 100, heartbeatTimeoutSeconds: 20,
        stationaryRadiusMeters: 150, stationaryTimeMinutes: 5,
        uploadMode: .everyMinutes, uploadEveryMinutes: 5, uploadEveryPoints: 100, uploadOnHeartbeat: true,
        allowCellular: true, lowPowerBehavior: .batterySaver, showsBackgroundIndicator: true)

    public static let batterySaver = TrackerSettings(
        preset: .batterySaver,
        movingAccuracy: .hundredMeters, movingDistanceMeters: 100, movingMaxIntervalSeconds: 120,
        stationaryIntervalMinutes: 15, heartbeatAccuracyTargetMeters: 100, heartbeatTimeoutSeconds: 15,
        stationaryRadiusMeters: 200, stationaryTimeMinutes: 5,
        uploadMode: .everyMinutes, uploadEveryMinutes: 15, uploadEveryPoints: 100, uploadOnHeartbeat: false,
        allowCellular: true, lowPowerBehavior: .batterySaver, showsBackgroundIndicator: true)

    public static let precise = TrackerSettings(
        preset: .precise,
        movingAccuracy: .best, movingDistanceMeters: 5, movingMaxIntervalSeconds: 5,
        stationaryIntervalMinutes: 1, heartbeatAccuracyTargetMeters: 15, heartbeatTimeoutSeconds: 30,
        stationaryRadiusMeters: 100, stationaryTimeMinutes: 3,
        uploadMode: .immediately, uploadEveryMinutes: 1, uploadEveryPoints: 1, uploadOnHeartbeat: true,
        allowCellular: true, lowPowerBehavior: .keepSettings, showsBackgroundIndicator: true)

    public static func forPreset(_ preset: Preset) -> TrackerSettings? {
        switch preset {
        case .batterySaver: return .batterySaver
        case .balanced: return .balanced
        case .precise: return .precise
        case .custom: return nil
        }
    }

    /// The settings as saved, with a preset's values brought up to date: a saved preset (not Custom) always means
    /// that preset's values, so a changed default reaches phones that saved the preset before.
    public var normalized: TrackerSettings {
        TrackerSettings.forPreset(preset) ?? self
    }

    /// What one edit on the Settings screen means: picking a preset takes all of its values; changing a value of a
    /// preset makes the settings Custom (keeping the change); anything else stays as edited.
    public static func afterEdit(from old: TrackerSettings, to new: TrackerSettings) -> TrackerSettings {
        if new.preset != old.preset, let values = forPreset(new.preset) { return values }
        if let values = forPreset(new.preset), values != new {
            var custom = new
            custom.preset = .custom
            return custom
        }
        return new
    }

    /// The settings to run with: Low Power Mode may switch recording to the Battery saver values.
    /// Upload and indicator choices stay the user's.
    public func effective(lowPowerMode: Bool) -> TrackerSettings {
        guard lowPowerMode, lowPowerBehavior == .batterySaver, preset != .batterySaver else { return self }
        var result = TrackerSettings.batterySaver
        result.preset = preset
        result.uploadMode = uploadMode
        result.uploadEveryMinutes = uploadEveryMinutes
        result.uploadEveryPoints = uploadEveryPoints
        result.uploadOnHeartbeat = uploadOnHeartbeat
        result.allowCellular = allowCellular
        result.lowPowerBehavior = lowPowerBehavior
        result.showsBackgroundIndicator = showsBackgroundIndicator
        return result
    }
}

// MARK: - Descriptions for the event log

extension TrackerSettings {
    /// One line with what the tracker does, for the launch and Low Power Mode log lines.
    public var summary: String {
        var parts = [
            "\(preset.label): moving \(movingAccuracy.label), a point every \(Self.number(movingDistanceMeters)) m"
                + (movingMaxIntervalSeconds > 0 ? " or \(Self.number(movingMaxIntervalSeconds)) s" : "")
        ]
        parts.append("stationary after \(Self.number(stationaryTimeMinutes)) min within \(Self.number(stationaryRadiusMeters)) m")
        parts.append(
            stationaryIntervalMinutes > 0
                ? "heartbeat every \(stationaryIntervalMinutes) min (±\(Self.number(heartbeatAccuracyTargetMeters)) m, "
                    + "\(Self.number(heartbeatTimeoutSeconds)) s)"
                : "heartbeats off")
        var upload = uploadDescription
        if uploadOnHeartbeat { upload += ", on heartbeats" }
        upload += ", cellular \(allowCellular ? "on" : "off")"
        parts.append(upload)
        if !showsBackgroundIndicator { parts.append("location indicator off") }
        return parts.joined(separator: "; ")
    }

    /// What changed from `old`, e.g. `["preset Balanced → Custom", "moving distance 25 → 40 m"]`.
    public func changes(from old: TrackerSettings) -> [String] {
        func onOff(_ value: Bool) -> String { value ? "on" : "off" }
        func seconds(_ value: Double) -> String { value > 0 ? Self.number(value) : "off" }
        let fields: [(String, (TrackerSettings) -> String, String)] = [
            ("preset", { $0.preset.label }, ""),
            ("moving accuracy", { $0.movingAccuracy.label }, ""),
            ("moving distance", { Self.number($0.movingDistanceMeters) }, " m"),
            ("moving max interval", { seconds($0.movingMaxIntervalSeconds) }, " s"),
            ("heartbeat interval", { $0.stationaryIntervalMinutes > 0 ? "\($0.stationaryIntervalMinutes)" : "off" }, " min"),
            ("heartbeat target", { Self.number($0.heartbeatAccuracyTargetMeters) }, " m"),
            ("heartbeat timeout", { Self.number($0.heartbeatTimeoutSeconds) }, " s"),
            ("stationary radius", { Self.number($0.stationaryRadiusMeters) }, " m"),
            ("stationary time", { Self.number($0.stationaryTimeMinutes) }, " min"),
            ("upload", { $0.uploadDescription }, ""),
            ("upload on heartbeat", { onOff($0.uploadOnHeartbeat) }, ""),
            ("cellular uploads", { onOff($0.allowCellular) }, ""),
            ("Low Power Mode", { $0.lowPowerBehavior == .batterySaver ? "Battery saver" : "keep settings" }, ""),
            ("location indicator", { onOff($0.showsBackgroundIndicator) }, "")
        ]
        return fields.compactMap { label, value, unit in
            let before = value(old)
            let after = value(self)
            guard before != after else { return nil }
            let suffix = before == "off" || after == "off" ? "" : unit
            return "\(label) \(before) → \(after)\(suffix)"
        }
    }

    private var uploadDescription: String {
        switch uploadMode {
        case .immediately: return "upload immediately"
        case .everyMinutes: return "upload every \(uploadEveryMinutes) min"
        case .everyPoints: return "upload every \(uploadEveryPoints) points"
        }
    }

    private static func number(_ value: Double) -> String {
        value == value.rounded() ? String(Int(value)) : String(format: "%.1f", value)
    }
}

extension Preset {
    public var label: String {
        switch self {
        case .batterySaver: return "Battery saver"
        case .balanced: return "Balanced"
        case .precise: return "Precise"
        case .custom: return "Custom"
        }
    }
}

extension AccuracyLevel {
    public var label: String {
        switch self {
        case .best: return "best"
        case .tenMeters: return "10 m"
        case .hundredMeters: return "100 m"
        }
    }
}
