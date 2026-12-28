import SwiftUI
import TrackerCore

// Notes, like the web's note cards and editor: read GeoPulse's and Memos' notes, write GeoPulse's (or new
// ones to Memos when it is set up).

/// Note text: Markdown for bold, italics and links; line breaks kept.
private func noteText(_ markdown: String) -> AttributedString {
    (try? AttributedString(markdown: markdown, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
        ?? AttributedString(markdown)
}

/// "Notes" in a stay's, trip's or gap's card: the notes, and a button to add one.
struct NotesSection: View {
    let notes: [TimelineNote]
    let calendar: Calendar
    var onOpen: (TimelineNote) -> Void
    var onAdd: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Text(notes.isEmpty ? "Notes" : notes.count == 1 ? "1 Note" : "\(notes.count) Notes")
                    .font(.subheadline.weight(.semibold))
                    .foregroundStyle(Color(.secondaryLabel))
                Spacer()
                Button(action: onAdd) {
                    Label("Add Note", systemImage: "plus")
                        .font(.subheadline.weight(.semibold))
                }
            }
            ForEach(notes) { note in
                Button {
                    onOpen(note)
                } label: {
                    NoteRow(note: note, calendar: calendar)
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(Color(.secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 12))
                }
                .buttonStyle(.plain)
            }
        }
    }
}

/// A note in a list: its title (or first words), a few lines of it, when, and where it lives.
struct NoteRow: View {
    let note: TimelineNote
    let calendar: Calendar
    var contentLineLimit: Int? = 3

    var body: some View {
        VStack(alignment: .leading, spacing: 4) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Image(systemName: "note.text").foregroundStyle(Color.noteViolet)
                if let title = note.title, !title.isEmpty {
                    Text(title).font(.body.weight(.semibold)).lineLimit(1)
                }
                Spacer(minLength: 4)
                if note.isMemos { MemosBadge() }
            }
            if let content = note.contentMarkdown ?? note.snippet, !content.isEmpty {
                Text(noteText(content)).font(.subheadline).lineLimit(contentLineLimit).foregroundStyle(Color(.label))
            }
            if let time = note.time {
                Text(Formatting.dayAndTime(time, in: calendar)).font(.caption).foregroundStyle(Color(.secondaryLabel))
            }
        }
        .contentShape(Rectangle())
    }
}

private struct MemosBadge: View {
    var body: some View {
        Text("Memos")
            .font(.caption2.weight(.semibold))
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            .background(Color(.tertiarySystemFill), in: Capsule())
            .foregroundStyle(Color(.secondaryLabel))
    }
}

extension Color {
    /// The web's note color (#7c3aed).
    static let noteViolet = Color(red: 0.49, green: 0.23, blue: 0.93)
}

/// What the notes sheet shows: several notes (a map pin), or one.
struct NotesBrowserItem: Identifiable {
    let id = UUID()
    let notes: [TimelineNote]
}

/// The notes of a map pin, or a single note, in a sheet: read, edit and delete GeoPulse notes; open Memos
/// notes in Memos.
struct NotesBrowser: View {
    let item: NotesBrowserItem
    let calendar: Calendar
    /// The current notes, so the sheet follows edits and deletions.
    let current: () -> [TimelineNote]
    var onUpdate: (TimelineNote, String?, String) async throws -> Void
    var onDelete: (TimelineNote) async throws -> Void
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            Group {
                if item.notes.count == 1, let note = item.notes.first {
                    NoteDetailView(note: note, calendar: calendar, current: current, onUpdate: onUpdate, onDelete: onDelete)
                } else {
                    List(liveNotes) { note in
                        NavigationLink {
                            NoteDetailView(
                                note: note, calendar: calendar, current: current, onUpdate: onUpdate,
                                onDelete: onDelete)
                        } label: {
                            NoteRow(note: note, calendar: calendar)
                        }
                    }
                    .navigationTitle(item.notes.count == 1 ? "Note" : "\(liveNotes.count) Notes")
                    .navigationBarTitleDisplayMode(.inline)
                    .overlay {
                        if liveNotes.isEmpty { ContentUnavailableView("No Notes", systemImage: "note.text") }
                    }
                }
            }
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("Done") { dismiss() } }
            }
        }
    }

    /// The pin's notes as they are now (one may have been deleted).
    private var liveNotes: [TimelineNote] {
        let ids = Set(item.notes.map(\.id))
        return current().filter { ids.contains($0.id) }
    }
}

/// One note in full.
struct NoteDetailView: View {
    let note: TimelineNote
    let calendar: Calendar
    let current: () -> [TimelineNote]
    var onUpdate: (TimelineNote, String?, String) async throws -> Void
    var onDelete: (TimelineNote) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @Environment(\.openURL) private var openURL
    @State private var editing = false
    @State private var confirmingDelete = false
    @State private var error: String?
    @State private var deleted = false

    /// The note after edits.
    private var shown: TimelineNote { current().first { $0.id == note.id } ?? note }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 12) {
                if let title = shown.title, !title.isEmpty {
                    Text(title).font(.title2.weight(.semibold))
                }
                HStack(spacing: 6) {
                    if let time = shown.time { Text(Formatting.dayAndTime(time, in: calendar)) }
                    if shown.isMemos { MemosBadge() }
                }
                .font(.subheadline)
                .foregroundStyle(Color(.secondaryLabel))
                if let content = shown.contentMarkdown ?? shown.snippet {
                    Text(noteText(content)).font(.body).textSelection(.enabled)
                }
                if shown.truncated == true {
                    Text("This note is longer than GeoPulse shows.").font(.footnote).foregroundStyle(Color(.secondaryLabel))
                }
                if shown.isMemos, let link = shown.externalUrl.flatMap(URL.init(string:)) {
                    Button("Open in Memos", systemImage: "arrow.up.right.square") { openURL(link) }
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding()
        }
        .navigationTitle("Note")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            if shown.canEdit {
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        Button("Edit", systemImage: "pencil") { editing = true }
                        Button("Delete", systemImage: "trash", role: .destructive) { confirmingDelete = true }
                    } label: {
                        Label("Note actions", systemImage: "ellipsis.circle")
                    }
                }
            }
        }
        .sheet(isPresented: $editing) {
            NoteEditorView(
                title: shown.title ?? "", content: shown.contentMarkdown ?? "", heading: "Edit Note",
                memos: nil
            ) { title, content, _, _ in
                try await onUpdate(shown, title, content)
            }
        }
        .confirmationDialog("Delete this note?", isPresented: $confirmingDelete, titleVisibility: .visible) {
            Button("Delete Note", role: .destructive) {
                Task {
                    do {
                        try await onDelete(shown)
                        dismiss()
                    } catch {
                        self.error = error.localizedDescription
                    }
                }
            }
        }
        .alert("Couldn't delete the note", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(error ?? "")
        }
    }
}

/// Writing a note: optional title, the text, and where it goes when Memos is set up.
struct NoteEditorView: View {
    @State var title: String
    @State var content: String
    let heading: String
    /// Memos settings when new notes may go there; nil hides the choice.
    let memos: MemosSettings?
    /// Title (nil when empty), content, destination, Memos visibility.
    var onSave: (String?, String, String, String?) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var destination = "GEOPULSE"
    @State private var visibility = "PRIVATE"
    @State private var saving = false
    @State private var error: String?
    @State private var confirmingDiscard = false
    @FocusState private var contentFocused: Bool
    private let initialTitle: String
    private let initialContent: String

    /// Something was typed that isn't saved.
    private var dirty: Bool { title != initialTitle || content != initialContent }

    init(
        title: String = "", content: String = "", heading: String, memos: MemosSettings?,
        onSave: @escaping (String?, String, String, String?) async throws -> Void
    ) {
        _title = State(initialValue: title)
        _content = State(initialValue: content)
        initialTitle = title
        initialContent = content
        self.heading = heading
        self.memos = memos
        self.onSave = onSave
        _destination = State(initialValue: memos?.isOn == true ? memos?.defaultSaveDestination ?? "GEOPULSE" : "GEOPULSE")
        _visibility = State(initialValue: memos?.defaultVisibility ?? "PRIVATE")
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("Title (optional)", text: $title)
                    TextField("Note", text: $content, axis: .vertical)
                        .lineLimit(6...16)
                        .focused($contentFocused)
                } footer: {
                    Text("**Bold**, *italics* and links work as in Markdown.")
                }
                if memos?.isOn == true {
                    Section("Save To") {
                        Picker("Save to", selection: $destination) {
                            Text("GeoPulse").tag("GEOPULSE")
                            Text("Memos").tag("MEMOS")
                        }
                        .pickerStyle(.segmented)
                        if destination == "MEMOS" {
                            Picker("Visibility", selection: $visibility) {
                                Text("Private").tag("PRIVATE")
                                Text("Protected").tag("PROTECTED")
                                Text("Public").tag("PUBLIC")
                            }
                        }
                    }
                }
            }
            .navigationTitle(heading)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("Cancel") { if dirty { confirmingDiscard = true } else { dismiss() } }
                        .disabled(saving)
                        .confirmationDialog("Discard this note?", isPresented: $confirmingDiscard, titleVisibility: .visible) {
                            Button("Discard", role: .destructive) { dismiss() }
                            Button("Keep Editing", role: .cancel) {}
                        }
                }
                ToolbarItem(placement: .confirmationAction) {
                    if saving {
                        ProgressView()
                    } else {
                        Button("Save") { save() }
                            .disabled(
                                content.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
                                    || title.count > 255)
                    }
                }
            }
            .disabled(saving)
            // Swiping the sheet away would lose what was typed.
            .interactiveDismissDisabled(saving || dirty)
            .onAppear { if content.isEmpty { contentFocused = true } }
            .alert("Couldn't save the note", isPresented: Binding(get: { error != nil }, set: { if !$0 { error = nil } })) {
                Button("OK", role: .cancel) {}
            } message: {
                Text(error ?? "")
            }
        }
    }

    private func save() {
        let trimmedTitle = title.trimmingCharacters(in: .whitespacesAndNewlines)
        saving = true
        Task {
            defer { saving = false }
            do {
                try await onSave(
                    trimmedTitle.isEmpty ? nil : trimmedTitle, content, destination,
                    destination == "MEMOS" ? visibility : nil)
                dismiss()
            } catch {
                self.error = error.localizedDescription
            }
        }
    }
}
