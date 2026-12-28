import Foundation

// Reverse geocoding management (`/api/v1/geocoding`), like the web's GeocodingManagementPage.vue: the addresses the
// user's stays use, edited one at a time or together, re-geocoded with a provider (one place by choosing among the
// provider's candidates, several or all as a background job), and the user's normalization rules for city and
// country names.

/// A reverse-geocoding result the user's stays use (`ReverseGeocodingDTO`).
public struct GeocodingResult: Decodable, Equatable, Sendable, Identifiable {
    public var id: Int64
    public var latitude: Double?
    public var longitude: Double?
    public var displayName: String?
    public var city: String?
    public var country: String?
    public var providerName: String?
    public var createdAt: Date?
    public var lastAccessedAt: Date?
    /// The user's own copy (edited), not a result shared with other users.
    public var userSpecific: Bool?

    public init(
        id: Int64, latitude: Double? = nil, longitude: Double? = nil, displayName: String? = nil, city: String? = nil,
        country: String? = nil, providerName: String? = nil, createdAt: Date? = nil, lastAccessedAt: Date? = nil,
        userSpecific: Bool? = nil
    ) {
        self.id = id
        self.latitude = latitude
        self.longitude = longitude
        self.displayName = displayName
        self.city = city
        self.country = country
        self.providerName = providerName
        self.createdAt = createdAt
        self.lastAccessedAt = lastAccessedAt
        self.userSpecific = userSpecific
    }

    /// As the place pages' known place (their rename form edits it).
    public var asPlace: GeocodedPlace {
        GeocodedPlace(id: id, displayName: displayName, city: city, country: country, providerName: providerName)
    }
}

/// A geocoding provider of the server (`/geocoding/providers`).
public struct GeocodingProvider: Decodable, Equatable, Sendable, Identifiable {
    public var name: String
    public var displayName: String?
    public var type: String?
    public var enabled: Bool?
    public var isPrimary: Bool?
    public var isFallback: Bool?

    public var id: String { name }

    /// The providers that can re-geocode now (the web offers the enabled ones).
    public static func usable(_ providers: [GeocodingProvider]) -> [GeocodingProvider] {
        providers.filter { $0.enabled == true }
    }
}

/// How the list is ordered (the server's `sortField`).
public enum GeocodingSort: String, CaseIterable, Sendable {
    case lastAccessedAt, displayName, city, country, providerName, createdAt
}

/// The list's filters and order, like the web's provider select, search box and sortable columns.
public struct GeocodingQuery: Equatable, Sendable {
    public var provider: String?
    public var search: String
    public var sort: GeocodingSort
    public var ascending: Bool

    public init(provider: String? = nil, search: String = "", sort: GeocodingSort = .lastAccessedAt, ascending: Bool = false) {
        self.provider = provider
        self.search = search
        self.sort = sort
        self.ascending = ascending
    }

    public var trimmedSearch: String { search.trimmingCharacters(in: .whitespacesAndNewlines) }

    public var isFiltered: Bool { provider != nil || !trimmedSearch.isEmpty }

    /// `page` counts from 0; the server's from 1.
    public func items(page: Int, limit: Int) -> [URLQueryItem] {
        var items = [
            URLQueryItem(name: "page", value: String(page + 1)), URLQueryItem(name: "limit", value: String(limit)),
            URLQueryItem(name: "sortField", value: sort.rawValue),
            URLQueryItem(name: "sortDirection", value: ascending ? "asc" : "desc")
        ]
        if let provider { items.append(URLQueryItem(name: "providerName", value: provider)) }
        if !trimmedSearch.isEmpty { items.append(URLQueryItem(name: "searchText", value: trimmedSearch)) }
        return items
    }

    /// What "re-geocode all" covers: the server takes the provider filter but not the search text.
    public var reconcileAllScope: GeocodingReconcile.Scope { .all(provider: provider) }
}

/// Re-geocoding several places with a provider (`POST /geocoding/reconcile/bulk`).
public enum GeocodingReconcile {
    public enum Scope: Equatable, Sendable {
        case selected([Int64])
        /// Every place of the user, or only those from one provider.
        case all(provider: String?)
    }

    public static func request(provider: String, scope: Scope) -> [String: Any] {
        var body: [String: Any] = ["providerName": provider]
        switch scope {
        case let .selected(ids):
            body["reconcileAll"] = false
            body["geocodingIds"] = ids
        case let .all(filter):
            body["reconcileAll"] = true
            body["geocodingIds"] = [Int64]()
            if let filter { body["filterByProvider"] = filter }
        }
        return body
    }
}

/// A background job re-geocoding places or applying normalization rules (`/geocoding/reconcile/jobs/{id}`).
public struct GeocodingJob: Decodable, Equatable, Sendable {
    public var jobId: String
    /// QUEUED, RUNNING, COMPLETED or FAILED.
    public var status: String
    public var progressPercentage: Int?
    public var totalItems: Int?
    public var processedItems: Int?
    public var successCount: Int?
    public var failedCount: Int?
    public var errorMessage: String?
    public var metadata: Metadata?

    /// What applying normalization rules changed.
    public struct Metadata: Decodable, Equatable, Sendable {
        public var geocodingUpdated: Int?
        public var favoritesUpdated: Int?
        public var geocodingFailed: Int?
        public var favoritesFailed: Int?
    }

    public var isFinished: Bool { status == "COMPLETED" || status == "FAILED" }
    public var failed: Bool { status == "FAILED" }
}

/// A provider's candidates for one place (`/geocoding/{id}/reconciliation-candidates`), valid ten minutes.
public struct GeocodingCandidates: Decodable, Equatable, Sendable {
    public var previewId: String
    public var candidates: [Candidate]

    public struct Candidate: Decodable, Equatable, Sendable, Identifiable {
        public var id: Int
        public var displayName: String?
        public var category: String?
        public var address: String?
        public var city: String?
        public var country: String?
        public var latitude: Double?
        public var longitude: Double?
        /// From the recorded point.
        public var distanceMeters: Double?
    }
}

/// The cities and countries already in use (`/geocoding/distinct-values`, `/favorites/distinct-values`).
public struct DistinctValues: Decodable, Equatable, Sendable {
    public var cities: [String]
    public var countries: [String]

    public init(cities: [String] = [], countries: [String] = []) {
        self.cities = cities
        self.countries = countries
    }

    /// Both lists, trimmed, once each, in order (the web's rule form offers geocoding's and favorites' names).
    public static func merged(_ lists: DistinctValues...) -> DistinctValues {
        func merge(_ values: [String]) -> [String] {
            Array(Set(values.map { $0.trimmingCharacters(in: .whitespacesAndNewlines) }.filter { !$0.isEmpty }))
                .sorted { $0.localizedCompare($1) == .orderedAscending }
        }
        return DistinctValues(cities: merge(lists.flatMap(\.cities)), countries: merge(lists.flatMap(\.countries)))
    }

    /// The values containing the typed text (not the text itself), for suggestions under a field.
    public static func suggestions(_ text: String, in values: [String], limit: Int = 5) -> [String] {
        let query = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !query.isEmpty else { return [] }
        if values.contains(where: { $0.compare(query, options: [.caseInsensitive]) == .orderedSame }) { return [] }
        return Array(values.filter { $0.localizedCaseInsensitiveContains(query) }.prefix(limit))
    }

    /// Levenshtein distance, case-insensitive.
    static func distance(_ a: String, _ b: String) -> Int {
        let a = Array(a.lowercased())
        let b = Array(b.lowercased())
        guard !a.isEmpty else { return b.count }
        guard !b.isEmpty else { return a.count }
        var previous = Array(0...b.count)
        for i in 1...a.count {
            var current = [i] + Array(repeating: 0, count: b.count)
            for j in 1...b.count {
                current[j] = a[i - 1] == b[j - 1] ? previous[j - 1] : min(previous[j - 1], previous[j], current[j - 1]) + 1
            }
            previous = current
        }
        return previous[b.count]
    }
}

/// Changing the city or country of several places at once (`PATCH /geocoding/bulk-update`).
public struct GeocodingBulkEdit: Equatable, Sendable {
    public var changeCity = false
    public var city = ""
    public var changeCountry = false
    public var country = ""

    public init() {}

    public var problem: String? {
        if !changeCity && !changeCountry { return "Choose a field to change." }
        if changeCity && city.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "Enter a city." }
        if changeCountry && country.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { return "Enter a country." }
        return nil
    }

    public struct Typo: Equatable, Sendable {
        public var field: String
        public var value: String
        /// Existing values within two letters of it.
        public var suggestions: [String]
    }

    /// New values that aren't used yet, with similar ones (the web's "Possible typo" check).
    public func typos(_ existing: DistinctValues) -> [Typo] {
        func check(_ field: String, _ on: Bool, _ value: String, _ list: [String]) -> Typo? {
            let value = value.trimmingCharacters(in: .whitespacesAndNewlines)
            guard on, !value.isEmpty, !list.contains(value) else { return nil }
            let similar = list.filter { (1...2).contains(DistinctValues.distance(value, $0)) }
            return Typo(field: field, value: value, suggestions: Array(similar.prefix(3)))
        }
        return [check("city", changeCity, city, existing.cities), check("country", changeCountry, country, existing.countries)]
            .compactMap { $0 }
    }

    public func body(ids: [Int64]) -> [String: Any] {
        func value(_ on: Bool, _ text: String) -> Any { on ? text.trimmingCharacters(in: .whitespacesAndNewlines) : NSNull() }
        return [
            "geocodingIds": ids, "updateCity": changeCity, "city": value(changeCity, city),
            "updateCountry": changeCountry, "country": value(changeCountry, country)
        ]
    }
}

/// What a bulk edit did.
public struct GeocodingBulkResult: Decodable, Equatable, Sendable {
    public var totalRequested: Int?
    public var successCount: Int?
    public var failedCount: Int?
}

/// A rule renaming a country or a city in the user's addresses (`/geocoding/normalization-rules`).
public struct NormalizationRule: Decodable, Equatable, Sendable, Identifiable {
    public enum Kind: String, Decodable, Sendable, CaseIterable {
        case country = "COUNTRY"
        case city = "CITY"
    }

    public var id: Int64
    public var ruleType: Kind
    public var sourceCountry: String?
    public var sourceCity: String?
    public var targetCountry: String?
    public var targetCity: String?

    public init(id: Int64, ruleType: Kind, sourceCountry: String?, sourceCity: String?, targetCountry: String?, targetCity: String?) {
        self.id = id
        self.ruleType = ruleType
        self.sourceCountry = sourceCountry
        self.sourceCity = sourceCity
        self.targetCountry = targetCountry
        self.targetCity = targetCity
    }

    public var source: String { (ruleType == .country ? sourceCountry : sourceCity) ?? "–" }
    public var target: String { (ruleType == .country ? targetCountry : targetCity) ?? "–" }
}

/// A rule being written: one name to another, of a country or a city.
public struct NormalizationRuleDraft: Equatable, Sendable {
    public var kind = NormalizationRule.Kind.country
    public var from = ""
    public var to = ""

    public init() {}

    public init(_ rule: NormalizationRule) {
        kind = rule.ruleType
        from = (rule.ruleType == .country ? rule.sourceCountry : rule.sourceCity) ?? ""
        to = (rule.ruleType == .country ? rule.targetCountry : rule.targetCity) ?? ""
    }

    private func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

    public var isValid: Bool { !trimmed(from).isEmpty && !trimmed(to).isEmpty }

    /// Only the fields of its kind; the others are null, like the web.
    public var body: [String: Any] {
        let country = kind == .country
        return [
            "ruleType": kind.rawValue,
            "sourceCountry": country ? trimmed(from) : NSNull(), "sourceCity": country ? NSNull() : trimmed(from),
            "targetCountry": country ? trimmed(to) : NSNull(), "targetCity": country ? NSNull() : trimmed(to)
        ]
    }
}

extension GeoPulseClient {
    private func json(_ body: [String: Any]) throws -> Data { try JSONSerialization.data(withJSONObject: body, options: [.sortedKeys]) }

    /// A page of the user's geocoding results; `page` counts from 0.
    public func geocodingResults(_ query: GeocodingQuery, page: Int, limit: Int = 50) async throws -> Page<GeocodingResult> {
        var result: Page<GeocodingResult> = try await authorizedJSON("api/v1/geocoding", query: query.items(page: page, limit: limit))
        result.page -= 1
        return result
    }

    /// The providers the server has enabled (for re-geocoding).
    public func geocodingProviders() async throws -> [GeocodingProvider] {
        try await authorizedJSON("api/v1/geocoding/providers")
    }

    /// The providers the user's results come from (for the filter).
    public func geocodingProvidersInUse() async throws -> [String] {
        try await authorizedJSON("api/v1/geocoding/providers/available")
    }

    public func geocodingCandidates(id: Int64, provider: String) async throws -> GeocodingCandidates {
        try await authorizedJSON(
            "api/v1/geocoding/\(id)/reconciliation-candidates", method: "POST",
            body: try json(["providerName": provider]))
    }

    /// Applies a candidate to the place and the user's stays there.
    public func chooseGeocodingCandidate(id: Int64, previewId: String, candidateId: Int) async throws -> GeocodingResult {
        try await authorizedJSON(
            "api/v1/geocoding/\(id)/reconciliation-selection", method: "POST",
            body: try json(["previewId": previewId, "candidateId": candidateId]))
    }

    /// Starts re-geocoding several places; follow the job with `geocodingJob`.
    public func reGeocode(provider: String, scope: GeocodingReconcile.Scope) async throws -> String {
        struct Started: Decodable { var jobId: String }
        let started: Started = try await authorizedJSON(
            "api/v1/geocoding/reconcile/bulk", method: "POST",
            body: try json(GeocodingReconcile.request(provider: provider, scope: scope)))
        return started.jobId
    }

    public func geocodingJob(id: String) async throws -> GeocodingJob {
        try await authorizedJSON("api/v1/geocoding/reconcile/jobs/\(id)")
    }

    public func bulkEditGeocoding(ids: [Int64], _ edit: GeocodingBulkEdit) async throws -> GeocodingBulkResult {
        try await authorizedJSON("api/v1/geocoding/bulk-update", method: "PATCH", body: try json(edit.body(ids: ids)))
    }

    public func geocodingDistinctValues() async throws -> DistinctValues {
        try await authorizedJSON("api/v1/geocoding/distinct-values")
    }

    public func favoriteDistinctValues() async throws -> DistinctValues {
        try await authorizedJSON("api/v1/favorites/distinct-values")
    }

    public func normalizationRules() async throws -> [NormalizationRule] {
        try await authorizedJSON("api/v1/geocoding/normalization-rules")
    }

    /// Adds a rule, or changes rule `id`.
    public func saveNormalizationRule(id: Int64?, _ draft: NormalizationRuleDraft) async throws -> NormalizationRule {
        if let id {
            return try await authorizedJSON("api/v1/geocoding/normalization-rules/\(id)", method: "PUT", body: try json(draft.body))
        }
        return try await authorizedJSON("api/v1/geocoding/normalization-rules", method: "POST", body: try json(draft.body))
    }

    public func deleteNormalizationRule(id: Int64) async throws {
        _ = try await authorized("api/v1/geocoding/normalization-rules/\(id)", method: "DELETE", query: [], body: nil)
    }

    /// Applies every rule, or rule `id`, to the saved addresses and/or favorites; returns the job to follow.
    public func applyNormalizationRules(id: Int64? = nil, toGeocoding: Bool, toFavorites: Bool) async throws -> String {
        struct Started: Decodable { var jobId: String }
        let path = id.map { "api/v1/geocoding/normalization-rules/\($0)/apply" } ?? "api/v1/geocoding/normalization-rules/apply"
        let started: Started = try await authorizedJSON(
            path, method: "POST",
            body: try json(["applyToGeocoding": toGeocoding, "applyToFavorites": toFavorites]))
        return started.jobId
    }
}
