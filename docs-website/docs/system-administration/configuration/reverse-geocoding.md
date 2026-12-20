# Reverse Geocoding

GeoPulse uses geocoding services to convert GPS coordinates into human-readable addresses and location names. You can
configure multiple providers with automatic fallback support. **This configuration applies to all users.**

## Shared cache and deletion

Provider results are cached across users so nearby stays can reuse an address without another provider request.
The cache includes the original request coordinates and creation/access timestamps. Shared entries have no user
owner; they can still contain coordinates originally queried for a user's stay.

**Delete all GPS data** removes GPS points and generated stays, trips, and data gaps. Shared geocoding cache entries
and private place customizations (such as renamed places) remain. Saved timeline corrections also remain after a
GPS-only deletion, so entries they reference are still considered in use. Account deletion removes the account's
corrections and private geocoding entries, but retains the shared provider cache. Neither action automatically prunes
the shared cache, and there is no automatic cache retention period.

Administrators can use **Admin → Settings → Geocoding → Advanced operations → Cache and Reconciliation → Purge unused
cache** to view the eligible row count and remove unused shared entries. Read-only demo administrators can view the
count but cannot purge. Private customizations and entries referenced by any user's stays or corrections are preserved,
including correction payloads and before-value snapshots. The deleted count is shown afterwards and recorded in the
admin audit log. The preview count may change before the purge if another operation adds or removes references.

Purge runs in batches, coordinating with correction and import transactions through database advisory locks. It may
wait for those transactions to finish. The next stay needing a deleted address queries the provider again, which can
make a later rebuild slower and consume provider quotas. Favorites, trip plans, saved exports, backups, and records
retained by an external provider are not erased by this cache operation.

## Overall Geocoding Configuration

| Property                      | Default | Description                                                                                                                                                            |
|-------------------------------|---------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `GEOPULSE_GEOCODING_DELAY_MS` | `1000`  | A delay in milliseconds between sending requests to geocoding provider.<br/> Nomatim's default rate limit is 1req/s. For selfhosted solutions change it to lower value |
| `GEOPULSE_GEOCODING_CACHE_MAX_BBOX_AREA_KM2` | `5000` | Maximum provider bounding box area (km²) accepted for cache containment matching. The area is measured on the lon/lat rectangle used for containment matching, so world-spanning and antimeridian-crossing boxes are also rejected. Oversized bboxes are dropped and matching falls back to coordinate tolerance. |

## Resilience Tuning

These settings tune retry and circuit breaker behavior for geocoding provider calls and reconciliation jobs.

| Property                                            | Default                               | Description                                                 |
|-----------------------------------------------------|---------------------------------------|-------------------------------------------------------------|
| `GEOPULSE_GEOCODING_RETRY_MAX_RETRIES`              | `5`                                   | Maximum retry attempts for provider calls                   |
| `GEOPULSE_GEOCODING_RETRY_DELAY_MS`                 | `1250`                                | Base delay between provider retries (milliseconds)          |
| `GEOPULSE_GEOCODING_RETRY_JITTER_MS`                | `250`                                 | Random jitter applied to retry delay (milliseconds)         |
| `GEOPULSE_GEOCODING_CB_FAILURE_RATIO`               | `0.7`                                 | Failure ratio that opens circuit breaker                    |
| `GEOPULSE_GEOCODING_CB_REQUEST_VOLUME`              | `10`                                  | Circuit breaker rolling window size                         |
| `GEOPULSE_GEOCODING_CB_DELAY_SECONDS`               | `20`                                  | Time circuit remains open before half-open                  |
| `GEOPULSE_GEOCODING_CB_SUCCESS_THRESHOLD`           | `2`                                   | Successful calls needed in half-open state to close breaker |
| `GEOPULSE_GEOCODING_RECONCILE_ITEM_MAX_ATTEMPTS`    | `4`                                   | Max attempts per item during reconciliation jobs            |
| `GEOPULSE_GEOCODING_RECONCILE_CIRCUIT_OPEN_WAIT_MS` | `20000`                               | Wait time before retry when circuit is open (milliseconds)  |
| `GEOPULSE_GEOCODING_RECONCILE_INTER_ITEM_DELAY_MS`  | `${GEOPULSE_GEOCODING_DELAY_MS:1000}` | Delay between reconciliation items (milliseconds)           |

## Available Providers

| Provider        | Free Tier                   | API Key Required | Rate Limits                 |
|-----------------|-----------------------------|------------------|-----------------------------|
| **Nominatim**   | Yes                         | No               | 1 request/second            |
| **Photon**      | Yes                         | No               | Unknown                     |
| **Google Maps** | Limited                     | Yes              | 40,000 requests/month free  |
| **Mapbox**      | Limited, see ToS note below | Yes              | 100,000 requests/month free |
| **Geoapify**    | Yes                         | Yes              | 3,000 requests/day free     |
| **ChibiGeo**    | Yes                         | Yes              | 2,500 requests/day free     |

## Geocoding Configuration

| Property                                 | Default                               | Description                                                               |
|------------------------------------------|---------------------------------------|---------------------------------------------------------------------------|
| `GEOPULSE_GEOCODING_PRIMARY_PROVIDER`    | `nominatim`                           | Primary geocoding service (`nominatim`, `googlemaps`, `mapbox`, `photon`, `geoapify`, `chibigeo`) |
| `GEOPULSE_GEOCODING_FALLBACK_PROVIDER`   | _(empty)_                             | Fallback service if primary fails                                         |
| `GEOPULSE_GEOCODING_NOMINATIM_ENABLED`   | `true`                                | Enable Nominatim geocoding service                                        |
| `GEOPULSE_GEOCODING_NOMINATIM_URL`       | `https://nominatim.openstreetmap.org` | Nominatim url                                                             |
| `GEOPULSE_GEOCODING_NOMINATIM_LANGUAGE`  | _(empty)_                             | Nominatim language preference (BCP 47: en-US, de, uk, ja). If not set, no Accept-Language header is sent |
| `GEOPULSE_GEOCODING_PHOTON_ENABLED`      | `false`                               | Enable Photon geocoding service                                           |
| `GEOPULSE_GEOCODING_PHOTON_URL`          | `https://photon.komoot.io`            | Photon url                                                                |
| `GEOPULSE_GEOCODING_PHOTON_LANGUAGE`     | _(empty)_                             | Photon language preference (allowed: de, pl, el, en, es, fa, fr, it, ja, ko). If not set, no Accept-Language header/lang query parameter is sent |
| `GEOPULSE_GEOCODING_GOOGLE_MAPS_ENABLED` | `false`                               | Enable Google Maps geocoding service                                      |
| `GEOPULSE_GEOCODING_GOOGLE_MAPS_API_KEY` | _(empty)_                             | Google Maps API key (required for Google Maps)                            |
| `GEOPULSE_GEOCODING_GOOGLE_MAPS_LANGUAGE` | _(empty)_                             | Google Maps language code for reverse geocoding responses (optional, query param `language`) |
| `GEOPULSE_GEOCODING_MAPBOX_ENABLED`      | `false`                               | Enable Mapbox geocoding service                                           |
| `GEOPULSE_GEOCODING_MAPBOX_ACCESS_TOKEN` | _(empty)_                             | Mapbox access token (required for Mapbox)                                 |
| `GEOPULSE_GEOCODING_GEOAPIFY_ENABLED`    | `false`                               | Enable Geoapify geocoding service                                         |
| `GEOPULSE_GEOCODING_GEOAPIFY_API_KEY`    | _(empty)_                             | Geoapify API key (required for Geoapify)                                  |
| `GEOPULSE_GEOCODING_GEOAPIFY_LANGUAGE`   | _(empty)_                             | Geoapify language preference (optional)                                   |
| `GEOPULSE_GEOCODING_GEOAPIFY_DELAY_MS`   | `0`                                   | Delay between Geoapify requests. Free tier is daily-quota based.          |
| `GEOPULSE_GEOCODING_CHIBIGEO_ENABLED`    | `false`                               | Enable ChibiGeo geocoding service                                         |
| `GEOPULSE_GEOCODING_CHIBIGEO_URL`        | `https://app.chibigeo.com/v1/photon`  | ChibiGeo Photon-compatible URL                                            |
| `GEOPULSE_GEOCODING_CHIBIGEO_API_KEY`    | _(empty)_                             | ChibiGeo API key (required for ChibiGeo)                                  |
| `GEOPULSE_GEOCODING_CHIBIGEO_LANGUAGE`   | _(empty)_                             | ChibiGeo Photon-compatible language preference                            |
| `GEOPULSE_GEOCODING_CHIBIGEO_DELAY_MS`   | `0`                                   | Delay between ChibiGeo requests. Free tier is daily-quota based.          |

## Custom Providers

Administrators can add additional reverse geocoding providers from **Admin Dashboard > System Settings > Geocoding**.
Custom providers are stored in GeoPulse's database and can be selected as the primary or fallback provider after they
are enabled.

Use custom providers when you need more than one endpoint with the same response format, for example:

- A self-hosted Photon instance as the primary provider and public Photon as fallback
- Multiple Nominatim-compatible endpoints with different URLs or rate limits
- A Photon-compatible paid service that requires custom request headers
- A self-hosted server for your home country as the primary provider and public Photon as fallback for trips abroad. For example, [GridPin](https://gridpin.dev/reverse-geocoding) answers from a single country file: type **Photon compatible**, URL `http://gridpin:8080/photon`

Custom provider fields:

| Field | Description |
|-------|-------------|
| **Name** | Stable routing key. Use lowercase letters, numbers, and hyphens only, for example `local-photon`. This cannot match a built-in provider name. |
| **Display Name** | Human-readable name shown in provider lists and cached geocoding records. |
| **Type** | Response format parser to use. Supported values are **Photon compatible** and **Nominatim compatible**. |
| **URL** | Base URL of the provider endpoint, for example `https://photon.komoot.io`. |
| **Enabled** | Only enabled providers can be selected as primary or fallback. |
| **Language** | Optional provider language preference. Photon-compatible providers support: `de`, `pl`, `el`, `en`, `es`, `fa`, `fr`, `it`, `ja`, `ko`. |
| **Delay** | Optional per-provider delay in milliseconds. If empty, GeoPulse uses the global geocoding delay. |
| **Headers JSON** | Optional request headers as a JSON object, for example `{"X-Api-Key":"secret"}`. Header values are encrypted at rest. |

Custom providers cannot be disabled or deleted while they are selected as the primary or fallback provider. Change the
primary/fallback setting first, then edit or remove the provider.

> **Provider switch behavior:** changing primary/fallback provider affects only new lookups.
> Existing cached geocoding records are reused until you run reconciliation from the Reverse Geocoding Management page.
>
> **BBox safety behavior:** provider bboxes larger than `GEOPULSE_GEOCODING_CACHE_MAX_BBOX_AREA_KM2` are automatically dropped, so they cannot over-match unrelated points. Area is measured on the same lon/lat rectangle used for containment matching, which also catches boxes spanning the full longitude range or the antimeridian.

## SOCKS5 Proxy

GeoPulse can send every geocoding provider request through a SOCKS5 proxy: reverse geocoding, place search and
reconciliation, for the built-in providers and for custom providers. Turn it on in
**Admin Dashboard > System Settings > Geocoding > Proxy**, or with the environment variables below. Changes made in the
admin panel apply to the next request without a restart; the environment variables are the defaults used until a value
is saved in the admin panel.

| Environment Variable                       | Default   | Description                                                                                   |
|--------------------------------------------|-----------|-----------------------------------------------------------------------------------------------|
| `GEOPULSE_GEOCODING_PROXY_ENABLED`         | `false`   | Send all geocoding provider requests through the proxy                                        |
| `GEOPULSE_GEOCODING_PROXY_HOST`            | _(empty)_ | Proxy host name or IP address, without scheme or port. Required when the proxy is enabled     |
| `GEOPULSE_GEOCODING_PROXY_PORT`            | `1080`    | Proxy port                                                                                    |
| `GEOPULSE_GEOCODING_PROXY_USERNAME`        | _(empty)_ | Optional. Needs a password with it                                                            |
| `GEOPULSE_GEOCODING_PROXY_PASSWORD`        | _(empty)_ | Optional. Needs a username with it. Stored encrypted when set in the admin panel              |
| `GEOPULSE_GEOCODING_PROXY_NON_PROXY_HOSTS` | _(empty)_ | Provider hosts that connect directly, for example `localhost,*.lan,192.168.*`                 |

How it behaves:

- **The proxy resolves provider host names.** GeoPulse sends the provider's host name to the proxy instead of looking
  it up itself. Only the proxy's own host name is looked up locally; use an IP address
  for the proxy host to avoid that lookup too.
- **No direct fallback.** If the proxy is unreachable or rejects the login, the request fails and is retried as usual,
  but never sent directly. A fallback provider goes through the same proxy.
- **Bypass list.** Comma-separated host names or IP addresses with `*` wildcards, matched case-insensitively against
  the host in the provider URL. `*.lan` matches `nominatim.home.lan` but not `lan`; `192.168.*` only matches provider
  URLs that use such an IP literally. CIDR ranges, ports and URLs are not supported. Typical use: a self-hosted
  Nominatim or Photon on your LAN that the proxy cannot reach.
- **Invalid settings fail closed.** The admin panel refuses inconsistent settings (for example a username without a password). If
  the environment variables are inconsistent, GeoPulse logs an error at startup and geocoding requests fail until it
  is fixed.
- **Credentials.** SOCKS5 usernames and passwords travel unencrypted between GeoPulse and the proxy. Requests to HTTPS
  providers stay encrypted end to end through the proxy.

> **SOCKS4 is not supported.** A bug in the Netty and Vert.x libraries that GeoPulse's HTTP client is built on closes
> every SOCKS4 connection right after the request is sent, so SOCKS4 proxies cannot work. Use a proxy that speaks
> SOCKS5; most SOCKS servers (Dante, microsocks, `ssh -D`, Shadowsocks clients) do.

Not covered by this proxy: the GeoNames city and country downloads at startup, other integrations (weather, AI,
Immich and others), and map tiles, which the browser loads directly.

> **Note:** GeoPulse builds the Google Maps, Mapbox and Geoapify clients itself, so of the
> `quarkus.rest-client.googlemaps-api.*`, `mapbox-api.*` and `geoapify-api.*` properties only `url` applies to them.

## Service Setup

**Nominatim (Default)**

- No API key required
- Uses OpenStreetMap data
- Rate limited to 1 request per second
- Best for privacy-conscious users
- Possible to use self-hosted version
- Language can be configured via `GEOPULSE_GEOCODING_NOMINATIM_LANGUAGE` (e.g., "en-US", "de", "uk")

**Photon**

- No API key required
- Rate limited to 2 request per second
- Possible to use self-hosted version
- Language can be configured via `GEOPULSE_GEOCODING_PHOTON_LANGUAGE` (allowed: "de", "pl", "el", "en", "es", "fa", "fr", "it", "ja", "ko")

**Geoapify**

1. Create an account at [Geoapify](https://www.geoapify.com/)
2. Generate an API key
3. Enable `GEOPULSE_GEOCODING_GEOAPIFY_ENABLED=true`
4. Set `GEOPULSE_GEOCODING_GEOAPIFY_API_KEY`

Geoapify supports both reverse geocoding and forward search. The default request delay is `0` because the free tier is daily-quota based rather than per-second based.

**ChibiGeo**

1. Create an account at [ChibiGeo](https://chibigeo.com/)
2. Generate an API key
3. Enable `GEOPULSE_GEOCODING_CHIBIGEO_ENABLED=true`
4. Set `GEOPULSE_GEOCODING_CHIBIGEO_API_KEY`

ChibiGeo is Photon-compatible and supports both reverse geocoding and forward search. GeoPulse sends the key as `X-Api-Key` and reuses the Photon response parser.

**Google Maps**

1. Get API key from [Google Cloud Console](https://console.cloud.google.com/)
2. Enable Geocoding API
3. Set billing account (free tier available)
4. Optional: set `GEOPULSE_GEOCODING_GOOGLE_MAPS_LANGUAGE` to force localized reverse geocoding results (Google `language` query param)

Supported Google Maps language codes:

| Language Code | Language | Language Code | Language |
|---------------|----------|---------------|----------|
| `af` | Afrikaans | `ja` | Japanese |
| `sq` | Albanian | `kn` | Kannada |
| `am` | Amharic | `kk` | Kazakh |
| `ar` | Arabic | `km` | Khmer |
| `hy` | Armenian | `ko` | Korean |
| `az` | Azerbaijani | `ky` | Kyrgyz |
| `eu` | Basque | `lo` | Lao |
| `be` | Belarusian | `lv` | Latvian |
| `bn` | Bengali | `lt` | Lithuanian |
| `bs` | Bosnian | `mk` | Macedonian |
| `bg` | Bulgarian | `ms` | Malay |
| `my` | Burmese | `ml` | Malayalam |
| `ca` | Catalan | `mr` | Marathi |
| `zh` | Chinese | `mn` | Mongolian |
| `zh-CN` | Chinese (Simplified) | `ne` | Nepali |
| `zh-HK` | Chinese (Hong Kong) | `no` | Norwegian |
| `zh-TW` | Chinese (Traditional) | `pl` | Polish |
| `hr` | Croatian | `pt` | Portuguese |
| `cs` | Czech | `pt-BR` | Portuguese (Brazil) |
| `da` | Danish | `pt-PT` | Portuguese (Portugal) |
| `nl` | Dutch | `pa` | Punjabi |
| `en` | English | `ro` | Romanian |
| `en-AU` | English (Australian) | `ru` | Russian |
| `en-GB` | English (Great Britain) | `sr` | Serbian (Cyrillic) |
| `et` | Estonian | `sr-Latn` | Serbian (Latin script) |
| `fa` | Farsi | `si` | Sinhalese |
| `fi` | Finnish | `sk` | Slovak |
| `fil` | Filipino | `sl` | Slovenian |
| `fr` | French | `es` | Spanish |
| `fr-CA` | French (Canada) | `es-419` | Spanish (Latin America) |
| `gl` | Galician | `sw` | Swahili |
| `ka` | Georgian | `sv` | Swedish |
| `de` | German | `ta` | Tamil |
| `el` | Greek | `te` | Telugu |
| `gu` | Gujarati | `th` | Thai |
| `iw` | Hebrew | `tr` | Turkish |
| `hi` | Hindi | `uk` | Ukrainian |
| `hu` | Hungarian | `ur` | Urdu |
| `is` | Icelandic | `uz` | Uzbek |
| `id` | Indonesian | `vi` | Vietnamese |
| `it` | Italian | `zu` | Zulu |

**Mapbox**

1. Create account at [Mapbox](https://account.mapbox.com/)
2. Generate access token
3. Monitor usage in dashboard

> ⚖️Terms of Service & Free Tier Notice for Mapbox
>
> Mapbox usage in this app is optional and requires your own access token.
>
> By providing a Mapbox token, you agree to the Mapbox Terms of Service and are responsible for complying with them,
> including any usage, caching, or data-storage restrictions.
>
> The Mapbox free tier includes a limited number of monthly requests and is intended for development and light personal
> use.
>
> If you exceed those limits or need to store geocoding results long-term — for example, saving reverse-geocoded
> addresses in your database (which this app does by default) — you may need a **paid** or **commercial** plan that
> supports permanent data storage.

# Configuration

## Docker / Docker Compose

```bash
# Geocoding Service Configuration
GEOPULSE_GEOCODING_PRIMARY_PROVIDER=nominatim
GEOPULSE_GEOCODING_FALLBACK_PROVIDER=googlemaps

# Service Enablement
GEOPULSE_GEOCODING_NOMINATIM_ENABLED=true
GEOPULSE_GEOCODING_GOOGLE_MAPS_ENABLED=true
GEOPULSE_GEOCODING_MAPBOX_ENABLED=false
GEOPULSE_GEOCODING_GEOAPIFY_ENABLED=false
GEOPULSE_GEOCODING_CHIBIGEO_ENABLED=false

# Custom URLs
GEOPULSE_GEOCODING_NOMINATIM_URL=https://nominatim.openstreetmap.org
GEOPULSE_GEOCODING_PHOTON_URL=https://photon.komoot.io

# Language preferences (optional - if not set, providers return local language)
GEOPULSE_GEOCODING_NOMINATIM_LANGUAGE=en-US
GEOPULSE_GEOCODING_PHOTON_LANGUAGE=en
GEOPULSE_GEOCODING_GOOGLE_MAPS_LANGUAGE=en
GEOPULSE_GEOCODING_GEOAPIFY_LANGUAGE=en
GEOPULSE_GEOCODING_CHIBIGEO_LANGUAGE=en

# API Credentials (if using paid services)
GEOPULSE_GEOCODING_GOOGLE_MAPS_API_KEY=your_google_api_key_here
GEOPULSE_GEOCODING_MAPBOX_ACCESS_TOKEN=your_mapbox_token_here
GEOPULSE_GEOCODING_GEOAPIFY_API_KEY=your_geoapify_api_key_here
GEOPULSE_GEOCODING_CHIBIGEO_API_KEY=your_chibigeo_api_key_here

#Delay between requests to geocoding provider
GEOPULSE_GEOCODING_DELAY_MS=1000
GEOPULSE_GEOCODING_GEOAPIFY_DELAY_MS=0
GEOPULSE_GEOCODING_CHIBIGEO_DELAY_MS=0

# Resilience tuning (optional)
GEOPULSE_GEOCODING_RETRY_MAX_RETRIES=5
GEOPULSE_GEOCODING_RETRY_DELAY_MS=1250
GEOPULSE_GEOCODING_RETRY_JITTER_MS=250
GEOPULSE_GEOCODING_CB_FAILURE_RATIO=0.7
GEOPULSE_GEOCODING_CB_REQUEST_VOLUME=10
GEOPULSE_GEOCODING_CB_DELAY_SECONDS=20
GEOPULSE_GEOCODING_CB_SUCCESS_THRESHOLD=2
GEOPULSE_GEOCODING_RECONCILE_ITEM_MAX_ATTEMPTS=4
GEOPULSE_GEOCODING_RECONCILE_CIRCUIT_OPEN_WAIT_MS=20000
GEOPULSE_GEOCODING_RECONCILE_INTER_ITEM_DELAY_MS=1000
```

## Kubernetes / Helm

Configure geocoding in `values.yaml`:

```yaml
config:
  geocoding:
    primaryProvider: "nominatim"
    fallbackProvider: "googlemaps"
    delayMs: 1000
    nominatim:
      enabled: true
      url: "https://nominatim.openstreetmap.org"
      language: "en-US"  # Optional
    photon:
      enabled: false
      url: "https://photon.komoot.io"
      language: "en-US"  # Optional
    googleMaps:
      enabled: true
      apiKey: "your-api-key"  # Stored as Kubernetes Secret
      language: "en"  # Optional (Google supported language code)
    mapbox:
      enabled: false
      accessToken: ""
    geoapify:
      enabled: false
      apiKey: "your-api-key"
      language: "en"
      delayMs: 0
    chibigeo:
      enabled: false
      url: "https://app.chibigeo.com/v1/photon"
      apiKey: "your-api-key"
      language: "en"
      delayMs: 0
```

Apply with: `helm upgrade geopulse ./helm/geopulse -f custom-values.yaml`

For more details, see the [Helm Configuration Guide](/docs/getting-started/deployment/helm-deployment#geocoding-configuration).

## Choose a result during manual reconciliation

On **Geocoding Management**, click a row's **Reconcile** action, or select exactly one row and click **Reconcile Selected**. Choose an enabled provider and click **Load candidates**, then review the results and save. The first candidate is selected automatically; you can choose a different result before saving. The dialog shows available category/address information and distance from the recorded coordinates. Cancelling leaves saved data unchanged.

Photon (including ChibiGeo and custom Photon providers) and Geoapify request up to 10 results. Google Maps and Mapbox show up to 10 returned results. Nominatim and custom Nominatim return a single reverse result. Providers can return fewer candidates; not every candidate represents a business or POI.

Saving corrects all your stays linked to that geocoding entry. Shared provider entries are copied for your user, leaving other users' data unchanged. Recorded GPS coordinates are preserved. Your correction can also influence future user-specific geocoding cache matches. Multiple-row and **Reconcile All** operations continue to select the provider's preferred result automatically.

### Candidate API

Both endpoints require authentication and use the `/api/v1/geocoding` prefix:

- `POST /{id}/reconciliation-candidates` with `{ "providerName": "Photon" }` returns `previewId` and a `candidates` array. Each candidate contains `id`, `displayName`, optional `category` and `address`, `city`, `country`, `latitude`, `longitude`, and `distanceMeters`.
- `POST /{id}/reconciliation-selection` with `{ "previewId": "<returned UUID>", "candidateId": 1 }` saves that candidate and returns the resulting geocoding DTO. Its `id` can change when a shared entry is copied.

Previews expire after 10 minutes, and loading another preview replaces the user's previous preview. They are held in server memory and are lost on restart; deployments with multiple backend replicas require requests to reach the same replica. Expired previews, changed target entries, invalid candidates and disabled providers require reloading candidates. Candidate data supplied by the client is never used as the saved provider result.
