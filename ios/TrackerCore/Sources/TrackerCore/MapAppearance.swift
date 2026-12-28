import Foundation

/// The colors and widths of the timeline map, resolved from the user's preferences like the web
/// (frontend/src/maps/shared/mapAppearance.js): an explicit preference wins, then the color scheme's preset,
/// then the default preset. Colors are "#rrggbb".
public struct MapAppearance: Equatable, Sendable {
    public struct SpeedBandColors: Equatable, Sendable {
        public var slow: String
        public var medium: String
        public var fast: String
        public var unknown: String

        public func color(_ band: SpeedBand) -> String {
            switch band {
            case .slow: return slow
            case .medium: return medium
            case .fast: return fast
            case .unknown: return unknown
            }
        }
    }

    public var defaultPathColor: String
    /// The selected trip.
    public var activePathColor: String
    /// Colors of a selected car trip by speed; nil when the user turned speed bands off.
    public var speedBandColors: SpeedBandColors?
    /// The path of a multi-day range is drawn in one color per day by default.
    public var dayColorsByDefault: Bool
    public var dayPalette: [String]
    public var heatmapGradient: [(stop: Double, color: String)]
    public var pathWidth: Double
    /// Colors of the movement types in charts (`movementTypeColors.js`): the default palette, or a color-blind
    /// safe one for every color vision preset.
    public var movementColors: [String: String]
    public var highlightedPathWidth: Double { pathWidth + 2 }
    public var outlineEnabled: Bool

    public static let speedBandPalettes: [String: SpeedBandColors] = [
        "DEFAULT": SpeedBandColors(slow: "#ef4444", medium: "#f59e0b", fast: "#22c55e", unknown: "#f59e0b"),
        "RED_GREEN_SAFE": SpeedBandColors(slow: "#4b2991", medium: "#56b4e9", fast: "#fde725", unknown: "#9e9e9e"),
        "BLUE_YELLOW_SAFE": SpeedBandColors(slow: "#b2182b", medium: "#f4a582", fast: "#0fa3b1", unknown: "#9e9e9e"),
        "HIGH_CONTRAST": SpeedBandColors(slow: "#004488", medium: "#bb5566", fast: "#ddaa33", unknown: "#9e9e9e")
    ]

    public static let heatmapGradients: [String: [(stop: Double, color: String)]] = [
        "CLASSIC": [(0, "#2563eb"), (0.35, "#22c55e"), (0.6, "#eab308"), (0.8, "#f97316"), (1, "#dc2626")],
        "VIRIDIS": [(0, "#440154"), (0.35, "#31688e"), (0.6, "#22a884"), (0.8, "#7ad151"), (1, "#fde725")],
        "CIVIDIS": [(0, "#00224e"), (0.35, "#575c6e"), (0.6, "#958f78"), (0.8, "#c8b86e"), (1, "#fee838")]
    ]

    public static let dayPalettes: [String: [String]] = [
        "CLASSIC": ["#1f77b4", "#2ca02c", "#9467bd", "#ff7f0e", "#e377c2", "#17becf", "#8c564b"],
        "OKABE_ITO": ["#0072B2", "#D55E00", "#56B4E9", "#E69F00", "#882255", "#009E73", "#CC79A7"],
        "TOL_MUTED": ["#332288", "#88ccee", "#999933", "#aa4499", "#44aa99", "#cc6677", "#117733"],
        "CONTRAST": ["#882255", "#bbcc33", "#004488", "#ee99aa", "#332288", "#88ccee", "#117733"]
    ]

    static let movementPalette = [
        "CAR": "#3b82f6", "MOTORCYCLE": "#06b6d4", "PUBLIC_TRANSPORT": "#ec4899", "WALK": "#10b981",
        "BICYCLE": "#f59e0b", "RUNNING": "#8b5cf6", "TRAIN": "#6366f1", "FLIGHT": "#ef4444", "BOAT": "#14b8a6",
        "UNKNOWN": "#94a3b8"
    ]
    static let colorBlindMovementPalette = [
        "CAR": "#88ccee", "MOTORCYCLE": "#44aa99", "PUBLIC_TRANSPORT": "#cc6677", "WALK": "#117733",
        "BICYCLE": "#ddcc77", "RUNNING": "#aa4499", "TRAIN": "#332288", "FLIGHT": "#882255", "BOAT": "#999933",
        "UNKNOWN": "#dddddd"
    ]

    /// What a color vision preset fills in for the values the user hasn't set.
    public struct Preset: Equatable, Sendable {
        public var defaultPathColor, activePathColor, speedBandPalette, heatmapGradient, dayPalette: String
    }

    /// The color vision presets, in the web's order.
    public static let colorSchemes = ["DEFAULT", "RED_GREEN_SAFE", "BLUE_YELLOW_SAFE", "HIGH_CONTRAST"]

    /// The preset of a color scheme (the default one for an unknown scheme).
    public static func preset(_ scheme: String?) -> Preset {
        presets[scheme ?? ""] ?? presets["DEFAULT"]!
    }

    private static let presets: [String: Preset] = [
        "DEFAULT": Preset(
            defaultPathColor: "#007bff", activePathColor: "#ef4444", speedBandPalette: "DEFAULT",
            heatmapGradient: "CLASSIC", dayPalette: "CLASSIC"),
        "RED_GREEN_SAFE": Preset(
            defaultPathColor: "#0072b2", activePathColor: "#ffb000", speedBandPalette: "RED_GREEN_SAFE",
            heatmapGradient: "CIVIDIS", dayPalette: "OKABE_ITO"),
        "BLUE_YELLOW_SAFE": Preset(
            defaultPathColor: "#007bff", activePathColor: "#d81b60", speedBandPalette: "BLUE_YELLOW_SAFE",
            heatmapGradient: "VIRIDIS", dayPalette: "TOL_MUTED"),
        "HIGH_CONTRAST": Preset(
            defaultPathColor: "#1a1a1a", activePathColor: "#ddaa33", speedBandPalette: "HIGH_CONTRAST",
            heatmapGradient: "VIRIDIS", dayPalette: "CONTRAST")
    ]

    public init(preferences: UserProfile.Preferences?) {
        let preset = Self.presets[preferences?.colorScheme ?? ""] ?? Self.presets["DEFAULT"]!
        let scheme = preferences?.colorScheme ?? "DEFAULT"
        movementColors = scheme.isEmpty || scheme == "DEFAULT" ? Self.movementPalette : Self.colorBlindMovementPalette
        defaultPathColor = Self.hex(preferences?.defaultPathColor) ?? preset.defaultPathColor
        activePathColor = Self.hex(preferences?.activePathColor) ?? preset.activePathColor
        let bands =
            preferences?.speedBandPalette.flatMap { $0 == "OFF" || Self.speedBandPalettes[$0] != nil ? $0 : nil }
            ?? preset.speedBandPalette
        speedBandColors = bands == "OFF" ? nil : Self.speedBandPalettes[bands]
        let gradient = preferences?.heatmapGradient.flatMap { Self.heatmapGradients[$0] }
        heatmapGradient = gradient ?? Self.heatmapGradients[preset.heatmapGradient]!
        dayPalette = preferences?.dayPalette.flatMap { Self.dayPalettes[$0] } ?? Self.dayPalettes[preset.dayPalette]!
        dayColorsByDefault = preferences?.pathColorMode == "DAY"
        pathWidth = min(10, max(2, (preferences?.pathWidth ?? 4).rounded()))
        outlineEnabled = preferences?.pathOutlineEnabled == true
    }

    public static func == (lhs: MapAppearance, rhs: MapAppearance) -> Bool {
        lhs.defaultPathColor == rhs.defaultPathColor && lhs.activePathColor == rhs.activePathColor
            && lhs.speedBandColors == rhs.speedBandColors && lhs.dayColorsByDefault == rhs.dayColorsByDefault
            && lhs.dayPalette == rhs.dayPalette && lhs.heatmapGradient.map(\.color) == rhs.heatmapGradient.map(\.color)
            && lhs.pathWidth == rhs.pathWidth && lhs.outlineEnabled == rhs.outlineEnabled
            && lhs.movementColors == rhs.movementColors
    }

    private static func hex(_ value: String?) -> String? {
        guard let value, value.count == 7, value.hasPrefix("#"),
            value.dropFirst().allSatisfy(\.isHexDigit)
        else { return nil }
        return value.lowercased()
    }

    // MARK: Day colors

    /// Below this CIE76 delta E a day's line could pass for the selected path.
    static let minimumDistanceFromActive = 25.0

    /// One color per day of a range, in order: the palette's colors (without those close to the selected-path
    /// color) while there are enough, otherwise oldest to newest along the gradient. Nil for a single day.
    public func dayColors(count: Int) -> [String]? {
        guard count >= 2 else { return nil }
        let distinct = dayPalette.filter { !isNearActive($0) }
        if count <= distinct.count { return Array(distinct.prefix(count)) }
        let (from, to) = safeGradientInterval()
        return (0..<count).map { Self.sample(heatmapGradient, at: from + (to - from) * Double($0) / Double(count - 1)) }
    }

    private func isNearActive(_ color: String) -> Bool {
        (Self.colorDistance(color, activePathColor) ?? .infinity) < Self.minimumDistanceFromActive
    }

    /// The longest stretch of the gradient that stays clear of the selected-path color; all of it if none does.
    private func safeGradientInterval() -> (Double, Double) {
        let steps = 100
        var best: (Int, Int)?
        var runStart: Int?
        for step in 0...steps {
            let safe = !isNearActive(Self.sample(heatmapGradient, at: Double(step) / Double(steps)))
            if safe && runStart == nil { runStart = step }
            if let start = runStart, !safe || step == steps {
                let end = safe ? step : step - 1
                if best.map({ end - start > $0.1 - $0.0 }) ?? true { best = (start, end) }
                runStart = nil
            }
        }
        guard let best, best.1 > best.0 else { return (0, 1) }
        return (Double(best.0) / Double(steps), Double(best.1) / Double(steps))
    }

    // MARK: Color math

    /// The gradient's color at `t` (0…1), interpolated between its stops.
    public static func sample(_ gradient: [(stop: Double, color: String)], at t: Double) -> String {
        let stops = gradient.sorted { $0.stop < $1.stop }
        let position = min(1, max(0, t))
        guard let upper = stops.firstIndex(where: { $0.stop >= position }) else { return stops.last!.color }
        guard upper > 0 else { return stops[0].color }
        let (lowerStop, lowerColor) = stops[upper - 1]
        let (upperStop, upperColor) = stops[upper]
        let ratio = (position - lowerStop) / (upperStop - lowerStop)
        guard let a = rgb(lowerColor), let b = rgb(upperColor) else { return lowerColor }
        return "#" + zip(a, b).map { String(format: "%02x", Int((Double($0) + Double($1 - $0) * ratio).rounded())) }.joined()
    }

    static func rgb(_ hex: String) -> [Int]? {
        guard hex.count == 7, hex.hasPrefix("#"), let value = Int(hex.dropFirst(), radix: 16) else { return nil }
        return [(value >> 16) & 0xff, (value >> 8) & 0xff, value & 0xff]
    }

    /// WCAG relative luminance.
    static func luminance(_ hex: String) -> Double? {
        rgb(hex).map { channels in
            let linear = channels.map { channel -> Double in
                let value = Double(channel) / 255
                return value <= 0.03928 ? value / 12.92 : pow((value + 0.055) / 1.055, 2.4)
            }
            return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
        }
    }

    /// A halo that contrasts with a line: dark for light lines, white for dark ones.
    public static func outlineColor(_ hex: String) -> String {
        (luminance(hex) ?? 0) > 0.35 ? "#111827" : "#ffffff"
    }

    private static func lab(_ hex: String) -> [Double]? {
        guard let channels = rgb(hex) else { return nil }
        let linear = channels.map { channel -> Double in
            let value = Double(channel) / 255
            return value <= 0.04045 ? value / 12.92 : pow((value + 0.055) / 1.055, 2.4)
        }
        let (r, g, b) = (linear[0], linear[1], linear[2])
        let xyz = [
            (0.4124 * r + 0.3576 * g + 0.1805 * b) / 0.95047,
            0.2126 * r + 0.7152 * g + 0.0722 * b,
            (0.0193 * r + 0.1192 * g + 0.9505 * b) / 1.08883
        ]
        .map { $0 > 0.008856 ? cbrt($0) : 7.787 * $0 + 16.0 / 116 }
        return [116 * xyz[1] - 16, 500 * (xyz[0] - xyz[1]), 200 * (xyz[1] - xyz[2])]
    }

    /// Perceptual difference (CIE76 delta E).
    static func colorDistance(_ first: String, _ second: String) -> Double? {
        guard let a = lab(first), let b = lab(second) else { return nil }
        return sqrt(pow(a[0] - b[0], 2) + pow(a[1] - b[1], 2) + pow(a[2] - b[2], 2))
    }
}

// MARK: - Speed bands

/// How fast a piece of a car trip was: slow < 10 km/h, medium 10–25 km/h, fast > 25 km/h.
public enum SpeedBand: String, Sendable {
    case slow, medium, fast, unknown

    public init(kmh: Double?) {
        guard let kmh, kmh.isFinite else {
            self = .unknown
            return
        }
        self = kmh < 10 ? .slow : kmh <= 25 ? .medium : .fast
    }

    /// The band of each piece between consecutive points: the average speed of the points within a minute of
    /// the piece's middle, or of the piece itself when that window has fewer than two points (like the web).
    public static func bands(_ points: [PathPoint], windowHalfSpan: TimeInterval = 60) -> [SpeedBand] {
        guard points.count >= 2 else { return [] }
        return (0..<points.count - 1).map { index in
            let middle = points[index].timestamp.addingTimeInterval(
                points[index + 1].timestamp.timeIntervalSince(points[index].timestamp) / 2)
            let window = points.filter { abs($0.timestamp.timeIntervalSince(middle)) <= windowHalfSpan }
            return SpeedBand(kmh: speed(window) ?? speed([points[index], points[index + 1]]))
        }
    }

    /// km/h over consecutive points, nil without elapsed time.
    private static func speed(_ points: [PathPoint]) -> Double? {
        guard points.count >= 2 else { return nil }
        var meters = 0.0
        var seconds = 0.0
        for (a, b) in zip(points, points.dropFirst()) {
            let elapsed = b.timestamp.timeIntervalSince(a.timestamp)
            guard elapsed > 0 else { continue }
            seconds += elapsed
            meters += haversine(a, b)
        }
        return seconds > 0 ? meters / seconds * 3.6 : nil
    }

    static func haversine(_ a: PathPoint, _ b: PathPoint) -> Double {
        let lat1 = a.latitude * .pi / 180
        let lat2 = b.latitude * .pi / 180
        let dLat = lat2 - lat1
        let dLon = (b.longitude - a.longitude) * .pi / 180
        let h = sin(dLat / 2) * sin(dLat / 2) + cos(lat1) * cos(lat2) * sin(dLon / 2) * sin(dLon / 2)
        return 6_371_000 * 2 * atan2(sqrt(h), sqrt(1 - h))
    }
}
