import SwiftUI
import TrackerCore
import UIKit

/// What a timeline item offers that leaves the app: Maps, a GPX file to share.
@MainActor
enum TimelineActions {
    static func openInMaps(_ entry: TimelineEntry) {
        guard case let .stay(name, _, latitude, longitude) = entry.kind else { return }
        var components = URLComponents(string: "maps://")!
        components.queryItems = [
            URLQueryItem(name: "q", value: name),
            URLQueryItem(name: "ll", value: "\(latitude),\(longitude)")
        ]
        if let url = components.url { UIApplication.shared.open(url) }
    }

    /// Downloads the item's GPX into a temporary file for the share sheet.
    static func exportGPX(_ entry: TimelineEntry) async throws -> URL {
        guard let id = entry.serverId, let client = AccountModel.shared.client else {
            throw APIError.invalidResponse("this item can't be exported")
        }
        let data = try await client.gpx(kind: entry.apiKind, id: id)
        let name = entry.isStay ? "geopulse-stay-\(id).gpx" : "geopulse-trip-\(id).gpx"
        let url = FileManager.default.temporaryDirectory.appendingPathComponent(name)
        try data.write(to: url, options: .atomic)
        return url
    }
}
