import Foundation

/// Turns an `Explanation` into sentences, like frontend/src/utils/timelineExplanation.js with the English
/// texts of frontend/src/locales/en/timeline.js (`timeline.explanation`). A code without a text (newer than
/// the app) is left out rather than shown raw.
public enum ExplanationText {
    /// `speed` formats km/h in the user's unit (parameters ending in "Kmh").
    public static func lines(
        _ explanation: Explanation?, duration: (TimeInterval) -> String,
        distance: (Double) -> String,
        speed: (Double) -> String = { "\(Int($0.rounded())) km/h" }
    ) -> [String] {
        guard let explanation else { return [] }
        var lines: [String] = []
        if let start = explanation.start, let text = sentence(start, in: startTexts, duration, distance, speed) {
            lines.append(text)
        }
        for note in explanation.notes {
            if let text = sentence(note, in: noteTexts, duration, distance, speed) { lines.append(text) }
        }
        if let end = explanation.end, let text = sentence(end, in: endTexts, duration, distance, speed) {
            lines.append(text)
        }
        return lines
    }

    private static func sentence(
        _ reason: Explanation.Reason, in texts: [String: String],
        _ duration: (TimeInterval) -> String, _ distance: (Double) -> String,
        _ speed: (Double) -> String
    ) -> String? {
        var code = reason.code
        if code == "WATER_TRANSITION" {
            code = reason.params["toWater"] == .flag(true) ? "WATER_TRANSITION_TO_WATER" : "WATER_TRANSITION_TO_LAND"
        }
        guard var text = texts[code] else { return nil }
        for (name, value) in reason.params {
            let formatted: String
            switch value {
            case .number(let number) where name.hasSuffix("Seconds"): formatted = duration(number)
            case .number(let number) where name.hasSuffix("Meters"): formatted = distance(number)
            case .number(let number) where name.hasSuffix("Kmh"): formatted = speed(number)
            case .number(let number):
                formatted = number.rounded() == number ? String(Int(number)) : String(format: "%.1f", number)
            case .text(let string): formatted = string
            case .flag(let flag): formatted = flag ? "yes" : "no"
            case .none: formatted = ""
            }
            text = text.replacingOccurrences(of: "{\(name)}", with: formatted)
        }
        return text
    }

    static let startTexts: [String: String] = [
        "FIRST_POINT": "Starts with the first GPS point there is.",
        "AFTER_DATA_GAP": "Starts with the first GPS point after a data gap.",
        "ARRIVAL": "Starts where you stopped moving: {points} points slower than {stopSpeedKmh} for {stopSeconds}.",
        "SPARSE_STOP": "Starts where you stopped: the next GPS point came {gapSeconds} later, only {distanceMeters} away.",
        "LEFT_STAY": "Starts when a point {distanceMeters} from the stay was recorded (stay radius {radiusMeters}).",
        "SHORT_STOP":
            "Starts with a stop of {stopSeconds}, too short to be a stay ({minMinutes} min needed), so it counts as part of this trip.",
        "WATER_TRANSITION_TO_WATER": "Starts where you moved from land onto water.",
        "WATER_TRANSITION_TO_LAND": "Starts where you moved from water onto land.",
        "INFERRED_DURING_GAP":
            "There are no GPS points here for {gapSeconds}, but the points before and after are only {distanceMeters} apart, so you probably stayed here.",
        "INFERRED_TRIP_DURING_GAP":
            "There are no GPS points here for {gapSeconds}; the points before and after are {distanceMeters} apart, so you must have travelled.",
        "CONTINUITY":
            "No trip was detected between the stays before and after, which are {distanceMeters} apart, so this trip connects them.",
        "NO_POINTS": "No GPS points for {gapSeconds}. Breaks longer than {thresholdSeconds} are shown as data gaps.",
        "NO_POINTS_SINCE_LAST":
            "No GPS points since the last one. A break longer than {thresholdSeconds} is shown as a data gap until new points arrive.",
        "STOPPED_BEFORE_GAP": "Starts where you stopped, right before a data gap.",
        "MANUAL_SPLIT": "You added this stay by splitting a trip.",
        "MANUAL_RECONSTRUCTION": "Created for the exact interval you entered during reconstruction.",
        "MANUAL_GAP_STAY": "You turned a data gap into this stay."
    ]

    static let noteTexts: [String: String] = [
        "CONFIRMED": "Counts as a stay: the points stayed within {radiusMeters} for at least {minMinutes} min.",
        "FAVORITE_AREA": "Points outside the stay radius were kept in this stay because they are in the same favorite area.",
        "CONTINUED_OVER_GAP": "Continues over a {gapSeconds} data gap: the points before and after it are in the same place.",
        "MERGED": "{stays} stays at the same place were merged into this one.",
        "JOINED_SEGMENTS": "{segments} parts of movement were joined into this trip.",
        "SHORT_STOP": "Includes a stop of {stopSeconds}, too short to be a stay ({minMinutes} min needed).",
        "MANUAL_SPLIT": "Changed by your manual trip split.",
        "MANUAL_RECONSTRUCTION": "Created for the exact interval you entered during reconstruction.",
        "MANUAL_GAP_STAY": "Extended by your manual data gap conversion."
    ]

    static let endTexts: [String: String] = [
        "MOVED_AWAY": "Ends when a point {distanceMeters} away was recorded (stay radius {radiusMeters}).",
        "ARRIVAL": "Ends where you stopped moving: {points} points slower than {stopSpeedKmh} for {stopSeconds}.",
        "SPARSE_STOP": "Ends where you stopped: the next GPS point came {gapSeconds} later, only {distanceMeters} away.",
        "DATA_GAP": "Ends at a data gap of {gapSeconds}.",
        "LAST_POINT": "Ends with the last GPS point there is, so it may still be going on.",
        "WATER_TRANSITION_TO_WATER": "Ends where you moved from land onto water.",
        "WATER_TRANSITION_TO_LAND": "Ends where you moved from water onto land.",
        "STOPPED_BEFORE_GAP": "Ends where you stopped, right before a data gap."
    ]
}
