# Immich Integration

GeoPulse supports integration with your **Immich** server, allowing you to see your personal photos directly on the *
*Timeline** map, aligned with your GPS history.

---

## 🔧 Configuration

You can set up Immich integration from your **Profile → Immich** tab (`/app/profile`).

**Available settings:**

- **Enable Immich Integration** — turn the feature on or off.
- **Immich Server URL** — the full URL of your Immich instance (must be accessible from your GeoPulse server).
- **API Key** — the API key you generated in Immich for authentication. The API key should have at least these 3
  permissions: **asset.read**, **asset.download**, **asset.view**. To add stays from your photos (see below), it also
  needs **user.read**, and **album.read** to pick albums.

Limiting photos to an album, in a share link or an import, needs Immich 1.135 or later.

Once you provide the **Immich URL** and **API Key**, GeoPulse will automatically test the connection and display the
status.

---

## 🗺️ Using Immich on the Timeline

When Immich integration is enabled and properly configured:

- A new **camera icon button** appears on the **Timeline** page.
- By enabling this button, GeoPulse fetches available images from Immich that match the current **Timeline timeframe**.
- The fetched photos are shown as icons on the map.

You can click any photo icon to:

- View the associated image directly within GeoPulse.
- Optionally download the **original photo** from your Immich server.

---

## 📷 Adding stays from your photos

For periods you did not track, your photos can fill the timeline: GeoPulse adds a stay where your photos were taken.
Go to **Menu → Import/Export Data → Import** and choose **Immich photos**.

1. Optionally pick **albums** (for example the album of a past trip) and a **date range**. Without them, all your photos
   are used.
2. Click **Preview**. GeoPulse reads your photos from Immich and shows the stays it would add, how many days they fill,
   and which photos it left out and why. Nothing is saved yet.
3. Click **Import stays** to add them. The import runs like any other import, and the timeline is regenerated.

How photos become stays:

- Photos taken within about 150 meters of each other, with no more than 2 hours between them, form one stay that lasts
  from the first photo to the last.
- A single photo becomes a short stay (15 minutes, or your minimum stay duration if that is longer), so the place still
  counts as visited.
- The time between two photo stays stays a **data gap**. Photos show where you were, not how you got there, so GeoPulse
  does not draw a trip between them. If you enable **Gap Trip Inference** in your timeline preferences, long
  jumps (for example between cities) can still appear as inferred trips.
- Photos only fill **days without other GPS data**. Days you tracked with a GPS source are left untouched.
- Only your own photos are used: videos, archived, hidden and trashed photos, photos without a location, and photos
  partners share with you are left out.

The added points have the source **Immich**, so you can find them on the **GPS Data** page. Importing the same period
again replaces the stays an earlier Immich import added there. To undo all Immich imports, use **Remove Immich stays**
at the bottom of the Immich import panel; your tracked GPS data is not touched.

A photo's time and location are only as good as its metadata: photos received from others can carry someone else's
location, and photos without time zone information may be off by some hours. Picking albums helps keep such photos out.

---

## 💾 Notes

- GeoPulse only requests image metadata and thumbnails within the selected timeline range to optimize performance.
- Original photos remain hosted on your Immich server — GeoPulse does not store or copy them.