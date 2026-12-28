import TrackerCore

@testable import GeoPulse

/// Records what a page asked the Timeline to follow.
@MainActor
final class FakeTimeline: TimelineFollowing {
    private(set) var followed: [TimelineMutation] = []

    func followMutation(_ change: TimelineMutation) async { followed.append(change) }
    func followRebuild(jobId: String?, scheduled: Bool) async { followed.append(TimelineMutation(jobId: jobId, queued: scheduled)) }
}
