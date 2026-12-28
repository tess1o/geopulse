# Frontend API error reads

Status: fixed on branch `tess1o/frontend-api-error-reads` (uncommitted)
Date: 2026-12-22
Origin: audit made on `tess1o/oidc-security-issue`, whose fix stays limited to the OIDC linking read

## 1. Summary

Several frontend call sites read fields from API error objects that never exist. Users got a generic fallback, an
empty toast body or "[object Object]" instead of the server's explanation. Each site now goes through the existing
`formatApiErrorDetail(error, fallback)` helper (`frontend/src/utils/apiErrorDetail.js`). A guard test stops the
broken reads from coming back.

## 2. Root cause

The frontend handles two error shapes, and call sites guessed which one they held:

- **Raw axios error**, rethrown by `apiService` after `handleError`: it has `.response.data` (the problem document),
  `.userMessage`, `.status`, and `.message`, which is axios's own "Request failed with status code N".
- **Normalized error**, thrown by stores through `this.fail(...)`, `fail(store, ...)` or `normalizeApiError(...)`:
  it has only `isApiError`, `status`, `code`, `errorId`, `parameters`, `violations`, `detail` and (since the fix in
  section 6) `detailIsFallback`. It has no `.message`, `.userMessage` or `.response`.

The backend problem document (`ProblemFactory`, `GeoPulseProblemPostProcessor`) carries `type`, `status`, `title`,
`detail`, `code`, `errorId`, `requestId`, `parameters` and `violations`. It never carries `message`, `error` or
`data.message`. `formatApiErrorDetail` reads both shapes and adds violations and the support reference.

**Correction to the audit.** Section 3 of the audit listed sites that would get a raw axios error and show "Request
failed with status code N". None of them reproduced that way, because every store involved normalizes:

- `admin.js` wraps every action in `normalizeApiError` (the loop at the end of the file), so `processWeatherNow`,
  `bulkUpdateSettings` and `testWeatherConnection` throw normalized errors.
- `timeline.updateTripMovementType` and `resetTripMovementType` have no catch of their own, but they call
  `previewCorrections`, `saveCorrections`, `fetchCorrections` and `undoCorrection`, which each normalize.
- `trips.unlinkTripFromTimelineLabel` normalizes through `fail(this, ...)`.

These sites were still broken: they read `.message` from a normalized error. The weather tab showed an empty toast
body; the others showed their generic fallback. The tests prove what users actually saw.

## 3. Findings and outcome

Every finding below was reproduced by a failing test first, then fixed. Tests go through the real stores with only
`apiService` mocked, except `TripStaySplitDialog`, whose existing test spies on `fetchTripPath`. That one rejects
with the normalized error the store throws.

| # | Site | Store call | Symptom before | Outcome | Test |
|---|------|-----------|----------------|---------|------|
| 1 | `views/app/TimelineReportsPage.vue` (timeline load) | `timeline.fetchMovementTimeline` | "[object Object]" | fixed | `views/app/TimelineReportsPage.test.js` |
| 2 | `views/app/DashboardPage.vue` (selected range, weekly, monthly) | `statistics.*` | empty toast body | fixed | `views/app/DashboardPage.errors.test.js` |
| 2 | `components/dialogs/EditTimelineLabelDialog.vue` | `timelineLabels.updateTimelineLabel` | generic fallback | fixed | `components/dialogs/TimelineLabelDialogs.errors.test.js` |
| 2 | `components/dialogs/CreateTimelineLabelDialog.vue` (`performCreate`) | `timelineLabels.createTimelineLabel` | generic fallback | fixed | same |
| 2 | `CreateTimelineLabelDialog.vue` outer catch | none | dead `data.message` read | cleaned up, see 4 | guard test |
| 2 | `views/app/TimelineLabelsManagementPage.vue` linked delete, single delete, bulk delete | `timelineLabels.deleteTimelineLabel` | generic English fallback | fixed | `views/app/TimelineLabelsManagementPage.errors.test.js` |
| 2 | `TimelineLabelsManagementPage.vue` create plan from label | `trips.createTripFromTimelineLabel` | generic English fallback | fixed; fallback now `trips.managementPage.toasts.conversionFailedFallback` | same |
| 2 | `components/dialogs/TripStaySplitDialog.vue` (path load) | `timeline.fetchTripPath` | generic fallback | fixed | `components/dialogs/TripStaySplitDialog.test.js` |
| 2 | `components/friends/FriendsTimelineTab.vue` | `friendsTimeline.fetchMultiUserTimeline` | generic fallback | fixed | `components/friends/FriendsTimelineTab.test.js` |
| 2 | `views/app/TimelinePreferencesPage.vue` Boat setup | `boatSetup.startSetup` (and `updateTimelinePreferences` in the same try) | generic fallback | fixed | `views/app/TimelinePreferencesPage.test.js` |
| 2 | `TimelinePreferencesPage.vue` classification save | `timelinePreferences.updateTimelinePreferences` | generic fallback | fixed | same |
| 2 | `components/dialogs/BulkEditDialog.vue` | `favorites.bulkUpdateFavorites`, `geocoding.bulkUpdateGeocoding` | generic fallback | fixed | `components/dialogs/BulkEditDialog.test.js` (both stores) |
| 2 | `components/ui/layout/NotificationBell.vue` (mark seen, mark all seen) | `notifications.*` | translated fallback | fixed; local `extractApiErrorMessage` removed | `components/ui/layout/NotificationsErrors.test.js` |
| 2 | `views/app/NotificationsPage.vue` (load, mark seen, mark all seen) | `notifications.*` | translated fallback | fixed; local `extractApiErrorMessage` removed | same |
| 3→2 | `components/admin/settings/tabs/WeatherSettingsTab.vue` (process now, save, connection test) | `admin.*` | empty toast body (not "Request failed…") | fixed | `components/admin/settings/tabs/WeatherSettingsTab.test.js` |
| 3→2 | `components/dialogs/TripClassificationDialog.vue` (save, reset) | `timeline.updateTripMovementType`, `resetTripMovementType` | generic fallback (not "Request failed…") | fixed | `components/dialogs/TripMovementTypeDialogs.errors.test.js` |
| 3→2 | `components/dialogs/TripMovementTypeQuickEditDialog.vue` (save, reset) | same | generic fallback (not "Request failed…") | fixed | same |
| 3→2 | `TimelineLabelsManagementPage.vue` unlink | `trips.unlinkTripFromTimelineLabel` | generic English fallback (not "Request failed…") | fixed; fallback now `trips.managementPage.toasts.unlinkFailedFallback` | `views/app/TimelineLabelsManagementPage.errors.test.js` |
| new | `composables/useTripPlanLocationSearch.js` | `trips.searchPlanLocations` | translated fallback | fixed | `composables/useTripPlanLocationSearch.test.js` |

The audit listed `useTripPlanLocationSearch.js:174` as a harmless dead branch (section 4). It is a real section 2
defect: `searchPlanLocations` throws a normalized error, so `data.message`, `userMessage` and `message` are all
absent and the server's detail was replaced by `trips.search.failed`.

The reset path of both movement-type dialogs also throws a plain `Error` with a translated message when there is no
correction to undo. `formatApiErrorDetail` keeps that message, and a test in
`TripMovementTypeDialogs.errors.test.js` checks it before and after the fix.

The `TimelineLabelsManagementPage` delete sites keep their hard-coded English fallbacks: the catalog has no
timeline-label delete key, and adding keys to all locales is outside this fix. In practice the store's own fallback
is used before the page's (see section 5).

## 4. Dead branches removed

These `data.message` reads could never match. Removing them changes no behaviour, and the guard test requires it:

- `views/LoginPage.vue`: `getLoginErrorMessage` and `getDemoLoginErrorMessage`. The auth store rethrows a normalized
  error, and the status-based messages beside them still apply.
- `views/app/UserProfilePage.vue`: `getErrorMessage`. The `isApiError` / `data.detail` branch above it already
  handles every problem document.
- `components/dialogs/CreateTimelineLabelDialog.vue`, outer catch. `checkOverlaps` swallows its errors and
  `performCreate` catches its own, so only a client-side exception can reach it. It now shows its fallback directly.

Left alone as asked: the `err.message.includes(...)` matches in `SharedLocationPage.vue` and `SharedTimelinePage.vue`
(they never match, but the `err.status` checks beside them work).

Checked and not touched: the client-side `error.message` reads in the `TimelineReportsPage` exports
(`DataExporter`), the `TimelinePreferencesPage` file import (JSON parse), and the favorite-history toasts in
`FavoritesManagementPage`. They show local errors, not API errors.

## 5. Guard

`frontend/src/utils/apiErrorReads.guard.test.js` scans `src/**/*.{vue,js}`, excluding tests, and fails on:

- `response.data.message` (any optional-chaining form)
- `response.data.error`
- `response.data.data.message`
- `error.toString()` / `err.toString()` / `e.toString()`

Before the fix it flagged exactly the audited sites plus `useTripPlanLocationSearch.js`, with no false positives.
It does not catch `.message` reads on normalized errors (`detail: error.message`), because `.message` is legitimate
on client-side errors. Those sites are covered by the component tests above.

## 6. Regression found in review, and its fix

A Codex review of the first round found that routing sites through `formatApiErrorDetail` exposed technical text
where users used to see a translated fallback. `normalizeApiError` used `error.message` whenever the response had no
`detail` or `title`, and stores normalize every exception they catch, including bugs in their own response handling.
Before the first round those sites read `.message` from the normalized error, found nothing, and showed their
fallback. Afterwards they showed the normalized `detail`. Reproduced on `FriendsTimelineTab` (red before the fix):

| Failure | Before round 1 | After round 1 | Now |
|---|---|---|---|
| Network failure | Could not load friend timelines | Network Error | Could not load friend timelines |
| Proxy HTML 500 | Could not load friend timelines | Request failed with status code 500 | Could not load friend timelines |
| Empty response body | Could not load friend timelines | Cannot read properties of null (reading 'timelines') | Could not load friend timelines |

The same applied to every site that passes a translated fallback (NotificationsPage, the movement-type dialogs and
others).

Fix, in `frontend/src/utils/apiErrorDetail.js`:

- `normalizeApiError` builds `detail` from the server's `detail`, then its `title`, then the message of an error the
  app threw on purpose (a plain `Error`, not an axios error and not a `TypeError` or other runtime error), then the
  fallback. Axios's own messages and runtime error messages are never used.
- It sets `detailIsFallback: true` when nothing explained the failure.
- `formatApiErrorDetail(error, fallback)` uses the caller's fallback instead of the store's when `detailIsFallback`
  is set. Pages that pass a translated fallback therefore show it, rather than the store's English fallback.

What still wins over a fallback: server `detail`/`title`, violations, the support reference on 5xx, and deliberate
messages such as `noCorrectionToReset` and `createAuthExpiredError`. The new tests check each of these.

Tests (red before the fix, green after):

- `frontend/src/utils/apiErrorDetail.test.js`: network failure, proxy page and runtime error each show the fallback;
  page fallback beats store fallback once normalized; server detail still beats the page fallback; deliberate
  messages are kept. The existing "appends nothing when a server-side failure carries no reference" case now
  expects the fallback instead of "Request failed with status code 500".
- `frontend/src/components/friends/FriendsTimelineTab.test.js`: network failure, proxy page, empty response body.
- `frontend/src/components/dialogs/TripMovementTypeDialogs.errors.test.js`: network failure on save, both dialogs.
- `frontend/src/components/ui/layout/NotificationsErrors.test.js`: network failure on load.
- `frontend/src/stores/timeline.edits.test.js`: its full-shape assertion now includes `detailIsFallback`.

Still open from the same review (not changed here): `TripWorkspacePage.vue:1618`, `RasterNotesLayer.vue:148`,
`VectorNotesLayer.vue:132` (normalized error read through `.message`/`.userMessage`), `PoiDiscoveryPanel.vue:69`
(renders the whole normalized error), and the guard's known false positives (comments, unrelated `e.toString()`) and
false negatives (multi-line chains, `data["message"]`, plain `.message` reads). Section 4 also overstates two
things. `UserProfilePage` does not handle every problem document: a raw title-only 500 can still show axios text.
And the shared pages' `err.message` checks can match `Error('No access token available')` from `shareLinks.js`.
Both predate this branch.

## 7. Verification

- Red: 13 test files, 32 failing tests, each failing on the expected wrong text (generic fallback, `undefined`,
  "[object Object]") or on the guard's offender list. The 5 that passed were the existing `TripStaySplitDialog`
  cases and the two no-correction reset checks.
- Green: the same files plus the existing `DashboardPage`, `TimelineLabelsManagementPage`,
  `TripMovementTypeQuickEditDialog` and `LoginPage` tests: 17 files, 52 tests passed.
- Round 2 (section 6) red: 11 failing tests on the old helper, each showing the technical text above.
- Round 2 green: those files plus all round-1 files: 15 files, 86 tests passed.
- `npm run test:run`: 218 files, 1632 tests passed, no unhandled errors.
- `npm run build`: succeeded.
