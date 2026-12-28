import CoreLocation
import SwiftUI
import TrackerCore

// Pages of the Friends tab: what you and a friend share, invitations, inviting someone, and a friend's timeline.

// MARK: - Sharing

/// What a friend shares with you and what you share with them (the web's friend card), and removing them.
struct FriendSharingView: View {
    let friendId: String
    @ObservedObject var model: FriendsModel
    @Binding var routes: [FriendsRoute]
    @State private var saving: String?
    @State private var failure: String?
    @State private var confirmingRemove = false

    var body: some View {
        Group {
            if let friend = model.friend(friendId) {
                form(friend)
            } else if model.loaded {
                ContentUnavailableView("No longer friends", systemImage: "person.crop.circle.badge.xmark")
            } else {
                ProgressView()
            }
        }
        .navigationTitle(model.friend(friendId)?.name ?? "Friend")
        .navigationBarTitleDisplayMode(.inline)
        .alert("Couldn't change it", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(failure ?? "")
        }
    }

    private func form(_ friend: Friend) -> some View {
        let shared = model.sharing[friendId.lowercased()]
        return Form {
            Section {
                HStack(spacing: 14) {
                    FriendAvatar(friend: friend, color: model.color(of: friend.id), size: 56)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(friend.name).font(.title3.weight(.semibold))
                        if let email = friend.email, email != friend.name {
                            Text(email).font(.subheadline).foregroundStyle(Color(.secondaryLabel))
                        }
                    }
                }
                .padding(.vertical, 4)
            }

            Section {
                status("Live location", on: friend.friendSharesLiveLocation)
                status("Timeline", on: friend.friendSharesTimeline)
                if friend.friendSharesTimeline {
                    Button {
                        routes.append(.timeline(friend.id))
                    } label: {
                        Label(
                            "Open \(friend.name.components(separatedBy: " ").first ?? friend.name)'s Timeline",
                            systemImage: "calendar.day.timeline.left")
                    }
                }
            } header: {
                Text("Shares with You")
            } footer: {
                Text("Only they can change what they share.")
            }

            Section {
                toggle("Live location", key: "live", isOn: shared?.shareLiveLocation ?? false) { on in
                    try await model.setShareLiveLocation(on, with: friend.id)
                }
                toggle("Timeline", key: "timeline", isOn: shared?.shareTimeline ?? false) { on in
                    try await model.setShareTimeline(on, with: friend.id)
                }
            } header: {
                Text("You Share")
            } footer: {
                Text(
                    "Live location shows them where you are now and your recent trail. Timeline lets them see your stays "
                        + "and trips for any day.")
            }

            Section {
                Button("Remove Friend", role: .destructive) { confirmingRemove = true }
            }
            .confirmationDialog("Remove \(friend.name)?", isPresented: $confirmingRemove, titleVisibility: .visible) {
                Button("Remove Friend", role: .destructive) {
                    Task {
                        do {
                            try await model.remove(friend.id)
                            routes.removeAll()
                        } catch {
                            AccountModel.shared.handle(error)
                            failure = FriendErrorText.message(error)
                        }
                    }
                }
            } message: {
                Text("You stop seeing each other's location and timeline. To be friends again, one of you sends a new invitation.")
            }
        }
    }

    private func status(_ title: String, on: Bool) -> some View {
        LabeledContent(title) {
            Label(on ? "Shared" : "Not shared", systemImage: on ? "checkmark.circle.fill" : "minus.circle")
                .foregroundStyle(on ? Color.green : Color(.secondaryLabel))
        }
    }

    private func toggle(_ title: String, key: String, isOn: Bool, change: @escaping (Bool) async throws -> Void) -> some View {
        Toggle(
            isOn: Binding(
                get: { isOn },
                set: { on in
                    saving = key
                    Task {
                        do { try await change(on) } catch {
                            AccountModel.shared.handle(error)
                            failure = FriendErrorText.message(error)
                        }
                        saving = nil
                    }
                })
        ) {
            HStack {
                Text(title)
                if saving == key { ProgressView().controlSize(.small) }
            }
        }
        .disabled(saving != nil)
    }
}

// MARK: - Invitations

/// Received invitations (accept, decline), sent ones (cancel), and inviting someone.
struct InvitationsView: View {
    @ObservedObject var model: FriendsModel
    @Binding var inviting: Bool
    @State private var busy: Int64?
    @State private var failure: String?

    var body: some View {
        List {
            Section {
                Button {
                    inviting = true
                } label: {
                    Label("Invite a Friend", systemImage: "person.badge.plus")
                }
            }
            Section("Received") {
                if model.pendingReceived.isEmpty {
                    Text("No invitations waiting.").foregroundStyle(Color(.secondaryLabel))
                }
                ForEach(model.pendingReceived) { invitation in
                    VStack(alignment: .leading, spacing: 10) {
                        HStack(spacing: 12) {
                            FriendAvatar(name: invitation.senderName ?? "?", avatar: nil, color: FriendsModel.palette[0], size: 36)
                            Text(invitation.senderName ?? "Someone").font(.body.weight(.semibold))
                            Spacer()
                            if busy == invitation.id { ProgressView() }
                        }
                        HStack(spacing: 10) {
                            Button("Accept") { act(invitation) { try await model.accept($0) } }
                                .buttonStyle(.borderedProminent)
                            Button("Decline") { act(invitation) { try await model.decline($0) } }
                                .buttonStyle(.bordered)
                        }
                        .disabled(busy != nil)
                    }
                    .padding(.vertical, 4)
                }
            }
            Section {
                if model.sent.isEmpty {
                    Text("You haven't invited anyone.").foregroundStyle(Color(.secondaryLabel))
                }
                ForEach(model.sent) { invitation in
                    HStack {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(invitation.receiverName ?? "Someone").font(.body.weight(.medium))
                            Text(statusText(invitation)).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                        }
                        Spacer()
                        if busy == invitation.id {
                            ProgressView()
                        } else if invitation.isPending {
                            Button("Cancel", role: .destructive) { act(invitation) { try await model.cancel($0) } }
                                .buttonStyle(.borderless)
                                .disabled(busy != nil)
                        }
                    }
                }
            } header: {
                Text("Sent")
            } footer: {
                Text("Once someone accepts, you're friends. Neither of you shares anything until you turn it on.")
            }
        }
        .navigationTitle("Invitations")
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await model.load() }
        .alert("Couldn't do it", isPresented: Binding(get: { failure != nil }, set: { if !$0 { failure = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(failure ?? "")
        }
    }

    private func statusText(_ invitation: FriendInvitation) -> String {
        switch (invitation.invitationStatus ?? "PENDING").uppercased() {
        case "PENDING": return "Waiting for an answer"
        case "ACCEPTED": return "Accepted"
        case "REJECTED": return "Declined"
        case "CANCELLED": return "Cancelled"
        default: return invitation.invitationStatus?.capitalized ?? ""
        }
    }

    private func act(_ invitation: FriendInvitation, _ action: @escaping (FriendInvitation) async throws -> Void) {
        busy = invitation.id
        Task {
            do { try await action(invitation) } catch {
                AccountModel.shared.handle(error)
                failure = FriendErrorText.message(error)
            }
            busy = nil
        }
    }
}

/// Invite someone on this server by email, with suggestions as you type (like the web's invite dialog).
struct InviteSheet: View {
    @ObservedObject var model: FriendsModel
    @Environment(\.dismiss) private var dismiss
    @State private var email = ""
    @State private var candidates: [InviteCandidate] = []
    @State private var sending = false
    @State private var failure: String?
    @FocusState private var focused: Bool

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Email", text: $email)
                        .keyboardType(.emailAddress)
                        .textContentType(.emailAddress)
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                        .focused($focused)
                        .submitLabel(.send)
                        .onSubmit(send)
                } footer: {
                    Text(failure ?? "They need an account on this GeoPulse server. Type part of a name or email to find them.")
                        .foregroundStyle(failure == nil ? Color(.secondaryLabel) : Color.red)
                }
                if !candidates.isEmpty {
                    Section("People on This Server") {
                        ForEach(candidates) { candidate in
                            Button {
                                email = candidate.email
                                candidates = []
                            } label: {
                                HStack(spacing: 12) {
                                    FriendAvatar(
                                        name: candidate.fullName ?? candidate.email, avatar: candidate.avatar,
                                        color: FriendsModel.palette[4], size: 34)
                                    let name = candidate.fullName?.trimmingCharacters(in: .whitespaces) ?? ""
                                    VStack(alignment: .leading, spacing: 1) {
                                        Text(name.isEmpty ? candidate.email : name).foregroundStyle(Color(.label))
                                        if !name.isEmpty, name != candidate.email {
                                            Text(candidate.email).font(.footnote).foregroundStyle(Color(.secondaryLabel))
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
            .navigationTitle("Invite a Friend")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Cancel") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if sending {
                        ProgressView()
                    } else {
                        Button("Send", action: send).disabled(!isEmail)
                    }
                }
            }
            .task(id: email) {
                failure = nil
                let query = email.trimmingCharacters(in: .whitespaces)
                guard query.count >= 2, !candidates.contains(where: { $0.email == query }) else {
                    if query.count < 2 { candidates = [] }
                    return
                }
                // Typing pauses before asking.
                try? await Task.sleep(for: .milliseconds(300))
                guard !Task.isCancelled, let client = AccountModel.shared.client else { return }
                let found = (try? await client.inviteCandidates(query)) ?? []
                guard !Task.isCancelled else { return }
                candidates = found.filter { $0.email != query }
            }
            .onAppear {
                focused = true
                #if DEBUG
                // Screenshots: `-debugInviteQuery ios` types into the field.
                if let query = UserDefaults.standard.string(forKey: "debugInviteQuery") { email = query }
                #endif
            }
        }
        .presentationDetents([.medium, .large])
    }

    private var isEmail: Bool {
        email.trimmingCharacters(in: .whitespaces).range(of: "^[^@\\s]+@[^@\\s]+\\.[^@\\s]+$", options: .regularExpression) != nil
    }

    private func send() {
        guard isEmail, !sending else { return }
        sending = true
        Task {
            do {
                try await model.invite(email.trimmingCharacters(in: .whitespaces))
                dismiss()
            } catch {
                AccountModel.shared.handle(error)
                failure = FriendErrorText.message(error)
            }
            sending = false
        }
    }
}

// MARK: - A friend's timeline

/// A friend's shared timeline, a day at a time: their path and stays on a map, and the day's rows.
struct FriendTimelineView: View {
    let friendId: String
    @ObservedObject var model: FriendsModel
    @State private var day = Formatting.calendar.startOfDay(for: Date())
    @State private var shared: SharedTimeline?
    @State private var timelineDay: TimelineDay?
    @State private var loadedKey: String?
    @State private var failure: String?
    @State private var selectedId: String?
    @State private var focusId = UUID()
    @State private var pickingDay = false

    private var calendar: Calendar { Formatting.calendar }
    private var friend: Friend? { model.friend(friendId) }
    private var key: String { "\(friendId)|\(day.timeIntervalSince1970)" }
    private var isToday: Bool { calendar.isDate(day, inSameDayAs: Date()) }

    var body: some View {
        VStack(spacing: 0) {
            GeoPulseMapView(
                style: MapStyle(profile: AccountModel.shared.profile, server: AppConfig.serverURL),
                content: mapContent, layers: MapLayers(),
                onSelectStays: { ids in select(ids.first) }
            )
            .frame(maxHeight: .infinity)
            .overlay(alignment: .top) {
                if loadedKey != key, failure == nil {
                    ProgressView().padding(8).background(.regularMaterial, in: Capsule()).padding(.top, 8)
                }
            }
            dayBar
            Divider()
            list.frame(maxHeight: .infinity)
        }
        .navigationTitle(friend.map { "\($0.name.components(separatedBy: " ").first ?? $0.name)'s Timeline" } ?? "Timeline")
        .navigationBarTitleDisplayMode(.inline)
        .sheet(isPresented: $pickingDay) {
            NavigationStack {
                DatePicker(
                    "Day",
                    selection: Binding(
                        get: { day },
                        set: {
                            day = calendar.startOfDay(for: $0)
                            pickingDay = false
                        }),
                    in: ...Date(), displayedComponents: .date
                )
                .datePickerStyle(.graphical)
                .padding()
                .navigationTitle("Choose a Day")
                .navigationBarTitleDisplayMode(.inline)
                .toolbar { ToolbarItem(placement: .cancellationAction) { Button("Cancel") { pickingDay = false } } }
            }
            .environment(\.locale, Formatting.locale)
            .environment(\.timeZone, calendar.timeZone)
            .presentationDetents([.medium])
        }
        .task(id: key) { await load() }
        // They stopped sharing, or aren't friends any more: what they shared goes.
        .onChange(of: sharesTimeline) { _, shares in
            if !shares {
                clear()
                failure = notShared
            } else {
                Task { await load() }
            }
        }
    }

    /// The previous and next day around the day's name, which opens a calendar.
    private var dayBar: some View {
        HStack {
            Button {
                shift(-1)
            } label: {
                Image(systemName: "chevron.left").font(.body.weight(.semibold)).frame(width: 44, height: 40)
            }
            .accessibilityLabel("Previous day")
            Spacer()
            Button {
                pickingDay = true
            } label: {
                HStack(spacing: 6) {
                    Image(systemName: "calendar").foregroundStyle(Color.accentColor)
                    Text(isToday ? "Today" : Formatting.day(day, in: calendar)).foregroundStyle(Color(.label))
                    Image(systemName: "chevron.down").font(.caption.weight(.bold)).foregroundStyle(Color(.secondaryLabel))
                }
                .font(.headline)
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(Color(.tertiarySystemFill), in: Capsule())
            }
            .accessibilityLabel("Choose a day, \(isToday ? "today" : Formatting.day(day, in: calendar))")
            Spacer()
            Button {
                shift(1)
            } label: {
                Image(systemName: "chevron.right").font(.body.weight(.semibold)).frame(width: 44, height: 40)
            }
            .disabled(isToday)
            .accessibilityLabel("Next day")
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 8)
        .padding(.vertical, 6)
        .background(Color(.systemBackground))
    }

    @ViewBuilder private var list: some View {
        if let failure {
            ContentUnavailableView {
                Label("Couldn't load the timeline", systemImage: "exclamationmark.triangle")
            } description: {
                Text(failure)
            } actions: {
                Button("Try Again") { Task { await load() } }
            }
        } else if let timelineDay, loadedKey == key {
            if timelineDay.entries.isEmpty {
                ContentUnavailableView(
                    "Nothing recorded", systemImage: "calendar",
                    description: Text("\(friend?.name ?? "Your friend") has no stays or trips on this day."))
            } else {
                ScrollViewReader { proxy in
                    List {
                        Section {
                            ForEach(timelineDay.entries) { entry in
                                Button {
                                    select(entry.id)
                                } label: {
                                    TimelineRow(entry: entry, calendar: calendar)
                                }
                                .buttonStyle(.plain)
                                .listRowBackground(entry.id == selectedId ? Color.accentColor.opacity(0.15) : nil)
                                .id(entry.id)
                            }
                        } header: {
                            DaySummaryView(summary: timelineDay.summary).textCase(nil).foregroundStyle(Color(.label))
                        }
                    }
                    .listStyle(.plain)
                    .onChange(of: selectedId) { _, id in if let id { withAnimation { proxy.scrollTo(id) } } }
                }
            }
        } else {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }

    private func shift(_ days: Int) {
        guard let next = calendar.date(byAdding: .day, value: days, to: day).map(calendar.startOfDay), next <= Date() else { return }
        day = next
    }

    private func select(_ id: String?) {
        selectedId = id
        focusId = UUID()
    }

    private func load() async {
        guard let client = AccountModel.shared.client else { return }
        let key = key
        let start = day
        let end = TravelTrip.nextDay(after: start, in: calendar) ?? DayRange.adding(days: 1, to: start, in: calendar)
        failure = nil
        guard sharesTimeline else {
            clear()
            failure = notShared
            return
        }
        do {
            let loaded = try await client.friendTimeline(friendId, from: start, to: end.addingTimeInterval(-0.001))
            guard key == self.key else { return }
            shared = loaded
            timelineDay = TimelineDay(timeline: loaded.timeline, dayStart: start, dayEnd: end)
            selectedId = nil
            focusId = UUID()
            loadedKey = key
        } catch {
            guard key == self.key else { return }
            AccountModel.shared.handle(error)
            // Nothing they no longer share stays on screen.
            clear()
            if case .http(403, _, _) = error as? APIError { failure = notShared } else { failure = error.localizedDescription }
        }
    }

    /// While they are friends and share their timeline (the Friends tab refreshes this every 15 seconds).
    private var sharesTimeline: Bool { friend?.friendSharesTimeline == true || !model.loaded }

    private var notShared: String { "\(friend?.name ?? "Your friend") doesn't share their timeline with you." }

    private func clear() {
        shared = nil
        timelineDay = nil
        loadedKey = nil
        selectedId = nil
    }

    private var mapContent: MapContent {
        var content = MapContent()
        content.focusId = focusId
        guard let shared, let timelineDay, loadedKey == key else { return content }
        // Their color on the Friends map, not the server's comparison color.
        let color = model.color(of: friendId)
        content.lineStyle = MapContent.LineStyle(pathWidth: 4, highlightWidth: 6, outline: true)
        content.path = shared.pathSegments.filter { $0.count >= 2 }.map { segment in
            MapContent.Line(
                coordinates: segment.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) },
                color: color)
        }
        content.pathFaded = selectedTrip != nil
        let stays = timelineDay.entries.compactMap { entry -> MapContent.StayInput? in
            guard case let .stay(_, _, latitude, longitude) = entry.kind, entry.stayNumber != nil else { return nil }
            let placeKey = entry.favoriteId.map { "favorite:\($0)" } ?? entry.geocodingId.map { "geocoding:\($0)" }
            return MapContent.StayInput(
                id: entry.id, itemId: entry.itemId, number: entry.stayNumber, placeKey: placeKey,
                coordinate: CLLocationCoordinate2D(latitude: latitude, longitude: longitude))
        }
        content.stays = MapContent.markers(stays, selectedIds: Set([selectedId].compactMap { $0 }))
        if let trip = selectedTrip, case let .trip(_, _, startLatitude, startLongitude, endLatitude, endLongitude) = trip.kind {
            // Per recorded segment, so a gap in the recording isn't bridged by a straight line.
            let pieces = shared.pathSegments.map { $0.filter { $0.timestamp >= trip.start && $0.timestamp <= trip.end } }
                .filter { $0.count >= 2 }
            let points = pieces.flatMap { $0 }
            content.highlight = pieces.map { MapContent.Line(coordinates: $0.map(\.coordinate), color: color) }
            let start = CLLocationCoordinate2D(latitude: startLatitude, longitude: startLongitude)
            let end = CLLocationCoordinate2D(latitude: endLatitude, longitude: endLongitude)
            content.tripEnds = MapContent.TripEnds(start: start, end: end)
            content.focus =
                points.isEmpty ? [start, end] : points.map { CLLocationCoordinate2D(latitude: $0.latitude, longitude: $0.longitude) }
        } else if let selected = timelineDay.entries.first(where: { $0.id == selectedId }),
            case let .stay(_, _, latitude, longitude) = selected.kind
        {
            content.focus = [CLLocationCoordinate2D(latitude: latitude, longitude: longitude)]
        }
        return content
    }

    private var selectedTrip: TimelineEntry? {
        timelineDay?.entries.first { $0.id == selectedId && $0.apiKind == .trip }
    }
}
