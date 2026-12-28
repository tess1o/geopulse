import Foundation

/// Picks the fix for "Send Current Location" (like OwnTracks' publish button): one fresh, plausible fix, as precise
/// as the phone gets within a few seconds. Fed every fix of a short burst of updates; the caller stops the burst when
/// `offer` returns true or `timeout` has passed, and sends `best`.
public struct CurrentFixPicker: Sendable {
    /// A fix this precise ends the burst at once.
    public static let goodAccuracy: Double = 20
    /// The longest the burst runs; then the best fix so far is sent.
    public static let timeout: TimeInterval = 15
    /// A fix taken more than this before the request is a cached one: it says where the phone was, not where it is.
    public static let maxAgeAtRequest: TimeInterval = 2
    /// A timestamp this far ahead of the clock is invalid.
    private static let maxFutureSkew: TimeInterval = 5

    public let requestedAt: Date
    /// The most precise usable fix so far.
    public private(set) var best: Fix?
    /// The most precise fix that was fresh but too coarse to send (worse than `TrackingPolicy.maxPlausibleAccuracy`),
    /// so a failure can say why: Precise Location off, or no GPS indoors.
    public private(set) var bestCoarseAccuracy: Double?

    public init(requestedAt: Date) {
        self.requestedAt = requestedAt
    }

    /// Returns true when `fix` is good enough to stop waiting.
    @discardableResult
    public mutating func offer(_ fix: Fix) -> Bool {
        guard fix.horizontalAccuracy >= 0, fix.horizontalAccuracy.isFinite,
            fix.latitude.isFinite, fix.longitude.isFinite, abs(fix.latitude) <= 90, abs(fix.longitude) <= 180,
            fix.timestamp >= requestedAt.addingTimeInterval(-Self.maxAgeAtRequest),
            fix.timestamp.timeIntervalSince(requestedAt) <= Self.timeout + Self.maxFutureSkew
        else { return false }
        guard fix.horizontalAccuracy <= TrackingPolicy.maxPlausibleAccuracy else {
            bestCoarseAccuracy = min(bestCoarseAccuracy ?? .infinity, fix.horizontalAccuracy)
            return false
        }
        if best.map({ fix.horizontalAccuracy < $0.horizontalAccuracy }) ?? true { best = fix }
        return fix.horizontalAccuracy <= Self.goodAccuracy
    }
}
