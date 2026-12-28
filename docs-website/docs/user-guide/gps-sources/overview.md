---
title: Connecting Your Location Sources
description: How to connect and configure your GPS tracking apps and devices with GeoPulse.
---

import Screenshot from '@site/src/components/Screenshot';

# Connecting Your Location Sources

The **Location Sources** page in GeoPulse is your central hub for connecting and managing external applications that send your GPS data. By integrating with third-party tracking apps, you can automatically sync your location history with GeoPulse, ensuring your timeline is always up-to-date.

You can access this page by navigating to `Location Sources` page from the menu or `/app/location-sources` in your browser.

---

<Screenshot name="location_sources" alt="Location Sources page with a configured OwnTracks source and setup instructions" width={1600} height={828} />

## Adding New Location Sources

For the GeoPulse iPhone app, choose **Connect iPhone** at the top of the page. See [Connecting the GeoPulse iPhone App](./iphone-app.md).

For every other app, click the **Add New Source** button.

GeoPulse supports a variety of common location tracking apps, including:

*   **OwnTracks:** A popular open-source solution that can send data via HTTP or MQTT.
*   **Overland:** A simple HTTP endpoint with token-based authentication.
*   **Traccar:** Position Forwarding integration using JSON payloads and bearer token auth.
*   **GPSLogger:** A versatile Android app that can be configured to send data via the OwnTracks HTTP format.
*   **Dawarich:** A privacy-focused tracking app with API key authentication.
*   **Home Assistant:** The GeoPulse integration sends your trackers' locations and brings your status, places and friends into Home Assistant. A manual `rest_command` setup is also supported.
*   **Colota:** Privacy-focused tracker with batch sync and smart tracking support.

During the creation process, you will provide the necessary credentials (e.g., username/password or a token/API key) specific to the chosen third-party system.

:::note Endpoint URLs changed in GeoPulse 2.0
HTTP sources now send data to `/api/v1/gps/ingest/<provider>` (for example `/api/v1/gps/ingest/owntracks`). Devices configured before 2.0 with the old `/api/<provider>` URLs (for example `/api/owntracks`) keep working, but those URLs are deprecated and log a warning on each request. Switch to the URL shown on the **Location Sources** page when convenient.
:::

---

## Managing Configured Sources

Once configured, your location sources will appear as individual cards in the **Configured Sources** section. Each card provides a summary of the source and quick actions:

*   **Source Information:** Displays the app type (e.g., OwnTracks), its identifier (e.g., username or a token snippet), its current status (Active/Inactive), and for OwnTracks, the connection type (HTTP/MQTT).
*   **Enable/Disable:** A toggle switch to quickly activate or deactivate the source without deleting it.
*   **Instructions:** Click this button to view detailed setup instructions for that specific source type.
*   **Edit:** Modify the source's credentials or filtering settings.
*   **Delete:** Permanently remove the source from GeoPulse.

### Checking that data arrives

Each card also shows the source's latest activity, which helps when a tracker is set up but nothing appears on your timeline:

*   **Last data received:** when GeoPulse last accepted a request from this source, or *No data received yet*. A dot next to it turns amber when nothing has arrived for a day.
*   **Newest stored point:** shown when the newest point's GPS time is well behind the time it arrived, for example after a tracker uploads points it queued while offline.
*   **Last skipped point:** the most recent point that was not stored, and why. For example, it was a duplicate, or its accuracy or speed exceeded the source's filter.
*   **Wrong password:** shown when a tracker uses this source's username with the wrong password.

A request with an unknown token or username can't be linked to any source, so it doesn't appear on any card. If a source still shows *No data received yet* while your device is sending, check the URL and the token or username in the tracker app.

---

## GPS Data Filtering

For each location source, you can optionally enable **GPS Data Filtering**. This feature helps improve the quality of your timeline by automatically rejecting GPS points that appear to be inaccurate or erroneous.

You can configure:

*   **Max Allowed Accuracy:** GPS points with an accuracy value (in meters) greater than this limit will be ignored. This helps filter out points with poor signal quality.
*   **Max Allowed Speed:** GPS points indicating a speed (in km/h) greater than this limit will be ignored. This is useful for filtering out unrealistic data spikes that can occur due to GPS errors.

These filtering settings are applied **per individual source**, allowing you to fine-tune data quality based on the characteristics of each tracking app or device.

---

## Setup Instructions

Below your configured sources, a dynamic **Setup Instructions** section appears. This section provides detailed, step-by-step guides for integrating each of your *currently active* source types with GeoPulse. It includes all the necessary URLs, data formats, and authentication details you'll need to set up the third-party app.

For more in-depth guides on each specific integration, please refer to the dedicated documentation pages:
*   [OwnTracks](/docs/user-guide/gps-sources/owntracks)
*   [Overland](/docs/user-guide/gps-sources/overland)
*   [Traccar](/docs/user-guide/gps-sources/traccar)
*   [GPSLogger](/docs/user-guide/gps-sources/gps_logger)
*   [Dawarich](/docs/user-guide/gps-sources/dawarich)
*   [Home Assistant](/docs/user-guide/gps-sources/home_assistant)
*   [Colota](/docs/user-guide/gps-sources/colota)
