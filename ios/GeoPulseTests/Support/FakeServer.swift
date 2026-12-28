import Foundation
import TrackerCore

/// A GeoPulse server for unit tests: answers by "METHOD /path", records every request, 404 for anything else.
final class FakeServer: UploadTransport, @unchecked Sendable {
    typealias Route = @Sendable (URLRequest) async throws -> HTTPResult

    private let lock = NSLock()
    private var routes: [String: Route] = [:]
    private var log: [URLRequest] = []

    func on(_ method: String, _ path: String, _ route: @escaping Route) {
        lock.withLock { routes["\(method) \(path)"] = route }
    }

    func on(_ method: String, _ path: String, json object: Any, status: Int = 200) {
        let body = try! JSONSerialization.data(withJSONObject: object)
        on(method, path) { _ in HTTPResult(status: status, body: body) }
    }

    var requests: [URLRequest] { lock.withLock { log } }

    func count(_ method: String, _ path: String) -> Int {
        requests.filter { $0.httpMethod == method && $0.url?.path == path }.count
    }

    func send(_ request: URLRequest) async throws -> HTTPResult {
        let route: Route? = lock.withLock {
            log.append(request)
            return routes["\(request.httpMethod ?? "GET") \(request.url?.path ?? "")"]
        }
        guard let route else { return HTTPResult(status: 404) }
        return try await route(request)
    }
}

/// Holds a response back until the test opens it, to put a request in flight across a session change.
final class Gate: @unchecked Sendable {
    private let lock = NSLock()
    private var waiters: [CheckedContinuation<Void, Never>] = []
    private var opened = false
    private var arrivals = 0

    /// Called by the route: waits until `open()`.
    func pass() async {
        await withCheckedContinuation { continuation in
            let resume: Bool = lock.withLock {
                arrivals += 1
                if opened { return true }
                waiters.append(continuation)
                return false
            }
            if resume { continuation.resume() }
        }
    }

    /// Waits until a request is held at the gate.
    func reached() async {
        while lock.withLock({ arrivals }) == 0 {
            try? await Task.sleep(for: .milliseconds(1))
        }
    }

    func open() {
        let held: [CheckedContinuation<Void, Never>] = lock.withLock {
            opened = true
            defer { waiters = [] }
            return waiters
        }
        for waiter in held { waiter.resume() }
    }
}

/// The Keychain of the tests: keeps the session in memory, or refuses to store it.
final class MemoryTokenStore: SessionTokenStore, @unchecked Sendable {
    private let lock = NSLock()
    private var tokens: SessionTokens?
    private var refusing = false

    init(_ tokens: SessionTokens? = nil) { self.tokens = tokens }

    var refusesSaves: Bool {
        get { lock.withLock { refusing } }
        set { lock.withLock { refusing = newValue } }
    }

    func load() -> SessionTokens? { lock.withLock { tokens } }

    @discardableResult
    func save(_ tokens: SessionTokens?) -> Bool {
        lock.withLock {
            guard !refusing else { return false }
            self.tokens = tokens
            return true
        }
    }
}

func json(_ object: Any, status: Int = 200) -> HTTPResult {
    HTTPResult(status: status, body: try! JSONSerialization.data(withJSONObject: object))
}

/// Lets main-actor work that was started with `Task { }` run before the test looks.
@MainActor
func settle() async {
    for _ in 0..<20 { await Task.yield() }
}
