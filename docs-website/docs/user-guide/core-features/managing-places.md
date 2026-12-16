---
title: Favorites and Geocoding
description: Learn how to manage place names using Favorite Locations and understand the reverse geocoding process.
---

# Managing Places: Favorites and Geocoding

GeoPulse gives you powerful tools to manage how locations are named in your timeline. You can set custom names for places you visit often using **Favorite Locations**, and for all other places, GeoPulse uses a process called **Reverse Geocoding** to provide meaningful names.

---

## Favorite Locations

Favorite Locations are the best way to keep your timeline organized and easy to read. By assigning a custom name to a location (e.g., "Home", "Office", "Gym"), you ensure that any visit to that place is always labeled correctly, overriding any automatic naming.

There are two types of favorites you can create:

*   **Favorite Point:** A single, specific location on the map. All your GPS points within your configured **Stay Detection Radius** of this point will be associated with this favorite. This is perfect for smaller, well-defined places.
*   **Favorite Area:** A polygon or rectangle that you draw on the map. Any GPS points that fall **inside this area** will be associated with this favorite. This is ideal for larger areas where you might move around, such as a university campus, a large park, or a shopping mall.

### The Favorites Management Page

The central hub for managing your favorites is the **Favorites Management** page, accessible from the main application menu. This page provides a comprehensive set of tools:

*   **Interactive Map:** A full-screen map that visually displays all your Favorite Points and Areas.
*   **Filter and Search:** Quickly find favorites by filtering by type (Point or Area) or searching by name, city, or country.
*   **Detailed Table:** A sortable list of all your favorites with key details, along with actions to manage them.

### How to Create a Favorite

There are three primary ways to create a new Favorite Location:

**1. From the Timeline Page Map**

You can quickly add a favorite directly from the interactive map on your Timeline page.

1.  Open your **Timeline** page.
2.  **Right-click** anywhere on the map where you want to add a favorite.
3.  A context menu will appear. Choose one of the following:
    *   **Add point to favorites:** To create a Favorite Point at the clicked location.
    *   **Add area to favorites:** To begin drawing a Favorite Area. Click and drag on the map to define the rectangular area.
4.  Enter a descriptive **name**, choose **Always**, **From a date**, **Until a date**, or **During a period**, and click **Save**.

**2. From the Favorites Management Page**

This is the most direct way to add a new favorite from scratch.

1.  Navigate to the **Favorites Management** page.
2.  On the map, **right-click** where you want to add your favorite.
3.  A context menu will appear. Choose one of the following:
    *   **Add to Favorites:** To create a Favorite Point at the location you clicked.
    *   **Add an area to Favorites:** To begin drawing a Favorite Area. Click and drag on the map to draw the rectangle that defines your area.
4.  Enter a descriptive **name**, choose **Always**, **From a date**, **Until a date**, or **During a period**, and click **Save**.

**3. From a Place's Detail Page**

You can easily "promote" any location you've visited to a Favorite.

1.  From your Timeline or another page, click on a location to navigate to its **Place Details** page.
2.  If the location is not already a favorite, you will see an **"Add to Favorites"** button in the header.
3.  Click the button, give the location a custom name, and save it. This creates a new Favorite Point at that location's coordinates.

### Names over Time

A favorite can have different names and details during different periods. For example, a café can apply before June 1 and a salon at the same address can apply from June 1 onward. Each period has its own visits, statistics, and CSV export, even when the name stays the same.

Favorites Management groups periods under one expandable place. The **Period** filter shows **Currently valid** places by default; choose **All periods**, **Past**, or **Scheduled** to find other periods. Searching an old name finds the place too. On the map, past periods are muted and scheduled periods use dashed outlines; the popup describes the period in text.

Open **Manage periods** from the Edit dialog or an owned favorite’s Place Details page, or use **Manage names over time** from a table row or the map context menu. From the timeline, editing a favorite opens the name and details used by that visit.

### Creating and Correcting Periods

All Add dialogs let you choose when a point or area applies. Existing favorites start with no date limits. Dates and times use your profile timezone, shown even when the input is empty. A date without a time means midnight at the **start** of that day. **Stops applying** on June 1 means it stops at the start of June 1; visits on June 1 use another saved name or address. **Now** uses the exact current instant. Local times skipped by a daylight-saving change are rejected. In pending additions, **No start** and **No end** deliberately leave that side open; an incomplete or invalid date prevents saving. Precise imported dates remain unchanged until you edit them.

In **Edit**, the dialog first asks **What happened?**:

- **There’s a mistake in the details** fixes the selected period, including its past visits. Change the name, city, country, point position, or area shape. Custom visit names stay unchanged. Moving a point or redrawing an area may match visits again; Preview shows the old and new details.
- **The place itself changed** is for a real change, such as a new name, owner, or location. Choose when it changed: the saved details are shown read-only as what applies **before** that moment, and the highlighted **new details** apply from then until the original end. Type the name to use from then in **New name**, which starts empty; use **Keep** to reuse the saved name when only the location, city, or country changed. Saving is disabled until something differs from the saved details. **Now** is available only inside that period. For a past or future period, choose a moment strictly between its bounds.
- From a timeline visit, there are exactly three choices: **Only this visit**, **This visit and later** at its fixed start, and **All visits of the place — correct the details**. Starting a change at or outside the period’s dates is disabled. Use **Manage periods › Change from a date** to choose an allowed date.

A stay automatically uses the favorite that applies when the stay **starts**. A stay already in progress when the name changes keeps the name and details it started with. You can deliberately select a favorite outside its period in a manual timeline correction; the picker warns you and keeps your choice.

### Managing Dates and Gaps

The periods editor lists saved names in date order and shows gaps where none applies. Periods of the same place cannot overlap. Separate favorites may overlap geographically and in time.

Each row offers **Change from a date**, **Correct the details**, **Edit dates**, and **More**. **Change from a date** opens the editor with **The place itself changed** already chosen; **Correct the details** opens it as a correction. The same editor is available from Favorites Management, the map, and owned place details. Friend and public views do not expose these controls.

- **Edit dates** changes when a name starts and stops applying, independently, with optional times and **No start** / **No end** choices. When two periods meet, the editor names the period next to it. When shortening a period, choose to move that period’s date too (the default) or deliberately leave a gap. When growing into another period, its date must move too and leave some time remaining. An existing gap is never closed automatically. A shared date cannot be cleared until the adjacent period is changed or removed.
- Both dates and up to two adjacent periods are saved together. Preview lists only changed periods and the earliest date from which the timeline is updated.
- **More › Use again from…** copies a past name and its details into unoccupied time, stopping at the next period when one exists. The previous period and any gap remain.
- **More › Remove…** removes only that period by default. When it has an adjacent predecessor, you may explicitly choose **Use the previous place for these dates instead**. Preview shows that predecessor extended to the removed period’s end. Later periods stay unchanged. Visits assigned manually outside these dates can also be affected.
- Deleting a favorite with just one period uses a plain confirmation. There is no whole-place deletion action.
- Previously grouped favorites still work. To replace a saved place, edit it and choose **The place itself changed**. Add dialogs include this advice without changing or discarding your draft.

### Pending changes and timeline updates

In **Bulk mode**, use **Add to pending changes** to queue additions, corrections, date edits, changes from a date, reuse of past names, and removals. **Apply all** saves them together; **Discard all** removes the queued work. **Cancel this edit** drops only the open form after confirmation when it has changes. **Back to Favorites** leaves queued work intact.

A place can have **one pending date or location change**, including removal or reuse of a past name. **Manage periods** shows its Preview in a pending card. Apply it or remove it before adding another. Changes from a date and location corrections can be edited from that card. Name, city, and country corrections remain available on periods that are not pending removal. Before removing a period with a pending correction, you must explicitly drop that correction. Pending additions are edited as drafts; their periods can be managed after saving.

A failed batch preserves all drafts. Items that need attention are highlighted, including related changes when a place was edited elsewhere. **Reload for review** refreshes the details and Previews before retrying. A deleted period is marked as unavailable and must be removed from pending; it is never silently recreated or redirected. A conflict outside bulk mode also retains the open draft and refreshes its Preview.

Name and address corrections update the affected period’s visits; custom visit names are preserved. A rename saved while the timeline is updating is kept and applied afterward. Date and location changes update visits from the earliest affected date onward. Removal also includes earlier visits or corrections that explicitly used that saved name. Updates may start earlier to include a stay already in progress. If another timeline job is running, the change is saved and waits for that job; the confirmation reports this.

Timeline maps show names that apply during the displayed dates, plus favorites explicitly used by the displayed stays. Unrelated current or scheduled names do not move the map away from the places visited then. Exports and imports preserve periods and which names belong to the same place. Older exports without dates still apply at all times.

---

## Understanding Reverse Geocoding

For any location that is not covered by one of your favorites, GeoPulse uses a process called **reverse geocoding** to convert raw GPS coordinates into a human-readable address (e.g., “Kyiv City Center” or “Berlin Hauptbahnhof”).

### How GeoPulse Resolves Location Names

When your timeline identifies a **stay** at a location, the system follows a clear priority order to name that place:

1.  **Favorite Locations (Highest Priority):** If the stay's coordinates fall within a Favorite Point or Area valid when the stay starts, its name is used. Explicit manual place corrections take priority.

2.  **Cached Reverse Geocoding Results:** GeoPulse saves all successful geocoding results. If the location has been identified before, the system reuses the stored name for speed and efficiency.

3.  **Primary Reverse Geocoding Provider:** If the location is new, GeoPulse queries the primary provider you have configured in the system settings.

4.  **Failover Provider:** If the primary provider fails or returns no result, the system automatically tries the configured failover provider.

5.  **Fallback: Unknown Location:** If all other methods fail, the stay is labeled **“Unknown location”**.

Administrators can choose built-in providers or custom Photon-compatible/Nominatim-compatible providers in
**Admin Dashboard > System Settings > Geocoding**. See
[Reverse Geocoding Configuration](/docs/system-administration/configuration/reverse-geocoding) for provider setup,
custom headers, and fallback behavior.

### Managing Cached Geocoding Data

Advanced users can view and maintain the cached reverse geocoding results from the **Reverse Geocoding Management page** (`/app/geocoding-management`). This page allows you to search, refresh (reconcile), and manually edit stored geocoding results.

### What You See on Reverse Geocoding Management

The table does **not** show every geocoding row in the database. It shows:

-   Geocoding entries currently referenced by your timeline stays
-   User-specific entries that you created by manual edit or reconciliation

Because of this, an older shared entry can temporarily disappear from the page when your timeline no longer references it, then appear again later if a regenerated timeline references it again.

### Who Is Affected by Edit/Reconcile Actions

Reverse Geocoding Management uses copy-on-write behavior:

-   If you edit or reconcile a shared original entry, GeoPulse creates a **user-specific copy** and switches **your** timeline references to that copy.
-   If you edit or reconcile your own user-specific entry, GeoPulse updates only your copy.
-   You cannot edit or reconcile another user's private copy.

This means edits/reconciliation from this page do **not** globally overwrite geocoding data for all users.

### Provider Changes and Cache Behavior

Changing primary/fallback provider settings affects only **new external lookups**.

-   Existing cached geocoding entries remain as they are until you reconcile them.
-   Cached rows from a disabled provider can still be reused if they match by coordinates/spatial cache logic.
-   Custom providers cannot be deleted or disabled while they are selected as the primary or fallback provider.

Key features of this page include:
-   **Search Records:** Find entries by provider, location name, city, or country.
-   **Reconcile Selected Records:** Refresh one or more entries using a specific provider. This is useful if you change providers and want to update existing data.
-   **Reconcile All:** Refresh all records currently in your management scope (optionally narrowed by filters). Use with caution, as this can be a long-running process.
-   **Manual Editing:** Manually update the display name, city, or country for any record.

### Troubleshooting: Why Nominatim Can Still Appear After Switching to Photon

Even after setting Photon as primary and disabling fallback, you may still see some Nominatim entries. Common reasons:

-   A cached Nominatim entry matched and was reused instead of making a new external lookup.
-   The entry already existed but was previously hidden because it was not referenced by your timeline; after regeneration it became referenced again and reappeared.
