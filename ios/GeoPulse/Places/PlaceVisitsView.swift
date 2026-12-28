import SwiftUI
import TrackerCore

/// A place visited several times in the shown days (a shared map marker): its visits, newest first, one
/// row per stay. Like a Photos location collection: summary in the header, tap a row to drill in.
struct PlaceVisitsView: View {
    let visits: [TimelineEntry]
    let calendar: Calendar
    var onSelect: (String) -> Void
    /// Shown above the visits (a favorite's actions).
    var header: AnyView? = nil
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        List {
            if let header {
                header
                    .listRowBackground(Color.clear)
                    .listRowSeparator(.hidden)
            }
            ForEach(visits) { visit in
                Button {
                    onSelect(visit.id)
                } label: {
                    VisitRow(visit: visit, calendar: calendar)
                }
                .buttonStyle(.plain)
                .listRowBackground(Color.clear)
            }
            if header == nil, let first = visits.first,
                let place = PlaceRef(favoriteId: first.favoriteId, geocodingId: first.geocodingId)
            {
                Button("All Stays Here", systemImage: "clock.arrow.circlepath") { navigation.open(.place(place)) }
                    .listRowBackground(Color.clear)
            }
        }
        .listStyle(.plain)
        // Keep the last rows clear of a floating tab bar.
        .contentMargins(.bottom, 72, for: .scrollContent)
    }
}

/// "16–17 Dec            14h 16m"
/// "19:36 → 09:52"
private struct VisitRow: View {
    let visit: TimelineEntry
    let calendar: Calendar
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        HStack(spacing: 12) {
            let layout =
                typeSize.isAccessibilitySize
                ? AnyLayout(VStackLayout(alignment: .leading, spacing: 2)) : AnyLayout(HStackLayout(alignment: .firstTextBaseline))
            VStack(alignment: .leading, spacing: 2) {
                layout {
                    Text(Formatting.visitDays(visit, in: calendar)).font(.body.weight(.semibold))
                    if !typeSize.isAccessibilitySize { Spacer(minLength: 8) }
                    Text(Formatting.duration(visit.duration)).font(.body.weight(.semibold)).monospacedDigit()
                }
                .foregroundStyle(Color(.label))
                Text(Formatting.visitTimes(visit, in: calendar))
                    .font(.subheadline)
                    .monospacedDigit()
                    .foregroundStyle(Color(.secondaryLabel))
            }
            Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
        }
        .padding(.vertical, 4)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }
}

/// The panel header for a selected place: its name, visit count and time spent in the shown days, close.
struct PlaceVisitsHeader: View {
    let visits: [TimelineEntry]
    let timeInRange: TimeInterval
    let singleDay: Bool
    var onClose: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "mappin.and.ellipse")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 34, height: 34)
                .background(Color.blue, in: Circle())
            VStack(alignment: .leading, spacing: 2) {
                Text(visits.first?.stayName ?? "Place").font(.title3.weight(.semibold)).lineLimit(2)
                Text("\(visits.count) visits · \(Formatting.duration(timeInRange)) \(singleDay ? "this day" : "in these days")")
                    .font(.subheadline)
                    .foregroundStyle(Color(.secondaryLabel))
            }
            Spacer(minLength: 4)
            Button(action: onClose) {
                Image(systemName: "xmark")
                    .font(.footnote.weight(.bold))
                    .foregroundStyle(Color(.label))
                    .frame(width: 30, height: 30)
                    .background(Color(.systemGray4), in: Circle())
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Close")
        }
    }
}
