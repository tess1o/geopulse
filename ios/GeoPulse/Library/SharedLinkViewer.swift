import CoreLocation
import CoreTransferable
import SwiftUI
import TrackerCore

struct SharedLinkEntryView: View {
    @State private var text = ""
    @State private var link: PublicSharedLink?
    @State private var invalid = false

    var body: some View {
        Form {
            Section {
                TextField("Shared link URL", text: $text)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .submitLabel(.go)
                    .onSubmit(open)
                PasteButton(payloadType: SharePasteItem.self) { values in
                    if let value = values.first { text = value.text }
                }
                Button("Open Link", action: open).disabled(text.isEmpty)
            } footer: {
                FieldProblem(text: invalid ? "Enter a GeoPulse live location or timeline link." : nil)
            }
        }
        .navigationTitle("Open Shared Link")
        .navigationDestination(item: $link) { SharedLinkViewer(link: $0) }
        .onChange(of: text) { _, _ in invalid = false }
        #if DEBUG
        .onAppear {
            if text.isEmpty, let url = UserDefaults.standard.string(forKey: "debugSharedLinkURL") {
                text = url
                open()
            }
        }
        #endif
    }

    private func open() {
        let url = URL(string: text.trimmingCharacters(in: .whitespacesAndNewlines))
        link = url.flatMap(PublicSharedLink.init)
        invalid = link == nil
    }
}

private struct SharePasteItem: Transferable {
    let text: String

    static var transferRepresentation: some TransferRepresentation {
        ProxyRepresentation(importing: { (url: URL) in Self(text: url.absoluteString) })
        ProxyRepresentation(importing: { (text: String) in Self(text: text) })
    }
}

struct SharedLinkViewer: View {
    let link: PublicSharedLink
    @Environment(\.scenePhase) private var scenePhase
    @State private var info: PublicSharedLinkInfo?
    @State private var access: PublicSharedLinkClient.Access?
    @State private var content: PublicSharedLinkContent?
    @State private var failure: String?
    @State private var password = ""
    @State private var loading = false
    @State private var detent: PanelDetent = .half
    @State private var selectedId: String?
    @State private var focusId = UUID()
    @State private var recenterId: UUID?
    @State private var updatedAt = Date.distantPast

    private var client: PublicSharedLinkClient { PublicSharedLinkClient(link: link) }
    private var asksForPassword: Bool { info?.hasPassword == true && access == nil }

    var body: some View {
        Group {
            if let info, let access, let content {
                viewer(info: info, access: access, content: content)
            } else if asksForPassword {
                if link.server.scheme?.lowercased() == "https" {
                    passwordForm
                } else {
                    ContentUnavailableView(
                        "HTTPS Required", systemImage: "lock",
                        description: Text("Open an HTTPS link to enter its password."))
                }
            } else {
                LoadingState(failure: failure, loaded: false, retry: { await load() }) { EmptyView() }
            }
        }
        .navigationTitle(info?.name ?? "Shared Link")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if content != nil {
                ToolbarItem(placement: .primaryAction) {
                    Button("Refresh", systemImage: "arrow.clockwise") { Task { await load(refreshInfo: true) } }
                        .disabled(loading)
                }
            }
        }
        .task { await load() }
        .task(id: scenePhase) {
            guard link.type == .liveLocation, scenePhase == .active else { return }
            while !Task.isCancelled {
                do { try await Task.sleep(for: .seconds(15)) } catch { return }
                if content != nil { await load(silent: true) }
            }
        }
        .task(id: info?.expiresAt) {
            guard let expiresAt = info?.expiresAt else { return }
            do { try await Task.sleep(for: .seconds(max(0, expiresAt.timeIntervalSinceNow))) } catch { return }
            clearExpired()
        }
    }

    @ViewBuilder
    private func viewer(
        info: PublicSharedLinkInfo, access: PublicSharedLinkClient.Access,
        content: PublicSharedLinkContent
    ) -> some View {
        let entries = TimelineDay(
            timeline: content.timeline ?? Timeline(), dayStart: info.startDate ?? .distantPast,
            dayEnd: info.endDate ?? .distantFuture
        ).entries
        if link.type == .timeline && link.variant == .full {
            GeometryReader { geometry in
                ZStack(alignment: .bottom) {
                    map(
                        info: info, content: content, entries: entries,
                        bottomInset: PanelDetent.height(detent, in: geometry.size.height)
                    )
                    .ignoresSafeArea(edges: .bottom)
                    .accessibilityHidden(detent == .full)
                    BottomPanel(detent: $detent, availableHeight: geometry.size.height) {
                        timelineHeader(info.sharedBy)
                    } content: {
                        SharedTimelineList(
                            info: info, entries: entries, client: client, access: access,
                            updatedAt: updatedAt, selectedId: selectedId, focusId: focusId, onSelect: select
                        )
                        .opacity(detent == .collapsed ? 0 : 1)
                        .accessibilityHidden(detent == .collapsed)
                    }
                }
            }
        } else if link.variant == .timeline {
            SharedTimelineList(info: info, entries: entries, client: client, access: access, updatedAt: updatedAt)
        } else {
            VStack(spacing: 0) {
                map(info: info, content: content, entries: entries)
                if link.variant == .full {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Shared by \(info.sharedBy)").font(.headline)
                        if let point = content.current {
                            Text("Location updated \(point.timestamp.formatted(.relative(presentation: .named)))")
                                .font(.subheadline).foregroundStyle(.secondary)
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding()
                }
            }
        }
    }

    private func timelineHeader(_ owner: String) -> some View {
        let collapsed = detent == .collapsed
        return HStack {
            VStack(alignment: .leading, spacing: 4) {
                Text("Timeline").font(.headline)
                Text("Shared by \(owner)").font(.subheadline).foregroundStyle(.secondary)
            }
            Spacer()
            Button {
                detent = collapsed ? .half : .collapsed
            } label: {
                Image(systemName: collapsed ? "chevron.up" : "chevron.down")
                    .font(.subheadline.weight(.semibold))
                    .frame(width: 44, height: 44)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel(collapsed ? "Expand Timeline" : "Collapse Timeline")
        }
    }

    private func select(_ id: String) {
        selectedId = id
        focusId = UUID()
        withAnimation { detent = .half }
    }

    private var passwordForm: some View {
        Form {
            Section {
                SecureField("Link Password", text: $password)
                    .submitLabel(.go)
                    .onSubmit(unlock)
                Button("Unlock Link", action: unlock).disabled(password.isEmpty || loading)
                if loading { ProgressView() }
            } header: {
                Text(link.server.host() ?? "Password Protected")
            } footer: {
                FieldProblem(text: failure)
            }
        }
    }

    private func unlock() {
        guard !password.isEmpty, !loading else { return }
        let entered = password
        password = ""
        Task { await load(password: entered) }
    }

    private func load(password: String? = nil, refreshInfo: Bool = false, silent: Bool = false) async {
        guard !loading else { return }
        loading = true
        defer { loading = false }
        do {
            let metadata: PublicSharedLinkInfo
            if let info, !refreshInfo {
                metadata = info
            } else {
                metadata = try await client.info()
                try Task.checkCancellation()
                if metadata.hasPassword && info?.hasPassword == false {
                    content = nil
                    access = nil
                }
                info = metadata
            }
            if let expiresAt = metadata.expiresAt, expiresAt <= .now {
                clearExpired()
                return
            }
            let granted: PublicSharedLinkClient.Access
            if let access, access.expiresAt > .now {
                granted = access
            } else {
                guard !metadata.hasPassword || password != nil else {
                    access = nil
                    content = nil
                    return
                }
                granted = try await client.unlock(password: password)
            }
            let updated = try await client.content(for: metadata, access: granted)
            try Task.checkCancellation()
            if let expiresAt = metadata.expiresAt, expiresAt <= .now {
                clearExpired()
                return
            }
            access = granted
            content = updated
            updatedAt = .now
            failure = nil
        } catch {
            guard !Task.isCancelled else { return }
            switch error {
            case APIError.http(404, _, _):
                clearExpired()
            case APIError.http(401, _, _), APIError.http(403, _, _):
                access = nil
                content = nil
                failure = error.localizedDescription
            default:
                if !silent || content == nil {
                    content = nil
                    failure = error.localizedDescription
                }
            }
        }
    }

    private func clearExpired() {
        info = nil
        access = nil
        content = nil
        password = ""
        failure = "This shared link could not be found or has expired."
    }

    @ViewBuilder
    private func map(
        info: PublicSharedLinkInfo, content: PublicSharedLinkContent, entries: [TimelineEntry],
        bottomInset: CGFloat = 0
    ) -> some View {
        let mapContent = makeMapContent(info: info, content: content, entries: entries)
        let showsPanel = bottomInset > 0
        let hidesControl = showsPanel && detent == .full
        if mapContent.focus.isEmpty {
            ContentUnavailableView("No Shared Location Yet", systemImage: "map")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .padding(.bottom, bottomInset)
        } else {
            GeoPulseMapView(
                style: mapStyle(info), content: mapContent, bottomInset: bottomInset,
                topControlsHeight: 54, recenterId: recenterId,
                onSelectStays: { ids in
                    guard showsPanel, let id = ids.first else { return }
                    select(selectedId.flatMap { ids.contains($0) ? $0 : nil } ?? id)
                }
            )
            .overlay(alignment: .topTrailing) {
                Button("Fit Shared Map", systemImage: "arrow.up.left.and.arrow.down.right") {
                    selectedId = nil
                    recenterId = UUID()
                }
                .labelStyle(.iconOnly)
                .frame(width: 44, height: 44)
                .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 10))
                .padding(10)
                .opacity(hidesControl ? 0 : 1)
                .allowsHitTesting(!hidesControl)
                .accessibilityHidden(hidesControl)
            }
        }
    }

    private func makeMapContent(
        info: PublicSharedLinkInfo, content: PublicSharedLinkContent,
        entries: [TimelineEntry]
    ) -> MapContent {
        let appearance = MapAppearance(preferences: info.mapAppearance)
        var map = MapContent()
        map.focusId = focusId
        map.lineStyle = MapContent.LineStyle(
            pathWidth: appearance.pathWidth, highlightWidth: appearance.highlightedPathWidth,
            outline: appearance.outlineEnabled)
        let path = content.path.map { $0.map(\.coordinate).filter(CLLocationCoordinate2DIsValid) }
        map.path = path.filter { $0.count >= 2 }.map {
            MapContent.Line(coordinates: $0, color: appearance.defaultPathColor)
        }
        let stays = entries.compactMap { entry -> MapContent.StayInput? in
            guard case let .stay(_, _, latitude, longitude) = entry.kind,
                let coordinate = coordinate(latitude, longitude)
            else { return nil }
            let placeKey = entry.favoriteId.map { "favorite:\($0)" } ?? entry.geocodingId.map { "geocoding:\($0)" }
            return MapContent.StayInput(
                id: entry.id, itemId: entry.itemId,
                number: link.variant == .full ? entry.stayNumber : nil,
                placeKey: placeKey, coordinate: coordinate)
        }
        map.stays = MapContent.markers(stays, selectedIds: Set([selectedId].compactMap { $0 }))
        if let pin = content.current?.coordinate, CLLocationCoordinate2DIsValid(pin) {
            let initials = info.sharedBy.split(separator: " ").prefix(2).compactMap(\.first).map(String.init).joined()
            map.people = [
                MapContent.Person(
                    id: link.id.uuidString, name: info.sharedBy, initials: initials,
                    color: appearance.defaultPathColor, coordinate: pin, selected: false, stale: false)
            ]
        }
        let people = map.people.map(\.coordinate)
        if link.type == .liveLocation, recenterId == nil, !people.isEmpty {
            map.focus = people
        } else {
            map.focus = path.flatMap { $0 } + stays.map(\.coordinate) + people
        }
        if let selected = entries.first(where: { $0.id == selectedId }) {
            switch selected.kind {
            case let .stay(_, _, latitude, longitude):
                if let pin = coordinate(latitude, longitude) {
                    map.focus = [pin]
                    map.focusCloseUp = 16
                }
            case let .trip(_, _, startLatitude, startLongitude, endLatitude, endLongitude):
                let trip = content.path.map { segment in
                    segment.filter { $0.timestamp >= selected.visibleStart && $0.timestamp <= selected.visibleEnd }
                        .map(\.coordinate).filter(CLLocationCoordinate2DIsValid)
                }
                map.highlight = trip.filter { $0.count >= 2 }.map {
                    MapContent.Line(coordinates: $0, color: appearance.activePathColor)
                }
                map.pathFaded = !map.highlight.isEmpty
                let points = trip.flatMap { $0 }
                let start = selected.startsBeforeDay ? points.first : coordinate(startLatitude, startLongitude)
                let end = selected.endsAfterDay ? points.last : coordinate(endLatitude, endLongitude)
                if let start, let end { map.tripEnds = MapContent.TripEnds(start: start, end: end) }
                let targets = points + [start, end].compactMap { $0 }
                if !targets.isEmpty { map.focus = targets }
            case .gap:
                break
            }
        }
        return map
    }

    private func coordinate(_ latitude: Double, _ longitude: Double) -> CLLocationCoordinate2D? {
        let coordinate = CLLocationCoordinate2D(latitude: latitude, longitude: longitude)
        return CLLocationCoordinate2DIsValid(coordinate) ? coordinate : nil
    }

    private func mapStyle(_ info: PublicSharedLinkInfo) -> MapStyle {
        if info.mapRenderMode == "RASTER" {
            let tile = info.customMapTileUrl.flatMap { mapURL($0) == nil ? nil : $0 } ?? MapStyle.defaultRasterTileURL
            return .json(MapStyle.rasterStyle(tileURL: tile, server: link.server))
        }
        return .url(info.customMapStyleUrl.flatMap(mapURL) ?? MapStyle.defaultStyleURL)
    }

    private func mapURL(_ text: String) -> URL? {
        guard let url = URL(string: text), ["http", "https"].contains(url.scheme?.lowercased() ?? ""),
            let host = url.host(), !host.isEmpty, url.user() == nil, url.password() == nil
        else { return nil }
        return url
    }
}

private struct SharedTimelineList: View {
    let info: PublicSharedLinkInfo
    let entries: [TimelineEntry]
    let client: PublicSharedLinkClient
    let access: PublicSharedLinkClient.Access
    let updatedAt: Date
    var selectedId: String?
    var focusId: UUID?
    var onSelect: ((String) -> Void)?
    @State private var notes: Result<[TimelineNote], Error>?
    @State private var photos: Result<[ImmichPhoto], Error>?

    var body: some View {
        ScrollViewReader { proxy in
            if onSelect != nil {
                list
                    .listStyle(.plain)
                    .scrollContentBackground(.hidden)
                    .onChange(of: focusId) {
                        if let selectedId { withAnimation { proxy.scrollTo(selectedId, anchor: .center) } }
                    }
            } else {
                list.listStyle(.insetGrouped)
            }
        }
        .task(id: updatedAt) {
            async let notes: Void = loadNotes()
            async let photos: Void = loadPhotos()
            _ = await (notes, photos)
        }
    }

    private var list: some View {
        let calendar = Calendar.current
        let days = Dictionary(grouping: entries) { calendar.startOfDay(for: $0.visibleStart) }
        return List {
            if entries.isEmpty {
                ContentUnavailableView("Nothing Recorded", systemImage: "calendar")
            }
            ForEach(days.keys.sorted(), id: \.self) { day in
                Section(day.formatted(date: .abbreviated, time: .omitted)) {
                    ForEach(days[day] ?? []) { entry in
                        Group {
                            if let onSelect, entry.apiKind != .dataGap {
                                Button {
                                    onSelect(entry.id)
                                } label: {
                                    TimelineRow(entry: entry, calendar: calendar)
                                }
                                .buttonStyle(.plain)
                                .accessibilityAddTraits(entry.id == selectedId ? .isSelected : [])
                                .accessibilityHint("Shows this activity on the map")
                            } else {
                                TimelineRow(entry: entry, calendar: calendar)
                            }
                        }
                        .listRowBackground(entry.id == selectedId ? Color.accentColor.opacity(0.15) : nil)
                        .id(entry.id)
                    }
                }
            }
            if info.showNotes == true {
                Section("Notes") {
                    switch notes {
                    case let .success(items):
                        if items.isEmpty { Text("No shared notes").foregroundStyle(.secondary) }
                        ForEach(items) { NoteRow(note: $0, calendar: calendar, contentLineLimit: nil) }
                    case .failure:
                        Button("Retry Loading Notes") { Task { await loadNotes() } }
                    case nil:
                        ProgressView("Loading Notes")
                    }
                }
            }
            if info.showPhotos == true {
                Section("Photos") {
                    switch photos {
                    case let .success(items):
                        if items.isEmpty { Text("No shared photos").foregroundStyle(.secondary) }
                        ForEach(items) { photo in
                            NavigationLink {
                                SharedPhotoImage(photo: photo, client: client, access: access, preview: true)
                                    .navigationTitle("Shared Photo")
                            } label: {
                                HStack(spacing: 12) {
                                    SharedPhotoImage(photo: photo, client: client, access: access, preview: false)
                                        .frame(width: 48, height: 48)
                                        .clipShape(RoundedRectangle(cornerRadius: 6))
                                        .accessibilityHidden(true)
                                    Text(Formatting.dayAndTime(photo.takenAt, in: calendar))
                                }
                            }
                        }
                    case .failure:
                        Button("Retry Loading Photos") { Task { await loadPhotos() } }
                    case nil:
                        ProgressView("Loading Photos")
                    }
                }
            }
        }
    }

    private func loadNotes() async {
        guard info.showNotes == true else { return }
        notes = nil
        do {
            let items = try await client.notes(access: access)
            if !Task.isCancelled { notes = .success(items) }
        } catch {
            if !Task.isCancelled { notes = .failure(error) }
        }
    }

    private func loadPhotos() async {
        guard info.showPhotos == true else { return }
        photos = nil
        do {
            let items = try await client.photos(access: access)
            if !Task.isCancelled { photos = .success(items) }
        } catch {
            if !Task.isCancelled { photos = .failure(error) }
        }
    }
}

private struct SharedPhotoImage: View {
    let photo: ImmichPhoto
    let client: PublicSharedLinkClient
    let access: PublicSharedLinkClient.Access
    let preview: Bool
    @State private var image: UIImage?
    @State private var failed = false

    var body: some View {
        Group {
            if let image {
                Image(uiImage: image).resizable().aspectRatio(contentMode: preview ? .fit : .fill)
                    .accessibilityLabel("Shared photo")
            } else if failed {
                Image(systemName: "photo").accessibilityLabel("Photo unavailable")
            } else {
                ProgressView()
            }
        }
        .task {
            do {
                let bytes = try await client.photoData(id: photo.id, preview: preview, access: access)
                image = UIImage(data: bytes)
                failed = image == nil
            } catch {
                if !Task.isCancelled { failed = true }
            }
        }
    }
}
