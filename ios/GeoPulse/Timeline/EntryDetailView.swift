import SwiftUI
import TrackerCore

/// The selected stay, trip or gap, shown in the bottom panel in place of the list (like a place card in
/// Maps): a one-line summary and the actions first, details below. Actions mirror the web card menu.
struct EntryDetailView: View {
    let entry: TimelineEntry
    let calendar: Calendar
    var onExplain: () -> Void
    var onExportGPX: () -> Void
    /// Immich photos taken during the item.
    var photos: [ImmichPhoto] = []
    var onOpenPhoto: (Int) -> Void = { _ in }
    /// A car trip drawn by speed: what its colors mean.
    var speedColors: MapAppearance.SpeedBandColors?
    var notes: [TimelineNote] = []
    /// A trip's road matching, when the user has it on, and what the map draws ("matched", "raw", "both").
    var roadMatch: MapMatchedTrip?
    var routeMode = "matched"
    var onOpenNote: (TimelineNote) -> Void = { _ in }
    var onAddNote: () -> Void = {}
    /// Opens the item's corrections.
    var onEdit: () -> Void = {}
    /// A trip with a path to replay, and the player.
    var replay: TripReplay?
    var player: TripReplayPlayer?
    var onReplay: () -> Void = {}
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                summary
                // Right under the summary: visible over the map at half height.
                if let player { TripReplayBar(player: player, entryId: entry.id, calendar: calendar) }
                if let speedColors { SpeedLegend(colors: speedColors) }
                actions
                if !photos.isEmpty { PhotoStrip(photos: photos, onOpen: onOpenPhoto) }
                if !notes.isEmpty {
                    NotesSection(notes: notes, calendar: calendar, onOpen: onOpenNote, onAdd: onAddNote)
                }
                if entry.startsBeforeDay || entry.endsAfterDay { overnightNote }
                if case .trip = entry.kind, entry.originName != nil || entry.destinationName != nil { route }
                if case let .trip(movement, _, _, _, _, _) = entry.kind,
                    entry.movementEdited || entry.duration == 0 || movement.uppercased() == "UNKNOWN"
                {
                    TripFacts(entry: entry, movement: movement)
                }
                if entry.manualRoute {
                    Label("Route drawn by you", systemImage: "scribble.variable")
                        .font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                } else if let roadMatch {
                    RoadMatchLabel(match: roadMatch, mode: routeMode)
                }
                if entry.editCount > 0 {
                    Button(action: onEdit) {
                        Label(
                            entry.editCount == 1 ? "Changed by you · 1 change" : "Changed by you · \(entry.editCount) changes",
                            systemImage: "pencil.circle"
                        )
                        .font(.subheadline)
                    }
                }
                details
                reasons
            }
            .padding(.horizontal)
            .padding(.vertical, 12)
        }
    }

    /// "Wed 18 Mar · 9:28 AM – 11:38 AM · 2h 10m", plus the distance of a trip.
    private var summary: some View {
        var parts = [
            Formatting.day(entry.visibleStart, in: calendar),
            "\(Formatting.time(entry.visibleStart, in: calendar, zone: entry.startZone)) – "
                + "\(Formatting.time(entry.visibleEnd, in: calendar, zone: entry.endZone))",
            Formatting.duration(entry.visibleDuration)
        ]
        if case let .trip(_, distance, _, _, _, _) = entry.kind { parts.append(Formatting.distance(distance)) }
        return Text(parts.joined(separator: " · "))
            .font(.headline)
            .monospacedDigit()
            .foregroundStyle(Color(.label))
    }

    // MARK: - Actions

    private var actions: some View {
        HStack(spacing: 10) {
            ActionButton(title: "Why?", icon: "questionmark.circle", action: onExplain)
                .disabled(entry.serverId == nil)
            if entry.isStay, let place = PlaceRef(favoriteId: entry.favoriteId, geocodingId: entry.geocodingId) {
                ActionButton(title: "Place", icon: "mappin.and.ellipse") { navigation.open(.place(place)) }
            }
            if entry.isStay {
                ActionButton(title: "Maps", icon: "map") { TimelineActions.openInMaps(entry) }
            }
            if let replay, let player {
                ActionButton(title: "Replay", icon: "play.circle") {
                    player.start(replay, entryId: entry.id)
                    onReplay()
                }
            }
            Menu {
                Button("Add Note", systemImage: "square.and.pencil", action: onAddNote)
                if entry.apiKind != .dataGap {
                    Button("Export as GPX", systemImage: "square.and.arrow.up", action: onExportGPX)
                        .disabled(entry.serverId == nil)
                }
                if let city = entry.city {
                    Button("About \(city)", systemImage: "building.2") { navigation.open(.city(city)) }
                }
                if let country = entry.country {
                    Button("About \(country)", systemImage: "globe") { navigation.open(.country(country)) }
                }
                // An ongoing gap can't be filled as a whole (the web hides it too).
                if entry.apiKind != .dataGap || entry.canFill {
                    Button(entry.apiKind == .dataGap ? "Fill In…" : "Edit…", systemImage: "pencil", action: onEdit)
                }
            } label: {
                ActionLabel(title: "More", icon: "ellipsis.circle")
            }
            .buttonStyle(.bordered)
            .buttonBorderShape(.roundedRectangle(radius: 12))
        }
    }

    // MARK: - Details

    private var overnightNote: some View {
        VStack(alignment: .leading, spacing: 4) {
            if entry.startsBeforeDay {
                Label("Started \(Formatting.dayAndTime(entry.start, in: calendar))", systemImage: "moon.fill")
            }
            if entry.endsAfterDay {
                Label("Ended \(Formatting.dayAndTime(entry.end, in: calendar))", systemImage: "sunrise.fill")
            }
            Label("Total \(Formatting.duration(entry.duration))", systemImage: "sum")
        }
        .font(.subheadline)
        .foregroundStyle(Color(.secondaryLabel))
    }

    private var route: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let origin = entry.originName {
                Label {
                    Text(origin)
                } icon: {
                    Image(systemName: "circle").foregroundStyle(.blue)
                }
            }
            if let destination = entry.destinationName {
                Label {
                    Text(destination)
                } icon: {
                    Image(systemName: "mappin.circle.fill").foregroundStyle(.red)
                }
            }
        }
        .font(.subheadline)
    }

    @ViewBuilder
    private var details: some View {
        let tiles = detailTiles
        if !tiles.isEmpty {
            LazyVGrid(columns: [GridItem(.adaptive(minimum: 150), spacing: 10)], spacing: 10) {
                ForEach(tiles, id: \.title) { tile in
                    FactTile(title: tile.title, value: tile.value, icon: tile.icon, multicolor: tile.multicolor)
                }
            }
        }
    }

    private var detailTiles: [(title: String, value: String, icon: String, multicolor: Bool)] {
        var tiles: [(title: String, value: String, icon: String, multicolor: Bool)] = []
        if case let .trip(_, distance, _, _, _, _) = entry.kind, entry.duration > 0 {
            tiles.append(("Average speed", Formatting.speed(metersPerSecond: distance / entry.duration), "speedometer", false))
        }
        if let weather = entry.weather {
            let icon = Formatting.weatherIcon(weather.weatherCode)
            tiles.append(
                (
                    Formatting.weatherName(weather.weatherCode),
                    weather.averageTemperature.map(Formatting.temperature) ?? "–", icon, icon.contains("sun")
                ))
            if weather.precipitationTotal > 0 {
                tiles.append(("Precipitation", String(format: "%.1f mm", weather.precipitationTotal), "drop", false))
            }
            if let wind = weather.maxWindSpeed {
                tiles.append(("Wind", Formatting.speed(metersPerSecond: wind / 3.6), "wind", false))
            }
        }
        return tiles
    }

    @ViewBuilder
    private var reasons: some View {
        let lines = ExplanationText.lines(
            entry.explanation, duration: Formatting.duration, distance: Formatting.distance,
            speed: { Formatting.speed(kmh: $0) })
        if !lines.isEmpty {
            VStack(alignment: .leading, spacing: 8) {
                Text("How it was decided").font(.headline)
                ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Image(systemName: "checkmark.circle.fill").font(.footnote).foregroundStyle(.green)
                        Text(line).font(.callout)
                    }
                }
                Button("Show the GPS points", action: onExplain)
                    .font(.callout)
                    .disabled(entry.serverId == nil)
            }
        }
    }
}

/// The panel header while an item is selected: what it is, previous/next, close.
struct EntryDetailHeader: View {
    let entry: TimelineEntry
    let canGoBack: Bool
    let canGoForward: Bool
    /// The place this visit was opened from ("‹ Home"); nil when opened from the list or the map.
    var backTitle: String?
    var onBack: () -> Void = {}
    var onStep: (Int) -> Void
    var onClose: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if let backTitle {
                Button(action: onBack) {
                    Label(backTitle, systemImage: "chevron.left").font(.subheadline.weight(.semibold))
                }
                .buttonStyle(.plain)
                .foregroundStyle(Color.accentColor)
                .accessibilityLabel("Back to \(backTitle)")
            }
            header
        }
    }

    private var header: some View {
        HStack(alignment: .top, spacing: 12) {
            EntryBadge(entry: entry)
            VStack(alignment: .leading, spacing: 2) {
                Text(entry.title).font(.title3.weight(.semibold)).lineLimit(2).minimumScaleFactor(0.85)
                if let subtitle = entry.subtitle {
                    Text(subtitle).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                }
            }
            Spacer(minLength: 4)
            HStack(spacing: 0) {
                CircleButton(icon: "chevron.up", label: "Previous item", prominent: false) { onStep(-1) }
                    .disabled(!canGoBack)
                CircleButton(icon: "chevron.down", label: "Next item", prominent: false) { onStep(1) }
                    .disabled(!canGoForward)
                CircleButton(icon: "xmark", label: "Close", prominent: true, action: onClose)
            }
        }
    }
}

// MARK: - Building blocks

struct EntryBadge: View {
    let entry: TimelineEntry

    var body: some View {
        switch entry.kind {
        case .stay:
            StayBadge(number: entry.stayNumber, size: 34)
        case let .trip(movement, _, _, _, _, _):
            Image(systemName: Formatting.movementIcon(movement))
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.orange)
                .frame(width: 34, height: 34)
                .background(Color.orange.opacity(0.15), in: Circle())
        case .gap:
            Image(systemName: entry.gapIcon)
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.secondary)
                .frame(width: 34, height: 34)
                .background(Color.secondary.opacity(0.15), in: Circle())
        }
    }
}

struct FactTile: View {
    let title: String
    let value: String
    let icon: String
    var multicolor = false

    var body: some View {
        HStack(spacing: 10) {
            Image(systemName: icon)
                .symbolRenderingMode(multicolor ? .multicolor : .monochrome)
                .font(.title3)
                .foregroundStyle(multicolor ? Color.primary : Color.accentColor)
                .frame(width: 26)
            VStack(alignment: .leading, spacing: 1) {
                // Plain gray, not the hierarchical style: over the panel's material that renders too faint.
                Text(title).font(.caption).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                Text(value).font(.body.weight(.semibold)).monospacedDigit().lineLimit(1).minimumScaleFactor(0.75)
            }
            Spacer(minLength: 0)
        }
        .padding(10)
        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12))
    }
}

struct ActionLabel: View {
    let title: String
    let icon: String

    var body: some View {
        VStack(spacing: 4) {
            Image(systemName: icon).font(.title3)
            Text(title).font(.caption.weight(.medium)).lineLimit(1).minimumScaleFactor(0.8)
        }
        .frame(maxWidth: .infinity, minHeight: 52)
    }
}

/// A round icon button with a 44 pt hit area; the close button is filled so it reads as the main way out.
private struct CircleButton: View {
    let icon: String
    let label: String
    let prominent: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.footnote.weight(.bold))
                .foregroundStyle(prominent ? Color(.label) : Color(.secondaryLabel))
                .frame(width: 30, height: 30)
                .background(prominent ? Color(.systemGray4) : Color(.systemGray6), in: Circle())
                .frame(width: 44, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(label)
    }
}

extension TimelineEntry {
    var title: String {
        switch kind {
        case let .stay(name, _, _, _): return name
        case let .trip(movement, _, _, _, _, _):
            return destinationName.map { "\(Formatting.movementLabel(movement)) to \($0)" } ?? Formatting.movementLabel(movement)
        case let .gap(ongoing): return likelyPlaceName ?? (ongoing ? "No data since" : "No data")
        }
    }

    var subtitle: String? {
        switch kind {
        case let .stay(_, place, _, _): return place
        case let .trip(_, distance, _, _, _, _):
            return "\(Formatting.distance(distance)) · \(Formatting.duration(duration))"
        case .gap: return likelyStaySubtitle ?? "GeoPulse has no points for this time"
        }
    }

    /// "Likely still here · last seen 2h 10m ago" for the ongoing gap after a stay.
    var likelyStaySubtitle: String? {
        guard likelyPlaceName != nil else { return nil }
        return "Likely still here · last seen \(Formatting.duration(max(0, Date().timeIntervalSince(start)))) ago"
    }

    var gapIcon: String { likelyPlaceName == nil ? "questionmark" : "mappin.and.ellipse" }
}

/// "● under 10 km/h  ● 10–25  ● over 25": the colors of a car trip on the map.
private struct SpeedLegend: View {
    let colors: MapAppearance.SpeedBandColors

    var body: some View {
        HStack(spacing: 14) {
            item(colors.slow, "Under \(Formatting.speed(metersPerSecond: 10 / 3.6))")
            item(
                colors.medium,
                "\(Formatting.speed(metersPerSecond: 10 / 3.6).split(separator: " ").first ?? "")–\(Formatting.speed(metersPerSecond: 25 / 3.6))"
            )
            item(colors.fast, "Over \(Formatting.speed(metersPerSecond: 25 / 3.6))")
        }
        .font(.caption)
        .foregroundStyle(Color(.secondaryLabel))
        .accessibilityElement(children: .combine)
        .accessibilityLabel("Map colors by speed")
    }

    private func item(_ hex: String, _ label: String) -> some View {
        HStack(spacing: 5) {
            Capsule().fill(Color(hex: hex)).frame(width: 14, height: 5)
            Text(label).lineLimit(1).monospacedDigit()
        }
    }
}

extension Color {
    /// "#rrggbb".
    init(hex: String) {
        let value = Int(hex.dropFirst(), radix: 16) ?? 0
        self.init(
            red: Double((value >> 16) & 0xff) / 255, green: Double((value >> 8) & 0xff) / 255,
            blue: Double(value & 0xff) / 255)
    }
}

extension TimelineEntry {
    /// Car trips are drawn by speed on the map.
    var isCarTrip: Bool {
        if case let .trip(movement, _, _, _, _, _) = kind { return movement.uppercased() == "CAR" }
        return false
    }
}

/// What road matching did with a trip: on roads, still working, or kept on the GPS line (and why).
private struct RoadMatchLabel: View {
    let match: MapMatchedTrip
    let mode: String

    var body: some View {
        Group {
            if match.isMatched {
                Label(
                    mode == "raw"
                        ? "Matched to roads; the map shows the recorded GPS line"
                        : mode == "both"
                            ? "Matched to roads; the dashed gray line is the recorded GPS"
                            : "Drawn along the roads",
                    systemImage: "road.lanes")
            } else if match.isPending {
                Label("Matching to roads…", systemImage: "hourglass")
            } else if match.status == "FAILED" || match.status == "SKIPPED" {
                Label {
                    // The server's reason is written for admins ("Valhalla matched only…"): say it plainly.
                    Text("Shown as recorded: GeoPulse couldn't match this trip to roads.")
                } icon: {
                    Image(systemName: "point.topleft.down.to.point.bottomright.curvepath")
                }
            }
        }
        .font(.subheadline)
        .foregroundStyle(Color(.secondaryLabel))
    }
}

/// How a trip was traveled when the user set it, and why a trip looks the way it does (like the web's trip
/// card hints).
private struct TripFacts: View {
    let entry: TimelineEntry
    let movement: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if entry.movementEdited {
                Label("\(Formatting.movementLabel(movement)), set by you", systemImage: Formatting.movementIcon(movement))
            }
            if entry.duration == 0 {
                Label(
                    "No points were recorded for this trip, so its route and time are unknown.",
                    systemImage: "info.circle")
            } else if movement.uppercased() == "UNKNOWN" {
                Label(
                    "GeoPulse couldn't tell how you traveled. Edit the trip in GeoPulse to set it.",
                    systemImage: "questionmark.circle")
            }
        }
        .font(.subheadline)
        .foregroundStyle(Color(.secondaryLabel))
    }
}

/// A stay's badge in the list and its card: its number on a single day, a pin across days (where numbers
/// through the whole range mean little), in its day's color with Day Colors on. Matches its map marker.
struct StayBadge: View {
    let number: Int?
    var size: CGFloat = 32
    @Environment(\.stayNumbersShown) private var numbersShown
    @Environment(\.stayBadgeTint) private var tint

    var body: some View {
        Group {
            if numbersShown, let number {
                Text("\(number)").font(.subheadline.weight(.bold))
            } else {
                Image(systemName: "mappin").font(.subheadline.weight(.bold))
            }
        }
        .foregroundStyle(.white)
        .frame(width: size, height: size)
        .background(tint ?? Color.blue, in: Circle())
        .accessibilityLabel(numbersShown && number != nil ? "Stay \(number!)" : "Stay")
    }
}

private struct StayNumbersShownKey: EnvironmentKey { static let defaultValue = true }
private struct StayBadgeTintKey: EnvironmentKey { static let defaultValue: Color? = nil }

extension EnvironmentValues {
    /// Stays show their numbers (a single day) or pins (several days).
    var stayNumbersShown: Bool {
        get { self[StayNumbersShownKey.self] }
        set { self[StayNumbersShownKey.self] = newValue }
    }

    /// The day color of the stays below, with Day Colors on.
    var stayBadgeTint: Color? {
        get { self[StayBadgeTintKey.self] }
        set { self[StayBadgeTintKey.self] = newValue }
    }
}
