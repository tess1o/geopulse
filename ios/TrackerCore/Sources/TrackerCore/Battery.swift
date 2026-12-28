import Foundation

/// One battery reading, logged by the tracker for measuring its own drain.
public struct BatterySample: Equatable, Sendable {
    public var timestamp: Date
    /// Percent, 0–100.
    public var level: Double
    public var charging: Bool
    public var lowPowerMode: Bool
    /// What the tracker was doing when the reading was taken.
    public var phase: TrackerPhase

    public init(timestamp: Date, level: Double, charging: Bool, lowPowerMode: Bool, phase: TrackerPhase) {
        self.timestamp = timestamp
        self.level = level
        self.charging = charging
        self.lowPowerMode = lowPowerMode
        self.phase = phase
    }
}

/// Battery drain while unplugged, split by tracker state, for comparing settings (and with OwnTracks).
///
/// Only pairs of consecutive readings that are both unplugged and not rising count: a rise means the
/// phone was charged in between. The interval is credited to the state at its start. This is the whole
/// phone's drain, not the app's share: compare days with similar use.
public struct BatteryDrain: Equatable, Sendable {
    public struct Rate: Equatable, Sendable {
        public var percent: Double = 0
        public var hours: Double = 0
        /// Percent per hour; nil until there is at least 15 minutes of data.
        public var perHour: Double? { hours >= 0.25 ? percent / hours : nil }
    }

    public var overall = Rate()
    public var moving = Rate()
    public var stationary = Rate()

    public init(samples: [BatterySample]) {
        for (earlier, later) in zip(samples, samples.dropFirst()) {
            guard !earlier.charging, !later.charging, later.level <= earlier.level else { continue }
            let hours = later.timestamp.timeIntervalSince(earlier.timestamp) / 3_600
            guard hours > 0 else { continue }
            let percent = earlier.level - later.level
            add(percent, hours, to: \.overall)
            switch earlier.phase {
            case .moving: add(percent, hours, to: \.moving)
            case .stationary, .heartbeat: add(percent, hours, to: \.stationary)
            case .idle: break
            }
        }
    }

    private mutating func add(_ percent: Double, _ hours: Double, to rate: WritableKeyPath<BatteryDrain, Rate>) {
        self[keyPath: rate].percent += percent
        self[keyPath: rate].hours += hours
    }
}
