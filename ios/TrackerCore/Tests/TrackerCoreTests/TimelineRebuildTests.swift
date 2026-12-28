import XCTest

@testable import TrackerCore

/// Scripted answers for the follower: one per poll, in order; the last one repeats.
private final class Script<Answer>: @unchecked Sendable {
    private let lock = NSLock()
    private var answers: [() throws -> Answer]
    private(set) var calls = 0

    init(_ answers: [() throws -> Answer]) { self.answers = answers }

    func next() throws -> Answer {
        let answer: () throws -> Answer = lock.withLock {
            calls += 1
            return answers.count > 1 ? answers.removeFirst() : answers[0]
        }
        return try answer()
    }
}

private final class Progress: @unchecked Sendable {
    private let lock = NSLock()
    private var seen: [RebuildProgress] = []
    var values: [RebuildProgress] { lock.withLock { seen } }
    func add(_ value: RebuildProgress) { lock.withLock { seen.append(value) } }
}

private func job(_ status: String, id: String = "j1", percent: Int? = nil, error: String? = nil) -> TimelineJob {
    TimelineJob(jobId: id, status: status, progressPercentage: percent, currentStep: nil, errorMessage: error)
}

final class TimelineRebuildTests: XCTestCase {
    private let noWait: TimelineRebuildFollower.Sleep = { _ in }

    private func follower(
        jobs: Script<TimelineJob>, current: Script<TimelineJob?> = Script([{ nil }]),
        maxPolls: Int = 300
    ) -> TimelineRebuildFollower {
        TimelineRebuildFollower(
            job: { _ in try jobs.next() }, current: { try current.next() }, maxPolls: maxPolls,
            sleep: noWait)
    }

    func testAChangeWithoutARebuildLoadsAtOnce() async throws {
        let jobs = Script<TimelineJob>([
            {
                XCTFail("polled")
                return job("COMPLETED")
            }
        ])
        let outcome = try await follower(jobs: jobs).follow(TimelineMutation()) { _ in }
        XCTAssertEqual(outcome, .completed)
        XCTAssertFalse(TimelineRebuildFollower.needsFollowing(TimelineMutation()))
        XCTAssertTrue(TimelineRebuildFollower.needsFollowing(TimelineMutation(queued: true)))
    }

    func testAJobIsFollowedWithItsProgressAndAFailedPollIsTriedAgain() async throws {
        let jobs = Script<TimelineJob>([
            { job("RUNNING", percent: 10) }, { throw APIError.transport("offline") },
            { job("RUNNING", percent: 60) }, { job("COMPLETED") }
        ])
        let progress = Progress()
        let outcome = try await follower(jobs: jobs).follow(TimelineMutation(jobId: "j1")) { progress.add($0) }
        XCTAssertEqual(outcome, .completed)
        XCTAssertEqual(progress.values.map(\.percent), [10, 60])
        XCTAssertEqual(jobs.calls, 4)
    }

    func testAFailedJobSaysWhy() async throws {
        let jobs = Script<TimelineJob>([{ job("FAILED", error: "Out of memory") }])
        let outcome = try await follower(jobs: jobs).follow(TimelineMutation(jobId: "j1")) { _ in }
        XCTAssertEqual(outcome, .failed("Out of memory"))
    }

    func testAJobThatNeverEndsTimesOutInsteadOfCountingAsDone() async throws {
        let jobs = Script<TimelineJob>([{ job("RUNNING") }])
        let outcome = try await follower(jobs: jobs, maxPolls: 5).follow(TimelineMutation(jobId: "j1")) { _ in }
        XCTAssertEqual(outcome, .timedOut)
        XCTAssertEqual(jobs.calls, 5)
    }

    func testAQueuedChangeWaitsThroughAFailedPollUntilNothingRuns() async throws {
        let jobs = Script<TimelineJob>([{ job("RUNNING", id: "other") }, { job("COMPLETED", id: "other") }])
        let current = Script<TimelineJob?>([
            { throw APIError.transport("offline") }, { job("RUNNING", id: "other") },
            { job("RUNNING", id: "mine") }, { nil }
        ])
        let mine = Script<TimelineJob>([{ job("COMPLETED", id: "mine") }])
        let follower = TimelineRebuildFollower(
            job: { id in try (id == "mine" ? mine : jobs).next() }, current: { try current.next() }, sleep: noWait)
        let progress = Progress()

        let outcome = try await follower.follow(TimelineMutation(queued: true)) { progress.add($0) }

        XCTAssertEqual(outcome, .completed)
        XCTAssertEqual(current.calls, 4, "a failed poll is not 'nothing runs'; the queue was watched until it was empty")
        XCTAssertEqual(mine.calls, 1)
        XCTAssertEqual(progress.values.first, .waiting)
    }

    func testAJobIdWithQueuedFollowsTheRunningJobThenWaitsForItsOwn() async throws {
        let jobs = Script<TimelineJob>([{ job("COMPLETED", id: "running") }])
        let current = Script<TimelineJob?>([{ job("RUNNING", id: "mine") }, { nil }])
        let mine = Script<TimelineJob>([{ job("COMPLETED", id: "mine") }])
        let follower = TimelineRebuildFollower(
            job: { id in try (id == "mine" ? mine : jobs).next() }, current: { try current.next() }, sleep: noWait)

        let outcome = try await follower.follow(TimelineMutation(jobId: "running", queued: true)) { _ in }

        XCTAssertEqual(outcome, .completed)
        XCTAssertEqual(jobs.calls, 1)
        XCTAssertEqual(mine.calls, 1)
        XCTAssertEqual(current.calls, 2)
    }

    func testALostSessionEndsTheFollow() async throws {
        let jobs = Script<TimelineJob>([{ throw APIError.signedOut }])
        do {
            _ = try await follower(jobs: jobs).follow(TimelineMutation(jobId: "j1")) { _ in }
            XCTFail("followed on without a session")
        } catch {
            XCTAssertEqual(error as? APIError, .signedOut)
        }
        XCTAssertEqual(jobs.calls, 1)
    }

    func testCancellingStopsTheFollow() async throws {
        let jobs = Script<TimelineJob>([{ job("RUNNING") }])
        let follower = TimelineRebuildFollower(
            job: { _ in try jobs.next() }, current: { nil },
            sleep: { try await Task.sleep(for: .milliseconds($0 == .zero ? 0 : 5)) })
        let task = Task { try await follower.follow(TimelineMutation(jobId: "j1")) { _ in } }
        try await Task.sleep(for: .milliseconds(20))
        task.cancel()
        do {
            _ = try await task.value
            XCTFail("a cancelled follow finished")
        } catch {
            XCTAssertTrue(error is CancellationError)
        }
    }
}
