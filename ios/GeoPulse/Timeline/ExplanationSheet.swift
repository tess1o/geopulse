import CoreLocation
import SwiftUI
import TrackerCore

/// "Why this stay / trip / data gap?": the event's GPS points on a map and the decisions in sentences.
/// Native counterpart of the web's explanation dialog.
struct ExplanationSheet: View {
    let entry: TimelineEntry
    let calendar: Calendar
    @EnvironmentObject private var account: AccountModel
    @Environment(\.dismiss) private var dismiss
    @State private var details: ExplanationDetails?
    @State private var failure: String?

    var body: some View {
        NavigationStack {
            List {
                Section {
                    Text(period).font(.subheadline).foregroundStyle(.secondary)
                }

                Section {
                    ZStack {
                        GeoPulseMapView(
                            style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                            content: mapContent)
                        if details == nil && failure == nil { ProgressView() }
                    }
                    .frame(height: 280)
                    .listRowInsets(EdgeInsets())
                    legend
                } header: {
                    Text("GPS points")
                } footer: {
                    if let filtered = leftOutCount, filtered > 0 {
                        Text("\(filtered) point\(filtered == 1 ? " was" : "s were") left out for their accuracy.")
                    }
                }

                Section("How it was decided") {
                    let lines = ExplanationText.lines(
                        details?.explanation ?? entry.explanation,
                        duration: Formatting.duration, distance: Formatting.distance,
                        speed: { Formatting.speed(kmh: $0) })
                    if lines.isEmpty {
                        Text("No decisions were recorded for this item.").foregroundStyle(.secondary)
                    }
                    ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                        Label(line, systemImage: "checkmark.circle.fill")
                            .labelStyle(ReasonLabelStyle())
                    }
                }

                if let failure {
                    Section { Label(failure, systemImage: "exclamationmark.triangle").foregroundStyle(.orange) }
                }
            }
            .navigationTitle(title)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
            .task { await load() }
        }
    }

    private var title: String {
        switch entry.kind {
        case .stay: return "Why this stay?"
        case .trip: return "Why this trip?"
        case .gap: return "Why a data gap?"
        }
    }

    /// "Mon 16 Mar · 9:28 – 11:38 · 2h 10m", with the end's date only when it is another day.
    private var period: String {
        let end =
            calendar.isDate(entry.start, inSameDayAs: entry.end)
            ? Formatting.time(entry.end, in: calendar) : Formatting.dayAndTime(entry.end, in: calendar)
        return "\(Formatting.day(entry.start, in: calendar)) · \(Formatting.time(entry.start, in: calendar)) – \(end)"
            + " · \(Formatting.duration(entry.duration))"
    }

    private var leftOutCount: Int? {
        details?.points.filter { !$0.used && $0.part == "EVENT" }.count
    }

    private var legend: some View {
        let items = Group {
            legendItem("Used", color: .blue)
            legendItem("Left out", color: .orange, hollow: true)
            legendItem("Before / after", color: .gray)
            legendItem("Decision", color: .purple)
            if details?.radiusMeters != nil { legendItem("Stay radius", color: .blue, hollow: true, dashed: true) }
        }
        // One line when it fits, a column at large text sizes.
        return ViewThatFits(in: .horizontal) {
            HStack(spacing: 14) { items }
            VStack(alignment: .leading, spacing: 6) { items }
        }
        .font(.caption)
        .foregroundStyle(Color(.secondaryLabel))
    }

    private func legendItem(_ text: String, color: Color, hollow: Bool = false, dashed: Bool = false) -> some View {
        HStack(spacing: 4) {
            Circle()
                .strokeBorder(color, style: StrokeStyle(lineWidth: hollow ? 2 : 0, dash: dashed ? [2, 1.5] : []))
                .background(Circle().fill(hollow ? Color.clear : color))
                .frame(width: 9, height: 9)
            Text(text)
        }
    }

    private var mapContent: MapContent {
        var content = MapContent()
        guard let details else { return content }
        content.dots = details.points.map { point in
            let coordinate = CLLocationCoordinate2D(latitude: point.latitude, longitude: point.longitude)
            let kind: MapContent.Dot.Kind
            if point.part != "EVENT" {
                kind = .context
            } else if !point.used {
                kind = .leftOut
            } else if !(point.reasons ?? []).isEmpty {
                kind = .decision
            } else {
                kind = .used
            }
            return MapContent.Dot(coordinate: coordinate, kind: kind)
        }
        if let centre = details.centre, let radius = details.radiusMeters {
            content.circle = MapContent.Circle(
                center: CLLocationCoordinate2D(
                    latitude: centre.latitude,
                    longitude: centre.longitude),
                radiusMeters: radius)
        }
        let event = details.points.filter { $0.part == "EVENT" }
            .map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
        if case .trip = entry.kind, event.count > 1 {
            let color = MapAppearance(preferences: AccountModel.shared.profile?.preferences).activePathColor
            content.highlight = [MapContent.Line(coordinates: event, color: color)]
        }
        // Frame the event itself (and the stay radius), not the context points before and after it.
        var focus = event
        if let circle = content.circle {
            let dLat = circle.radiusMeters / 111_195
            let dLon = dLat / max(0.1, cos(circle.center.latitude * .pi / 180))
            focus += [
                CLLocationCoordinate2D(latitude: circle.center.latitude + dLat, longitude: circle.center.longitude),
                CLLocationCoordinate2D(latitude: circle.center.latitude - dLat, longitude: circle.center.longitude),
                CLLocationCoordinate2D(latitude: circle.center.latitude, longitude: circle.center.longitude + dLon),
                CLLocationCoordinate2D(latitude: circle.center.latitude, longitude: circle.center.longitude - dLon)
            ]
        }
        content.focus = focus
        return content
    }

    private func load() async {
        guard let id = entry.serverId, let client = account.client else {
            failure = "This item has no GPS points to show."
            return
        }
        do {
            details = try await client.explanation(kind: entry.apiKind, id: id)
        } catch {
            account.handle(error)
            failure = "Could not load the GPS points: \(error.localizedDescription)"
        }
    }
}

/// Multi-line reasons with a small leading icon.
private struct ReasonLabelStyle: LabelStyle {
    func makeBody(configuration: Configuration) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            configuration.icon.foregroundStyle(.green).font(.footnote)
            configuration.title.font(.callout)
        }
    }
}
