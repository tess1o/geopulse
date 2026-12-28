import SwiftUI

/// The timeline map's layers (the web toolbar's toggles). Kept between launches.
struct MapLayers: Codable, Equatable {
    var path = true
    var stays = true
    var favorites = false
    var rawPoints = false
    var photos = false
    var notes = false
    /// How trips snapped to roads are drawn: "matched" (the roads), "raw" (the GPS line) or "both".
    var route = "matched"
    /// Heatmap of where you stayed ("stays") or moved ("trips"); nil is off.
    var heatmap: String?
    /// Buildings in 3D (vector styles); nil follows the profile.
    var buildings3D: Bool?
    var weather = false
    /// One color per day for a range; nil follows the profile's path color mode.
    var dayColors: Bool?

    init(
        path: Bool = true, stays: Bool = true, favorites: Bool = false, rawPoints: Bool = false, photos: Bool = false,
        notes: Bool = false, dayColors: Bool? = nil
    ) {
        self.notes = notes
        self.path = path
        self.stays = stays
        self.favorites = favorites
        self.rawPoints = rawPoints
        self.photos = photos
        self.dayColors = dayColors
    }

    /// Saved layers from an older version lack the newer keys: those take their defaults.
    init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        path = try container.decodeIfPresent(Bool.self, forKey: .path) ?? true
        stays = try container.decodeIfPresent(Bool.self, forKey: .stays) ?? true
        favorites = try container.decodeIfPresent(Bool.self, forKey: .favorites) ?? false
        rawPoints = try container.decodeIfPresent(Bool.self, forKey: .rawPoints) ?? false
        photos = try container.decodeIfPresent(Bool.self, forKey: .photos) ?? false
        dayColors = try container.decodeIfPresent(Bool.self, forKey: .dayColors)
        notes = try container.decodeIfPresent(Bool.self, forKey: .notes) ?? false
        route = try container.decodeIfPresent(String.self, forKey: .route) ?? "matched"
        heatmap = try container.decodeIfPresent(String.self, forKey: .heatmap)
        buildings3D = try container.decodeIfPresent(Bool.self, forKey: .buildings3D)
        weather = try container.decodeIfPresent(Bool.self, forKey: .weather) ?? false
    }

    private static let key = "timeline.mapLayers"

    static func load() -> MapLayers {
        guard let data = UserDefaults.standard.data(forKey: key),
            let layers = try? JSONDecoder().decode(MapLayers.self, from: data)
        else { return MapLayers() }
        return layers
    }

    func save() {
        if let data = try? JSONEncoder().encode(self) { UserDefaults.standard.set(data, forKey: Self.key) }
    }
}

/// Following the user's location on the map, like the Maps location button.
enum LocateMode: Equatable {
    case off, follow, heading

    /// Off → follow → heading → follow. Panning the map turns it off.
    var next: LocateMode { self == .follow ? .heading : .follow }

    var icon: String {
        switch self {
        case .off: return "location"
        case .follow: return "location.fill"
        case .heading: return "location.north.line.fill"
        }
    }
}

/// Floating buttons at the top right of the timeline map, grouped like the Maps controls: layers,
/// your location, and "show all" (the whole day, or the selected item).
struct MapControls: View {
    @Binding var layers: MapLayers
    @Binding var locate: LocateMode
    /// A layer's data is loading.
    var loading = false
    /// Immich is set up: the photos layer is offered.
    var photosAvailable = false
    /// Several days are shown: "Day Colors" is offered; `dayColorsOn` is what applies now.
    var multiDay = false
    var dayColorsOn = false
    /// Some trips are snapped to roads: the route choice is offered.
    var routeAvailable = false
    /// A vector style: 3D buildings are offered; `buildingsOn` is what applies now.
    var buildingsAvailable = false
    var buildingsOn = false
    /// What "show all" frames: "Show Whole Day", "Show Selection"…
    var showAllLabel = "Show All"
    var onShowAll: () -> Void

    static let buttonSize: CGFloat = 44
    static let height = buttonSize * 3 + 2

    var body: some View {
        VStack(spacing: 0) {
            Menu {
                Section("Show on Map") {
                    Toggle(isOn: $layers.path) { Label("Path", systemImage: "point.topleft.down.to.point.bottomright.curvepath") }
                    if multiDay {
                        Toggle(isOn: Binding(get: { dayColorsOn }, set: { layers.dayColors = $0 })) {
                            Label("Day Colors", systemImage: "paintpalette")
                        }
                        .disabled(!layers.path)
                    }
                    Toggle(isOn: $layers.stays) { Label("Stays", systemImage: "mappin.and.ellipse") }
                    Toggle(isOn: $layers.favorites) { Label("Favorites", systemImage: "star") }
                    if photosAvailable {
                        Toggle(isOn: $layers.photos) { Label("Photos", systemImage: "photo.on.rectangle") }
                    }
                    Toggle(isOn: $layers.notes) { Label("Notes", systemImage: "note.text") }
                    Toggle(isOn: $layers.weather) { Label("Weather", systemImage: "cloud.sun") }
                    Toggle(isOn: $layers.rawPoints) { Label("GPS Points", systemImage: "circle.dotted") }
                }
                Section {
                    Picker(selection: $layers.heatmap) {
                        Text("Off").tag(String?.none)
                        Label("Where I Stayed", systemImage: "flame").tag(String?.some("stays"))
                        Label("Where I Moved", systemImage: "point.topleft.down.to.point.bottomright.curvepath").tag(String?.some("trips"))
                    } label: {
                        Label("Heatmap", systemImage: "flame")
                    }
                    .pickerStyle(.menu)
                    if buildingsAvailable {
                        Toggle(isOn: Binding(get: { buildingsOn }, set: { layers.buildings3D = $0 })) {
                            Label("3D Buildings", systemImage: "building.2")
                        }
                    }
                }
                if routeAvailable {
                    Picker(selection: $layers.route) {
                        Label("Roads", systemImage: "road.lanes").tag("matched")
                        Label("GPS", systemImage: "point.topleft.down.to.point.bottomright.curvepath").tag("raw")
                        Label("Both", systemImage: "square.on.square").tag("both")
                    } label: {
                        Label("Trip Routes", systemImage: "road.lanes")
                    }
                    .pickerStyle(.menu)
                }
            } label: {
                ZStack {
                    Image(systemName: "square.3.layers.3d")
                        .opacity(loading ? 0 : 1)
                    if loading { ProgressView().controlSize(.small) }
                }
                .modifier(ControlButtonStyle())
            }
            .menuActionDismissBehavior(.disabled)
            .accessibilityLabel("Map layers")

            Divider().frame(width: 28)

            Button {
                locate = locate.next
            } label: {
                Image(systemName: locate.icon)
                    .foregroundStyle(locate == .off ? Color.primary : Color.accentColor)
                    .contentTransition(.symbolEffect(.replace))
                    .modifier(ControlButtonStyle())
            }
            .accessibilityLabel(locate == .heading ? "Your location, with heading" : "Your location")
            .accessibilityValue(locate == .off ? "Off" : "On")

            Divider().frame(width: 28)

            Button(action: onShowAll) {
                Image(systemName: "viewfinder")
                    .modifier(ControlButtonStyle())
            }
            .accessibilityLabel(showAllLabel)
        }
        .buttonStyle(.plain)
        .modifier(ControlGroupBackground())
    }
}

struct ControlButtonStyle: ViewModifier {
    func body(content: Content) -> some View {
        content
            .font(.system(size: 17, weight: .medium))
            .foregroundStyle(Color.primary)
            .frame(width: MapControls.buttonSize, height: MapControls.buttonSize)
            .contentShape(Rectangle())
    }
}

/// Liquid Glass on iOS 26, a material card before.
struct ControlGroupBackground: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 26, *) {
            content.glassEffect(.regular.interactive(), in: .rect(cornerRadius: 14))
        } else {
            content
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 14))
                .shadow(color: .black.opacity(0.15), radius: 6, y: 2)
        }
    }
}

/// A small note over the map, e.g. that not every GPS point of a long range is shown.
struct MapNote: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.caption.weight(.medium))
            .padding(.horizontal, 10)
            .padding(.vertical, 6)
            .background(.regularMaterial, in: Capsule())
    }
}
