import CoreLocation
import SwiftUI
import TrackerCore

// The Friends tab, like the web's FriendsPage.vue on a phone: a map of where friends who share their live location
// are now (refreshed every 15 seconds while it is on screen, with their recent trails), a card per friend, and
// pages for what each side shares, invitations and a friend's shared timeline.

/// A page pushed in the Friends tab.
enum FriendsRoute: Hashable {
    /// What you and they share, and removing them.
    case friend(String)
    case invitations
    /// Their timeline, when they share it.
    case timeline(String)
}

@MainActor
final class FriendsModel: ObservableObject {
    /// Marker colors, in friend order (the web's friend palette is the same idea: one color per person).
    static let palette = ["#3b82f6", "#e91e63", "#10b981", "#f59e0b", "#8b5cf6", "#06b6d4", "#ef4444", "#84cc16"]
    static let pollInterval: Duration = .seconds(15)

    @Published private(set) var friends: [Friend] = []
    /// What you share with each friend.
    @Published private(set) var sharing: [String: FriendSharing] = [:]
    @Published private(set) var received: [FriendInvitation] = []
    @Published private(set) var sent: [FriendInvitation] = []
    @Published private(set) var trails: [String: [PathPoint]] = [:]
    @Published private(set) var loaded = false
    @Published private(set) var error: String?
    @Published private(set) var updatedAt: Date?
    /// The user's own position, for distances: the phone's last fix, else their last point on the server.
    @Published private(set) var me: CLLocation?
    /// `me` is the phone's own recent fix (the blue dot), not a point from the server.
    private(set) var meOnPhone = false
    @Published var selectedId: String?
    @Published var showTrails: Bool {
        didSet {
            UserDefaults.standard.set(showTrails, forKey: "friendsShowTrails")
            if showTrails { Task { await loadTrails() } }
        }
    }
    @Published var trailRange: FriendTrailRange {
        didSet {
            UserDefaults.standard.set(trailRange.rawValue, forKey: "friendsTrailRange")
            Task { await loadTrails() }
        }
    }
    /// The account everything here belongs to.
    private var identity: String?
    private var trailRequest = 0

    init() {
        showTrails = UserDefaults.standard.object(forKey: "friendsShowTrails") as? Bool ?? true
        trailRange = UserDefaults.standard.string(forKey: "friendsTrailRange").flatMap(FriendTrailRange.init) ?? .hour
    }

    var calendar: Calendar { Formatting.calendar }

    /// Friends who share their live location and have a point, by name.
    var onMap: [Friend] {
        friends.filter { $0.position != nil }.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }
    /// Everyone else, by name.
    var others: [Friend] {
        friends.filter { $0.position == nil }.sorted { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
    }
    var pendingReceived: [FriendInvitation] { received.filter(\.isPending) }
    var selected: Friend? { selectedId.flatMap { id in friends.first { $0.id == id } } }

    func friend(_ id: String) -> Friend? { friends.first { $0.id == id } }

    /// A color per friend that stays while the friends stay the same.
    func color(of id: String) -> String {
        let ids = friends.map(\.id).sorted()
        return Self.palette[(ids.firstIndex(of: id) ?? 0) % Self.palette.count]
    }

    func distance(to friend: Friend) -> Double? {
        guard let me, let position = friend.position else { return nil }
        return me.distance(from: CLLocation(latitude: position.latitude, longitude: position.longitude))
    }

    /// Everything: friends, what you share, invitations, trails. Keeps what was shown when a reload fails.
    /// The account a request was made for is still the signed-in one.
    private func current(_ identity: String?) -> Bool { identity != nil && identity == AccountModel.shared.identity }

    func load() async {
        // The account and its client before anything is awaited: a sign-in meanwhile makes the answers stale.
        let identity = AccountModel.shared.identity
        guard let client = AccountModel.shared.client, AccountModel.shared.isSignedIn, identity != nil else { return }
        if identity != self.identity {
            reset()
            self.identity = identity
        }
        if AccountModel.shared.profile == nil { await AccountModel.shared.loadProfile() }
        guard current(identity) else { return }
        do {
            async let friends = client.friends()
            async let sharing = client.friendSharing()
            async let received = client.receivedInvitations()
            async let sent = client.sentInvitations()
            let (loadedFriends, loadedSharing, loadedReceived, loadedSent) = try await (friends, sharing, received, sent)
            guard current(identity) else { return }
            self.friends = loadedFriends
            self.sharing = Dictionary(loadedSharing.map { ($0.friendId.lowercased(), $0) }, uniquingKeysWith: { $1 })
            self.received = loadedReceived
            self.sent = loadedSent
            updatedAt = Date()
            loaded = true
            error = nil
            if let selectedId, !loadedFriends.contains(where: { $0.id == selectedId }) { self.selectedId = nil }
        } catch {
            guard current(identity) else { return }
            AccountModel.shared.handle(error)
            self.error = error.localizedDescription
        }
        await updateMe(client, identity: identity)
        await loadTrails(client, identity: identity)
    }

    /// The live part only (friends' positions and trails), for the 15-second refresh.
    func refreshLive() async {
        let identity = AccountModel.shared.identity
        guard let client = AccountModel.shared.client, AccountModel.shared.isSignedIn, loaded, identity == self.identity else { return }
        do {
            let loadedFriends = try await client.friends()
            guard current(identity) else { return }
            friends = loadedFriends
            updatedAt = Date()
            error = nil
        } catch {
            AccountModel.shared.handle(error)
        }
        await updateMe(client, identity: identity)
        await loadTrails(client, identity: identity)
    }

    private func updateMe(_ client: GeoPulseClient, identity: String?) async {
        if let fix = TrackerController.shared.lastFix, Date().timeIntervalSince(fix.timestamp) < 3_600 {
            me = CLLocation(latitude: fix.latitude, longitude: fix.longitude)
            meOnPhone = true
        } else if let point = try? await client.latestPoint(), current(identity) {
            me = CLLocation(latitude: point.coordinates.lat, longitude: point.coordinates.lng)
            meOnPhone = false
        }
    }

    private func loadTrails() async {
        guard let client = AccountModel.shared.client else { return }
        await loadTrails(client, identity: AccountModel.shared.identity)
    }

    private func loadTrails(_ client: GeoPulseClient, identity: String?) async {
        guard showTrails, current(identity), friends.contains(where: { $0.friendSharesLiveLocation }) else {
            trails = [:]
            return
        }
        trailRequest += 1
        let request = trailRequest
        let range = trailRange
        let calendar = calendar
        let now = Date()
        guard let loaded = try? await client.friendTrails(minutes: range.minutes(now: now, calendar: calendar)),
            request == trailRequest, current(identity)
        else { return }
        trails = Dictionary(
            loaded.map { ($0.friendId.lowercased(), range.keep($0.points, now: now, calendar: calendar)) },
            uniquingKeysWith: { $1 })
    }

    func reset() {
        trailRequest += 1
        friends = []
        sharing = [:]
        received = []
        sent = []
        trails = [:]
        loaded = false
        error = nil
        selectedId = nil
        me = nil
        meOnPhone = false
    }

    // MARK: Changes

    func setShareLiveLocation(_ on: Bool, with friendId: String) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let identity = AccountModel.shared.identity
        let updated = try await client.shareLiveLocation(with: friendId, on)
        if current(identity) { sharing[friendId.lowercased()] = updated }
    }

    func setShareTimeline(_ on: Bool, with friendId: String) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let identity = AccountModel.shared.identity
        let updated = try await client.shareTimeline(with: friendId, on)
        if current(identity) { sharing[friendId.lowercased()] = updated }
    }

    func remove(_ friendId: String) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let identity = AccountModel.shared.identity
        try await client.removeFriend(friendId)
        guard current(identity) else { return }
        friends.removeAll { $0.id == friendId }
        if selectedId == friendId { selectedId = nil }
        await load()
    }

    func invite(_ email: String) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        let identity = AccountModel.shared.identity
        let invitation = try await client.sendInvitation(to: email)
        guard current(identity) else { return }
        sent.insert(invitation, at: 0)
        await load()
    }

    func accept(_ invitation: FriendInvitation) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        _ = try await client.acceptInvitation(invitation.id)
        await load()
    }

    func decline(_ invitation: FriendInvitation) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        _ = try await client.declineInvitation(invitation.id)
        await load()
    }

    func cancel(_ invitation: FriendInvitation) async throws {
        guard let client = AccountModel.shared.client else { throw APIError.signedOut }
        _ = try await client.cancelInvitation(invitation.id)
        await load()
    }

    // MARK: Map

    func mapContent(focusId: UUID) -> MapContent {
        var content = MapContent()
        content.focusId = focusId
        content.clusterStays = false
        content.refitWhenPanelMoves = false
        let now = Date()
        content.people = onMap.compactMap { friend in
            guard let position = friend.position else { return nil }
            return MapContent.Person(
                id: friend.id, name: friend.name.components(separatedBy: " ").first ?? friend.name,
                initials: friend.initials, color: color(of: friend.id),
                coordinate: CLLocationCoordinate2D(latitude: position.latitude, longitude: position.longitude),
                selected: friend.id == selectedId, stale: friend.freshness(now: now) == .offline)
        }
        if showTrails {
            content.path = onMap.compactMap { friend in
                let points = trails[friend.id.lowercased()] ?? []
                guard points.count >= 2 else { return nil }
                return MapContent.Line(
                    coordinates: points.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) },
                    color: color(of: friend.id))
            }
            content.lineStyle = MapContent.LineStyle(pathWidth: 4, highlightWidth: 6, outline: true)
        }
        if let selected, let position = selected.position {
            content.focus = [CLLocationCoordinate2D(latitude: position.latitude, longitude: position.longitude)]
        } else {
            // With the phone's position (its blue dot) when there is one; a point on the server isn't drawn.
            content.focus = content.people.map(\.coordinate) + (meOnPhone ? me.map { [$0.coordinate] } ?? [] : [])
        }
        return content
    }
}

struct FriendsScreen: View {
    @EnvironmentObject private var account: AccountModel
    @StateObject private var model = FriendsModel()
    @State private var detent: PanelDetent = .half
    @State private var locate = LocateMode.off
    @State private var recenterId = UUID()
    @State private var focusId = UUID()
    @State private var routes: [FriendsRoute] = []
    @State private var inviting = false
    @State private var signingIn = false
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        NavigationStack(path: $routes) {
            Group {
                if !account.isSignedIn {
                    ContentUnavailableView {
                        Label("Sign in to see your friends", systemImage: "person.2")
                    } description: {
                        Text("Friends who share their location with you show on a map here.")
                    } actions: {
                        Button("Sign In") { signingIn = true }.buttonStyle(.borderedProminent)
                    }
                } else {
                    map
                }
            }
            .navigationTitle("Friends")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button {
                        routes.append(.invitations)
                    } label: {
                        Label("Invitations", systemImage: model.pendingReceived.isEmpty ? "envelope" : "envelope.badge")
                    }
                    .accessibilityValue(model.pendingReceived.isEmpty ? "" : "\(model.pendingReceived.count) new")
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Button("Invite a Friend", systemImage: "person.badge.plus") { inviting = true }
                }
            }
            .navigationDestination(for: FriendsRoute.self) { route in
                switch route {
                case let .friend(id): FriendSharingView(friendId: id, model: model, routes: $routes)
                case .invitations: InvitationsView(model: model, inviting: $inviting)
                case let .timeline(id): FriendTimelineView(friendId: id, model: model)
                }
            }
            .sheet(isPresented: $inviting) { InviteSheet(model: model) }
            .sheet(isPresented: $signingIn) { SignInFlow() }
        }
        .environment(\.locale, Formatting.locale)
        // Loads when the tab is shown and every 15 seconds while it is (and the app is active).
        .task(id: "\(account.identity ?? "")|\(scenePhase == .active)") {
            guard scenePhase == .active else { return }
            await model.load()
            // Frame everyone once their positions are known.
            focusId = UUID()
            applyDebugArguments()
            while !Task.isCancelled {
                try? await Task.sleep(for: FriendsModel.pollInterval)
                guard !Task.isCancelled else { break }
                await model.refreshLive()
            }
        }
        .onChange(of: account.identity) { _, _ in
            routes = []
            model.reset()
        }
    }

    private var map: some View {
        GeometryReader { geometry in
            ZStack(alignment: .bottom) {
                GeoPulseMapView(
                    style: MapStyle(profile: account.profile, server: AppConfig.serverURL),
                    content: model.mapContent(focusId: focusId),
                    layers: MapLayers(),
                    bottomInset: PanelDetent.height(detent, in: geometry.size.height),
                    topControlsHeight: MapControls.buttonSize * 3 + 12,
                    locate: $locate,
                    recenterId: recenterId,
                    onSelectPerson: { select($0) },
                    showsUserLocation: true
                )
                .ignoresSafeArea(edges: .bottom)
                .overlay(alignment: .topTrailing) {
                    FriendsMapControls(
                        model: model, locate: $locate,
                        onShowAll: {
                            model.selectedId = nil
                            focusId = UUID()
                            recenterId = UUID()
                        }
                    )
                    .padding(.top, 10)
                    .padding(.trailing, 10)
                    .opacity(detent == .full ? 0 : 1)
                    .allowsHitTesting(detent != .full)
                }
                BottomPanel(detent: $detent, availableHeight: geometry.size.height) {
                    panelHeader
                } content: {
                    panelContent
                }
            }
        }
    }

    /// Shows a friend's card and their position; closing the card leaves the map where it is.
    private func select(_ id: String?) {
        model.selectedId = id
        guard id != nil else { return }
        focusId = UUID()
        if detent != .half { detent = .half }
    }

    @ViewBuilder private var panelHeader: some View {
        if let friend = model.selected {
            HStack(spacing: 12) {
                FriendAvatar(friend: friend, color: model.color(of: friend.id), size: 44)
                VStack(alignment: .leading, spacing: 2) {
                    Text(friend.name).font(.title3.weight(.semibold)).lineLimit(1)
                    if let email = friend.email, email != friend.name {
                        Text(email).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
                    }
                }
                Spacer(minLength: 4)
                CloseButton { select(nil) }
            }
        } else {
            HStack(alignment: .firstTextBaseline) {
                VStack(alignment: .leading, spacing: 2) {
                    Text(
                        model.onMap.isEmpty
                            ? "Friends" : model.onMap.count == 1 ? "1 Friend on the Map" : "\(model.onMap.count) Friends on the Map"
                    )
                    .font(.headline)
                    TimelineView(.periodic(from: .now, by: 30)) { context in
                        Text(statusLine(now: context.date)).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                    }
                }
                Spacer()
            }
        }
    }

    private func statusLine(now: Date) -> String {
        if let error = model.error { return "Couldn't update: \(error)" }
        guard let updated = model.updatedAt else { return "Loading…" }
        let friends = model.friends.count == 1 ? "1 friend" : "\(model.friends.count) friends"
        return "\(friends) · updated \(Friend.ago(updated, now: now).lowercasedFirst)"
    }

    @ViewBuilder private var panelContent: some View {
        if let friend = model.selected {
            ScrollView {
                FriendCard(friend: friend, model: model, routes: $routes)
                    .padding(.horizontal)
                    .padding(.vertical, 12)
            }
        } else if !model.loaded {
            if let error = model.error {
                ContentUnavailableView {
                    Label("Couldn't load your friends", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                } actions: {
                    Button("Try Again") { Task { await model.load() } }
                }
            } else {
                ProgressView().frame(maxWidth: .infinity).padding(.top, 30)
            }
        } else if model.friends.isEmpty {
            ScrollView {
                VStack(spacing: 14) {
                    if !model.pendingReceived.isEmpty { invitationsBanner }
                    ContentUnavailableView {
                        Label("No friends yet", systemImage: "person.2")
                    } description: {
                        Text("Invite someone who uses this GeoPulse server. Once they accept, you each choose what to share.")
                    } actions: {
                        Button("Invite a Friend") { inviting = true }.buttonStyle(.borderedProminent)
                    }
                }
                .padding()
            }
        } else {
            friendList
        }
    }

    private var invitationsBanner: some View {
        Button {
            routes.append(.invitations)
        } label: {
            HStack(spacing: 12) {
                Image(systemName: "envelope.badge.fill").font(.title3).foregroundStyle(Color.accentColor)
                Text(model.pendingReceived.count == 1 ? "1 friend invitation" : "\(model.pendingReceived.count) friend invitations")
                    .font(.body.weight(.medium))
                Spacer()
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
            }
            .padding(12)
            .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12))
        }
        .buttonStyle(.plain)
    }

    private var friendList: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                if !model.pendingReceived.isEmpty { invitationsBanner.padding(.bottom, 12) }
                if !model.onMap.isEmpty {
                    sectionTitle("On the Map")
                    ForEach(model.onMap) { friend in
                        Button {
                            select(friend.id)
                        } label: {
                            FriendRow(friend: friend, model: model)
                        }
                        .buttonStyle(.plain)
                        Divider().padding(.leading, 56)
                    }
                }
                if !model.others.isEmpty {
                    sectionTitle("Not Sharing Their Location").padding(.top, model.onMap.isEmpty ? 0 : 14)
                    ForEach(model.others) { friend in
                        Button {
                            routes.append(.friend(friend.id))
                        } label: {
                            FriendRow(friend: friend, model: model)
                        }
                        .buttonStyle(.plain)
                        Divider().padding(.leading, 56)
                    }
                }
            }
            .padding(.horizontal)
            .padding(.vertical, 10)
        }
    }

    private func sectionTitle(_ text: String) -> some View {
        Text(text.uppercased()).font(.footnote.weight(.semibold)).foregroundStyle(Color(.secondaryLabel)).padding(.bottom, 4)
    }

    /// Screenshots (debug builds): `-debugFriend 0` selects the first friend on the map,
    /// `-debugFriendsPage invitations|sharing:0|timeline:0`, `-debugInvite YES`.
    private func applyDebugArguments() {
        #if DEBUG
        let defaults = UserDefaults.standard
        if let index = Int(defaults.string(forKey: "debugFriend") ?? ""), model.onMap.indices.contains(index) {
            select(model.onMap[index].id)
        }
        if let page = defaults.string(forKey: "debugFriendsPage") {
            let parts = page.split(separator: ":").map(String.init)
            let all = model.onMap + model.others
            switch parts.first {
            case "invitations": routes = [.invitations]
            case "sharing": if let index = Int(parts.last ?? ""), all.indices.contains(index) { routes = [.friend(all[index].id)] }
            case "timeline": if let index = Int(parts.last ?? ""), all.indices.contains(index) { routes = [.timeline(all[index].id)] }
            default: break
            }
        }
        if defaults.string(forKey: "debugInvite") == "YES" { inviting = true }
        if let panel = defaults.string(forKey: "debugPanel") {
            detent = panel == "full" ? .full : panel == "collapsed" ? .collapsed : .half
        }
        #endif
    }
}

/// Locate, trails and "show everyone", grouped like the Timeline's map buttons.
private struct FriendsMapControls: View {
    @ObservedObject var model: FriendsModel
    @Binding var locate: LocateMode
    var onShowAll: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            Menu {
                Toggle(isOn: $model.showTrails) { Label("Show Trails", systemImage: "point.topleft.down.to.point.bottomright.curvepath") }
                Picker(selection: $model.trailRange) {
                    ForEach(FriendTrailRange.allCases, id: \.self) { range in Text(range.title).tag(range) }
                } label: {
                    Label("Trail Length", systemImage: "clock")
                }
                .pickerStyle(.menu)
                .disabled(!model.showTrails)
            } label: {
                Image(
                    systemName: model.showTrails
                        ? "point.topleft.down.to.point.bottomright.curvepath.fill"
                        : "point.topleft.down.to.point.bottomright.curvepath"
                )
                .modifier(ControlButtonStyle())
            }
            .menuActionDismissBehavior(.disabled)
            .accessibilityLabel("Trails")
            .accessibilityValue(model.showTrails ? model.trailRange.title : "Off")

            Divider().frame(width: 28)

            Button {
                locate = locate.next
            } label: {
                Image(systemName: locate.icon)
                    .foregroundStyle(locate == .off ? Color.primary : Color.accentColor)
                    .modifier(ControlButtonStyle())
            }
            .accessibilityLabel("Your location")

            Divider().frame(width: 28)

            Button(action: onShowAll) {
                Image(systemName: "viewfinder").modifier(ControlButtonStyle())
            }
            .accessibilityLabel("Show everyone")
        }
        .buttonStyle(.plain)
        .modifier(ControlGroupBackground())
    }
}

/// The friend's avatar from GeoPulse, or their initials in their color.
struct FriendAvatar: View {
    let name: String
    let initials: String
    let avatarURL: URL?
    let color: String
    var size: CGFloat = 40

    init(friend: Friend, color: String, size: CGFloat = 40) {
        name = friend.name
        initials = friend.initials
        avatarURL = AppConfig.serverURL.flatMap(friend.avatarURL(on:))
        self.color = color
        self.size = size
    }

    init(name: String, avatar: String?, color: String, size: CGFloat = 40) {
        self.name = name
        initials = Friend.initials(of: name)
        avatarURL = AppConfig.serverURL.flatMap { Friend(friendId: "", avatar: avatar).avatarURL(on: $0) }
        self.color = color
        self.size = size
    }

    var body: some View {
        ZStack {
            Circle().fill(Color(hex: color))
            Text(initials).font(.system(size: size * 0.38, weight: .bold)).foregroundStyle(.white)
            if let avatarURL {
                AsyncImage(url: avatarURL) { phase in
                    if let image = phase.image { image.resizable().scaledToFill() }
                }
            }
        }
        .frame(width: size, height: size)
        .clipShape(Circle())
        .overlay(Circle().stroke(Color(hex: color), lineWidth: 2))
        .accessibilityHidden(true)
    }
}

/// A friend in the panel's list: name, where they are, when they were seen, how far away.
private struct FriendRow: View {
    let friend: Friend
    @ObservedObject var model: FriendsModel

    var body: some View {
        HStack(spacing: 12) {
            FriendAvatar(friend: friend, color: model.color(of: friend.id))
            VStack(alignment: .leading, spacing: 2) {
                HStack(alignment: .firstTextBaseline) {
                    Text(friend.name).font(.body.weight(.semibold)).lineLimit(1)
                    Spacer(minLength: 6)
                    if let distance = model.distance(to: friend) {
                        Text(Formatting.distance(distance)).font(.subheadline).monospacedDigit().foregroundStyle(Color(.secondaryLabel))
                    }
                }
                Text(detail).font(.subheadline).foregroundStyle(Color(.secondaryLabel)).lineLimit(1)
            }
            Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(Color(.tertiaryLabel))
        }
        .padding(.vertical, 9)
        .contentShape(Rectangle())
        .accessibilityElement(children: .combine)
    }

    private var detail: String {
        if friend.position != nil {
            let seen = friend.lastSeen.map { Friend.ago($0) } ?? ""
            return [friend.place, seen].compactMap { $0?.isEmpty == false ? $0 : nil }.joined(separator: " · ")
        }
        if friend.friendSharesTimeline { return "Shares their timeline" }
        return friend.friendSharesLiveLocation ? "No location yet" : "Doesn't share with you"
    }
}

/// A friend on the map: where and when they were last seen, battery, distance, and what to do next.
private struct FriendCard: View {
    let friend: Friend
    @ObservedObject var model: FriendsModel
    @Binding var routes: [FriendsRoute]

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            if let place = friend.place {
                Label(place, systemImage: "mappin.and.ellipse").font(.body.weight(.medium)).lineLimit(2)
            }
            if let activity { Text(activity).font(.subheadline).foregroundStyle(Color(.secondaryLabel)) }
            HStack(spacing: 10) {
                ActionButton(title: "Maps", icon: "map") { openInMaps(directions: false) }
                ActionButton(title: "Directions", icon: "arrow.triangle.turn.up.right.diamond") { openInMaps(directions: true) }
                if friend.friendSharesTimeline {
                    ActionButton(title: "Timeline", icon: "calendar.day.timeline.left") { routes.append(.timeline(friend.id)) }
                }
                ActionButton(title: "Sharing", icon: "person.crop.circle.badge.checkmark") { routes.append(.friend(friend.id)) }
            }
            TimelineView(.periodic(from: .now, by: 30)) { context in
                LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                    ForEach(facts(now: context.date), id: \.title) { fact in
                        FactTile(title: fact.title, value: fact.value, icon: fact.icon, multicolor: fact.multicolor)
                    }
                }
            }
        }
    }

    private struct Fact {
        var title: String
        var value: String
        var icon: String
        var multicolor = false
    }

    private func facts(now: Date) -> [Fact] {
        var facts: [Fact] = []
        if let seen = friend.lastSeen {
            facts.append(Fact(title: "Last Seen", value: Friend.ago(seen, now: now), icon: freshnessIcon(now: now)))
        }
        if let distance = model.distance(to: friend) {
            facts.append(Fact(title: "From You", value: Formatting.distance(distance), icon: "location"))
        }
        if let battery = friend.lastBattery {
            facts.append(Fact(title: "Battery", value: "\(Int(battery.rounded()))%", icon: batteryIcon(battery), multicolor: battery <= 20))
        }
        if let accuracy = friend.lastAccuracy {
            facts.append(Fact(title: "Accuracy", value: "±" + Formatting.distance(accuracy), icon: "scope"))
        }
        return facts
    }

    private func freshnessIcon(now: Date) -> String {
        switch friend.freshness(now: now) {
        case .online: return "dot.radiowaves.left.and.right"
        case .recent: return "clock"
        default: return "clock.badge.exclamationmark"
        }
    }

    private func batteryIcon(_ percent: Double) -> String {
        switch percent {
        case ..<13: return "battery.0percent"
        case ..<38: return "battery.25percent"
        case ..<63: return "battery.50percent"
        case ..<88: return "battery.75percent"
        default: return "battery.100percent"
        }
    }

    /// "Staying here for 2h 10m" / "Moving for 12m", from their timeline.
    private var activity: String? {
        guard let type = friend.latestActivityType?.uppercased(), let seconds = friend.latestActivityDurationSeconds, seconds > 0 else {
            return nil
        }
        switch type {
        case "STAY": return "At this place for \(Formatting.duration(seconds))"
        case "TRIP": return "Moving for \(Formatting.duration(seconds))"
        default: return nil
        }
    }

    private func openInMaps(directions: Bool) {
        guard let position = friend.position else { return }
        var components = URLComponents(string: "maps://")!
        let point = "\(position.latitude),\(position.longitude)"
        components.queryItems =
            directions
            ? [URLQueryItem(name: "daddr", value: point)]
            : [URLQueryItem(name: "q", value: friend.name), URLQueryItem(name: "ll", value: point)]
        if let url = components.url { UIApplication.shared.open(url) }
    }
}
