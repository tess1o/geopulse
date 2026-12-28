import Foundation

/// How a followed timeline rebuild looks while it runs.
public struct RebuildProgress: Equatable, Sendable {
    public var percent: Int?
    public var step: String?

    public init(percent: Int? = nil, step: String? = nil) {
        self.percent = percent
        self.step = step
    }

    public static let waiting = RebuildProgress(step: "Waiting for another update")
}

public enum RebuildOutcome: Equatable, Sendable {
    /// Done, or there was nothing to wait for: load the days again.
    case completed
    case failed(String)
    /// Still not done after the last poll: load what there is, and say the update goes on.
    case timedOut
}

/// Follows the timeline rebuild a change started (`TimelineMutation`): its job; then, when the change waits behind
/// another rebuild (`queued`), whatever runs until none does. A poll that fails (offline for a moment) counts as a
/// poll and is tried again; a lost session ends the follow. Cancel the task to stop following (a newer change took
/// over, or the account changed).
public struct TimelineRebuildFollower: Sendable {
    public typealias Sleep = @Sendable (Duration) async throws -> Void

    private let job: @Sendable (String) async throws -> TimelineJob
    private let current: @Sendable () async throws -> TimelineJob?
    private let sleep: Sleep
    private let interval: Duration
    private let maxPolls: Int

    public init(
        client: GeoPulseClient, interval: Duration = .seconds(2), maxPolls: Int = 300,
        sleep: @escaping Sleep = { try await Task.sleep(for: $0) }
    ) {
        self.init(
            job: { try await client.timelineJob(id: $0) }, current: { try await client.currentTimelineJob() },
            interval: interval, maxPolls: maxPolls, sleep: sleep)
    }

    init(
        job: @escaping @Sendable (String) async throws -> TimelineJob,
        current: @escaping @Sendable () async throws -> TimelineJob?,
        interval: Duration = .seconds(2), maxPolls: Int = 300, sleep: @escaping Sleep
    ) {
        self.job = job
        self.current = current
        self.interval = interval
        self.maxPolls = maxPolls
        self.sleep = sleep
    }

    /// Whether the change started a rebuild to follow at all; without one the days can be loaded at once.
    public static func needsFollowing(_ change: TimelineMutation) -> Bool {
        change.jobId != nil || change.queued == true
    }

    public func follow(
        _ change: TimelineMutation,
        progress: @Sendable (RebuildProgress) async -> Void
    ) async throws -> RebuildOutcome {
        var polls = 0
        if let id = change.jobId {
            let outcome = try await followJob(id, polls: &polls, progress: progress)
            // A job id with `queued`: that was the rebuild already running; this change's runs after it.
            guard outcome == .completed, change.queued == true else { return outcome }
        } else if change.queued != true {
            return .completed
        }
        return try await waitForQueue(polls: &polls, progress: progress)
    }

    private func followJob(
        _ id: String, polls: inout Int,
        progress: @Sendable (RebuildProgress) async -> Void
    ) async throws -> RebuildOutcome {
        while polls < maxPolls {
            polls += 1
            if let status = try await poll({ try await job(id) }) {
                switch status.status {
                case "FAILED": return .failed(status.errorMessage ?? "The timeline couldn't be updated.")
                case "COMPLETED": return .completed
                default: await progress(RebuildProgress(percent: status.progressPercentage, step: status.currentStep?.fallback))
                }
            }
            try await sleep(interval)
        }
        return .timedOut
    }

    private func waitForQueue(
        polls: inout Int,
        progress: @Sendable (RebuildProgress) async -> Void
    ) async throws -> RebuildOutcome {
        await progress(.waiting)
        while polls < maxPolls {
            polls += 1
            try await sleep(interval)
            guard let answer = try await poll({ try await current() }) else { continue }
            // Nothing runs (204): this change's rebuild is done too.
            guard let running = answer else { return .completed }
            guard let id = running.jobId, !running.isFinished else { continue }
            // Another change's rebuild (or this one's, which has no id here): follow it, then look again.
            if try await followJob(id, polls: &polls, progress: progress) == .timedOut { return .timedOut }
            await progress(.waiting)
        }
        return .timedOut
    }

    /// One request of a poll: nil when it failed for a moment, the answer otherwise. A lost session and
    /// cancellation end the follow.
    private func poll<T>(_ request: () async throws -> T) async throws -> T? {
        do {
            return try await request()
        } catch let error as APIError where error == .signedOut {
            throw error
        } catch is CancellationError {
            throw CancellationError()
        } catch {
            try Task.checkCancellation()
            return nil
        }
    }
}
