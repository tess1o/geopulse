import SwiftUI
import TrackerCore

/// Choosing the days the Timeline shows: quick ranges, or any start and end (up to 31 days).
struct RangePickerView: View {
    let calendar: Calendar
    let initialStart: Date
    let initialEnd: Date
    /// The user's named periods offered as quick choices.
    var labels: [TimelineLabel] = []
    /// The longest range offered (the Timeline's 31 days); nil for any length.
    var maxDays: Int?
    var onPick: (Date, Date) -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var start: Date
    @State private var end: Date

    init(
        calendar: Calendar, start: Date, end: Date, labels: [TimelineLabel] = [], maxDays: Int? = TimelineModel.maxDays,
        onPick: @escaping (Date, Date) -> Void
    ) {
        self.calendar = calendar
        self.labels = labels
        self.maxDays = maxDays
        initialStart = start
        initialEnd = end
        self.onPick = onPick
        _start = State(initialValue: start)
        _end = State(initialValue: end)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    ForEach(QuickRange.allCases) { range in
                        Button {
                            let (from, to) = range.dates(calendar: calendar)
                            pick(from, to)
                        } label: {
                            HStack {
                                Text(range.title).foregroundStyle(Color(.label))
                                Spacer()
                                Text(range.detail(calendar: calendar)).foregroundStyle(Color(.secondaryLabel))
                            }
                        }
                    }
                }

                if !labels.isEmpty {
                    Section("Periods") {
                        ForEach(labels) { label in
                            if let range = label.range(calendar: calendar, maxDays: maxDays ?? 100_000) {
                                Button {
                                    pick(range.from, range.to)
                                } label: {
                                    HStack {
                                        Circle().fill(Color(hex: label.hexColor)).frame(width: 10, height: 10)
                                        Text(label.name).foregroundStyle(Color(.label)).lineLimit(1)
                                        Spacer()
                                        Text(
                                            Formatting.range(from: range.from, to: range.to, in: calendar)
                                                + (range.clipped ? " (first \(maxDays ?? 0) days)" : "")
                                        )
                                        .foregroundStyle(Color(.secondaryLabel))
                                        .lineLimit(1)
                                    }
                                }
                            }
                        }
                    }
                }

                Section {
                    DatePicker("From", selection: $start, in: ...Date(), displayedComponents: .date)
                    DatePicker("To", selection: $end, in: start...Date(), displayedComponents: .date)
                    Button("Show These Days") { pick(start, end) }
                        .disabled(dayCount < 1)
                } header: {
                    Text("Custom")
                } footer: {
                    if let maxDays, dayCount > maxDays {
                        Text("Up to \(maxDays) days; the first \(maxDays) are shown.")
                    }
                }
            }
            .environment(\.timeZone, calendar.timeZone)
            .environment(\.locale, Formatting.locale)
            .navigationTitle("Show")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
            }
            .onChange(of: start) { _, newStart in
                if end < newStart { end = newStart }
            }
        }
    }

    private var dayCount: Int {
        (calendar.dateComponents([.day], from: calendar.startOfDay(for: start), to: calendar.startOfDay(for: end)).day ?? 0) + 1
    }

    private func pick(_ from: Date, _ to: Date) {
        onPick(from, to)
        dismiss()
    }
}

/// The ranges offered at the top of the picker.
enum QuickRange: String, CaseIterable, Identifiable {
    case today, yesterday, last7Days, thisWeek, thisMonth, lastMonth

    var id: String { rawValue }

    var title: String {
        switch self {
        case .today: return "Today"
        case .yesterday: return "Yesterday"
        case .last7Days: return "Last 7 Days"
        case .thisWeek: return "This Week"
        case .thisMonth: return "This Month"
        case .lastMonth: return "Last Month"
        }
    }

    func dates(calendar: Calendar) -> (Date, Date) {
        let today = calendar.startOfDay(for: Date())
        func add(_ value: Int, _ unit: Calendar.Component, to date: Date) -> Date {
            calendar.date(byAdding: unit, value: value, to: date) ?? date
        }
        switch self {
        case .today: return (today, today)
        case .yesterday: return (add(-1, .day, to: today), add(-1, .day, to: today))
        case .last7Days: return (add(-6, .day, to: today), today)
        case .thisWeek:
            return (calendar.dateInterval(of: .weekOfYear, for: today)?.start ?? today, today)
        case .thisMonth:
            return (calendar.dateInterval(of: .month, for: today)?.start ?? today, today)
        case .lastMonth:
            let lastMonth = add(-1, .month, to: today)
            let interval = calendar.dateInterval(of: .month, for: lastMonth)
            return (interval?.start ?? lastMonth, add(-1, .day, to: interval?.end ?? lastMonth))
        }
    }

    func detail(calendar: Calendar) -> String {
        let (from, to) = dates(calendar: calendar)
        return Formatting.range(from: from, to: to, in: calendar)
    }
}
