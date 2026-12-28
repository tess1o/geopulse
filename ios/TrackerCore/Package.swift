// swift-tools-version: 5.10
import PackageDescription

// Everything the app decides that needs no device: the tracker's state machine, point queue and uploader, the
// GeoPulse API client, and the rules behind the screens (drafts, validation, dates, map geometry). No UIKit, SwiftUI,
// CoreLocation or Keychain, so `swift test` runs it on the Mac and in CI.
let package = Package(
    name: "TrackerCore",
    platforms: [.iOS(.v17), .macOS(.v14)],
    products: [
        .library(name: "TrackerCore", targets: ["TrackerCore"])
    ],
    targets: [
        .target(name: "TrackerCore", linkerSettings: [.linkedLibrary("sqlite3")]),
        .testTarget(name: "TrackerCoreTests", dependencies: ["TrackerCore"])
    ]
)
