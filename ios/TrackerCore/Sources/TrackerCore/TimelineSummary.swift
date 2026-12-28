import Foundation

/// The Timeline panel's totals and chips for the shown days.
public enum TimelineSummary {
    /// Time spent in `intervals` within `from..<to`, overlapping ones counted once.
    public static func time(in intervals: [(start: Date, end: Date)], from: Date, to: Date) -> TimeInterval {
        let parts = intervals.map { (max($0.start, from), min($0.end, to)) }
            .filter { $0.0 < $0.1 }
            .sorted { $0.0 < $1.0 }
        var total: TimeInterval = 0
        var current: (Date, Date)?
        for part in parts {
            if let open = current, part.0 <= open.1 {
                current = (open.0, max(open.1, part.1))
            } else {
                if let open = current { total += open.1.timeIntervalSince(open.0) }
                current = part
            }
        }
        if let open = current { total += open.1.timeIntervalSince(open.0) }
        return total
    }

    /// The label chips of each day: a label shows once, on the first day that has items and is in it; `skip`
    /// leaves out a label (the one whose days are shown, which the header names).
    public static func labelChips(
        perDay labels: [[TimelineLabel]], dayHasItems: [Bool],
        skip: (TimelineLabel) -> Bool = { _ in false }
    ) -> [[TimelineLabel]] {
        var shown = Set<Int64>()
        return zip(labels, dayHasItems).map { labels, hasItems in
            guard hasItems else { return [] }
            return labels.filter { label in
                guard !skip(label), !shown.contains(label.id) else { return false }
                shown.insert(label.id)
                return true
            }
        }
    }
}
