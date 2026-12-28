import Foundation

// Timeline preferences: how GeoPulse turns GPS points into stays, trips and data gaps, like the web's
// TimelinePreferencesPage.vue and its tabs (StayPointDetectionTab, StayPointMergingTab, TripClassificationTab,
// GpsGapsDetectionTab). The form starts from `GET /timeline/preferences` (the user's settings merged with the
// server's defaults), checks itself like the web (its slider and input ranges, useClassificationValidation.js),
// and sends only what changed to `PUT /preferences/timeline`. What saving does depends on what changed, as on the
// server: detection settings rebuild the whole timeline, movement-type speeds only reclassify the trips, and turning
// boat detection on starts its setup first.

/// One of the 55 settings the web page manages (`TIMELINE_PREFERENCE_LABELS`), in the web's order.
public enum TimelineSetting: String, CaseIterable, Sendable, Hashable {
    case staypointRadiusMeters, staypointMinDurationMinutes, useVelocityAccuracy, staypointVelocityThreshold
    case staypointMaxAccuracyThreshold, tripDetectionAlgorithm
    case walkingMaxAvgSpeed, walkingMaxMaxSpeed
    case carEnabled, motorcycleEnabled, publicTransportationEnabled, preferredMotorizedType, carMinAvgSpeed, carMinMaxSpeed
    case shortDistanceKm
    case bicycleEnabled, bicycleMinAvgSpeed, bicycleMaxAvgSpeed, bicycleMaxMaxSpeed
    case runningEnabled, runningMinAvgSpeed, runningMaxAvgSpeed, runningMaxMaxSpeed
    case trainEnabled, trainMinAvgSpeed, trainMaxAvgSpeed, trainMinMaxSpeed, trainMaxMaxSpeed, trainMaxSpeedVariance
    case flightEnabled, flightMinAvgSpeed, flightMinMaxSpeed, flightMinDistanceKm
    case flightAltitudeDetectionEnabled, flightAltitudeMinHeightMeters, flightAltitudeMinVerticalSpeed
    case boatEnabled, boatMinWaterRatio, boatMinWaterDistanceMeters, boatMinContinuousWaterDistanceMeters, boatMaxPlausibleSpeed
    case tripArrivalDetectionMinDurationSeconds, tripSustainedStopMinDurationSeconds, tripArrivalMinPoints
    case isMergeEnabled, mergeMaxDistanceMeters, mergeMaxTimeGapMinutes
    case dataGapThresholdSeconds, dataGapMinDurationSeconds
    case gapStayInferenceEnabled, gapStayInferenceMaxGapHours
    case gapTripInferenceEnabled, gapTripInferenceMinDistanceMeters, gapTripInferenceMinGapHours, gapTripInferenceMaxGapHours
}

/// A setting's value as the server sends it.
public enum TimelineValue: Equatable, Sendable {
    case number(Double)
    case flag(Bool)
    case text(String)
}

// MARK: - What each setting is

extension TimelineSetting {
    /// How a setting is edited.
    public enum Kind: Equatable, Sendable {
        case number(NumberSpec)
        case flag
        case choice([Choice])
    }

    public struct Choice: Equatable, Sendable, Identifiable {
        public var value: String
        public var label: String
        public var id: String { value }
    }

    /// A number: the web's slider (range and step) and what its input accepts, in the server's unit.
    public struct NumberSpec: Equatable, Sendable {
        public var unit: Unit
        public var slider: ClosedRange<Double>
        public var step: Double
        /// What the web's input accepts (`input-min`/`input-max`, else the slider's range).
        public var allowed: ClosedRange<Double>
        /// Fraction digits kept (the web's `decimal-places`).
        public var decimals: Int
        /// The server's field is an Integer.
        public var integer: Bool
    }

    /// The server's unit of a number, and how it shows and is typed.
    public enum Unit: Sendable {
        case meters
        /// Stored in meters, shown and typed in km (the web's gap trip distance).
        case metersAsKilometers
        case kilometers
        case kilometersPerHour
        case metersPerSecond
        case seconds
        /// Stored in seconds, shown as a duration and typed in minutes (data gaps, up to a week).
        case secondsAsMinutes
        case minutes
        case hours
        case points
        /// A share from 0 to 1, shown and typed in percent.
        case ratio
        case plain

        /// Typed value × factor = stored value.
        var entryFactor: Double {
            switch self {
            case .metersAsKilometers: return 1000
            case .secondsAsMinutes: return 60
            case .ratio: return 0.01
            default: return 1
            }
        }

        /// The unit a typed value is in.
        public var entryName: String {
            switch self {
            case .meters: return "m"
            case .metersAsKilometers, .kilometers: return "km"
            case .kilometersPerHour: return "km/h"
            case .metersPerSecond: return "m/s"
            case .seconds: return "seconds"
            case .secondsAsMinutes, .minutes: return "minutes"
            case .hours: return "hours"
            case .points: return "points"
            case .ratio: return "%"
            case .plain: return ""
            }
        }
    }

    private static func number(
        _ unit: Unit, _ slider: ClosedRange<Double>, step: Double, allowed: ClosedRange<Double>? = nil,
        decimals: Int = 0, integer: Bool = false
    ) -> Kind {
        .number(NumberSpec(unit: unit, slider: slider, step: step, allowed: allowed ?? slider, decimals: decimals, integer: integer))
    }

    public var kind: Kind {
        switch self {
        case .staypointRadiusMeters: return Self.number(.meters, 10...500, step: 10, allowed: 1...2000, integer: true)
        case .staypointMinDurationMinutes: return Self.number(.minutes, 1...60, step: 1, allowed: 1...300, integer: true)
        case .staypointVelocityThreshold: return Self.number(.kilometersPerHour, 1...20, step: 0.5, allowed: 0.5...100, decimals: 1)
        case .staypointMaxAccuracyThreshold: return Self.number(.meters, 5...200, step: 5, allowed: 1...500, decimals: 1)
        case .tripDetectionAlgorithm:
            return .choice([Choice(value: "single", label: "Single trip"), Choice(value: "multiple", label: "Multiple trips")])
        case .walkingMaxAvgSpeed: return Self.number(.kilometersPerHour, 3...10, step: 0.5, decimals: 1)
        case .walkingMaxMaxSpeed: return Self.number(.kilometersPerHour, 5...15, step: 0.5, decimals: 1)
        case .preferredMotorizedType: return .choice(Self.motorizedChoices)
        case .carMinAvgSpeed: return Self.number(.kilometersPerHour, 5...25, step: 0.5, decimals: 1)
        case .carMinMaxSpeed: return Self.number(.kilometersPerHour, 10...50, step: 5, decimals: 1)
        case .shortDistanceKm: return Self.number(.kilometers, 0.1...3, step: 0.1, decimals: 1)
        case .bicycleMinAvgSpeed: return Self.number(.kilometersPerHour, 5...15, step: 0.5, decimals: 1)
        case .bicycleMaxAvgSpeed: return Self.number(.kilometersPerHour, 15...35, step: 1, decimals: 1)
        case .bicycleMaxMaxSpeed: return Self.number(.kilometersPerHour, 20...80, step: 5, decimals: 1)
        case .runningMinAvgSpeed: return Self.number(.kilometersPerHour, 5...10, step: 0.5, decimals: 1)
        case .runningMaxAvgSpeed: return Self.number(.kilometersPerHour, 10...18, step: 0.5, decimals: 1)
        case .runningMaxMaxSpeed: return Self.number(.kilometersPerHour, 12...25, step: 1, decimals: 1)
        case .trainMinAvgSpeed: return Self.number(.kilometersPerHour, 20...50, step: 5, decimals: 1)
        case .trainMaxAvgSpeed: return Self.number(.kilometersPerHour, 80...400, step: 10, decimals: 1)
        case .trainMinMaxSpeed: return Self.number(.kilometersPerHour, 60...120, step: 10, decimals: 1)
        case .trainMaxMaxSpeed: return Self.number(.kilometersPerHour, 100...500, step: 10, decimals: 1)
        case .trainMaxSpeedVariance: return Self.number(.plain, 5...30, step: 1, decimals: 1)
        case .flightMinAvgSpeed: return Self.number(.kilometersPerHour, 100...600, step: 50, decimals: 1)
        case .flightMinMaxSpeed: return Self.number(.kilometersPerHour, 150...900, step: 50, decimals: 1)
        case .flightMinDistanceKm: return Self.number(.kilometers, 0...500, step: 1)
        case .flightAltitudeMinHeightMeters: return Self.number(.meters, 50...5000, step: 50)
        case .flightAltitudeMinVerticalSpeed: return Self.number(.metersPerSecond, 0.3...10, step: 0.1, decimals: 1)
        case .boatMinWaterRatio: return Self.number(.ratio, 0.1...1, step: 0.05, decimals: 2)
        case .boatMinWaterDistanceMeters: return Self.number(.meters, 100...10_000, step: 100)
        case .boatMinContinuousWaterDistanceMeters: return Self.number(.meters, 100...10_000, step: 100)
        case .boatMaxPlausibleSpeed: return Self.number(.kilometersPerHour, 20...300, step: 10)
        case .tripArrivalDetectionMinDurationSeconds: return Self.number(.seconds, 10...300, step: 10, integer: true)
        case .tripSustainedStopMinDurationSeconds: return Self.number(.seconds, 10...600, step: 10, integer: true)
        case .tripArrivalMinPoints: return Self.number(.points, 2...5, step: 1, integer: true)
        case .mergeMaxDistanceMeters: return Self.number(.meters, 20...500, step: 10, allowed: 10...1000, integer: true)
        case .mergeMaxTimeGapMinutes: return Self.number(.minutes, 1...60, step: 1, allowed: 1...300, integer: true)
        case .dataGapThresholdSeconds:
            return Self.number(.secondsAsMinutes, 300...86_400, step: 300, allowed: 60...604_800, integer: true)
        case .dataGapMinDurationSeconds:
            return Self.number(.secondsAsMinutes, 300...7_200, step: 300, allowed: 60...14_400, integer: true)
        case .gapStayInferenceMaxGapHours: return Self.number(.hours, 1...72, step: 1, allowed: 1...168, integer: true)
        case .gapTripInferenceMinDistanceMeters:
            return Self.number(.metersAsKilometers, 10_000...500_000, step: 10_000, allowed: 1_000...1_000_000, integer: true)
        case .gapTripInferenceMinGapHours: return Self.number(.hours, 0...12, step: 1, allowed: 0...24, integer: true)
        case .gapTripInferenceMaxGapHours: return Self.number(.hours, 1...168, step: 1, allowed: 1...336, integer: true)
        case .useVelocityAccuracy, .carEnabled, .motorcycleEnabled, .publicTransportationEnabled, .bicycleEnabled,
            .runningEnabled, .trainEnabled, .flightEnabled, .flightAltitudeDetectionEnabled, .boatEnabled, .isMergeEnabled,
            .gapStayInferenceEnabled, .gapTripInferenceEnabled:
            return .flag
        }
    }

    static let motorizedChoices = [
        Choice(value: "CAR", label: "Car"), Choice(value: "MOTORCYCLE", label: "Motorcycle"),
        Choice(value: "PUBLIC_TRANSPORT", label: "Public transport")
    ]

    public var numberSpec: NumberSpec? {
        if case let .number(spec) = kind { return spec }
        return nil
    }

    /// The row's title (its section names the rest).
    public var title: String { text.title }
    /// What it does, under the control.
    public var detail: String { text.detail }
    /// The web's full name (`TIMELINE_PREFERENCE_LABELS`), for search results and the import preview.
    public var name: String { text.name }

    private var text: (title: String, detail: String, name: String) {
        switch self {
        case .staypointRadiusMeters:
            return (
                "Radius",
                "Points this close together form one stay, and two stays must be farther apart than this for a trip between them. Lower separates nearby places; higher joins them.",
                "Stay Detection Radius"
            )
        case .staypointMinDurationMinutes:
            return (
                "Minimum Duration", "How long you must be there for a stay. Shorter catches brief stops, but some may be false.",
                "Minimum Stay Duration"
            )
        case .useVelocityAccuracy:
            return (
                "Enhanced Filtering", "Use each point's speed and accuracy to find stays, and leave out poor GPS points.",
                "Enhanced Filtering"
            )
        case .staypointVelocityThreshold:
            return (
                "Velocity Threshold", "Points slower than this count as staying. Higher allows more movement within a stay.",
                "Velocity Threshold"
            )
        case .staypointMaxAccuracyThreshold:
            return (
                "GPS Accuracy", "Points less accurate than this are left out. Higher accepts less accurate points.",
                "GPS Accuracy Threshold"
            )
        case .tripDetectionAlgorithm:
            return (
                "Trips Between Stays",
                "Single: always one trip between two stays. Multiple: one or more, split where the speed changes (car → walk → car).",
                "Trip Detection Algorithm"
            )
        case .walkingMaxAvgSpeed:
            return ("Maximum Average Speed", "Trips faster than this on average aren't walks.", "Walking Maximum Average Speed")
        case .walkingMaxMaxSpeed:
            return ("Maximum Peak Speed", "Bursts above this make the trip something else.", "Walking Maximum Peak Speed")
        case .carEnabled:
            return ("Car", "Motor vehicle trips may be labelled car.", "Car Label Enabled")
        case .motorcycleEnabled:
            return ("Motorcycle", "Motor vehicle trips may be labelled motorcycle.", "Motorcycle Label Enabled")
        case .publicTransportationEnabled:
            return (
                "Public transport", "Motor vehicle trips may be labelled public transport. It's a label, not bus detection.",
                "Public Transportation Label Enabled"
            )
        case .preferredMotorizedType:
            return ("Preferred Label", "With more than one label on, motor vehicle trips get this one.", "Preferred Motor Vehicle Label")
        case .carMinAvgSpeed:
            return (
                "Minimum Average Speed", "Slower trips are walks, runs or bike trips when those match first.",
                "Motor Vehicle Minimum Average Speed"
            )
        case .carMinMaxSpeed:
            return (
                "Minimum Peak Speed", "Trips that never reach this aren't motor vehicles, unless the average matches.",
                "Motor Vehicle Minimum Peak Speed"
            )
        case .shortDistanceKm:
            return (
                "Short Trip Distance", "Trips shorter than this get a little more room in the walking speeds, for GPS inaccuracy.",
                "Short Trip Distance Threshold"
            )
        case .bicycleEnabled:
            return (
                "Detect Cycling", "Bike trips, 8–25 km/h typical. The order above sorts out speeds shared with running and cars.",
                "Bicycle Detection Enabled"
            )
        case .bicycleMinAvgSpeed:
            return ("Minimum Average Speed", "Slower trips are runs or walks.", "Bicycle Minimum Average Speed")
        case .bicycleMaxAvgSpeed:
            return ("Maximum Average Speed", "Faster trips are motor vehicles. Up to 35 km/h for e-bikes.", "Bicycle Maximum Average Speed")
        case .bicycleMaxMaxSpeed:
            return ("Maximum Peak Speed", "Allows downhill stretches, road bikes and e-bikes.", "Bicycle Maximum Peak Speed")
        case .runningEnabled:
            return (
                "Detect Running", "Runs, 7–14 km/h typical. When off, these speeds go to Bike (when on), else Car or Unknown.",
                "Running Detection Enabled"
            )
        case .runningMinAvgSpeed:
            return ("Minimum Average Speed", "Slower trips are walks.", "Running Minimum Average Speed")
        case .runningMaxAvgSpeed:
            return ("Maximum Average Speed", "Faster trips are bike or motor vehicle trips.", "Running Maximum Average Speed")
        case .runningMaxMaxSpeed:
            return ("Maximum Peak Speed", "Allows sprints while staying below cycling speeds.", "Running Maximum Peak Speed")
        case .trainEnabled:
            return (
                "Detect Trains", "Fast, steady trips (30–150 km/h). Steady speed is what tells a train from a car.",
                "Train Detection Enabled"
            )
        case .trainMinAvgSpeed:
            return ("Minimum Average Speed", "Separates trains from cars in heavy traffic.", "Train Minimum Average Speed")
        case .trainMaxAvgSpeed:
            return (
                "Maximum Average Speed", "Covers regional and intercity trains; up to 400 km/h for high-speed lines.",
                "Train Maximum Average Speed"
            )
        case .trainMinMaxSpeed:
            return ("Minimum Peak Speed", "Leaves out trips that are only waiting at a station.", "Train Minimum Peak Speed")
        case .trainMaxMaxSpeed:
            return ("Maximum Peak Speed", "The upper limit for trains.", "Train Maximum Peak Speed")
        case .trainMaxSpeedVariance:
            return (
                "Maximum Speed Variance", "Trains move steadily (under 15), cars don't (over 25): the key to telling them apart.",
                "Train Maximum Speed Variance"
            )
        case .flightEnabled:
            return (
                "Detect Flights",
                "Very fast trips: 400+ km/h on average or 500+ km/h at the peak, so long taxiing still counts. GPS noise above 1,200 km/h is ignored.",
                "Flight Detection Enabled"
            )
        case .flightMinAvgSpeed:
            return ("Minimum Average Speed", "Including taxiing, takeoff and landing.", "Flight Minimum Average Speed")
        case .flightMinMaxSpeed:
            return (
                "Minimum Peak Speed", "Either speed is enough, which catches flights with long taxiing or waiting.",
                "Flight Minimum Peak Speed"
            )
        case .flightMinDistanceKm:
            return (
                "Minimum Distance", "Shorter trips are never flights, so GPS jumps don't become flights. 0 for no minimum.",
                "Flight Minimum Distance"
            )
        case .flightAltitudeDetectionEnabled:
            return (
                "Altitude Detection",
                "Also a flight when the trip stays well above its start and end and climbs or descends strongly: gliders, balloons, light aircraft. Needs GPS altitude; ski days or cable cars may become flights.",
                "Flight Altitude Detection Enabled"
            )
        case .flightAltitudeMinHeightMeters:
            return (
                "Minimum Height",
                "How far above the higher of its start and end the trip must stay for a quarter of its time. Lower may catch drives in the mountains.",
                "Flight Altitude Minimum Height"
            )
        case .flightAltitudeMinVerticalSpeed:
            return (
                "Minimum Vertical Speed",
                "How fast it must climb or descend, over one-minute windows. Gliders and balloons usually do 1–5 m/s; lower may match cable cars or ski lifts.",
                "Flight Altitude Minimum Vertical Speed"
            )
        case .boatEnabled:
            return (
                "Detect Boat Trips", "Trips with sustained evidence of being over water. Speed is only a sanity check.",
                "Boat Detection Enabled"
            )
        case .boatMinWaterRatio:
            return ("Minimum Water Share", "How much of the trip's distance must be over water.", "Boat Minimum Water Ratio")
        case .boatMinWaterDistanceMeters:
            return ("Minimum Water Distance", "The distance over water a boat trip needs in total.", "Boat Minimum Water Distance")
        case .boatMinContinuousWaterDistanceMeters:
            return (
                "Minimum Continuous Water", "Leaves out bridges, tunnels and shoreline crossings.", "Boat Minimum Continuous Water Distance"
            )
        case .boatMaxPlausibleSpeed:
            return ("Maximum Speed", "Only a sanity limit; slow trips can still be boat trips.", "Boat Maximum Plausible Speed")
        case .tripArrivalDetectionMinDurationSeconds:
            return (
                "Arrival Detection", "How long points must stay close together and slow to count as arriving. Lower catches brief stops.",
                "Arrival Detection Duration"
            )
        case .tripSustainedStopMinDurationSeconds:
            return ("Sustained Stop", "How long slow movement must last to be a real stop rather than traffic.", "Sustained Stop Duration")
        case .tripArrivalMinPoints:
            return (
                "Points for Arrival",
                "How many points an arrival needs: 2 suits trackers that record every 10–15 minutes, 3–4 a point every 30–60 seconds.",
                "Minimum Stop Points for Arrival Detection"
            )
        case .isMergeEnabled:
            return (
                "Merge Nearby Stays", "Join stays close in place and time into one, like several GPS clusters at the same place.",
                "Stay Point Merging Enabled"
            )
        case .mergeMaxDistanceMeters:
            return ("Maximum Distance", "Stays closer together than this can merge.", "Maximum Merge Distance")
        case .mergeMaxTimeGapMinutes:
            return ("Maximum Time Between", "Stays with less time than this between them can merge.", "Maximum Merge Time Gap")
        case .dataGapThresholdSeconds:
            return (
                "Gap After", "When two points are further apart in time than this, a data gap starts instead of the stay or trip going on.",
                "Data Gap Threshold"
            )
        case .dataGapMinDurationSeconds:
            return ("Minimum Gap", "Shorter gaps aren't recorded, so brief connection problems don't add gaps.", "Minimum Gap Duration")
        case .gapStayInferenceEnabled:
            return (
                "Infer Stays",
                "When points stop and start again at the same place, you stayed there: a night at home becomes a stay, not a gap.",
                "Gap Stay Inference"
            )
        case .gapStayInferenceMaxGapHours:
            return ("Longest Gap", "Longer gaps stay data gaps.", "Gap Stay Inference Max Gap Duration")
        case .gapTripInferenceEnabled:
            return (
                "Infer Trips",
                "When points stop and start again far away, there was a trip: an overnight flight or a drive with the phone off. Its movement type comes from the distance, time and speed.",
                "Gap Trip Inference"
            )
        case .gapTripInferenceMinDistanceMeters:
            return ("Minimum Distance", "Shorter movements stay data gaps.", "Gap Trip Inference Minimum Distance")
        case .gapTripInferenceMinGapHours:
            return ("Shortest Gap", "Shorter gaps stay data gaps.", "Gap Trip Inference Minimum Gap Duration")
        case .gapTripInferenceMaxGapHours:
            return ("Longest Gap", "Longer gaps stay data gaps.", "Gap Trip Inference Maximum Gap Duration")
        }
    }

    /// The switch this setting needs on to matter (and show).
    var requires: TimelineSetting? {
        switch self {
        case .staypointVelocityThreshold, .staypointMaxAccuracyThreshold: return .useVelocityAccuracy
        case .mergeMaxDistanceMeters, .mergeMaxTimeGapMinutes: return .isMergeEnabled
        case .bicycleMinAvgSpeed, .bicycleMaxAvgSpeed, .bicycleMaxMaxSpeed: return .bicycleEnabled
        case .runningMinAvgSpeed, .runningMaxAvgSpeed, .runningMaxMaxSpeed: return .runningEnabled
        case .trainMinAvgSpeed, .trainMaxAvgSpeed, .trainMinMaxSpeed, .trainMaxMaxSpeed, .trainMaxSpeedVariance: return .trainEnabled
        case .flightMinAvgSpeed, .flightMinMaxSpeed, .flightMinDistanceKm, .flightAltitudeDetectionEnabled: return .flightEnabled
        case .flightAltitudeMinHeightMeters, .flightAltitudeMinVerticalSpeed: return .flightAltitudeDetectionEnabled
        case .boatMinWaterRatio, .boatMinWaterDistanceMeters, .boatMinContinuousWaterDistanceMeters, .boatMaxPlausibleSpeed:
            return .boatEnabled
        case .gapStayInferenceMaxGapHours: return .gapStayInferenceEnabled
        case .gapTripInferenceMinDistanceMeters, .gapTripInferenceMinGapHours, .gapTripInferenceMaxGapHours: return .gapTripInferenceEnabled
        default: return nil
        }
    }

    /// Changing it rebuilds the whole timeline (the web's and the server's `STRUCTURAL_FIELDS`); every other
    /// setting only reclassifies the trips.
    public var isStructural: Bool {
        switch self {
        case .staypointVelocityThreshold, .staypointRadiusMeters, .staypointMinDurationMinutes, .tripDetectionAlgorithm,
            .useVelocityAccuracy, .staypointMaxAccuracyThreshold, .isMergeEnabled, .mergeMaxDistanceMeters,
            .mergeMaxTimeGapMinutes, .dataGapThresholdSeconds, .dataGapMinDurationSeconds, .gapStayInferenceEnabled,
            .gapStayInferenceMaxGapHours, .gapTripInferenceEnabled, .gapTripInferenceMinDistanceMeters,
            .gapTripInferenceMinGapHours, .gapTripInferenceMaxGapHours, .tripArrivalDetectionMinDurationSeconds,
            .tripSustainedStopMinDurationSeconds, .tripArrivalMinPoints:
            return true
        default:
            return false
        }
    }

    /// The page it is on.
    public var page: TimelinePreferencesPage {
        TimelinePreferencesPage.allCases.first { $0.sections.contains { $0.allSettings.contains(self) } } ?? .stays
    }

    // MARK: Typing a value

    /// A stored value in the unit it is typed in ("90" minutes for 5,400 seconds).
    public func entry(_ value: Double) -> String {
        guard let spec = numberSpec else { return "" }
        let decimals = spec.unit == .ratio ? max(0, spec.decimals - 2) : spec.unit.entryFactor > 1 ? 2 : spec.decimals
        return Self.plain(value / spec.unit.entryFactor, decimals: decimals)
    }

    /// A typed value as stored, nil when it isn't a number. Accepts "," as the decimal separator.
    public func parse(_ text: String) -> Double? {
        guard let spec = numberSpec else { return nil }
        let cleaned = text.trimmingCharacters(in: .whitespaces).replacingOccurrences(of: ",", with: ".")
        guard let typed = Double(cleaned), typed.isFinite else { return nil }
        return round(typed * spec.unit.entryFactor, spec)
    }

    func round(_ value: Double, _ spec: NumberSpec) -> Double {
        if spec.integer { return value.rounded() }
        let scale = pow(10, Double(spec.decimals))
        return (value * scale).rounded() / scale
    }

    /// A number with up to `decimals` fraction digits, without trailing zeros, "." as separator.
    static func plain(_ value: Double, decimals: Int) -> String {
        var text = String(format: "%.\(decimals)f", value)
        if text.contains(".") {
            while text.hasSuffix("0") { text.removeLast() }
            if text.hasSuffix(".") { text.removeLast() }
        }
        return text == "-0" ? "0" : text
    }

    /// Like `plain`, with thousands separators ("2,000").
    static func grouped(_ value: Double, decimals: Int) -> String {
        let formatter = NumberFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.numberStyle = .decimal
        formatter.usesGroupingSeparator = true
        formatter.groupingSeparator = ","
        formatter.groupingSize = 3
        formatter.minimumFractionDigits = 0
        formatter.maximumFractionDigits = decimals
        return formatter.string(from: NSNumber(value: value)) ?? plain(value, decimals: decimals)
    }

    /// A number in its unit: "50 m", "9 km/h", "3 h", "60%".
    public func format(_ value: Double) -> String {
        guard let spec = numberSpec else { return Self.plain(value, decimals: 2) }
        let number = { (v: Double, d: Int) in Self.grouped(v, decimals: d) }
        switch spec.unit {
        case .meters: return "\(number(value, spec.decimals)) m"
        case .metersAsKilometers: return "\(number(value / 1000, 1)) km"
        case .kilometers: return "\(number(value, spec.decimals)) km"
        case .kilometersPerHour: return "\(number(value, spec.decimals)) km/h"
        case .metersPerSecond: return "\(number(value, spec.decimals)) m/s"
        case .seconds:
            return value < 120 ? "\(number(value, 0)) s" : Self.duration(minutes: value / 60)
        case .secondsAsMinutes: return Self.duration(minutes: value / 60)
        case .minutes: return Self.duration(minutes: value)
        case .hours: return "\(number(value, 0)) h"
        case .points: return value == 1 ? "1 point" : "\(number(value, 0)) points"
        case .ratio: return "\(number(value * 100, 0))%"
        case .plain: return number(value, spec.decimals)
        }
    }

    /// "45 min", "3 h", "1 h 30 min", "1 min 30 s".
    static func duration(minutes: Double) -> String {
        let seconds = Int(minutes * 60 + 0.5)
        let hours = seconds / 3600
        let mins = (seconds % 3600) / 60
        let secs = seconds % 60
        if hours > 0 { return mins == 0 ? "\(hours) h" : "\(hours) h \(mins) min" }
        if secs > 0 { return mins == 0 ? "\(secs) s" : "\(mins) min \(secs) s" }
        return "\(mins) min"
    }

    /// "Between 1 and 2,000 m", in the unit values are typed in.
    func rangeProblem(_ spec: NumberSpec) -> String {
        let decimals = spec.unit.entryFactor > 1 ? 2 : spec.unit == .ratio ? 0 : spec.decimals
        let low = Self.grouped(spec.allowed.lowerBound / spec.unit.entryFactor, decimals: decimals)
        let high = Self.grouped(spec.allowed.upperBound / spec.unit.entryFactor, decimals: decimals)
        let unit = spec.unit.entryName
        return unit.isEmpty
            ? "Between \(low) and \(high)"
            : unit == "%"
                ? "Between \(low) and \(high)%"
                : "Between \(low) and \(high) \(unit)"
    }
}

// MARK: - Pages and sections

/// The app's pages. The web's four tabs, with its Trip Classification tab split in two: what finds trips (it rebuilds
/// the timeline) and the movement types (they only reclassify trips), so each page's Save does one kind of thing.
public enum TimelinePreferencesPage: String, CaseIterable, Sendable, Identifiable, Hashable {
    case stays, trips, movementTypes, dataGaps

    public var id: String { rawValue }

    public var title: String {
        switch self {
        case .stays: return "Stays"
        case .trips: return "Trips"
        case .movementTypes: return "Movement Types"
        case .dataGaps: return "Data Gaps"
        }
    }

    public var sections: [TimelinePreferencesSection] {
        switch self {
        case .stays:
            return [
                TimelinePreferencesSection(
                    id: "stayDetection", title: "Stay Detection",
                    settings: [.staypointRadiusMeters, .staypointMinDurationMinutes]),
                TimelinePreferencesSection(
                    id: "filtering", title: "Filtering", toggle: .setting(.useVelocityAccuracy),
                    settings: [.staypointVelocityThreshold, .staypointMaxAccuracyThreshold]),
                TimelinePreferencesSection(
                    id: "merging", title: "Merging", toggle: .setting(.isMergeEnabled),
                    settings: [.mergeMaxDistanceMeters, .mergeMaxTimeGapMinutes])
            ]
        case .trips:
            return [
                TimelinePreferencesSection(id: "tripDetection", title: "Trip Detection", settings: [.tripDetectionAlgorithm]),
                TimelinePreferencesSection(
                    id: "arrival", title: "Arrival",
                    settings: [
                        .tripArrivalDetectionMinDurationSeconds, .tripSustainedStopMinDurationSeconds, .tripArrivalMinPoints
                    ])
            ]
        case .movementTypes:
            return [
                TimelinePreferencesSection(
                    id: "walk", title: "Walk", settings: [.walkingMaxAvgSpeed, .walkingMaxMaxSpeed],
                    movement: .walk),
                TimelinePreferencesSection(
                    id: "bicycle", title: "Bike", toggle: .setting(.bicycleEnabled),
                    settings: [.bicycleMinAvgSpeed, .bicycleMaxAvgSpeed, .bicycleMaxMaxSpeed],
                    movement: .bicycle),
                TimelinePreferencesSection(
                    id: "running", title: "Run", toggle: .setting(.runningEnabled),
                    settings: [.runningMinAvgSpeed, .runningMaxAvgSpeed, .runningMaxMaxSpeed],
                    movement: .running),
                TimelinePreferencesSection(
                    id: "car", title: "Motor Vehicle", toggle: .motorVehicle,
                    settings: [
                        .carEnabled, .motorcycleEnabled, .publicTransportationEnabled, .preferredMotorizedType,
                        .carMinAvgSpeed, .carMinMaxSpeed
                    ], movement: .car),
                TimelinePreferencesSection(
                    id: "train", title: "Train", toggle: .setting(.trainEnabled),
                    settings: [
                        .trainMinAvgSpeed, .trainMaxAvgSpeed, .trainMinMaxSpeed, .trainMaxMaxSpeed, .trainMaxSpeedVariance
                    ],
                    movement: .train),
                TimelinePreferencesSection(
                    id: "flight", title: "Flight", toggle: .setting(.flightEnabled),
                    settings: [
                        .flightMinAvgSpeed, .flightMinMaxSpeed, .flightMinDistanceKm, .flightAltitudeDetectionEnabled,
                        .flightAltitudeMinHeightMeters, .flightAltitudeMinVerticalSpeed
                    ], movement: .flight),
                TimelinePreferencesSection(
                    id: "boat", title: "Boat", toggle: .setting(.boatEnabled),
                    settings: [
                        .boatMinWaterRatio, .boatMinWaterDistanceMeters, .boatMinContinuousWaterDistanceMeters,
                        .boatMaxPlausibleSpeed
                    ], movement: .boat),
                TimelinePreferencesSection(id: "short", title: "Short Trips", settings: [.shortDistanceKm])
            ]
        case .dataGaps:
            return [
                TimelinePreferencesSection(
                    id: "gaps", title: "Data Gaps",
                    settings: [.dataGapThresholdSeconds, .dataGapMinDurationSeconds]),
                TimelinePreferencesSection(
                    id: "stayInference", title: "Stays in Gaps", toggle: .setting(.gapStayInferenceEnabled),
                    settings: [.gapStayInferenceMaxGapHours]),
                TimelinePreferencesSection(
                    id: "tripInference", title: "Trips in Gaps", toggle: .setting(.gapTripInferenceEnabled),
                    settings: [
                        .gapTripInferenceMinDistanceMeters, .gapTripInferenceMinGapHours,
                        .gapTripInferenceMaxGapHours
                    ])
            ]
        }
    }
}

/// A group of settings on a page, with the switch that turns them on.
public struct TimelinePreferencesSection: Identifiable, Sendable, Hashable {
    public enum Toggle: Sendable, Hashable {
        case setting(TimelineSetting)
        /// On while any of the car, motorcycle or public transport labels is (the web's `isMotorVehicleEnabled`).
        case motorVehicle
    }

    public var id: String
    public var title: String
    public var toggle: Toggle?
    /// The settings under the switch, shown while it is on.
    public var settings: [TimelineSetting]
    /// The movement type its classification warnings are about.
    public var movement: ClassificationWarning.Movement?

    init(
        id: String, title: String, toggle: Toggle? = nil, settings: [TimelineSetting],
        movement: ClassificationWarning.Movement? = nil
    ) {
        self.id = id
        self.title = title
        self.toggle = toggle
        self.settings = settings
        self.movement = movement
    }

    /// The switch's setting and the ones under it.
    public var allSettings: [TimelineSetting] {
        if case let .setting(setting) = toggle { return [setting] + settings }
        return settings
    }
}

/// The page's own search (the web's `SettingsSearchTrigger` for the timeline tab): settings whose name, title,
/// section or page has every word typed.
public enum TimelinePreferencesSearch {
    public static func settings(_ query: String) -> [TimelineSetting] {
        let words = query.lowercased().split(whereSeparator: \.isWhitespace).map(String.init)
        guard query.trimmingCharacters(in: .whitespaces).count >= 2, !words.isEmpty else { return [] }
        var found: [(TimelineSetting, Int)] = []
        for page in TimelinePreferencesPage.allCases {
            for section in page.sections {
                for setting in section.allSettings {
                    let title = "\(setting.name) \(setting.title)".lowercased()
                    let text = "\(title) \(section.title) \(page.title)".lowercased()
                    guard words.allSatisfy(text.contains) else { continue }
                    // Names that match come before settings found through their section or page.
                    found.append((setting, words.allSatisfy(title.contains) ? 0 : 1))
                }
            }
        }
        return found.enumerated().sorted { ($0.element.1, $0.offset) < ($1.element.1, $1.offset) }.map(\.element.0)
    }
}

// MARK: - The form

/// The user's timeline preferences as the server sent them, and as they are being edited.
public struct TimelinePreferences: Equatable, Sendable, Decodable {
    public private(set) var values: [TimelineSetting: TimelineValue]

    public init(_ values: [TimelineSetting: TimelineValue] = [:]) {
        self.values = values
    }

    private struct Key: CodingKey {
        var stringValue: String
        var intValue: Int? { nil }
        init(stringValue: String) { self.stringValue = stringValue }
        init?(intValue: Int) { nil }
    }

    /// Each setting by its type; one of the wrong type is left out (the web's import does the same).
    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: Key.self)
        var values: [TimelineSetting: TimelineValue] = [:]
        for setting in TimelineSetting.allCases {
            let key = Key(stringValue: setting.rawValue)
            switch setting.kind {
            case .number:
                if let value = try? container.decodeIfPresent(Double.self, forKey: key) { values[setting] = .number(value) }
            case .flag:
                if let value = try? container.decodeIfPresent(Bool.self, forKey: key) { values[setting] = .flag(value) }
            case let .choice(choices):
                // The web's import only takes the algorithm's two values.
                if let value = try? container.decodeIfPresent(String.self, forKey: key),
                    setting != .tripDetectionAlgorithm || choices.contains(where: { $0.value == value })
                {
                    values[setting] = .text(value)
                }
            }
        }
        self.values = values
    }

    public func has(_ setting: TimelineSetting) -> Bool { values[setting] != nil }

    public func number(_ setting: TimelineSetting) -> Double? {
        if case let .number(value) = values[setting] { return value }
        return nil
    }

    public func flag(_ setting: TimelineSetting) -> Bool? {
        if case let .flag(value) = values[setting] { return value }
        return nil
    }

    public func text(_ setting: TimelineSetting) -> String? {
        if case let .text(value) = values[setting] { return value }
        return nil
    }

    /// A number, rounded to what the setting keeps (a slider's 1.2000000000000002 is 1.2; Integer fields whole).
    public mutating func set(_ setting: TimelineSetting, number: Double) {
        guard let spec = setting.numberSpec else { return }
        values[setting] = .number(setting.round(number, spec))
    }

    public mutating func set(_ setting: TimelineSetting, flag: Bool) {
        values[setting] = .flag(flag)
    }

    public mutating func set(_ setting: TimelineSetting, text: String) {
        values[setting] = .text(text)
    }

    /// Takes the imported values.
    public mutating func apply(_ changes: [ImportChange]) {
        for change in changes { values[change.setting] = change.imported }
    }

    // MARK: Motor vehicles (TripClassificationTab.vue)

    private var carLabel: Bool { flag(.carEnabled) != false }

    /// Any motor vehicle label is on. Off turns them all off; on turns the car label on.
    public var motorVehicleEnabled: Bool {
        get { carLabel || flag(.motorcycleEnabled) == true || flag(.publicTransportationEnabled) == true }
        set {
            if newValue {
                set(.carEnabled, flag: true)
            } else {
                set(.carEnabled, flag: false)
                set(.motorcycleEnabled, flag: false)
                set(.publicTransportationEnabled, flag: false)
            }
        }
    }

    /// The labels that are on, to choose the preferred one from.
    public var preferredMotorizedChoices: [TimelineSetting.Choice] {
        TimelineSetting.motorizedChoices.filter { choice in
            switch choice.value {
            case "CAR": return carLabel
            case "MOTORCYCLE": return flag(.motorcycleEnabled) == true
            default: return flag(.publicTransportationEnabled) == true
            }
        }
    }

    /// The movement types that can come out of classification now, in the order trips are listed by.
    public var enabledMovementTypes: [String] {
        var types = ["WALK"]
        if flag(.bicycleEnabled) == true { types.append("BICYCLE") }
        if flag(.runningEnabled) == true { types.append("RUNNING") }
        if carLabel { types.append("CAR") }
        if flag(.motorcycleEnabled) == true { types.append("MOTORCYCLE") }
        if flag(.publicTransportationEnabled) == true { types.append("PUBLIC_TRANSPORT") }
        if flag(.trainEnabled) == true { types.append("TRAIN") }
        if flag(.flightEnabled) == true { types.append("FLIGHT") }
        if flag(.boatEnabled) == true { types.append("BOAT") }
        return types
    }

    /// Whether a setting matters now: the server sent it and the switches it depends on are on.
    public func isShown(_ setting: TimelineSetting) -> Bool {
        guard has(setting) else { return false }
        if [.carEnabled, .motorcycleEnabled, .publicTransportationEnabled, .carMinAvgSpeed, .carMinMaxSpeed].contains(setting) {
            return motorVehicleEnabled
        }
        if setting == .preferredMotorizedType { return motorVehicleEnabled && preferredMotorizedChoices.count > 1 }
        var required = setting.requires
        while let requirement = required {
            if flag(requirement) != true { return false }
            required = requirement.requires
        }
        return true
    }

    // MARK: Showing

    /// The value in its unit: "50 m", "Single trip", "On".
    public func display(_ setting: TimelineSetting) -> String {
        Self.display(setting, values[setting])
    }

    public static func display(_ setting: TimelineSetting, _ value: TimelineValue?) -> String {
        switch value {
        case nil: return "Not set"
        case let .flag(on): return on ? "On" : "Off"
        case let .number(number): return setting.format(number)
        case let .text(text):
            if case let .choice(choices) = setting.kind, let choice = choices.first(where: { $0.value == text }) {
                return choice.label
            }
            return text
        }
    }

    // MARK: Changes

    /// The settings that differ from the saved ones, in the web's order.
    public func changes(from original: TimelinePreferences) -> [TimelineSetting] {
        TimelineSetting.allCases.filter { values[$0] != nil && values[$0] != original.values[$0] }
    }

    /// The `PUT /preferences/timeline` body: only what changed (the web's `getChangedPrefs`), Integer fields as
    /// whole numbers.
    public func request(from original: TimelinePreferences) throws -> Data {
        var body: [String: Any] = [:]
        for setting in changes(from: original) {
            switch values[setting] {
            case let .number(value):
                if setting.numberSpec?.integer == true {
                    body[setting.rawValue] = Int(value.rounded())
                } else {
                    body[setting.rawValue] = value
                }
            case let .flag(value): body[setting.rawValue] = value
            case let .text(value): body[setting.rawValue] = value
            case nil: break
            }
        }
        return try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys])
    }

    /// Boat detection goes from off to on.
    public func enablesBoat(from original: TimelinePreferences) -> Bool {
        flag(.boatEnabled) == true && original.flag(.boatEnabled) != true
    }

    /// What saving does, as the server decides it (`UserService.updateTimelinePreferences`).
    public func effect(from original: TimelinePreferences) -> TimelinePreferencesEffect {
        let changed = changes(from: original)
        if changed.contains(where: \.isStructural) { return .rebuild }
        if enablesBoat(from: original) { return .boatSetup }
        return changed.isEmpty ? .none : .classification
    }

    /// Changed values outside what the web accepts (its inputs' ranges). Values the server already had are left
    /// alone, so they don't block other changes.
    public func problems(comparedTo original: TimelinePreferences) -> [TimelineSetting: String] {
        var problems: [TimelineSetting: String] = [:]
        for setting in changes(from: original) {
            guard let spec = setting.numberSpec, let value = number(setting) else { continue }
            if !spec.allowed.contains(value) { problems[setting] = setting.rangeProblem(spec) }
        }
        return problems
    }

    /// The question before saving, like the web's: what saving does, and for boat detection what its setup needs
    /// (`boat` is the setup's current status, nil when unknown).
    public func confirmation(from original: TimelinePreferences, boat: BoatSetupStatus?) -> TimelinePreferencesConfirmation? {
        let effect = effect(from: original)
        if enablesBoat(from: original) {
            let rebuild = effect == .rebuild
            if boat?.status == "READY" {
                return TimelinePreferencesConfirmation(
                    title: "Turn On Boat Detection?",
                    message: rebuild
                        ? "Boat setup is already done. Saving rebuilds your timeline with boat detection on."
                        : "Boat setup is already done. Saving updates the movement types of your trips with boat detection on.",
                    action: rebuild ? "Turn On & Rebuild" : "Turn On")
            }
            let waits =
                rebuild
                ? " Your timeline is rebuilt once the setup is done." : " Your trips get their movement types again once it is done."
            if boat?.datasetStatus == "READY" {
                return TimelinePreferencesConfirmation(
                    title: "Turn On Boat Detection?",
                    message:
                        "Boat detection needs a one-time check of your GPS points against the water map. The map is already on the server, so nothing large is downloaded."
                        + waits,
                    action: "Turn On & Start Setup")
            }
            return TimelinePreferencesConfirmation(
                title: "Turn On Boat Detection?",
                message:
                    "Boat detection needs a global water map of about 800–900 MB, downloaded to your GeoPulse server, and a one-time check of your GPS points against it."
                    + waits,
                action: "Turn On & Start Setup")
        }
        switch effect {
        case .none: return nil
        case .classification, .boatSetup:
            return TimelinePreferencesConfirmation(
                title: "Update Movement Types?",
                message: "Your existing trips get their movement types again with these settings. This is quick.",
                action: "Update Movement Types")
        case .rebuild:
            return TimelinePreferencesConfirmation(
                title: "Rebuild Your Timeline?",
                message:
                    "Saving rebuilds your whole timeline from your GPS points with these settings. With a lot of data this takes a while.",
                action: "Save & Rebuild")
        }
    }

    // MARK: Classification checks (useClassificationValidation.js)

    /// The web's warnings about the movement-type speeds, for the types that are on.
    public var classificationWarnings: [ClassificationWarning] {
        let n = { (setting: TimelineSetting, fallback: Double) in number(setting) ?? fallback }
        let on = { (setting: TimelineSetting) in flag(setting) == true }
        let js = ClassificationWarning.js
        var warnings: [ClassificationWarning] = []
        func add(_ movement: ClassificationWarning.Movement, _ severity: ClassificationWarning.Severity, _ message: String) {
            warnings.append(ClassificationWarning(movement: movement, severity: severity, message: message))
        }
        let motor = motorVehicleEnabled

        if on(.bicycleEnabled) && motor {
            let bicycleMaxAvg = n(.bicycleMaxAvgSpeed, 25)
            let carMinMax = n(.carMinMaxSpeed, 15)
            if bicycleMaxAvg > carMinMax * 2 {
                add(
                    .bicycle, .warning,
                    "Bicycle max avg speed (\(js(bicycleMaxAvg)) km/h) is very high. Motor vehicle trips may be misclassified as bicycle. Consider lowering to ~25 km/h."
                )
            }
            let carMinAvg = n(.carMinAvgSpeed, 10)
            let gap = carMinAvg - bicycleMaxAvg
            if gap > 5 {
                add(
                    .bicycle, .warning,
                    "Large \(String(format: "%.1f", gap)) km/h gap between bicycle max (\(js(bicycleMaxAvg)) km/h) and motor vehicle min (\(js(carMinAvg)) km/h). Trips in this range will be UNKNOWN."
                )
            }
        }
        if on(.bicycleEnabled) {
            let walkMaxMax = n(.walkingMaxMaxSpeed, 8)
            let bicycleMinAvg = n(.bicycleMinAvgSpeed, 8)
            let gap = bicycleMinAvg - walkMaxMax
            if gap > 3 {
                add(
                    .bicycle, .warning,
                    "Large gap (\(String(format: "%.1f", gap)) km/h) between walking max (\(js(walkMaxMax)) km/h) and bicycle min (\(js(bicycleMinAvg)) km/h). Trips in this range will be classified as UNKNOWN."
                )
            }
            if let minAvg = number(.bicycleMinAvgSpeed), let maxAvg = number(.bicycleMaxAvgSpeed), minAvg >= maxAvg {
                add(.bicycle, .error, "Bicycle min avg speed (\(js(minAvg)) km/h) must be less than max avg speed (\(js(maxAvg)) km/h).")
            }
            if let maxAvg = number(.bicycleMaxAvgSpeed), let maxMax = number(.bicycleMaxMaxSpeed), maxAvg > maxMax {
                add(.bicycle, .error, "Bicycle max avg speed (\(js(maxAvg)) km/h) cannot exceed max peak speed (\(js(maxMax)) km/h).")
            }
        }
        if on(.trainEnabled) {
            let variance = n(.trainMaxSpeedVariance, 15)
            if variance > 20 {
                add(
                    .train, .warning,
                    "High variance threshold (\(js(variance))) may allow cars to be classified as trains. Recommended: ≤ 20.0")
            }
            // The web shows only the first of its two inversions.
            if let minAvg = number(.trainMinAvgSpeed), let maxAvg = number(.trainMaxAvgSpeed), minAvg >= maxAvg {
                add(.train, .error, "Train min avg speed (\(js(minAvg)) km/h) must be less than max avg speed (\(js(maxAvg)) km/h).")
            } else if let minMax = number(.trainMinMaxSpeed), let maxMax = number(.trainMaxMaxSpeed), minMax >= maxMax {
                add(.train, .error, "Train min peak speed (\(js(minMax)) km/h) must be less than max peak speed (\(js(maxMax)) km/h).")
            }
            let minMax = n(.trainMinMaxSpeed, 80)
            if minMax < 60 {
                add(
                    .train, .warning,
                    "Train min peak speed (\(js(minMax)) km/h) is very low. May detect station waiting time as train trips.")
            }
        }
        if on(.flightEnabled) {
            if let minAvg = number(.flightMinAvgSpeed), let minMax = number(.flightMinMaxSpeed), minAvg > minMax {
                add(
                    .flight, .warning,
                    "Flight min avg speed (\(js(minAvg)) km/h) is higher than min peak speed (\(js(minMax)) km/h). This may be intentional but is unusual."
                )
            }
            if on(.trainEnabled) {
                let flightMinAvg = n(.flightMinAvgSpeed, 400)
                let trainMaxAvg = n(.trainMaxAvgSpeed, 150)
                if flightMinAvg <= trainMaxAvg {
                    add(
                        .flight, .warning,
                        "Flight min avg speed (\(js(flightMinAvg)) km/h) is at or below train max avg speed (\(js(trainMaxAvg)) km/h). Flight is checked first, so train trips in this range will be classified as FLIGHT."
                    )
                }
                let flightMinMax = n(.flightMinMaxSpeed, 500)
                let trainMaxMax = n(.trainMaxMaxSpeed, 180)
                if flightMinMax <= trainMaxMax {
                    add(
                        .flight, .warning,
                        "Flight min peak speed (\(js(flightMinMax)) km/h) is at or below train max peak speed (\(js(trainMaxMax)) km/h). Flight is checked first, so train trips in this range will be classified as FLIGHT."
                    )
                }
            }
            let flightMinMax = n(.flightMinMaxSpeed, 500)
            let minDistance = n(.flightMinDistanceKm, 0)
            if flightMinMax < 300 && minDistance <= 0 {
                add(
                    .flight, .warning,
                    "Flight min peak speed (\(js(flightMinMax)) km/h) is low and no minimum flight distance is set. Fast car trips or short trips with GPS jumps may be classified as FLIGHT. Consider setting a minimum distance."
                )
            }
            if flag(.flightAltitudeDetectionEnabled) == true {
                let minHeight = n(.flightAltitudeMinHeightMeters, 300)
                if minHeight < 100 {
                    add(
                        .flight, .warning,
                        "Altitude-based flight minimum height (\(js(minHeight)) m) is low. Car or bicycle trips in hilly or mountain terrain may be classified as FLIGHT."
                    )
                }
            }
        }
        if motor, let minAvg = number(.carMinAvgSpeed), let minMax = number(.carMinMaxSpeed), minAvg > minMax {
            add(
                .car, .warning,
                "Motor vehicle min avg speed (\(js(minAvg)) km/h) is higher than min peak speed (\(js(minMax)) km/h). Trips may be harder to classify."
            )
        }
        if let maxAvg = number(.walkingMaxAvgSpeed), let maxMax = number(.walkingMaxMaxSpeed), maxAvg > maxMax {
            add(.walk, .error, "Walking max avg speed (\(js(maxAvg)) km/h) cannot exceed max peak speed (\(js(maxMax)) km/h).")
        }
        if on(.boatEnabled), let water = number(.boatMinWaterDistanceMeters),
            let continuous = number(.boatMinContinuousWaterDistanceMeters), continuous > water
        {
            add(.boat, .error, "Boat continuous water distance (\(js(continuous)) m) cannot exceed total water distance (\(js(water)) m).")
        }
        return warnings
    }

    /// An error-level warning: the app doesn't save these (the web only shows them).
    public var hasClassificationErrors: Bool {
        classificationWarnings.contains { $0.severity == .error }
    }

    // MARK: Export and import (the web's Export Config / Import Config)

    public static let schemaVersion = "timeline-preferences.v1"

    /// The web's export file: `{schemaVersion, exportedAt, preferences}` with the managed settings.
    public func exportDocument(exportedAt: Date) throws -> Data {
        var preferences: [String: Any] = [:]
        for (setting, value) in values {
            switch value {
            case let .number(number):
                preferences[setting.rawValue] = setting.numberSpec?.integer == true ? Int(number.rounded()) : number
            case let .flag(flag): preferences[setting.rawValue] = flag
            case let .text(text): preferences[setting.rawValue] = text
            }
        }
        let body: [String: Any] = [
            "schemaVersion": Self.schemaVersion, "exportedAt": Self.isoString(exportedAt),
            "preferences": preferences
        ]
        return try JSONSerialization.data(withJSONObject: body, options: [.prettyPrinted, .sortedKeys])
    }

    /// `timeline-preferences.v1.2026-12-23T04-26-40-000Z.json`, like the web's.
    public static func exportFileName(_ date: Date) -> String {
        let stamp = isoString(date).replacingOccurrences(of: ":", with: "-").replacingOccurrences(of: ".", with: "-")
        return "\(schemaVersion).\(stamp).json"
    }

    /// JavaScript's `toISOString()`: milliseconds, UTC.
    private static func isoString(_ date: Date) -> String {
        date.formatted(Date.ISO8601FormatStyle(includingFractionalSeconds: true))
    }

    public enum ImportError: LocalizedError, Equatable {
        case unreadable, invalidFormat, unsupportedVersion, noPreferences, noCompatibleFields

        public var errorDescription: String? {
            switch self {
            case .unreadable: return "Failed to parse imported configuration file."
            case .invalidFormat: return "Invalid import file format."
            case .unsupportedVersion: return "Unsupported schema version. Expected \(TimelinePreferences.schemaVersion)."
            case .noPreferences: return "Import file does not contain a valid preferences object."
            case .noCompatibleFields: return "Import file contains no compatible timeline preference fields."
            }
        }
    }

    /// The settings of an exported file that this page knows, with the right types (the web's
    /// `sanitizeImportedPreferences`).
    public static func imported(_ data: Data) throws -> TimelinePreferences {
        guard let json = try? JSONSerialization.jsonObject(with: data) else { throw ImportError.unreadable }
        guard let file = json as? [String: Any] else { throw ImportError.invalidFormat }
        guard file["schemaVersion"] as? String == schemaVersion else { throw ImportError.unsupportedVersion }
        guard let preferences = file["preferences"] as? [String: Any] else { throw ImportError.noPreferences }
        let body = try JSONSerialization.data(withJSONObject: preferences)
        let imported: TimelinePreferences = try GeoPulseClient.decode(body)
        guard !imported.values.isEmpty else { throw ImportError.noCompatibleFields }
        return imported
    }

    /// What an import would change, sorted by name like the web's preview.
    public func importChanges(_ imported: TimelinePreferences) -> [ImportChange] {
        imported.values.compactMap { setting, value in
            values[setting] == value ? nil : ImportChange(setting: setting, current: values[setting], imported: value)
        }
        .sorted { $0.setting.name.localizedCompare($1.setting.name) == .orderedAscending }
    }
}

/// A setting an import changes.
public struct ImportChange: Equatable, Sendable, Identifiable {
    public var setting: TimelineSetting
    public var current: TimelineValue?
    public var imported: TimelineValue
    public var id: TimelineSetting { setting }
}

/// What saving does on the server.
public enum TimelinePreferencesEffect: Equatable, Sendable {
    case none
    /// Movement types only: the trips are reclassified at once (`204`).
    case classification
    /// The whole timeline is rebuilt (a job).
    case rebuild
    /// Boat detection was turned on: its setup runs first (a boat setup job).
    case boatSetup
}

/// The question before saving.
public struct TimelinePreferencesConfirmation: Equatable, Sendable {
    public var title: String
    public var message: String
    public var action: String
}

/// One of the web's warnings about the movement-type speeds.
public struct ClassificationWarning: Equatable, Sendable, Hashable {
    public enum Movement: String, Sendable, Hashable { case walk, bicycle, running, car, train, flight, boat }
    public enum Severity: Sendable, Hashable { case warning, error }

    public var movement: Movement
    public var severity: Severity
    public var message: String

    /// A number the way JavaScript's template strings print it: 25 for 25.0, 6.5 for 6.5.
    static func js(_ value: Double) -> String {
        if value == value.rounded(), abs(value) < 1e15 { return String(Int(value)) }
        return String(value)
    }
}

// MARK: - Boat setup

/// `GET /trip-planning/boat-setup` and its jobs: the water map and the check of the user's points boat detection
/// needs.
public struct BoatSetupStatus: Decodable, Equatable, Sendable {
    public struct Message: Decodable, Equatable, Sendable {
        public var key: String?
        public var fallback: String?
    }

    public var jobId: String?
    /// PENDING, QUEUED, RUNNING, READY, FAILED.
    public var status: String?
    /// NOT_IMPORTED, DOWNLOADING, IMPORTING, READY, FAILED.
    public var datasetStatus: String?
    public var phase: String?
    public var progressPercentage: Int?
    public var downloadedBytes: Int64?
    public var totalBytes: Int64?
    public var processedGpsPoints: Int64?
    public var totalGpsPoints: Int64?
    public var errorCode: String?
    public var error: Message?
    public var docsUrl: String?

    public var isReady: Bool { status == "READY" }
    public var isRunning: Bool { status == "QUEUED" || status == "RUNNING" }
    public var hasFailed: Bool { status == "FAILED" }
    /// With boat detection on, the setup has to be started (or tried again).
    public var needsAction: Bool { status == "PENDING" || status == "FAILED" || status == nil }

    public var title: String {
        switch status {
        case "READY": return "Boat setup ready"
        case "FAILED": return "Boat setup failed"
        case "QUEUED", "RUNNING": return "Boat setup in progress"
        default: return "Boat setup required"
        }
    }

    /// The web's phase texts (`boat.setup.phases`).
    public var phaseText: String {
        if isReady { return "Cached water evidence is available." }
        switch phase {
        case "BOAT_SETUP_IS_READY": return "Boat setup is ready"
        case "GPS_WATER_EVIDENCE_NEEDS_ENRICHMENT": return "GPS water evidence needs enrichment"
        case "WATER_DATASET_IS_NOT_IMPORTED": return "Water dataset is not imported"
        case "STARTING_BOAT_SETUP": return "Starting Boat setup"
        case "BOAT_SETUP_COMPLETED": return "Boat setup completed"
        case "RECLASSIFYING_EXISTING_TRIPS": return "Reclassifying existing trips"
        case "WATER_DATASET_READY": return "Water dataset ready"
        case "PREPARING_WATER_DATASET_ARTIFACT": return "Preparing water dataset artifact"
        case "IMPORTING_WATER_POLYGONS": return "Importing water polygons"
        case "USING_LOCAL_WATER_DATASET_FILE": return "Using local water dataset file"
        case "DOWNLOADING_WATER_DATASET": return "Downloading water dataset"
        case "GPS_WATER_EVIDENCE_READY": return "GPS water evidence ready"
        case "CLASSIFYING_GPS_WATER_EVIDENCE": return "Classifying GPS water evidence"
        case "WAITING_FOR_WATER_DATASET_IMPORT": return "Waiting for water dataset import"
        case "WAITING_FOR_GPS_WATER_EVIDENCE": return "Waiting for GPS water evidence"
        case "BOAT_SETUP_WORKER_DID_NOT_START": return "Boat setup worker did not start"
        case "WATER_DATASET_SETUP_FAILED": return "Water dataset setup failed"
        case "BOAT_SETUP_FAILED": return "Boat setup failed"
        default: return "Preparing Boat setup..."
        }
    }

    /// Why it failed.
    public var errorText: String? {
        guard hasFailed || error != nil else { return nil }
        return error?.fallback ?? "Water dataset setup failed. Check offline setup instructions."
    }

    /// "Downloaded 350.0 MB / 840.0 MB" while the water map downloads.
    public var downloadText: String? {
        guard datasetStatus == "DOWNLOADING", let downloaded = downloadedBytes, downloaded > 0 else { return nil }
        var text = "Downloaded \(Self.bytes(downloaded))"
        if let total = totalBytes, total > 0 { text += " / \(Self.bytes(total))" }
        return text
    }

    /// The question before starting the setup by hand (the web's `confirmStartBoatSetup`).
    public static func startConfirmation(_ status: BoatSetupStatus?) -> TimelinePreferencesConfirmation {
        let retry = status?.hasFailed == true
        let message: String
        if status?.isReady == true {
            message = "Boat setup is already done: the water evidence for your GPS points is ready for the timeline."
        } else if status?.datasetStatus == "READY" {
            message = "Boat setup checks your GPS points against the water map. Boat detection waits until it is done."
        } else {
            message =
                "Boat setup downloads or reads the water map on your GeoPulse server and checks your GPS points against it. Boat detection waits until it is done."
        }
        return TimelinePreferencesConfirmation(
            title: retry ? "Retry Boat Setup?" : "Start Boat Setup?", message: message,
            action: retry ? "Retry Setup" : "Start Setup")
    }

    /// The web's `formatBytes`.
    static func bytes(_ count: Int64) -> String {
        guard count > 0 else { return "0 B" }
        let units = ["B", "KB", "MB", "GB"]
        var value = Double(count)
        var index = 0
        while value >= 1024 && index < units.count - 1 {
            value /= 1024
            index += 1
        }
        return index == 0 ? "\(Int(value)) B" : String(format: "%.1f %@", value, units[index])
    }
}

/// `POST /trip-planning/boat-setup`.
public struct BoatSetupStart: Decodable, Equatable, Sendable {
    public var jobId: String?
    public var status: BoatSetupStatus?
}

/// What saving or resetting answers: the rebuild or the boat setup it started (all nil for `204`).
public struct TimelinePreferencesUpdate: Decodable, Equatable, Sendable {
    public var jobId: String?
    public var boatSetupJobId: String?
    public var boatSetupStatus: BoatSetupStatus?

    public init(jobId: String? = nil, boatSetupJobId: String? = nil, boatSetupStatus: BoatSetupStatus? = nil) {
        self.jobId = jobId
        self.boatSetupJobId = boatSetupJobId
        self.boatSetupStatus = boatSetupStatus
    }
}

// MARK: - Client

extension GeoPulseClient {
    /// The settings in effect: the user's own merged with the server's defaults.
    public func timelinePreferences() async throws -> TimelinePreferences {
        try await authorizedJSON("api/v1/timeline/preferences")
    }

    /// Saves changed settings (`TimelinePreferences.request`).
    public func updateTimelinePreferences(_ body: Data) async throws -> TimelinePreferencesUpdate {
        let result = try await authorized("api/v1/preferences/timeline", method: "PUT", query: [], body: body)
        guard result.status != 204, !result.body.isEmpty else { return TimelinePreferencesUpdate() }
        return try Self.decode(result.body)
    }

    /// Back to the server's defaults; the rebuild it starts.
    public func resetTimelinePreferences() async throws -> TimelinePreferencesUpdate {
        let result = try await authorized("api/v1/preferences/timeline", method: "DELETE", query: [], body: nil)
        guard result.status != 204, !result.body.isEmpty else { return TimelinePreferencesUpdate() }
        return try Self.decode(result.body)
    }

    /// Rebuilds the whole timeline with the current settings; the job's id. Refused while another job runs.
    public func regenerateTimeline() async throws -> String? {
        struct Job: Decodable { var jobId: String? }
        let job: Job = try await authorizedJSON("api/v1/timeline/jobs", method: "POST", body: Data("{}".utf8))
        return job.jobId
    }

    public func boatSetup() async throws -> BoatSetupStatus {
        try await authorizedJSON("api/v1/trip-planning/boat-setup")
    }

    /// Starts the boat setup (or answers the one running, or the finished one when it's ready).
    public func startBoatSetup() async throws -> BoatSetupStart {
        try await authorizedJSON("api/v1/trip-planning/boat-setup", method: "POST", body: Data("{}".utf8))
    }

    public func boatSetupJob(id: String) async throws -> BoatSetupStatus {
        try await authorizedJSON("api/v1/trip-planning/boat-setup/jobs/\(id)")
    }
}
