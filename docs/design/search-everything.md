# Search everything (v1)

Status: proposed, 2026-12-17. Branch `tess1o/search-everything`.

## Goal

Let a user find a day from what they remember about it: "the rainy day we walked to the lake and I wrote about the café", "days in Lisbon with beach photos", "every snowy day in 2025 with a note". Search runs over the user's own stays, trips, notes, labels, weather and Immich photos, and the same search is available to AI chat and MCP.

## Decisions

| Question | Decision |
|---|---|
| What is one result? | A **day** in the user's profile timezone (`users.timezone`). |
| Which clock defines a day? | Profile timezone, even if the user shows times in location time elsewhere. |
| Days with photos but no stay, trip or note | Not results. A day needs at least one of the user's own stays, trips or local notes. |
| Photos in v1 | Yes: "has photos" (Immich metadata search) and photo text search ("beach") through Immich smart search, labelled as approximate. |
| Saved searches | Not stored in v1. The query is versioned JSON and lives in the `/app/search` URL, so storing it later needs no contract change. |
| AI and MCP | A `searchTimeline` tool in v1, backed by the same service as the REST endpoint. |
| Friends' data | Out of v1. Every source is scoped to the authenticated user. |
| Memos notes | Out of v1. Only local, undeleted `timeline_notes` rows. |
| Typed sentence to filters with AI | Out of v1. |

## What exists today

- The navbar `LocationSearchBar` (`frontend/src/components/search/LocationSearchBar.vue`) finds places, cities, countries, labels, pages and settings. Those suggestions stay.
- `GET /notes/search` filters by time and radius only and may include Memos (`notes/service/TimelineNoteService.java:75`).
- Immich: `ImmichClient` only calls `POST /api/search/metadata`, fetching all pages (up to 1000). `ImmichService` deduplicates concurrent requests and caches results (300 s, 200 entries, `immich/service/ImmichService.java:47`). The client's truncation flag is dropped by the service (`ImmichService.java:511`, `:535`).
- `weather_samples` rows belong to a user (`user_id`) and are planned from that user's stays and trips: up to 4 samples per 24 h of a stay and 8 per trip, timestamps floored to the hour (`weather/service/WeatherSamplingPolicy.java:21`). Index `(user_id, observed_at)`.
- Stays: `timestamp`, `stay_duration`, `location_name`, `visit_name`, `favorite_id` or `geocoding_id`; city and country are `COALESCE(favorite.city, geocoding.city)` (`streaming/repository/TimelineStayGeographyRepository.java:30`).
- Trips: `timestamp`, `trip_duration`, `distance_meters`, `movement_type`. The `path` column is deprecated and empty for new data; search and the map must not use it. There is no "hike" type (`streaming/model/shared/TripType.java`).
- Labels: `timeline_labels(name, start_time, end_time NULL = open)` (renamed from `period_tags` in `V36.57.0`), index `idx_timeline_labels_time_range`.
- Weather is switched on server-wide (`WeatherConfigurationService.isEnabled()`), not per user.
- No text indexes anywhere.

## Query model

One JSON object, shared by the REST API, the `/app/search` URL and the AI/MCP tool.

```text
TimelineSearchQuery {
  version: 1,
  fromDate?: "YYYY-MM-DD",          // inclusive, profile timezone
  toDate?:   "YYYY-MM-DD",          // inclusive
  text?: string,                    // 1..200 chars, see "Text"
  places?: [ { type: "FAVORITE"|"GEOCODING"|"CITY"|"COUNTRY", id?: long, name?: string, country?: string } ],
  stay?: { minDurationSeconds?: long },
  trip?: { types?: [TripType], minDistanceMeters?: long, minDurationSeconds?: long },
  labelIds?: [long],
  hasNote?: boolean,
  weather?: { conditions?: [SUNNY|PARTLY_CLOUDY|CLOUDY|RAIN|SNOW], minTempC?: number, maxTempC?: number },
  photos?: { hasPhotos?: boolean, text?: string }
}
```

All fields are optional. An empty query lists all days with timeline data, newest first.

### Day semantics

- Day D is `[D 00:00, D+1 00:00)` in the profile timezone, converted to UTC per day so DST days are 23 or 25 hours.
- A stay or trip belongs to every day its `[timestamp, timestamp + duration)` overlaps. An event ending exactly at midnight does not belong to the next day.
- A note belongs to the day of its `event_time`, whatever its anchor.
- A label belongs to every day its range overlaps; an open label ends at the query end (or now).
- Weather samples and photos belong to the day of `observed_at` / `fileCreatedAt`.
- **Base days** are the days with at least one stay, trip or local note. Every result is a base day.

### Combining filters

- Groups are ANDed per day. Each group may be satisfied by a different event on that day.
- Values inside a group are ORed (`places`, `trip.types`, `labelIds`, `weather.conditions`).
- Constraints inside the `trip` group hold on **one** trip; inside `stay` (with `places`) on **one** stay; inside `weather`, the temperature bounds on **one** sample of the matched condition (a rainy or snowy sample, or a daylight sample of the matched sky). "WALK, at least 10 km" means one 10 km walk.
- Duration and distance use the whole event, not the part clipped to the day. Evidence also reports the clipped part.

| Group | A day matches when |
|---|---|
| `fromDate`/`toDate` | the day is in range |
| `text` | any source on that day contains the text (see below) |
| `places` + `stay` | one stay that day is at one of the places and meets `minDurationSeconds` |
| `trip` | one trip that day meets every trip constraint |
| `labelIds` | one of the labels overlaps the day |
| `hasNote` | true: a local note that day; false: none |
| `weather` | any listed condition holds: RAIN / SNOW when one sample that day has rain (`rain > 0` or a rain/drizzle code) / snow (`snowfall > 0` or a snow code) and is within the temperature bounds; SUNNY (WMO 0–1), PARTLY_CLOUDY (2) or CLOUDY (3) when more than half of the day's daylight samples have that code and one daylight sample of that sky is within the bounds. Only bounds: one sample within them |
| `photos.hasPhotos` | true: Immich has at least one owned asset taken that day; false: it has none |
| `photos.text` | the day has one of the user's own photos among Immich's top smart-search matches (see Photos) |

### Text

- One literal, case-insensitive substring (`ILIKE '%' || :text || '%'` with `%`, `_` and `\` escaped).
- Sources ORed: stay `location_name`, `visit_name`, favorite name, coalesced city and country; note `title` and `content_markdown`; label `name`.
- Each source table is filtered by the text once (rows in the date range whose text matches), and only those rows are joined to days.
- Photo text is the separate `photos.text` field. Typed text in the launcher never goes to Immich by itself.
- No pg_trgm in v1. We benchmark on a multi-year account first (see Performance) and add trigram indexes on the columns that need them only if ILIKE is too slow.

### Weather

- "Rainy day" means at least one of the user's samples that day recorded rain. It does not prove it rained during a particular walk, and the UI says "rain recorded that day".
- Missing samples or fields mean unknown, and unknown never matches a weather filter (no sample is not "dry").
- If weather is disabled on the server, a weather filter returns `sourceStatus.weather = DISABLED` and no days, rather than being ignored. Without a weather filter the search runs normally and only weather evidence is missing.
- There are no negative conditions in v1 ("no rain" would need proof of dry weather the sparse samples cannot give).
- Sky conditions describe the day, so they use most of its daylight samples rather than one: a single clear hour does not make a stormy day sunny. Daylight means the sun is above -0.833° at the sample's place and time, from a low-precision solar position computed in SQL once per sample (an `OFFSET 0` lateral, so the formula is not inlined into every reference; inlined it took 7 s on the seeded account, once per sample 0.54 s). Days with no daylight samples have no sky. If this gets slow on larger accounts, store the flag as a generated column on `weather_samples`.

## Backend

### Package and classes

New package `org.github.tess1o.geopulse.search`:

- `rest/TimelineSearchResource` at `@Path("/timeline/search")` (served as `/api/v1/timeline/search`, no aliases).
- `service/TimelineSearchService`: validates and normalizes the query, runs the day query, applies photo filters, loads evidence. Used by REST, AI and MCP.
- `repository/TimelineSearchRepository`: native SQL for candidate days and evidence.
- `service/TimelineSearchPhotoService`: Immich metadata and smart search at day granularity.
- `model/`: query, request, response, day and evidence DTOs.

### Native image: reflection registration

The release runs as a GraalVM native image, so **every new DTO must be registered for reflection**, including nested classes, records and enums that appear in JSON. Do it in the same change that adds the class, not at the end.

- New `search/SearchNativeConfig` with `@RegisterForReflection(targets = {...})` (pattern: `home/HomeNativeConfig.java`). It lists the query and every nested group (`places` entry, `stay`, `trip`, `weather`, `photos`), the request, response, `Day`, `Evidence`, counts, `sourceStatus` and its enums, the capabilities and text-match responses, the decoded cursor payload, and the photo-cache entry if it is ever serialized.
- New Immich smart-search request and response DTOs go into `immich/ImmichNativeConfig.java`, along with the `/api/users/me` response DTO.
- The compact `searchTimeline` result and any tool-argument DTOs go into `ai/AINativeConfig.java`. The MCP method returns the same DTOs.
- Every new direct `ObjectMapper` call (cursor encode/decode, tool-argument parsing, cache serialization) needs a row in `backend/src/test/resources/reflection/boundaries.tsv` naming the payload classes.
- `ReflectionRegistrationTest` (unit, `make backend-test-unit`) must pass. It walks REST endpoint types and the payloads of every direct `ObjectMapper` call it finds in source (a new call fails until it has a `boundaries.tsv` row). It does not see MCP `@Tool` return types or anything a library serializes for us, so the explicit lists above still apply.
- Native behaviour is verified through the CI Dev Docker Build, since a local GraalVM build is not a faithful check.

### Endpoints

`POST /api/v1/timeline/search`

```text
Request  { query: TimelineSearchQuery, cursor?: string, limit?: int }   // limit default 25, max 50
Response {
  query: TimelineSearchQuery,        // normalized
  timezone: string,
  days: [Day],
  nextCursor?: string,
  sourceStatus: { photos: OK|NOT_CONFIGURED|UNAVAILABLE|AUTH_FAILED|SMART_SEARCH_UNAVAILABLE|SOURCE_LIMIT,
                  weather: OK|DISABLED },
  complete: boolean,                  // false when a time budget stopped the page early; nextCursor continues it
  retryCursor?: string                // only with SOURCE_LIMIT; used by a manual retry, never automatically
  sourceLimitDay?: "YYYY-MM-DD"       // only with SOURCE_LIMIT: the day Immich could not list completely
  approximate: boolean                // true only when photos.text ran through smart search successfully
}
Day      { date, startUtc, endUtc, counts: { stays, trips, notes, photos? }, evidence: [Evidence] }
Evidence { kind: STAY|TRIP|NOTE|LABEL|WEATHER|PHOTO, id?, matched: [group], startUtc?, endUtc?,
           title?, snippet?, latitude?, longitude?, metrics? }
```

- WEATHER evidence: `title` is the condition the sample was counted for (e.g. `RAIN`) when a weather filter matched, so a sample that fits several conditions is named by the one the day matched on; without a weather filter it is null.
- Each kind of evidence is capped per day (5 stays, 5 trips, 3 notes, 5 labels, 1 weather summary, up to 6 photo ids) with a `hasMore` flag. The events that satisfied a filter (the "witnesses") are picked first; remaining slots are filled with other events of the day.
- No exact total; counting all matching days is the expensive path.
- The cursor is opaque and holds `beforeDay`, the resolved `fromDate`/`toDate` (so defaults like "today" do not move between pages), the timezone and a hash of the normalized query. A cursor that does not match the query or timezone is rejected with 400.
- `beforeDay` is the oldest **safely consumed** candidate day: the last returned day when the page is full, otherwise the last candidate fully checked, even if the page has zero days. The first page uses `toDate + 1`.
- End of results is `nextCursor` absent. A page cut short by a time budget has `complete: false` and a `nextCursor`, possibly with zero days; the UI keeps loading.

`GET /api/v1/timeline/search/text-match?text=` returns `{ matches: bool }`: whether a text-only search (default date range) would return a day. It runs the same day query with limit 1 and loads no evidence or photos, so the launcher can call it while typing. Text is validated like `query.text` (400 when blank or over 200 characters).

`GET /api/v1/timeline/search/capabilities` returns `{ weather: bool, photos: bool, photoTextSearch: bool }` so the UI can hide chips that cannot work. `photoTextSearch` comes from a cached probe of Immich smart search (see Photos).

Validation (400 with a field message):
- `version` must be 1; date format and order; `limit`; enum values; text and photo text 1..200 characters.
- Non-negative durations and distances; `minTempC <= maxTempC`; lists at most 20 entries.
- `labelIds` and `FAVORITE` ids owned by the user. A `GEOCODING` id is accepted when the row is the user's own copy or a shared row (`user_id` NULL) that the user's data references, using `GeocodingReferences.referencedByUser` (the visibility rule from #739). Unknown or invisible ids get the same 400, so ids of other users' places are not revealed.
- `CITY` requires `name` and takes an optional `country`, so cities with the same name in different countries stay apart. `COUNTRY` requires `name`.
- `weather.conditions` accepts SUNNY, PARTLY_CLOUDY, CLOUDY, RAIN and SNOW (a list, any of them). `photos.hasPhotos` and `hasNote` accept both values; `photos.hasPhotos: false` cannot be combined with `photos.text`.
- Empty groups and arrays are normalized away before hashing the query.

### Candidate-day SQL

One native query per page (`TimelineSearchRepository.candidateSql`). Each source contributes rows of `(day, flags)`:

- Stays, trips and notes are read once per page, bounded by `[fromUtc, toUtc)` (an interval's effective end `GREATEST(end, start + 1 µs)` must pass `fromUtc`), and each row is expanded to the local days it overlaps with `generate_series` in the profile timezone. Days whose midnight is moved by a DST transition use exact instant bounds from a `midnight_days` calendar instead of a date cast.
- Every row carries bit flags: `BASE` for stays, trips and local notes, plus one bit per filter group it satisfies on its own (`TEXT`, `STAY` for place and minimum duration on one stay, `TRIP` for all trip constraints on one trip, `LABEL`, `NOTE`). So "one trip satisfies all trip constraints" holds by construction.
- Labels add `TEXT`/`LABEL` contributions over the days they overlap. Weather is grouped per day first (`weatherDays`): per-sample bits for precipitation in range, in range, daylight and each asked sky, then RAIN/SNOW need one such sample and a sky needs most daylight samples plus one sample of that sky in range.
- The contributions are combined with `UNION ALL`, grouped by day, and a day is a candidate when `BIT_OR(flags)` contains every required bit (`hasNote: false` requires the `NOTE` bit to be absent). With `photos.text`, days are limited to the smart-search day set. `ORDER BY day DESC LIMIT :candidateLimit`.
- `fromDate` defaults to the user's first stay/trip/note day, `toDate` to today in the profile timezone; both are frozen into the cursor. `:toUtc` is `min(toDate + 1, beforeDay)` at local midnight, so later pages scan less.
- Zero-duration stays and trips belong to the day containing `timestamp`, through the effective end above.
- Only the SQL is written as one statement; the repository builds it from the active groups so inactive groups add nothing.
- Evidence is loaded in a second query for the returned days only.

### Performance

- Existing indexes cover the bounded scans: stays/trips `(user_id, timestamp)`, `idx_timeline_notes_user_event_time`, `idx_timeline_labels_time_range`, `idx_weather_samples_user_observed_at`.
- Stays and trips have no end column, so the lower bound is `timestamp + duration > :fromUtc`, which the `(user_id, timestamp)` index cannot use; a recent date range still reads older rows up to `:toUtc`. Possible fix: also bound `timestamp > :fromUtc - :maxDuration` with the user's longest stay/trip. That `MAX` is itself a scan of the user's rows (no index on duration), so benchmark both before choosing. No fixed cap: a 60-day stay that started 45 days ago still overlaps today.
- Each source is scanned once and expanded only across the days its rows touch (`EXPLAIN` in `TimelineSearchPerformanceIntegrationTest` with `-Dgeopulse.search.explain=true`). Measured on the seeded 5-year account: about 0.1–0.4 s per page for text, trips and their combinations, 0.6–0.8 s for a sky condition, whose daylight is computed per sample.
- No per-day materialized table in v1: edits, timeline rebuilds and timezone changes would all need invalidation.
- Before merge, run `EXPLAIN (ANALYZE, BUFFERS)` on a seeded account with 5+ years of stays, trips, notes and weather for: empty query, text only, text with no match (worst case, scans everything), trip + weather, full combination. Target under 1 s per page. Add a pg_trgm GIN index only on columns where text search exceeds that.

### Photos

Photo predicates cannot run in SQL, and photos never create days, so the service always filters SQL candidate days.

Common rules:
- Immich's `takenBefore` is inclusive, so every bucketing step re-checks `[start, end)` locally on `fileCreatedAt`.
- **Ownership:** keep only assets whose `ownerId` equals the Immich user the API key belongs to (`/api/users/me`, cached), so partner photos and shared albums do not turn days into matches.

**`photos.text` (smart search):**
1. Before the SQL query, call `POST /api/search/smart` through a new `ImmichClient.smartSearch` method and request DTO (the existing `ImmichSearchRequest` has no `query` field). Send `query`, `takenAfter`/`takenBefore` from the query range, `type: IMAGE`, `withExif: true`, `size: 200`, `page: 1`.
2. Immich ranks partner photos too, so the first 200 can contain few owned ones. Keep requesting pages of 200 until 200 owned matches are collected or 3 pages (600 ranked results) have been read. The result is defined as "the user's own photos among Immich's top 600 matches, at most 200".
3. Bucket the owned matches into profile-timezone days. That day set is bound as `:photoDays` (an empty set means no days).
4. Store the day set plus asset ids per day in a new small bounded cache (`TimelineSearchPhotoCache`, 300 s TTL), keyed by user, normalized photo text, resolved range, timezone and Immich config revision. Clear it, the cached Immich owner id and the capability probe whenever Immich settings change (where `ImmichService` already invalidates).
5. If the cache expired between pages, recompute. This is best-effort pagination: a day whose ranking changed may be added above `beforeDay` and missed until the search is rerun. The response sets `approximate: true` and the UI shows "Best photo matches".
6. With `photos.text`, `hasPhotos` is implied and not checked again.

**`photos.hasPhotos`** (both values; `false` keeps the days whose complete answer from Immich holds no owned photo, so a day Immich could not answer for is never called photo-free):
1. Take SQL candidate days in batches (up to 100 candidate days or a 31-day span, whichever comes first).
2. One metadata search for the batch span (all pages), bucketed into days.
3. If that search was truncated, the batch is not complete: split it in half and retry each half. A single day that is still truncated is not an absence, so the request stops with `sourceStatus.photos = SOURCE_LIMIT`, the day that could not be checked, no `nextCursor`, and a `retryCursor` that does **not** move past that day. Unknown days are never skipped, and nothing continues automatically.
4. A complete batch is consumed: its matching days are emitted in order until the page is full; `beforeDay` then points at the last emitted day, so surplus matches in the batch are found again on the next page (the batch is re-fetched, usually from the Immich cache).
5. One budget of about 10 s for the page, checked before every batch and bounding each wait for Immich. When it runs out, return what was found with `complete: false` and `beforeDay` at the last fully checked candidate; if no candidate was checked yet there is no safe place to continue from, so the page reports `UNAVAILABLE` instead of skipping days. Optional photo evidence on unfiltered pages uses the same budget and returns the days without photos when it runs out.
6. The search is not one database transaction: each query opens its own short transaction, so no connection is held while waiting for Immich. A metadata reply without an `items` list is an error (`UNAVAILABLE`), never "no photos", and is not cached; an empty list is a real answer.

**Evidence without a photo filter:** after the page of days is chosen, one metadata search over the page's span adds photo counts and up to 6 asset ids per day. A failure here leaves photo counts out and sets `sourceStatus.photos`; it never fails the search.

**Status mapping:**
- No Immich config → `NOT_CONFIGURED`.
- Connection error or timeout → `UNAVAILABLE`.
- 401/403 → `AUTH_FAILED`.
- Smart search returning an error (machine learning off, model missing) → `SMART_SEARCH_UNAVAILABLE`. An empty smart result is a valid "no matches", not unavailability.
- With an active photo filter, any of these returns no days plus the status, never a result that silently ignored the filter.

Also fix the dropped truncation flag in `ImmichService` (`ImmichService.java:511`, `:535`) so the metadata path can see truncation.

`photoTextSearch` in `capabilities` comes from a cached probe: a smart search with a short fixed query and `size: 1`. Success, including an empty result, means available.

### AI and MCP tool

`searchTimeline`, registered in `ai/tools/ToolRegistry.java` (JSON schema + invoker) and as an annotated method in `mcp/GeoPulseContextMcpTools.java`:

```text
searchTimeline(query: TimelineSearchQuery, cursor?: string, limit?: int /* default 10, max 20 */)
```

- Calls `TimelineSearchService` for the authenticated user only; no friend/target-user parameter.
- Output is a compact view of the same response: per day the date, counts, and at most 3 evidence items per kind with short snippets (notes cut to about 200 characters); `nextCursor`, `sourceStatus`, `approximate`.
- Description tells the model: use it to find days by what happened (text, place, trip type and length, labels, notes, weather, photos); resolve place names with `searchVisitedPlaces` and labels with `listTimelineLabels` first; then use `queryTimeline`, `searchNotes` or `searchPhotos` for details.
- `queryTimeline`, `searchNotes` and `searchPhotos` keep their current contracts.
- Update `quarkus.mcp.server.server-info.instructions` and the AI chat system instructions to mention `searchTimeline`.

## Frontend

### Entry points

- Sidebar: **Search** under Timeline, opening `/app/search` with no query and no inherited Timeline dates.
- Navbar on every signed-in page (`GlobalSearchLauncher.vue` in both navbar variants): a "Search" button on desktop, an icon on narrow screens, opening the launcher in a dialog with inline results. Hidden on `/app/search`, which has its own query field. It replaces the Timeline/Dashboard navbar input and the Location Analytics copy.
- "Find days here" on place, city and country pages, and "Find days with this label" in a label's actions, open the search with that filter.
- Later: Cmd/Ctrl+K opening the same dialog.

### Launcher (`LocationSearchBar.vue`)

The launcher serves two intents, so the list has two labelled sections and every row does one thing. There are no per-row buttons and no modifier keys; an entity may appear in both sections.

- **Find days** opens `/app/search?q=<encoded query>`. Each row is labelled exactly like the chip it adds on the search page (`utils/searchFilterLabels.js`), so the launcher and the page use one vocabulary: `Mentions: "<text>"`, `Visited: <place, city or country>`, `Label: <name>`, `Trip: Walk`, `Weather: Rain`, `Has a note`, `With photos`. Rows:
  - first, `Mentions: "<text>"` (`text`), highlighted by default so Enter opens it. Enter before suggestions arrive does the same. The row is only shown when `text-match` says the search finds a day; if it finds none, the row is left out. If the check fails, the row stays;
  - keyword filters for the typed word (below);
  - up to two of the matching places, cities, countries and labels as typed filters (`places`, `labelIds`).
- **Go to** keeps the existing suggestions (places, cities, countries, labels, pages, settings) and opens their pages.
- Keyword filters: text search only matches names, notes and labels, so words for trip types, weather, notes and photos are offered as filters. Words are matched locally (exact, or a prefix of at least 3 letters) against the movement-type names and the `search.keywords.*` lists of the current language and English: "walk"/"bus" → `trip.types`, "sunny"/"overcast"/"rain"/"snow" → `weather.conditions`, "note" → `hasNote`, "photo" → `photos.hasPhotos`. The photo row only appears when the user's Immich integration is enabled with a server URL and an API key (GeoPulse's own `/integrations/immich`). Shared with the search page in `utils/searchKeywordFilters.js`.
- When no day mentions the text and nothing else matched, Find days offers a single "Browse by filters" row (opens the empty search) instead of a dead end.
- Text check, place search and keyword filters run in parallel and the list is updated once, so rows do not move as answers arrive. With no rows at all the list says "Nothing found for "<text>"".
- Tab closes the list without selecting the highlighted row; the first Escape closes only the list and keeps the text. Focusing the empty field offers "Browse by filters". Weather suggestions are skipped when `/weather/status` says weather is disabled.
- The dialog is one surface: the field is its top row, the results follow. Filter rows show the filter's name muted and its value bold; every row names its type (Place, City, Country, Label, Pages, Settings) at the end, so same-named entries can be told apart. The highlighted row shows ↵. While new rows are looked up the dialog keeps its height and says "Searching…".
- No weather or Immich calls while typing.
- Remove the forced-selection restriction (`force-selection`, `LocationSearchBar.vue:12`) so free text can be submitted.

### `/app/search` page (`views/app/SearchPage.vue`)

- Route `search` under `/app`, title key `nav.items.search`.
- Query state is the URL (`q` = JSON, compact). Back/forward and shared links work; this is the v1 stand-in for saved searches.
- Top: the text field with suggestions, a clear button and a submit arrow (active only while the typed text differs from the applied one), then one row of filter buttons: Dates, Place (with minimum stay duration), Trip (types, min distance, min duration), Weather (sunny, partly cloudy, cloudy, rain, snow, temperature), Photos (all days, with photos, without photos; with photos also the photo text), Label, Note. An active filter shows its value in place of its name, with a remove button; "Clear filters" keeps the text. The text is only shown in its field, not as a chip. Distances, durations and temperatures are typed and shown in the user's units (km or mi, minutes, °C or °F); the query keeps meters, seconds and °C. Editors open next to their button (`Popover`) on wide screens and as a dialog on phones; Escape closes an open list first, then the editor. Weather is hidden when the server has it disabled; the Photos editor says why photos cannot be searched.
- Left: "Recent days" without a query, otherwise the number of days found (or shown, while more can load). Days are newest first under sticky month headings, with infinite scroll through `nextCursor` (keeps loading through `complete: false` pages). On `SOURCE_LIMIT` it stops and shows which day has too many photos to check, with "narrow the date range" and a manual Retry that sends `retryCursor`. A day card shows the weekday and date, a one-line weather summary (icon and temperature), stays, trips, notes and labels, and up to four photos with "+N" for the rest. Things the day does not have are not mentioned. Visits to the same place (same name within 200 m) share a row, each time still leading to its own visit. Evidence that matched carries a check mark; the day's other events follow under a muted "Also that day". Long days are cut to four rows plus three others with "Show N more"; when `hasMore` says the response itself was capped, "More in Timeline" opens the day. The whole card selects the day. A banner shows `sourceStatus` problems and "best photo matches" when `approximate`.
- Right: `TimelineMap` in `TimelineSplitLayout` (`side-start`, resizable, own remembered width). "Hide map" puts it away and is remembered; phones ignore it. While the map is away a selected day offers "Show on map", and the day's data is requested only then. Until a day is chosen the map shows the matched stays, trips and notes of every listed day, from the evidence already loaded (so at most 5 stays and 5 trips per day, and no paths); a day that matched only on weather, a label or photos shows all its located evidence. Without a query the camera frames the newest day with a place ("Centered on …", with "Fit all shown days"); a search frames everything found on its first page. Loading more days never moves the camera. Pointing at a card dims the other days' markers. A marker opens its day, and "All shown days" returns to the overview. A single result opens directly. The Immich control appears when `capabilities.photos` is true and is on by default; it loads photos only for the shown days, and none while the map is hidden. For the selected day the map loads that day by the row's `startUtc`/`endUtc` through the timeline API directly, not through the shared timeline store, whose location-time mode widens and filters days (`stores/timeline.js:147`, `:180`). Never loads years of paths. Clicking a stay, trip or note focuses it on the map (a note opens when the map is hidden or it has no place); "Open in Timeline" goes to `/app/timeline` for that day.
- The field suggests what the launcher does, without "Go to": `LocationSearchBar` with `filters-only`, up to eight places and labels. Choosing a filter replaces the typed text and joins the current query, widening a filter of the same kind (`widenFilter`: lists grow without repeats). "Mentions" applies the text. Enter without a highlighted row submits the text as typed, and lookups still running then no longer open the list.
- Phones show either the list or the map, each full size, with a List/Map switch; a new search starts on the list, which keeps its scroll position while the map is shown. Choosing a day selects it in place; choosing a stay, trip or located note goes to the map and moves focus there. A "Filters · N" button opens a bottom sheet (`SearchFilterSheet.vue`) with every filter and its value, which stays open while several are edited; the page itself shows only the active ones.
- When the applied text is also a keyword filter ("rain", "walk"), the page offers that filter; choosing it replaces the text and widens an existing filter of the same kind.
- Applying a filter keeps text typed but not yet submitted. The selected day is kept in the link (`day=YYYY-MM-DD`), so Open in Timeline and Back return to it. A polite live region announces results. An empty history gets its own message. When Immich could not answer a photo-filtered page (`UNAVAILABLE`), the page shows a Retry that repeats the same request instead of "No days match".
- The Visited dialog will not apply a place that was typed but not chosen, and the weather dialog rejects a minimum above the maximum.
- Note and photo dialogs reuse the existing components. The photo viewer stays mounted and is shown by toggling `visible`, because it loads the photo when `visible` turns true.
- All strings in `en`, `de`, `nl`, `uk`, `zh`. `keys.test.js` only checks English static references and skips router metadata, so also run `locales.test.js` and check `nav.items.search` exists in all five catalogs.

## Tests

Backend integration tests (Quarkus + PostgreSQL), written first per group:

- Day attribution: stay crossing midnight in profile timezone appears on both days; event ending exactly at midnight does not; zero-duration stay at exactly local midnight belongs to that day, including when it equals `fromDate 00:00`; both DST transitions (23 h and 25 h days); profile timezone different from UTC moves an event to the other day; DB session timezone different from the profile timezone does not change results.
- Combining: trip type and min distance on different trips of one day does **not** match; on one trip does. Place and minimum duration on different stays does not match; on one stay does. Rain and temperature on different samples do not match; on one sample do. Text from a note plus weather from a sample on the same day matches.
- Text: matches stay name, favorite name, city, note body, label name; `%`, `_` and `\` are literal; case-insensitive; deleted notes and Memos do not match.
- Ownership: another user's stays, notes, labels and weather never match or appear in evidence; a shared geocoding id referenced by the user's stay is accepted, an unrelated one is rejected.
- Base days: a note-only day is a result; a label-only, weather-only or photo-only day is not.
- Weather: no samples means no match; server weather disabled returns `DISABLED` and no days.
- Pagination: keyset cursor returns non-overlapping pages; cursor from another query or timezone is rejected; resolved default `toDate` stays fixed across pages.
- Photos with a mocked `ImmichClient` (Mockito, as in `ImmichTimelineImportIntegrationTest`):
  - smart-search day set intersects SQL days; an empty smart result gives zero days, not an error;
  - partner photos filling Immich's first page still lead to the user's own lower-ranked matches;
  - smart cache expiry between pages recomputes;
  - `hasPhotos`: a batch with 100 rejected days returns zero days and a cursor that moved; a batch with more matches than `limit` returns them over two pages without loss; a truncated batch is split and retried; a single truncated day gives `SOURCE_LIMIT` and the cursor does not pass it;
  - Immich down with a photo filter returns `UNAVAILABLE` and no days; 401 gives `AUTH_FAILED`; assets of another owner ignored.
- Immich contract test against a small fake HTTP server (Vert.x), because a mocked client cannot prove the request fields, pagination and error parsing of the new smart-search method.
- AI tool through `ToolRegistry` (JSON schema and invoker with a nested query) and the MCP method both return the compact shape and respect limits.

Reflection: `ReflectionRegistrationTest` passes with the new DTOs registered and new `ObjectMapper` calls listed in `boundaries.tsv`.

Frontend (vitest): query ⇄ URL round trip, chip ⇄ query mapping, launcher Enter with and without a highlighted suggestion, result row renders each evidence kind, status banners, `complete: false` keeps loading, `SOURCE_LIMIT` stops loading and only retries on the button. Build must pass.

## Phases inside v1

1. Query model, validation, candidate-day SQL for text, places, trips, labels, notes, weather; REST endpoint; `SearchNativeConfig`; integration tests; performance check.
2. Evidence loading and the `/app/search` page with launcher entry.
3. Photos: metadata evidence, `hasPhotos`, smart search, statuses, capabilities; new Immich DTOs in `ImmichNativeConfig`.
4. `searchTimeline` for AI and MCP, instructions; tool DTOs in `AINativeConfig`.

## Later

- Storing saved searches and using them as filters on Timeline, Dashboard and reports.
- Memos notes, friends' data, AI turning a sentence into a query.
- Per-event weather (weather during that walk), which needs a stay/trip ↔ sample association.
- pg_trgm or full-text search if measurements call for it.
