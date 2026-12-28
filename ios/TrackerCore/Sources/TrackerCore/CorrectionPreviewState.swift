import Foundation

/// A correction exactly as it is sent, without its preview token: the request a preview was made for, compared byte
/// for byte (keys sorted), so every input counts, coordinates and ids included.
public struct CorrectionRequest: Equatable, Sendable {
    public let body: Data

    /// From one of the builders (`TimelineCorrections.request`, `GapFill.request`, …). A `previewToken` in it is left
    /// out: the token belongs to the preview, see `body(previewToken:)`.
    public init(_ json: [String: Any]) {
        var json = json
        json["previewToken"] = nil
        body = (try? JSONSerialization.data(withJSONObject: json, options: [.sortedKeys])) ?? Data()
    }

    /// The request to save: this one with the token of its preview.
    public func body(previewToken: String) -> Data {
        guard var json = (try? JSONSerialization.jsonObject(with: body)) as? [String: Any] else { return body }
        json["previewToken"] = previewToken
        return (try? JSONSerialization.data(withJSONObject: json, options: [.sortedKeys])) ?? body
    }
}

/// The server's preview of a correction form, bound to the exact request it was made for. Any change of the inputs
/// drops the preview at once (Save waits for the new one); an answer for older inputs is ignored; Save sends the
/// previewed request with its token, never inputs the preview didn't see.
public struct CorrectionPreviewState: Equatable, Sendable {
    /// The request of the current inputs; nil while they are incomplete.
    public private(set) var request: CorrectionRequest?
    public private(set) var preview: CorrectionPreview?
    public private(set) var error: String?

    public init() {}

    /// True while the current inputs wait for their preview.
    public var loading: Bool { request != nil && preview == nil && error == nil }

    /// The inputs changed. True when the new request needs a preview.
    public mutating func inputsChanged(to request: CorrectionRequest?) -> Bool {
        guard request != self.request else { return false }
        self.request = request
        preview = nil
        error = nil
        return request != nil
    }

    public mutating func received(_ preview: CorrectionPreview, for request: CorrectionRequest) {
        guard request == self.request else { return }
        self.preview = preview
        error = nil
    }

    public mutating func failed(_ message: String, for request: CorrectionRequest) {
        guard request == self.request else { return }
        preview = nil
        error = message
    }

    /// A save failed (the timeline moved on): the preview is used up, and the same inputs are previewed again.
    public mutating func previewAgain() -> CorrectionRequest? {
        preview = nil
        error = nil
        return request
    }

    public var hasBlockingWarning: Bool { preview?.warnings?.contains { $0.severity == "INVALID" } == true }

    /// The body to save: the previewed request with its token. Nil until the current inputs have a usable preview.
    public var saveBody: Data? {
        guard let request, let token = preview?.token, !hasBlockingWarning else { return nil }
        return request.body(previewToken: token)
    }
}

/// The inputs of a correction of one item (the web's edit drawer): what the form starts with, whether they make a
/// change, and the exact request they make.
public struct CorrectionDraft: Equatable, Sendable {
    public let op: TimelineCorrections.Op
    public let entry: TimelineEntry
    public let neighbours: TimelineCorrections.Neighbours
    public var label: String
    public var place: TimelineCorrections.Place?
    public var movement: String
    public var start: Date
    public var end: Date
    public var splitAt: Date
    public var mergeNext: Bool
    public var resolution: TimelineCorrections.Resolution

    /// Starts from the item as it is: its label, place and movement, its times, a split in the middle, the neighbour
    /// there is to merge with, and the first way its time can be filled.
    public init(op: TimelineCorrections.Op, entry: TimelineEntry, neighbours: TimelineCorrections.Neighbours) {
        self.op = op
        self.entry = entry
        self.neighbours = neighbours
        label = entry.visitName ?? ""
        place = op == .setPlace ? TimelineCorrections.Place(stay: entry) : nil
        if case let .trip(current, _, _, _, _, _) = entry.kind { movement = current } else { movement = "CAR" }
        start = entry.start
        end = entry.end
        splitAt = entry.start.addingTimeInterval(entry.duration / 2)
        mergeNext = neighbours.mergePrevious == nil
        resolution = .gap
        resolution = resolutions.first ?? .gap
    }

    /// What a removed item's time can become: joined neighbours (when they can be joined), part of the one before or
    /// after, or a gap.
    public var resolutions: [TimelineCorrections.Resolution] {
        var options: [TimelineCorrections.Resolution] = []
        if TimelineCorrections.canMerge(neighbours.previous, neighbours.next) { options.append(.merge) }
        if neighbours.previous != nil { options.append(.extendPrevious) }
        if neighbours.next != nil { options.append(.extendNext) }
        options.append(.gap)
        return options
    }

    /// Why there is nothing to preview yet, or nil when the inputs make a change.
    public var problem: String? {
        switch op {
        case .setLabel:
            return label.trimmingCharacters(in: .whitespaces) != (entry.visitName ?? "") ? nil : "Nothing changed yet."
        case .setPlace:
            guard let place else { return "Choose a place." }
            return place.same(as: TimelineCorrections.Place(stay: entry)) ? "Choose another place." : nil
        case .setTripType:
            if case let .trip(current, _, _, _, _, _) = entry.kind, movement != current { return nil }
            return "Nothing changed yet."
        case .resize:
            guard start < end else { return "The start must be before the end." }
            return start != entry.start || end != entry.end ? nil : "Change a time."
        case .placeStay:
            guard place != nil else { return "Choose a place." }
            return splitAt > entry.start && splitAt < entry.end ? nil : "Split inside the stay."
        case .merge, .clear:
            return nil
        }
    }

    /// The request of these inputs; nil while `problem` says why not.
    public var request: CorrectionRequest? {
        guard problem == nil else { return nil }
        return CorrectionRequest(
            TimelineCorrections.request(
                op, entry: entry, neighbours: neighbours, label: label, place: place, movement: movement, start: start,
                end: end, splitAt: splitAt, mergeNext: mergeNext, resolution: entry.duration == 0 ? .dismiss : resolution))
    }
}
