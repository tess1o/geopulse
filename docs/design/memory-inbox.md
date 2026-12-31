# Memories: a weekly inbox of past moments

Status: agreed design (Claude and Codex, revision 3, after four review rounds); implemented 2026-12-17
Date: 2026-12-17

## 1. Summary

GeoPulse records years of stays, trips, notes, labels and trip plans, but users only see old moments when they go
looking for them (Timeline, Rewind, search). Memories brings them back on its own: a page in the app and an optional
weekly notification with up to five cards such as:

> **This week, 3 years ago** · 14–17 Dec 2023
> **Lisbon, 4 nights.** A 212 km train trip to Porto, and your note "best pastel de nata".
>
> **First recorded visit** · 5 years ago today
> **Japan.** You arrived in Tokyo on 17 Dec 2021.
>
> **Rediscover** · last recorded visit March 2025
> **Café Central.** 23 days with a visit between 2021 and 2025.

Everything is computed when asked, from live timeline data, so it stays correct after a timeline rebuild. The only
new table stores what the user chose to hide. Notifications follow the Rewind notification, are off by default, and
never put place names or notes into external (Apprise) messages.

## 2. Goals and non-goals

Goals:

- High value with no effort: a few good cards a week, never a wall of boring ones; fewer than five when there are not
  five good ones.
- Easy to use on desktop and mobile: one column of cards, one primary action each, one "Hide" menu.
- Correct facts only: dates in the local time where the user was, "recorded" wording for things tracking cannot prove,
  counts that never mix two different businesses.
- Fast: a fixed, small set of queries per page, no per-card queries, no GPS paths, photos loaded after the text.

Non-goals for v1:

- Friends ("you and Anna were here"), Memos notes, AI-written captions, a home-screen card or widget.
- A banner on the Timeline (possible later step).
- A result cache (section 11).
- Localized Apprise text and exactly-once external delivery (section 10.4).

## 3. Decisions taken

| Question | Decision |
|---|---|
| Where it lives | A separate Memories page, `/app/memories`, in the Explore navigation group next to Rewind |
| Delivery | Weekly, Sunday 09:00 in the profile timezone; the page is always available, also with notifications off |
| Memory types | All four in v1: this week in past years, first recorded visits, trip and label anniversaries, rediscover |
| Usual places | Detected automatically from nights and time spent, reusing Rewind's home rule plus a routine-place rule |

## 4. User experience

### 4.1 The weekly edition

An edition is identified by its Sunday: the edition date `D` is the latest Sunday on or before today in the profile
timezone, so the page switches to a new edition at local midnight between Saturday and Sunday. The notification goes
out at 09:00 that Sunday. The edition covers the seven local dates `D .. D+6`: the coming week. The page shows it
until the next Sunday, so a notification and the page it opens always agree. Data corrections (a rebuild, a new note)
still change the edition, because it is computed live.

**Anniversary rule.** A historical local date `h` falls in edition `D` with offset `N >= 1` when
`h.plusYears(N)` is one of `D .. D+6`. `LocalDate.plusYears` maps Feb 29 to Feb 28 when the target year is not a leap
year, so:

- a historical Feb 29 belongs to the week that contains Feb 28 of a non-leap edition year (also when that week ends
  on Feb 28), and to the week that contains Feb 29 of a leap edition year;
- every other date belongs to exactly one edition per year, so adjacent editions never show the same day twice (an
  edition starting Sunday 2032-02-29 does not repeat 2031-02-28, which belongs to the edition of 2032-02-22).

SQL fetches use conservative bounds per offset, `[D.minusYears(N) - 1 day, (D+6).minusYears(N) + 1 day]` widened by
26 hours on each side (section 6.2); the exact rule above is applied in Java afterwards. Weeks across the new year need
no special case.

**What the date `h` is**, per memory type:

| Memory | Date that must match |
|---|---|
| Journey, city visit (section 5.1) | Any local date of the event: it qualifies when it overlaps the week |
| Long single trip, note | Its local start date |
| First recorded visit | The local date of the first stay |
| Named trip, label | Their local start date |

All intervals with a duration are half-open, `[start, end)`. An event's last local date is the local date of the
instant just before its end, so an event ending exactly at Sunday 00:00 does not overlap the week that starts then,
and neither its card dates nor its hide range include that Sunday. Point records (notes, open-ended labels) have a
single date.

A journey longer than a week can therefore appear in consecutive editions. Within a ranking tier, events that start in
the week rank above events that only continue into it, and hiding the memory hides it for all weeks (section 8).

**Labels on the card.** In the current edition, a card says "On this day, N years ago" when today is one of the
anniversary dates of the event's local dates within the week (the card's local dates projected by `plusYears(N)`, so a
14–17 Dec event qualifies on any of those four days, and the Feb 29 rule applies); others say "This week, N years ago" with the exact dates. Previous editions
(section 4.2) never say "today": they show the absolute dates and "N years earlier", where `N` is the card's offset to
its edition.

### 4.2 Page layout

- `AppLayout` + `PageContainer`, like Rewind. Header: "Memories", the edition range ("Week of 14 Dec"), and a settings
  icon that opens the hidden-memories list (section 4.5).
- When Memories notifications are off, a small "Get these weekly" link under the header opens the existing
  notification preferences.
- One column of cards, max width about 720 px on desktop, centred; the same order on mobile. No per-card live maps.
- Cards are ordered by the selection rank (section 7), not by date.
- A "Previous week" link at the bottom loads the previous edition (`?edition=YYYY-MM-DD`). Only past Sundays back to
  the first recorded week are accepted; future editions are refused.

### 4.3 Card anatomy

```
┌──────────────────────────────────────────────┐
│ THIS WEEK, 3 YEARS AGO · 14–17 Dec 2023   ⋯ │  type label + exact local dates, Hide menu
│ Lisbon, 4 nights                             │  headline
│ 212 km train trip to Porto                   │  one line of facts
│ "best pastel de nata"                        │  optional note snippet (max 2 lines)
│ [photo] [photo] [photo]                      │  up to 3 thumbnails, loaded lazily
│ [ Open those days → ]                        │  one primary action
│ First recorded visit to Portugal             │  optional badges merged from other memories
└──────────────────────────────────────────────┘
```

On mobile the photos become a horizontally scrollable row of the same three thumbnails, the primary action is
full-width, and the Hide menu is the `⋯` button (labelled for screen readers). Nothing depends on hover or swipe.
Cards show no photo count. When photos fail to load, the card keeps its text and shows a small retry control instead
of the strip.

Dates on a card are the backend's local calendar dates (`YYYY-MM-DD` strings) and are formatted as calendar dates in
the user's locale, never converted through the profile/location display-mode helpers.

Primary actions:

| Card | Action | Target |
|---|---|---|
| Journey, city visit, long trip | Open those days | `/app/timeline?start=…&end=…&focusTime=…` (section 4.6) |
| Note | Open that day | The Timeline on the note's day; no automatic note focus in v1 (the Timeline's focus parameters cover stays, trips and gaps only) |
| Named trip | Open trip | `/app/trips/:tripId` |
| Label | Open label | The label's range on the Timeline; an open-ended label opens its start day |
| First recorded visit | Open that day | The Timeline on the arrival day, focused on the first stay |
| Rediscover | View visits | `/app/place-details/:type/:id` |

### 4.4 Empty and error states

| State | What the page shows |
|---|---|
| No recorded history | Memories need recorded history; links to import data and to tracking setup |
| Less than one year of history | Anniversaries start one year after the first recorded day (the date is shown); links to Timeline and Rewind |
| Nothing notable this week | Not an empty state: the week itself is told (section 5.5) |
| Nothing recorded in this week of any earlier year | A calm message, the next edition date, and the Previous week link |
| Everything was hidden | "Your hidden memories filtered out this week", with a link to the hidden list |
| Request failed | Error with retry, never presented as "no memories" |

### 4.5 Hiding

Each card has one Hide menu with up to three kinds of choice, each saying exactly what it hides:

- **Hide this memory**: this card's subject in every week and year (section 8.2).
- **Don't show memories from <place / city / country>**: one choice per location the card names. For a saved place it
  hides all versions of that favorite ("all versions of this saved place").
- **Hide memories from <dates>**: offered for event cards, prefilled with the event's local dates and editable; hides
  every event that overlaps that local date range.

Hiding shows an Undo toast; if saving fails, the card comes back with an error. The settings icon opens "Hidden
memories": everything hidden, each with an Unhide button. Nothing in the user's data is deleted.

### 4.6 Opening the Timeline

The Timeline's `start`/`end` query parameters are dates in the profile timezone. For events with a duration, the card
sends the profile dates that cover the event's real UTC interval: `start` = profile date of the event start, `end` =
profile date of the instant just before the event end, so an event ending at midnight does not add a day. Events
without a duration (notes, open-ended labels) use the profile date of their instant for both and send no
`focusTime`. Stays add `focusTime` (the stay start);
when a rebuild has moved the start, `focusTime` finds nothing and the user still lands on the right range. No new
route contract.

## 5. Memory types

All fetches use the bounds of section 4.1. Section 11 lists how they are batched into a fixed number of statements.

### 5.1 This week in past years

Sources, for all offsets at once:

- stay projections (id, start, duration, coordinates, favorite version id, favorite history id, geocoding id, display
  name, city, country) for each offset's place context, `[window start - 90 days, window end + 90 days]`, including the
  stay in progress at the context start. These are the same stays the place context uses (section 6.1);
- geometry-free timeline trips (start, duration, distance, movement type, start and end coordinates) for the union of
  the conservative windows (standalone long trips are discovered here) and the **full** interval of every preliminary
  stay-based event, deduplicated by id, so a journey's facts cover the whole journey and not only the part in the week;
- local notes (`timeline_notes`, not deleted), labels and named trips, each in one statement, for the union of the
  windows and the full intervals of the preliminary events. Only those whose own start matches the edition become
  noted-moment or anniversary candidates; ones that started earlier but overlap a qualifying event enrich it (snippet,
  user title, rank) and protect it from routine suppression.

Events:

1. **Journey**: a run of stays away from home (section 6.1) that overlaps the week. One card per journey, with its
   destination, nights away, farthest distance, and the main movement types and distances of its trips. A journey cut
   off by the end of the loaded context is shown as "at least N nights"; it is never presented as complete.
2. **City visit**: consecutive stays in one `(country, city)` that is not the home city at that time, at least 2 hours
   in total over stays that are neither routine places (section 6.1) nor within 5 km of home, overlapping the week. The
   distance decides next to the name because providers and languages spell one city differently ("Ternopil, Ukraine",
   "Тернопіль, Україна"). Consecutive stays at one place without a known city count the same way, as a `PLACE_VISIT`
   named after the place.
3. **Noted moment**: a note whose local date matches. A note is notable on its own, also at home or at work: the user
   wrote it. A note without a location has no place and uses the profile timezone.
4. **Long trip**: a single timeline trip of at least 100 km whose local start date matches and that does not run
   between two different routine places (a long commute). A loop from home back home, such as a 150 km bike ride,
   is a memory. Its ends are the stays just before and just after it.

The card's dates and facts always describe the whole event. A year with none of these produces no card. Photos never
decide whether a year or an event qualifies; they only decorate cards that qualified on local data (section 9).

### 5.2 First recorded visits

One grouped query over the user's whole history for countries and one for cities (keyed by `(country, city)`, never by
city alone), selecting the earliest stay start per group; then one query fetches those earliest stays' coordinates,
ties broken by stay id. A first visit is a candidate when its local date matches the edition by the rule of section
4.1. The anniversary is found only after the all-history minimum, never by searching the window first.

Rules:

- Wording is "first recorded visit", with the hint "in your recorded history"; the data only shows the earliest
  tracked stay. Gaps from piecemeal imports are a documented limitation, not handled by extra rules.
- Skip the city and country of the home at that date (section 6.1), and any first visit within 5 km of that home.
- The first city and first country of one journey become one card ("first recorded visit to Japan" headline, Tokyo as
  the arrival city), or badges on that journey's card when the journey is also in the edition (section 7).
- Stays without geography do not count.

### 5.3 Trip and label anniversaries

- Named trips that start in the windows and are taken (status not UPCOMING or CANCELLED; the same predicate as
  `TripRepository.findTakenStartingBetween`, in one batched statement). Uses the trip start index.
- Timeline labels that **start** in the windows. Not the existing overlap query: a years-long label would recur every
  week. Past labels count; the active flag does not matter.
- Trips and labels have no stored destination. Their **date anchor** and their **headline place** are separate:
  - the start anniversary uses the timezone of the stay covering (or last before) the trip's or label's start: the
    place the user left from. Without such a stay, the profile timezone. A trip leaving Boston at 19:00 on 12 Dec is a
    12 Dec anniversary even though it is already 13 Dec in Tokyo;
  - the headline place and the locations to hide come from the journey assigned to them (section 7), else from the
    overlapping stays' longest-dwell city that is not the home city, else none.
- Incomplete ranges (open end) say "started" rather than claiming a duration.

### 5.4 Rediscover

One grouped query over the user's history, grouped by place identity:

- the favorite version (`favorite_locations.id`) when the stay has one, with that version's name;
- otherwise the geocoding location id.

Counts never span favorite versions: a version split can be a different business at the same address, or even new
coordinates (V36.104.0, `FavoriteHistoryService.applySplit`), so "Café B, 21 visits" must not include Café A's 20. A
renamed favorite therefore splits its counts; that is accepted.

Per place, computed in the profile timezone: distinct local visit dates, first visit date, total duration, and the
start and **end** of the last stay (`MAX(timestamp + stay_duration)`; the existing place statistics return the last
start, which is wrong here). A place is a candidate when:

- its last recorded end is more than 12 calendar months before the edition date, and
- it has at least 5 visit dates, or at least 12 hours over at least 2 visit dates, and
- those visits fall in at least 3 different weeks, so it is a place the user went back to, not one hotel stay (a
  single overnight stay already covers 2 dates and 12 hours), and
- it is not hidden.

Candidates are ordered by a stable hash of `(user, place key)` with the key as tie-break; `editionNumber` counts weeks
since 1970-01-04. Starting at index `editionNumber mod count` and wrapping around, the first five candidates in that
order are checked against the place context at their last visit (section 6.1): a candidate is skipped when it was the
home or a routine place at its last visit, `homeAt(lastVisit)` / `isRoutineAt(place, lastVisit)`. The first one that
passes is the edition's rediscover card; if none of the five passes, the edition has none. The five context windows
are added to the coalesced stay statement (section 11), so this adds rows, not statements. A café visited every
Saturday for six months stays eligible (it is rarely among the top 3 by time), and so do four weekend trips to the same
cabin.

One rediscover card per edition at most. No delivery history is stored, so repeats are possible when the candidate set
changes, and a single eligible place recurs every week until hidden.

Wording: "Last recorded visit: March 2025", "23 days with a visit". Never "you haven't been back".

### 5.5 The week itself

An edition without a memory of its own (no card but a rediscover one) starts with one `WEEK` card: the edition's seven
dates, in the profile timezone, in the most recent earlier year with a stay or trip in them. It tells the number of
places other than home, the distance and main movement type of the trips, the farthest distance from home, up to three
named places, and the longest visit of at least 30 minutes to a place that was not routine. It has no headline; the
client words it ("Your week a year ago").

- Hiding: its MEMORY key is `week:<first date>`. Stays at a hidden place, city or country are left out, and then also
  the distance, which would tell of the way there. A DATES or EVENT rule touching the week leaves out that year, and so
  does a week of which only home is left; the year before is tried next. When nothing is left because of the rules,
  `hiddenCount` is at least 1, so the page says that everything was hidden.
- It never triggers a notification: every week has one.

## 6. Places, homes and time zones

### 6.1 Shared place context

Rewind's `ReplayJourneys` finds home as the place with the most local 03:00 nights (in the one zone it is given, the
profile timezone) within 90 days either side of a departure, ignoring stays already identified as away; a journey is a
run of stays more than 50 km from that home. Places are keyed by favorite **version** id, then geocoding id, then a
coordinate bucket (`ReplayJourneys.placeKey`).

Memories shares this through a public `digest.service.PlaceContext`, built from one list of stay projections.
`DigestReplayService` keeps calling `ReplayJourneys` directly; both use the same detector:

- `rawJourneys()`: Rewind's journeys with Rewind's identity policy and profile-zone nights; the existing replay tests
  stay green unchanged. One fix applies to Rewind too (owner decision, 2026-12-17): a move to a home more than 50 km
  away used to be one open journey from the old home (a year in the new city came out as a 365-night journey). Now,
  while a run of away stays is extended, home is looked up again around each later stay; once that stay is near the
  home found there, the run is a move and not a journey, and later trips leave from the new home.
- `homeAt(t)`: Rewind's home rule, counting every stay (no stays left out as away), so a long holiday or a move does
  not hide where the user lived.
- `isRoutineAt(placeKey, t)` (Memories only): over 90 days either side of the start of `t`'s local day (computed once
  per day), clipping dwell and visit dates to that
  window, the home at `t` plus the top 3 other places by total time among places with visits on at least 6 distinct
  local dates spanning at least 28 days. A two-week hotel stay cannot qualify; work, gym and parents' place do. It uses
  the same place keys as home.
- Memories drops an inferred journey only when **all** its away stays are routine at their time and it has no note,
  label or named trip; the dominant destination alone does not decide.
- Only the home city at a time is suppressed as a whole city. Other cities are judged by their non-routine stays
  (section 5.1).

History-wide identity (favorite history id) is used only for "Don't show this saved place" (section 8).

Performance fix: `homeAround` rescans the stay list from index 0 on every lookup, so a long input is quadratic. The
shared version keeps a sliding window with running per-place night totals: stays enter and leave the totals as the
window moves, and stays newly identified as away are subtracted. Memories calls it with bounded contexts (one per
offset and one per checked rediscover candidate, overlapping windows coalesced), never with the full history.
Measured on a synthetic history of 9 stays a day (`ReplayJourneys.find`, warm JVM): 189 ms → 8 ms for a 190-day
context, 777 ms → 10 ms for 545 days (a yearly Rewind), 4.9 s → 53 ms for 10 years. A randomized test compares the
window with the old full scan, including ties and where home is.

### 6.2 Local dates

Fetch bounds are widened by 26 hours on each side (the largest gap between UTC offsets, as the frontend's location-day
padding). Preliminary candidates (not context stays) then get the timezone of their **date-anchor** coordinate in one
batched call to `LocationTimezoneService.resolve`: the arrival stay for journeys, first visits and city visits; the
start coordinate for long trips; the departure stay for named trips and labels (section 5.3); the note location for
notes. Unresolved coordinates, notes without a location, and servers with the feature off fall back to the profile
timezone, and the card's date tooltip says so. The matching date of section 4.1 is computed in that zone.

Order of work: stays and preliminary events → trips and annotations for their intervals → one timezone batch → exact
anniversary filter → clustering (section 7). Location resolution never depends on the final clusters.

Example: a Tokyo stay at 01:00 on 13 Dec 2025 is 12 Dec in a Honolulu profile. Its card belongs to the edition whose
week contains 13 Dec, and says 13 Dec.

## 7. Clustering, hiding and selection

1. **Candidates**: all memories of section 5, each with its stable subject keys and location identities (place key,
   favorite history id, `(country, city)`, country).
2. **Clusters**, without transitive chaining:
   1. a named trip and the label it references are one cluster;
   2. each journey joins at most one named trip or label cluster, the one it overlaps most (ties: earlier start, then
      lower id); unassigned journeys form their own clusters;
   3. city visits, long trips, notes and first visits join the cluster whose interval contains them; when several do,
      the one with the shortest interval, then the earlier start, then type order (named trip, label, journey), then
      lower id. If none, they stay their own cluster. A first visit with no parent remains a standalone first-visit card;
   4. every stay and trip counts once in a cluster's facts;
   5. a named trip or label longer than 31 days is a period of life ("Year abroad"), not an event: it takes in nothing
      but its own linked trip or label, otherwise it would headline every memory of that period.
   Headline: named trip > label > journey > city visit > long trip > note; a standalone first visit uses its country or
   `(country, city)`, a rediscover card its place name.
3. **Hide**, on whole clusters: a cluster is hidden when any constituent's subject key matches a MEMORY rule, any
   constituent event's target and local dates match an EVENT rule, any constituent's location identity matches a
   PLACE, CITY or COUNTRY rule, or the cluster's local dates overlap a DATES rule (section 8). A Kyoto EVENT hide
   therefore still hides the card after the Kyoto journey merges into a named trip headlined Tokyo.
4. **Rank** each cluster by the best tier among its parts:
   1. a user-authored name or note;
   2. a first recorded visit to a country;
   3. a journey, by nights away then distance;
   4. a first recorded visit to a city;
   5. city visits and long trips, by duration then distance;
   6. the rediscover card.
   Within a tier, clusters that start in the week rank above clusters that only continue into it.
5. **Pick** at most 5, at most 1 per headline place and at most 1 rediscover, ties broken by historical date then
   subject key. No quota per year and no forced mix of types.
6. **Enrich** only the picked cards (timezones are already resolved; photos load in the frontend).

Photo availability never changes the order.

## 8. Hidden memories

### 8.1 Table

```sql
CREATE TABLE memory_hidden (
    id           BIGSERIAL PRIMARY KEY,
    user_id      UUID         NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         VARCHAR(16)  NOT NULL,         -- MEMORY, EVENT, PLACE, CITY, COUNTRY, DATES
    subject_key  TEXT         NOT NULL,         -- section 8.2, canonical encoding
    label        VARCHAR(500) NOT NULL,         -- shown in the hidden list, captured when hidden
    date_from    DATE,                          -- EVENT and DATES only: local dates, inclusive
    date_to      DATE,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_memory_hidden_kind
        CHECK (kind IN ('MEMORY', 'EVENT', 'PLACE', 'CITY', 'COUNTRY', 'DATES')),
    CONSTRAINT chk_memory_hidden_dates CHECK (
        (kind IN ('EVENT', 'DATES') AND date_from IS NOT NULL AND date_to IS NOT NULL AND date_from <= date_to)
        OR (kind NOT IN ('EVENT', 'DATES') AND date_from IS NULL AND date_to IS NULL))
);
CREATE UNIQUE INDEX uq_memory_hidden ON memory_hidden (user_id, kind, md5(subject_key));
```

City and country names can be 200 and 100 characters long, so keys are `TEXT` and uniqueness uses an `md5` of the key.
The unique index also covers lookups by user. A user has at most a few hundred rows; the page loads them all once.

### 8.2 Subject keys

Subjects with their own persistent ids are hidden exactly (MEMORY). Inferred events have no stable id, because a
rebuild replaces stays and can move an event's start or change its grouping, so they are hidden by what the user saw:
the event's target and the local dates (EVENT). The target is the destination `(country, city)` when known, else the
destination's place key (favorite version, geocoding id or coordinate bucket, as in section 6.1); there is no global
"trip" target. An EVENT rule hides any later constituent event with the same target that overlaps those dates, which
survives a rebuild that shifts the start across midnight or regroups the stays. A correction that moves the event to
another target or to dates that no longer overlap creates a new memory; that is accepted.

Encoding: every key is a kind-specific prefix followed by its components, each percent-encoded and joined by `:`, so
separators never appear inside a component. EVENT keys end with `@<from>/<to>`, the same dates as `date_from` and
`date_to`; matching uses the target part before `@` and the date columns, never the display label.

| Subject | Kind | Key |
|---|---|---|
| Journey, city visit, long trip | EVENT | `city:<country>:<city>@<from>/<to>` or `place:<place key>@<from>/<to>` |
| Note | MEMORY | `note:<id>` |
| Named trip / label | MEMORY | `trip:<id>` / `label:<id>` |
| First recorded visit | MEMORY | `first-country:<country>` / `first-city:<country>:<city>` |
| Rediscover | MEMORY | `rediscover-fav:<version id>` / `rediscover-geo:<id>` |
| Saved place / geocoded place | PLACE | `favhist:<history id>` / `geo:<id>` |
| City / country | CITY / COUNTRY | `city:<country>:<city>` / `country:<country>` |
| Date range | DATES | `dates:<from>/<to>` |

Keys never contain the edition or the "years ago" offset. "Hide this memory" on a merged card stores the headline's
subject; since hiding is applied to whole clusters, any hidden part hides the card in later weeks too.

## 9. Photos

Photos are optional decoration, loaded by the frontend after the cards render. The existing Immich search stays as it
is (its callers rely on the complete filtered total for Load more). A new, dedicated preview path:

- `GET /api/v1/memories/photos?start=…&end=…` returns at most 3 photos for the interval and no total. Server side,
  `ImmichService.previewPhotos` searches with a small page size (50), stops after 3 photos pass the existing filters,
  after 2 pages, or after a 4-second deadline, whichever comes first, and has its own small cache keyed by user and
  interval;
- the frontend requests previews only for cards in or near the viewport, at most 2 at a time, at most 15 thumbnails per
  edition; each newly visible batch has its own 6-second deadline, after which that card shows the retry control and
  the request is aborted. Cards not yet visible are not loaded, not failed. Thumbnails reuse the existing thumbnail
  endpoint, also through the 2-request limit.

Cards never wait for Immich, and the notifier never calls Immich or Memos.

## 10. Backend

### 10.1 API

| Method | Path | Purpose |
|---|---|---|
| GET | `/api/v1/memories?edition=YYYY-MM-DD` | The edition's cards; `edition` defaults to the current one and must be a past or current Sunday |
| GET | `/api/v1/memories/photos?start=…&end=…` | Photo preview for one card (section 9) |
| GET | `/api/v1/memories/hidden` | The hidden list |
| POST | `/api/v1/memories/hidden` | Hide `{kind, subjectKey, label, dateFrom?, dateTo?}`; idempotent on the unique key |
| DELETE | `/api/v1/memories/hidden/{id}` | Unhide |

Response of the first:

```json
{
  "editionDate": "2026-12-13",
  "current": true,
  "nextEditionDate": "2026-12-20",
  "historyStart": "2019-03-02",
  "generatedAt": "2026-12-17T08:12:00Z",
  "hiddenCount": 1,
  "cards": [{
    "key": "city:Portugal:Lisbon@2023-12-14/2023-12-17",
    "type": "PAST_WEEK",
    "yearsAgo": 3,
    "startsInWeek": true,
    "localStart": "2023-12-14", "localEnd": "2023-12-17", "timezone": "Europe/Lisbon", "timezoneFallback": false,
    "headline": "Lisbon",
    "facts": {"nights": 4, "nightsAtLeast": false, "distanceKm": 212, "movementType": "TRAIN", "farthestPlace": "Porto"},
    "note": {"id": 55, "snippet": "best pastel de nata"},
    "badges": [{"type": "FIRST_COUNTRY", "name": "Portugal"}],
    "photoWindow": {"start": "2023-12-14T00:00:00Z", "end": "2023-12-18T00:00:00Z"},
    "action": {"type": "TIMELINE", "start": "2023-12-14", "end": "2023-12-17", "focusTime": "2023-12-14T15:20:00Z"},
    "hideTargets": [
      {"kind": "EVENT", "subjectKey": "city:Portugal:Lisbon@2023-12-14/2023-12-17", "dateFrom": "2023-12-14", "dateTo": "2023-12-17", "label": "Lisbon, Dec 2023"},
      {"kind": "CITY", "subjectKey": "city:Portugal:Lisbon", "label": "Lisbon"},
      {"kind": "DATES", "subjectKey": "dates:2023-12-14/2023-12-17", "dateFrom": "2023-12-14", "dateTo": "2023-12-17", "label": "14–17 Dec 2023"}
    ]
  }]
}
```

Card types: `PAST_WEEK`, `FIRST_VISIT`, `ANNIVERSARY`, `REDISCOVER`. The backend returns facts, not sentences; the
frontend builds the text with i18n in the five languages.

### 10.2 Modules

- `memories` package: `MemoriesResource`, `MemoriesService` (orchestrates), `MemoryCandidateRepository` (the batched
  statements of section 11), `MemorySelector` (pure clustering, hiding and ranking, unit-tested), `MemoryHiddenRepository`,
  `MemoriesNotificationService`.
- `digest.service.PlaceContext` (section 6.1), used by `DigestReplayService` and `MemoriesService`.
- `ImmichService.previewPhotos` (section 9).
- Notification plumbing: `NotificationType.MEMORIES_READY`, `NotificationSource.MEMORIES`, `memoriesEnabled` and a
  `memories` channel in `NotificationPreferences`, the preferences DTOs, request, normalisation and validation.
- Native image: every new DTO, record and nested class that is serialized to or from JSON (the edition response, card,
  facts, badges, note, photo window, action, hide target, hidden-memory request and response, photo preview response)
  is listed in a new `memories.MemoriesNativeConfig` with `@RegisterForReflection(targets = {...})`, like
  `home.HomeNativeConfig`. `NotificationPreferences` and its DTOs are already registered in
  `NotificationsNativeConfig`; changed classes stay registered there.

### 10.3 Notifier

`MemoriesNotificationService`, scheduled every 15 minutes with `SKIP` concurrency, not `@Transactional` itself:

1. For each active user with `memoriesEnabled`: compute `D` in the profile timezone. Due when local now is in
   `[D 09:00, D+1 09:00)`: Sunday 09:00 with catch-up until Monday 09:00 after downtime.
2. Skip when the dedupe key `memories:<userId>:<D>` already exists, or when an in-process memo says this user's
   edition `D` was found empty less than one hour ago. Both checks happen before any memory query. Memo entries expire
   after one hour and are purged when their due window ends, so a note or import made on Sunday morning still counts,
   at the cost of at most one recomputation per hour while due.
3. Build the edition in the user's own transaction, from local data only (no Immich, no Memos).
4. If at least one card: publish with the generic text and metadata `{editionDate, count, targetRoute:
   "/app/memories?edition=<D>"}`; otherwise record the empty result in the memo.
5. A failure for one user is logged and does not affect the others.

The dedupe key holds the edition date, so a timezone change in the middle of a week does not deliver the same edition
twice.

### 10.4 Notification text and delivery

- In-app: `notificationDisplay.js` gets `MEMORIES_READY` with a title key and a message key with `count`. The display
  resolver gains a resolved `message` (today it resolves title and action only), and every in-app surface uses the
  resolved title and message: the bell, the notifications page, the toast and the browser notification.
- Apprise: generic English text, "You have 3 memories this week" / "Open GeoPulse to see them". This is a deliberate v1
  choice; the user's UI language is stored (`UserUiPreferences.language`) and can be used later. No place names, notes
  or photos.
- Delivery is best effort, as for Rewind today: the publisher sends Apprise before recording the notification, a
  failed send is recorded and not retried, and two instances could both send. Documented, not changed in v1.

## 11. Performance

Statement budget for building one edition (10 statements, asserted at most 12), excluding authentication, loading the user, and the notifier's dedupe check
and write:

| # | Statement (in execution order) |
|---|---|
| 1 | History bounds over every locally notable source: stays, timeline trips, undeleted notes, taken named trips, labels (scalar aggregates or a `UNION` in one statement); used for the offsets and the empty states |
| 2 | Hidden rules |
| 3 | Rediscover aggregates |
| 4 | Stays for all contexts (each offset's window and the checked rediscover candidates' windows, coalesced), with each context's preceding stay, in one statement over a `VALUES` list of windows |
| 5 | Timeline trips for the windows and the full intervals of preliminary events |
| 6 | Notes for the windows and the full intervals of preliminary events |
| 7 | Labels for the windows and the full intervals of preliminary events |
| 8 | Named trips for the windows and the full intervals of preliminary events |
| 9 | First visits: the earliest stay per country and per city with its coordinates (minimum times by hashing, then those stays by time) |
| 10 | Timezones of preliminary candidates (one `LocationTimezoneService.resolve` call) |

Targets, to be measured on a 10-year fixture (about 40,000 stays, 40,000 timeline trips, 500 notes) after a warm-up
request (warm database and JIT, no result cache): p95 under 500 ms warm and under 2 s on the first request after
start, the statement count above, zero reads of `timeline_trips.path` or `gps_points`. These are targets, not
measurements; the statement count is asserted in a test, the timings are measured by hand and recorded in this
document. The heaviest statements are the all-history aggregates (3, 9) and the contexts (4).

Measured (2026-12-17, `MemoriesPerformanceTest`, Testcontainers PostgreSQL on a laptop): a ten-year history of 36,000
stays, 33,000 trips and 500 notes, 21 editions across 2025. First build 591 ms, warm median 287 ms, warm p95 450 ms;
10 statements for every edition. Run together with other integration tests on the same laptop, a later run measured
673 ms first, 365 ms warm median and 492 ms warm p95: within the targets, with little margin on p95. The first version measured 1,010 ms median: city visits checked the routine rule for
every run of the loaded contexts before checking whether the run was near the week (620 ms), and the first-visit and
rediscover queries sorted every stay (`DISTINCT ON`, repeated `COUNT(DISTINCT)`). The fixes: the cheap window check
first, a binary search for the routine window and local days computed once per stay, first visits by hash
aggregation in one statement, rediscover aggregated per day before per place.

If the fixture misses the targets: profile, then optimize the measured bottleneck. Any cache is designed only then,
with a key and expiry that cover all its inputs (including favorite city and country edits, which change geography
without a rebuild).

## 12. Frontend

- Route `/app/memories` (lazy), nav entry in Explore next to Rewind, i18n in en, de, uk, nl, zh (`memories.*` in a new
  locale file per language, plus `nav.items.memories`, the notification display keys and the profile block).
- `views/app/MemoriesPage.vue`: edition loading and states, previous and this week, "Get these every Sunday" link
  when the notification is off, the hide flow with an inline Undo in place of the card, the date-range dialog for
  DATES rules, and the photo viewer.
- `components/memories/MemoryCard.vue` (anatomy, Hide menu as a popup menu, main action),
  `MemoryPhotoStrip.vue` (preview endpoint once the card is near the viewport, thumbnails through a page-wide limit
  of 2 requests, a 6-second deadline per card then a retry control), `HiddenMemoriesDialog.vue`.
- `stores/memories.js` (edition, hidden rules, photos; the shared request limiter) and `utils/memoryText.js` (card
  wording, "On this day" with the Feb 29 rule, calendar-date formatting, links).
- Notifications tab in the profile: a Memories block like Rewind's (enable, in-app, Apprise channel).
- Notification display: `MEMORIES_READY` titles and messages come from the catalog with the `count` metadata; the
  resolver now returns a `message`, used by the bell, the notifications page, the toast and the browser notification.
- Verification: build + vitest (`memoryText.test.js`, `memories.test.js`, `MemoryCard.test.js`,
  `MemoriesPage.test.js`, `notificationDisplay.test.js`).

## 13. Testing plan

Integration tests first, each failing before its implementation (QuarkusTest, Testcontainers PostgreSQL):

1. Past week: a journey 3 years ago in the week produces one card; a journey that started 5 days before the week and
   continues into it qualifies and shows the full journey's facts, and its note written before the week is its
   snippet; a routine week (home and work only) produces none; a note at home produces a card; a standalone 150 km
   trip with no other event produces a card; an edition of 28 Dec finds an event on 2 Jan; an event ending exactly at
   Sunday 00:00 is not in the week starting then. History bounds: a user with only notes gets note cards and no
   "no history" state; a note older than the first stay counts towards the offsets.
2. Feb 29 and adjacent weeks: editions 2032-02-22 and 2032-02-29 do not both show a 2031-02-28 event; a non-leap
   edition ending on Feb 28 includes a historical Feb 29; a leap edition containing Feb 29 includes a historical Feb 29
   and not a historical Feb 28 that belongs to the previous week.
3. Local dates: the Tokyo/Honolulu case of section 6.2 lands in the right edition; a named trip leaving Boston at
   19:00 on 12 Dec for Tokyo is a 12 Dec anniversary.
4. First visits: first recorded country and city anniversaries; the home city is skipped; city keys use city and
   country; a first visit with no journey in the edition stays a standalone card.
5. Anniversaries: a named trip starting in the week, a label starting in the week, a long overlapping label that does
   not recur, a cancelled trip skipped, a trip with its label merged into one card, a journey assigned to the named
   trip it overlaps most.
6. Rediscover: eligibility by last end (a stay crossing the 12-month cutoff is not eligible), visit-date threshold,
   favorite versions not merged, a former home and a former workplace (routine at their last visit) skipped, a
   Saturday café and a cabin visited on four weekends kept, rotation stable for an edition; the check inspects
   `min(5, count)` distinct unhidden candidates, wraps around the end of the order, handles fewer than five
   candidates, and leaves the edition without a rediscover card when only a sixth candidate would pass (accepted).
7. Place context: routine detection (work qualifies, a two-week hotel does not), a home that moves over time, a
   journey dropped only when all its away stays are routine; the existing replay tests unchanged.
8. Hidden: each kind hides what it says; a hidden first-country subject hides the journey card it merged into; a muted
   city hides a cluster whose headline is a named trip; an EVENT hide still applies after a timeline regeneration that
   moves the journey's start across midnight; a Kyoto EVENT hide still hides the card after the journey merges into a
   named trip headlined Tokyo; an event without a city is hidden by its place key; a 200-character city name hides
   correctly; two notes on the same day and place are hidden separately.
9. Notifier: fires once on Sunday 09:00, catches up on Monday 08:00, not on Monday 09:00; nothing for an empty edition;
   an edition found empty at 09:00 is delivered after a note is added at 10:00, at the next check after the memo
   expires; no Immich call; Apprise text has no place names; opt-in default off.
10. Photos: the preview stops after 3 photos, 2 pages or the deadline; the existing search's totals are unchanged.
11. Performance: a fixture test asserting the statement count of section 11 (Hibernate statistics) and logging
    timings; the p95 measurement itself is manual on the 10-year fixture.

## 14. Implementation plan

1. `PlaceContext` extraction with the sliding-window home lookup and the routine predicate; replay tests green.
2. Hidden table migration, repository and endpoints.
3. Candidate statements and `MemorySelector`, type by type in the order of section 13, each test first.
4. `GET /api/v1/memories` and the edition rules.
5. Photo preview path.
6. Notification type, preferences, notifier, resolved notification message.
7. Frontend page, card, hide flow, settings block, translations.
8. 10-year fixture measurement; record results in this document.

In every step: each new DTO gets registered for reflection in `MemoriesNativeConfig` (section 10.2) in the same change
that adds it, and the final check before hand-off greps the `memories` package for serialized classes missing from
that list. Native fixes are verified through the CI Dev Docker Build, since local GraalVM native builds are not
faithful to CI.

## 15. Decisions confirmed by the owner (2026-12-17)

1. Notifications use local GeoPulse data only; a moment that only has photos never triggers one.
2. Routine places are the home plus the top 3 by time among places visited on at least 6 dates, in a window of 90 days
   either side.
3. Rediscover needs 5 visit dates, or 12 hours over at least 2 dates, and 12 months since the last recorded visit, and
   skips places that were home or routine at their last visit.
4. A place the user stopped visiting for a painful reason is handled by the card's "Don't show memories from <place>";
   no blanket rule (skipping every place with a night would also drop good memories, such as a cabin visited on
   weekends).

## 16. Revision 4: making editions less dull (2026-12-17)

The owner found the first UI "boring and dull" on real data. Claude proposed a redesign, Codex reviewed it against the
code, and the owner decided the Rediscover rule. Changes:

Content
- **Rediscover only places the user made their own**: a favorite, or a geocoded location the user edited
  (`reverse_geocoding_location.user_id` set). A provider's unedited building ("Офісний центр (вулиця …)") never comes
  back by itself (owner decision).
- **Rediscover spacing**: a place can come up only in editions where `(editionNumber − phase(user, place)) mod 4 = 0`,
  with a stable hash phase, before rotation. The same place never fills week after week; a week without one stays
  without one. No delivery state.
- **City visits split at tracking gaps** as long as those that split journeys (3 days): separate visits are no longer
  told as one.
- **Visit names**: a stay's own `visit_name` is its name wherever Memories names places.
- **Names**: a provider's `Name (address)` (the geocoding formatter's format) is split into a headline and an address
  line; names the user chose are kept whole.
- New facts: `distanceFromHomeKm` (straight line from the home at the time), `places` (up to 3 named places of the
  event by time: names the user chose, or provider names that hold more than an address), and `lead`.

Presentation
- Header and cards share one 960 px column: kicker, "This week in your past" (or the week with its year in older
  editions), and "N memories from 2019 – 2023" counted from the cards shown. No year strip: the server only knows the
  cards it picked.
- The first card is shown large only when `lead`: a named trip or label, a note, a first visit, a journey with a
  night away, or a city visit with 4 hours not at routine places. A place to rediscover or a lone long trip never
  leads. Two columns only for three to five cards; one column on mobile.
- One colour family and icon per kind (journey, city visit, personal, first visit, rediscover) from theme tokens with
  dark variants; colour marks icons and media only, text keeps the text colours. The kind is always named in text.
- The lead's media is decorative (`aria-hidden`): a schematic home → destination line when the distance from home is
  known, the country flag for a first visit, or the kind's icon. No map tiles: `/osm/tiles` proxies public OSM and the
  app's maps default to vector styles, so tiles would bypass a user's own map provider and need attribution.
- Whole sentences per locale tell only what the facts say ("You spent 4 nights away. 7,000 km of travel recorded,
  mostly by plane. 3,456 km from home."), with plural forms tested for Ukrainian; distances follow the user's unit.
- Country flags reuse `utils/countryFlags.js` and the bundled sprite; unknown countries show none.
- Weather is deferred: one temperature over a multi-day journey is not well defined.

Measured after the changes (`MemoriesPerformanceTest`): 10 statements per edition, first 738 ms, warm median 340 ms,
warm p95 411 ms.

## 17. Revision 5: no empty weeks (2026-12-31)

On the owner's data 23 of 35 editions were empty, and most cards of a second instance were wrong.

- The week itself is told when nothing in it stands out (section 5.5, owner decision: mandatory instead of the empty
  state).
- Home is also recognised by distance, and visits to places without a city count (sections 5.1 and 5.2).
- "Made their own" means that the user **named** the address: `reverse_geocoding_location.name_edited`. A `user_id` did
  not say so, because imports, city and country rules and a new answer of the provider make copies too. Archives carry
  the flag as `nameEdited`; without it an imported address is not the user's own. The migration marks existing copies
  whose shared original, from the same provider, has another name.
