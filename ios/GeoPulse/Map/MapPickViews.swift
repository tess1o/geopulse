import SwiftUI
import TrackerCore

// Cards for things tapped on the map that are not timeline items: a favorite place, a recorded GPS point.

/// "British Museum" · "London, United Kingdom" · "2 visits · 3h 10m this day".
struct FavoriteHeader: View {
    let favorite: FavoritePlace
    let visits: Int
    let timeInRange: TimeInterval
    let singleDay: Bool
    var onClose: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "star.fill")
                .font(.subheadline.weight(.semibold))
                .foregroundStyle(.white)
                .frame(width: 34, height: 34)
                .background(Color(GeoPulseMapView.Coordinator.favoriteColor), in: Circle())
            VStack(alignment: .leading, spacing: 2) {
                Text(favorite.name).font(.title3.weight(.semibold)).lineLimit(2)
                Text(subtitle).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(2)
            }
            Spacer(minLength: 4)
            CloseButton(action: onClose)
        }
    }

    private var subtitle: String {
        let period = singleDay ? "this day" : "in these days"
        let stays =
            visits == 0
            ? "No visits \(period)"
            : "\(visits == 1 ? "1 visit" : "\(visits) visits") · \(Formatting.duration(timeInRange)) \(period)"
        let place = [favorite.city, favorite.country].compactMap { $0 }.joined(separator: ", ")
        return place.isEmpty ? stays : "\(place)\n\(stays)"
    }
}

/// The favorite's actions, and its visits in the shown days.
struct FavoriteDetailView: View {
    let favorite: FavoritePlace
    let visits: [TimelineEntry]
    let calendar: Calendar
    var onSelect: (String) -> Void
    var onEdit: () -> Void = {}
    var onDelete: () -> Void = {}
    @Environment(\.timelineNavigation) private var navigation

    var body: some View {
        PlaceVisitsView(visits: visits, calendar: calendar, onSelect: onSelect, header: AnyView(actions))
    }

    private var actions: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack(spacing: 10) {
                ActionButton(title: "Place", icon: "mappin.and.ellipse") {
                    navigation.open(.place(PlaceRef(kind: .favorite, id: favorite.id)))
                }
                ActionButton(title: "Maps", icon: "map") { openInMaps() }
                ActionButton(title: "Edit", icon: "pencil", action: onEdit)
                Menu {
                    Button("Delete Favorite", systemImage: "trash", role: .destructive, action: onDelete)
                } label: {
                    ActionLabel(title: "More", icon: "ellipsis.circle")
                }
                .buttonStyle(.bordered)
                .buttonBorderShape(.roundedRectangle(radius: 12))
            }
            if visits.isEmpty {
                Text(favorite.isArea ? "An area you saved as a favorite." : "A place you saved as a favorite.")
                    .font(.subheadline)
                    .foregroundStyle(Color(.secondaryLabel))
            }
        }
        .padding(.vertical, 6)
    }

    private func openInMaps() {
        var components = URLComponents(string: "maps://")!
        components.queryItems = [
            URLQueryItem(name: "q", value: favorite.name),
            URLQueryItem(name: "ll", value: "\(favorite.latitude),\(favorite.longitude)")
        ]
        if let url = components.url { UIApplication.shared.open(url) }
    }
}

/// "GPS point" · "Mon 16 Mar, 08:07:12".
struct GpsPointHeader: View {
    let point: RawGpsPoint
    let calendar: Calendar
    var onClose: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 12) {
            Image(systemName: "location.circle.fill")
                .font(.title2)
                .foregroundStyle(.white, Color(red: 0.11, green: 0.31, blue: 0.85))
                .frame(width: 34, height: 34)
            VStack(alignment: .leading, spacing: 2) {
                Text("GPS Point").font(.title3.weight(.semibold))
                Text(time).font(.subheadline).monospacedDigit().foregroundStyle(Color(.secondaryLabel))
            }
            Spacer(minLength: 4)
            CloseButton(action: onClose)
        }
    }

    private var time: String {
        "\(Formatting.day(point.timestamp, in: calendar)) at "
            + Formatting.preferences.time(point.timestamp, in: calendar.timeZone, seconds: true)
    }
}

/// What the tracker recorded at a point: accuracy, speed, altitude, battery, source.
struct GpsPointDetailView: View {
    let point: RawGpsPoint

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                LazyVGrid(columns: [GridItem(.adaptive(minimum: 150), spacing: 10)], spacing: 10) {
                    ForEach(tiles, id: \.title) { tile in
                        FactTile(title: tile.title, value: tile.value, icon: tile.icon)
                    }
                }
                Label(String(format: "%.6f, %.6f", point.latitude, point.longitude), systemImage: "mappin")
                    .font(.subheadline.monospacedDigit())
                    .foregroundStyle(Color(.secondaryLabel))
                    .textSelection(.enabled)
            }
            .padding(.horizontal)
            .padding(.vertical, 12)
        }
    }

    private var tiles: [(title: String, value: String, icon: String)] {
        var tiles: [(title: String, value: String, icon: String)] = []
        if let accuracy = point.accuracy {
            tiles.append(("Accuracy", "± " + Formatting.shortDistance(accuracy), "scope"))
        }
        if let velocity = point.velocity {
            tiles.append(("Speed", Formatting.speed(metersPerSecond: velocity / 3.6), "speedometer"))
        }
        if let altitude = point.altitude {
            tiles.append(("Altitude", Formatting.shortDistance(altitude), "mountain.2"))
        }
        if let battery = point.battery {
            tiles.append(("Battery", "\(Int(battery.rounded())) %", Self.batteryIcon(battery)))
        }
        if let source = point.sourceType {
            tiles.append(("Source", Self.sourceName(source), "antenna.radiowaves.left.and.right"))
        }
        return tiles
    }

    private static func batteryIcon(_ percent: Double) -> String {
        switch percent {
        case ..<13: return "battery.0percent"
        case ..<38: return "battery.25percent"
        case ..<63: return "battery.50percent"
        case ..<88: return "battery.75percent"
        default: return "battery.100percent"
        }
    }

    /// "MOBILE_APP" → "Mobile app".
    static func sourceName(_ source: String) -> String {
        switch source.uppercased() {
        case "OWNTRACKS": return "OwnTracks"
        case "OVERLAND": return "Overland"
        case "GPSLOGGER": return "GPSLogger"
        case "HOME_ASSISTANT": return "Home Assistant"
        case "DAWARICH": return "Dawarich"
        default:
            let words = source.lowercased().split(separator: "_").joined(separator: " ")
            return words.prefix(1).uppercased() + words.dropFirst()
        }
    }
}

/// The filled close button of the panel cards, with a 44 pt hit area.
struct CloseButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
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

extension FavoritePlace {
    var isArea: Bool { if case .area = shape { return true } else { return false } }
}
