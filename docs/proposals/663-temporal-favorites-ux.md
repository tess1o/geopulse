# #663 temporal favorites — agreed UX contract (Claude + Codex, 2026-11-30)

Status: final UX proposal agreed by Claude and Codex after two discussion rounds. API cleanup policy updated
following the user’s clarification that the new API has not been released and needs no backward compatibility.

Scope: simplify the user workflows and remove unused parts of the unreleased temporal-favorites API. Preserve
favorite IDs, historical data, imports/exports, existing grouped histories, ownership and concurrency protections.
This proposal does not require rewriting user data or adding a migration. Nothing below has been implemented yet.

## 1. Verdict: "Link an existing favorite" (SUCCESSOR)

**Remove existing-favorite reuse from the product and the unreleased API.** Remove the linking endpoint, the
bulk-apply SUCCESSOR operation and their unused request models, store actions and implementation code. Do not keep
compatibility wrappers for them.

Already-linked histories remain valid: they still display, edit and remove normally. Removing the linking operation
does not mean deleting history membership or predecessor/successor relationships used to describe adjacent periods.
Do not add an optional reuse step unless new user evidence appears.

Evidence:

- [Issue #663](https://github.com/tess1o/geopulse/issues/663) (mikeiwalker) asks for optional "Valid from / Valid until", or edit options "Apply to all history /
  Apply from this date / Replace with new favorite from now".
  - Its example is two favorites, "Dark Horse valid until D" and "Vanilla valid from D".
  - It never mentions linking already-saved favorites, history grouping, gaps, resume or boundary moves.
  - It does not say Vanilla is already a saved favorite.
  - The owner replied only "I will check".
- Two independently dated favorites already produce correct automatic names and keep both IDs and manual
  references. Grouping into one history and coordinated date moves are conveniences, not correctness.
- The common journey (only the old favorite exists) is served by "The place itself changed" (SPLIT). Its new
  ID is unreferenced, so it costs nothing.
- `applyLinkSuccessor` silently overwrites the chosen favorite's own period with `[at, version.validUntil)`. Its
  picker lists every favorite, with multi-version ones disabled.
- The user explicitly had to ask what "Link an existing favorite" means. There is no evidence of pre-existing
  duplicate pairs.

## 2. Entry points (identical on every surface; owner-only)

| Surface | Edit | History | Delete/Remove |
|---|---|---|---|
| Favorites management row, map popup and context menu | Editor (§3) | History dialog (§4) | §6 |
| Place details (owned favorite): header Edit, history card "Manage history" | Editor | History dialog | via History › More |
| Timeline stay editor | Editor with stay scopes (§3.3); "Manage history" link opens History on the stay's version | — | — |

Friend and public views show no owner history and no edit controls.

## 3. Editor

### 3.1 Persisted favorite (management, place details, History › Edit)

First control, shown before the fields, for every persisted favorite including single-version ones. It asks
**"What happened?"**:
- ◉ **There’s a mistake in the details** — hint, one sentence per kind of period: "All visits to {name} get the
  corrected details." / "Visits to {name} from {date} on …" / "… before {date} …" / "… from {from} until {until} …"
  (default)
- ○ **The place itself changed** — hint: "For example, a new name, owner or location. Visits before the date you
  choose stay {name}; later visits get the new details."

The fields are the existing name, city, country and position/area geometry editor. There is no new drawing system.

"The place itself changed" adds a date field, "Changed from", and splits the form into before and after:
- A read-only "Before {date}" box shows the saved details that keep applying (`Test 1 · city, country`). The
  "Applies: … · Manage periods" line is hidden, as it describes the period being split.
- The fields sit in a highlighted "From {date}: new details" box. The name field is labelled **New name**, starts
  empty with the saved name as placeholder, and takes focus. A "Keep {name}" link fills in the saved name for a
  change of location or city only. Going back to a correction with the field left empty restores the saved name.
- Under the name, a live summary: "Enter the name to use from {date}." until a name is typed, then "{name} applies
  before {date}; {newName} applies from then."
- Save is refused while name, city, country and location all equal the saved details ("This is the same as {name}.
  Change the name, city, country or location.").
- City and country are sent as edited: clearing one clears it in the new period instead of inheriting it.

The date field:
- The default is **Now**, but only when now lies strictly inside the selected period.
- Otherwise the field is empty, with min/max set and "Choose a date between {from} and {until}."
- A date at or outside the bounds is refused inline (no empty split).
- Geometry type is preserved: a point stays a point and an area stays an area.

Preview block (labelled "Preview"):
- Correction, name/city/country only: "Visits already linked to {name} get the corrected details. Custom visit
  names stay unchanged. Other periods stay the same."
- Correction including position/shape: Before → After definition, plus "Visits in this period may be matched
  again."
- The place itself changed: Before `[Dark Horse · no date limits]` → After `[Dark Horse · until 6 Nov 2026]
  [Vanilla · from 6 Nov 2026]`, plus "The timeline is updated from 6 Nov 2026."

Buttons: **Cancel** · **Save** (correction) / **Save {newName} from {date}** (the place changed; **Save change from
{date}** while the name is empty). The word "version"
does not appear in these choices.

### 3.2 Pending creation (bulk)

Edit the draft's details and its optional start and end dates directly. There is no "What happened?"
question.

### 3.3 Timeline stay context (exactly three scopes)

- **Only this visit** — SET_PLACE correction with a custom name; the favorite link is kept.
- **This visit and later (from {visit start})**
  - Fixed to the actual visit start; not editable here.
  - Disabled when the visit start is at or outside the selected period’s bounds; never create an empty split.
  - At the period’s start, explain that correcting the existing details is the alternative for that period.
    Outside the period, explain that a change cannot start there; offer Only this visit or an allowed date through
    History › Edit. Do not describe a correction of the whole period as equivalent to changing only later visits.
- **All visits of {name} — correct the details**

Arbitrary-date changes stay reachable via History › Edit on that version, without the visit context. Explicit
manual favorite selection outside validity remains allowed, with the existing picker warning.

## 4. History dialog

- Title "History of {name}", with a one-sentence intro and no overlap-rule text.
- Rows are in chronological order with display-only gap rows.
- Each row shows name · period · status tag, then its actions:
  - **Change from a date** (filled): the editor in §3.1, opened on this row with "The place itself changed" chosen.
  - **Correct the details** (outlined): the editor in §3.1, opened on this row as a correction.
  - **Edit dates** (outlined): §5.
  - **More (⋯)**:
    - **Use again from…** (RESUME), only for an ended row with unoccupied time after it.
    - **Remove…** (§6).
- No longer visible as separate actions: "Edit period", "Move change date" and
  "End without a successor" (now in Edit dates); "Undo change" (now an explicit choice in Remove); "Link an existing
  favorite" (removed). The approved date, resume and removal behaviors remain available through the simplified workflows. Internal
  helpers can be reused; redundant unreleased HTTP routes do not need to be preserved.

## 5. Edit dates (final-state PERIOD batch)

**Fields:** "Starts" (No start / date) and "Ends" (No end / date). These are exact, timezone-aware instants: midnight
start of day by default, an optional time, and DST-skipped times refused.

Starts are inclusive; ends are exclusive. An end of 6 Nov without a time means the start of 6 Nov, so visits on
6 Nov are outside that period. State this under the end field. Show the profile timezone and offset, preserve an
unchanged imported instant exactly, and make Now the exact current instant rather than today’s midnight.

**Neighbor labels:** an endpoint equal to an adjacent row's endpoint names that row: "Takes over from {previous}" /
"Hands over to {next}". An unshared endpoint has no label. A gap on either side is never closed automatically.

**Rules** (symmetric for start and end):

| Change to a shared endpoint | Behaviour |
|---|---|
| Shrinks the selected period: shared start later, or shared end earlier | Radios: ◉ "Move {neighbor}'s {end/start} too" (default; keeps no gap) · ○ "Leave a gap between them" |
| Grows into the neighbor: shared start earlier, or shared end later | The neighbor always moves; shown in Preview. Refused if the neighbor would become empty ("{neighbor} would have no remaining period; remove it instead.") |
| Cleared (No start / No end) while shared | Refused inline: "{neighbor} starts on {date}. Change or remove {neighbor} first." No implicit unbounding or removal. |
| Isolated endpoint (gap or nothing beyond) | Changes only the selected row. The server may refuse OVERLAP with a non-adjacent row; map that error to the field. |

**Submission:**
- Compute final `[from, until)` values for the selected persisted row and its directly adjacent neighbors (the rows
  whose bound equals the selected row's bound before the edit). That is at most 3 rows.
- Send one PERIOD per changed row, carrying both bounds, in **one bulk-apply request** with the single base revision.
  This works both outside and inside bulk mode.
  - Verified: the backend locks once, applies changes in order, checks overlaps once at the end, and its database
    constraint allows a temporary overlap mid-save.
  - Do not use ordered BOUNDARY operations from the UI: the valid ordering depends on the direction of the move.
    A fixed start-first or end-first order can reject an otherwise valid final arrangement.
- Each row must stay non-empty (from < until). Client checks only drive the Preview and early refusals; the server is
  authoritative.
- Implementation check: the bulk-apply response must feed the same toast, regeneration modal and history refresh
  path as `setPeriod`.

**Preview:**
- Lists every changed row with old → new dates; unchanged rows are not listed.
- Adds "Visits in the changed dates may be matched again; the timeline is updated from {earliest}."

**Buttons:** Cancel · **Save dates**. A queued edit is one logical item.

END and re-setting an end are both PERIOD on the selected row. RESUME stays separate because it creates a new row.

## 6. Delete / Remove

**Single-version favorite** — the plain confirm (fixes the current `historyId` guard that routes every delete to the
history dialog and makes `queueDelete` unreachable):
- Text: "Delete {name}? Its visits will be matched again using your other favorites or address names."
- In bulk mode it calls `queueDelete`.

**Period of a multi-version place** (row trash or History › More › Remove…):
- Title: "Remove {name} ({period})?"
- Body: "Other periods of this place stay as they are. Visits in this period will be matched again using your other
  favorites or address names. Visits you assigned to {name} manually, even outside these dates, can also be
  affected."
- Only when an adjacent predecessor exists:
  - ◉ **Remove only this period** (DELETE, default)
  - ○ **Use {previous} for these dates instead** (UNDO_CHANGE; Preview shows {previous} extended to this row's end)
- Button: **Remove**. The word "Undo" is never used here.
- There is no new whole-place delete journey.

## 7. Add favorite

- Keep "When does this apply?" with Always (default), From, Until and Between, with independently optional start and
  end dates.
- Add a short disclosure, **"Replacing a saved place?"**, available in every mode and more prominent in From/Between:
  "Edit that favorite and choose 'The place itself changed' so it stops applying. Otherwise both may apply and the
  existing one may still be used."
- No frontend geometry or radius matcher, no automatic routing, linking or replacement, no forced navigation, no draft
  loss.
- Follow-up, out of scope here: a "a saved favorite may apply here" hint evaluated by the backend's own matcher, for
  same-type candidates only.

## 8. Bulk mode

**Kept:** adds (with dates), detail fixes, and structural changes.

**Structural changes:** SPLIT, Edit dates (1–3 PERIOD ops), RESUME, Remove (DELETE / UNDO_CHANGE), and corrections
that change position or area shape. Shape corrections count because `applyEdit` treats any geometry change as a
location change and requests a rebuild.

**One pending structural change per history.** The cap and the grouping are intentional and must be documented.
- In the History dialog, the history shows **one pending card**: the captured Preview (taken at queue time against
  the loaded revision) plus:
  - "Remove from pending"
  - "Edit pending change" (pending SPLIT definitions and pending geometry corrections only)
- That history's Edit dates, Use again, Remove, "Change from a date" and "The place itself changed" entries are disabled. A second structural
  request is pointed to the existing pending change and never silently replaces it.
- Details-only edits (name/city/country) stay available on rows that are not pending removal. They do not use up the
  slot.
  - A details-only edit is blocked on a version with a pending DELETE / UNDO_CHANGE ("This period has a pending
    removal.").
  - The reverse case: removing a version that has a pending update first asks to drop that update, because the
    backend rejects update + delete of the same version.
- Pending detail fixes appear as separate pending items or with the existing pending-details overlay. The structural
  card never claims to show the combined batch result. There is no client history simulator.
- Pending creations are edited through their drafts. No history operations target pending rows.

**Copy:**
- Form submit: **Add to pending changes**. Form cancel: **Cancel this edit** (drops only this form; asks first if it
  has edits).
- Dialog close: **Back to Favorites** (never discards queued work).
- Notice: "Pending changes are saved together with Apply all on the Favorites page. Discard all removes them."
- Pending panel: **Apply all** / **Discard all**, replacing Save All / Clear All.
- This replaces the current incorrect "Cancel discards it".

**Errors on Apply all** (new wiring; today only a text prefix exists):
- Keep a mapping from each flattened wire operation to its logical pending item (one Edit dates item can produce 3
  PERIODs).
- `operationIndex` → highlight that logical item and show the reason inline.
- `FAVORITE_HISTORY_CHANGED` is raised while the history is being locked, before any change is applied, and carries
  `historyId` but no `operationIndex` → highlight the pending items of that history.
- An error that identifies nothing → batch-level error; do not guess.
- The whole batch is refused and drafts are kept. "Reload for review" rebuilds each draft's Preview from the
  refreshed definitions before retry is allowed. If the target version no longer exists, the item is marked invalid;
  it is never retargeted or recreated automatically.

## 9. Non-bulk conflicts and drafts

- A `FAVORITE_HISTORY_CHANGED` conflict must keep the draft, reload, and re-render the Preview from fresh state
  before retry. Existing draft/reload handling is reusable; the new Preview and confirmation wiring must be implemented.
- Validation reasons appear under the offending field.
- Closing a form that has unsaved edits asks first.

## 10. Product copy rules

- Do not show job IDs, revisions, endpoint names, or suffix-processing details.
- A rebuild queued behind another job reads as saved/queued, not finished.
- Previews are labelled "Preview"; the server stays authoritative.

## 11. Unreleased API and implementation policy

The user has confirmed that the new API has not been delivered to users. **Backward compatibility is not a
constraint for that API.** This supersedes the earlier discussion’s decision to retain the linking API.

- Remove unused linking routes, SUCCESSOR batch support, request models, service/store helpers, registrations,
  translations and tests that only support the removed operation. Keep tests for reading and editing histories that
  already contain several linked periods.
- Do not retain obsolete endpoint aliases or duplicate payload formats merely for compatibility.
- Keep the verified atomic batch mechanism for Edit dates: up to three final-state PERIOD operations, checked and
  committed together. Reusing this mechanism is a choice to minimize implementation work, not a compatibility rule.
- Public route names and payloads may be consolidated when that makes the approved flows simpler to implement.
  Preserve the operation semantics defined here; do not add a general command framework or rewrite working APIs
  solely to rename them.
- Keep one common mutation service behind immediate and bulk actions. A logical user change has one result and one
  pending item even when it updates several saved periods.
- The server must check ownership, require the appropriate loaded history revision, lock affected histories in a
  consistent order, validate the final arrangement, and commit the change with its durable timeline-update intent.
- Date writes must still be unambiguous: every changed row supplies both nullable bounds. A missing bound is an
  invalid request, not an instruction to clear it. This is a data-safety rule, not legacy compatibility.
- The immediate Edit dates flow and Apply all must consume the same mutation result: affected histories and whether
  timeline work is unnecessary, running, or queued. They must not lose successful changes because a subsequent
  refresh fails.
- Logical pending-item error mapping is part of implementation. If the batch payload is simplified, its error
  correlation can change too; users must still see which pending change needs attention. An operation index is not
  product terminology.
- Regenerate/update the API documentation and contract tests for the resulting API. Do not claim the agreed UX is
  complete while an old linking action or obsolete temporal route remains exposed by accident.
- No existing favorite IDs, manually assigned visits, history memberships or imported references are discarded as
  part of this cleanup. No automatic regrouping or history-splitting migration is included.
- This policy concerns the unreleased temporal API. It does not authorize unrelated breaking changes elsewhere in
  GeoPulse.

## 12. Non-goals

- Merging multi-version histories, or splitting a history into independent favorites.
- Existing-favorite reuse/link functionality in the UI or the unreleased API.
- Whole-place delete.
- A Gantt or drag timeline editor, a map as-of selector, or a client projected-history simulator.
- Auto-grouping, or a frontend duplicate/overlap matcher.
- Idempotency keys; #640.
- Any migration or data rewrite.

## 13. Validation scenarios

1. Typo fix on the only, always-valid favorite: There’s a mistake in the details; names refresh only; custom visit names are
   kept.
2. Dark Horse → Vanilla from 6 Nov: The place itself changed; Preview shows two rows; the timeline is updated from 6 Nov;
   2025 visits stay Dark Horse.
3. Correct a point position (or redraw an area) via There’s a mistake in the details: the Preview shows the definition change and
   says visits may be matched again.
4. The transition was really 1 Nov: Edit dates on Vanilla's start (earlier) moves Dark Horse's end too; both rows
   appear in Preview; one request.
5. Shared start moved later with the default: the neighbor follows. With "Leave a gap": a gap row appears, and
   Dark Horse is unchanged.
6. Mirror of 5 on the end side: shared end moved earlier, both options.
7. Both bounds moved disjointly. A[..10) B[10,12) C[12,..): B → [13,14) moves C's start to 14 and A's end to 13 (or
   leaves gaps per the radios) as one batch of PERIODs. The mirror move to the left also succeeds. Neither ordering
   problem from BOUNDARY occurs.
8. A move that would empty a neighbor is refused with "remove it instead".
9. Clearing a shared end (No end) while a later row exists is refused inline. An isolated end is cleared
   successfully.
10. An isolated bound moved across a gap into a non-adjacent row: the server OVERLAP error is shown on the field.
11. Remove Vanilla (default): gap; the text includes the manual-assignment line.
12. Remove Vanilla with "Use Dark Horse for these dates": UNDO_CHANGE; Dark Horse is extended in Preview.
13. A visit manually assigned to Vanilla, outside Vanilla's dates: the removal warning covers it; after removal that
    visit is matched again.
14. Single-version delete: plain confirm; in bulk it queues a delete.
15. End from today via Edit dates, then More › Use again from a later date: a new row, with the gap kept.
16. Timeline "This visit and later" when the visit starts at the version boundary: disabled, pointing to Correct the
    details. A visit inside the period: a split at the visit start.
17. A historical (past) version: the "Changed from" date is empty with a min/max range; Now is not offered outside
    the period.
18. Bulk: Edit dates queued on history H, then a second structural change on H is blocked and points to the pending
    card. A name-only fix on H is allowed and appears as a separate pending item.
19. Bulk: a geometry correction on H counts as the structural slot; a SPLIT on H is then blocked.
20. Bulk: a name fix on a version, then Remove that version, asks to drop the fix first. The reverse is blocked.
21. Bulk: changes to two histories plus adds, then Apply all, applied as one atomic batch.
22. Bulk: a PERIOD failure inside a 3-op Edit dates item highlights that one logical item, mapped via
    `operationIndex`.
23. Bulk: a stale revision (`FAVORITE_HISTORY_CHANGED` with `historyId`) refuses the whole batch and highlights that
    history's items; Reload rebuilds the Previews; a removed target is marked invalid and not retargeted.
24. Outside bulk: a concurrent edit gives a conflict; the draft is kept and re-previewed.
25. A history linked before this change still opens; Edit, Edit dates and Remove work; no link action is shown.
26. Add with From date shows the "Replacing a saved place?" disclosure; it is also present (less prominently) in
    Always mode; there is no detection and no draft loss.
27. A friend or public view of a favorite shows no history controls.
28. Rebuild while another timeline job runs: the copy says saved/queued.

## 14. Decision record

No unresolved UX disagreement. Claude and Codex resolved the following in two rounds:

- Delete default: conceded to "Remove only this period".
- Bulk: conceded to keeping temporal edits with a one-structural-change cap.
- Add guidance: reduced to a static hint.
- After the discussion, the user clarified that no backward compatibility is required for the unreleased API.
  Section 11 applies that instruction: remove the unused linking API rather than retaining it.

## 15. Implementation sequence and completion criteria

1. Restructure the shared editor and history rows around Edit / Edit dates / More. Add one shared Preview renderer
   for the affected definitions and periods. Wire all owner entry points to these same flows.
2. Implement Edit dates as one final-state batch, including both shared-bound directions, deliberate gaps and
   unbounded endpoints. Use the same result handling inside and outside bulk mode.
3. Simplify removal and resume. Restore the simple single-period deletion confirmation; keep predecessor extension
   an explicit alternative.
4. Group structural pending changes by history, enforce the one-change cap, preserve editable creation/split/geometry
   drafts, clarify Apply all / Discard all, and implement logical-item conflict/error handling.
5. Remove existing-favorite reuse from the UI and unreleased API. Add the nonblocking Add disclosure, align all five
   locales, and update the user guide and API documentation.
6. Verify the scenarios in section 13, including point and polygon changes, past/current/future periods, independent
   start/end bounds, exact imported instants, date-only midnight, Now, skipped DST times, and owner/public separation.
   Check desktop/mobile and light/dark rendering, keyboard navigation, focus after dialog transitions, and draft
   preservation.
7. Finish only when the workflows match the proposal, obsolete controls/API paths are gone, affected checks pass,
   and any remaining limitations are stated.

The 28 scenarios above are acceptance criteria, not results from this design discussion. Implementation and runtime
verification remain separate work.
