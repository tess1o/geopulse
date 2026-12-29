import favoriteHistory from './favoriteHistory.js'
import missingActivity from './missingActivity.js'
import nav from './nav.js'
import search from './search.js'
import memories from './memories.js'
import common from './common.js'
import errors from './errors.js'
import insights from './insights.js'
import badges from './badges.js'
import movementTypes from './movementTypes.js'
import profile from './profile/index.js'
import settings from './settings.js'
import weather from './weather.js'
import auth from './auth.js'
import timeline from './timeline.js'
import trips from './trips.js'
import data from './data.js'
import sharing from './sharing.js'
import admin from './admin.js'
import adminSettings from './adminSettings.js'
import adminProviderSettings from './adminProviderSettings.js'
import adminAuditInvitations from './adminAuditInvitations.js'
import adminCampaignsAndUsers from './adminCampaignsAndUsers.js'
import analytics from './analytics.js'
import digest from './digest.js'
import maps from './maps.js'
import ui from './ui.js'
import notifications from './notifications.js'
import friends from './friends.js'
import place from './place.js'
import geofences from './geofences.js'
import locationAnalytics from './locationAnalytics.js'
import locationSources from './locationSources.js'
import timelineJobs from './timelineJobs.js'
import help from './help.js'
import aiChat from './aiChat.js'
import geocoding from './geocoding.js'
import timelinePreferences from './timelinePreferences.js'
import technicalData from './technicalData.js'
import classification from './classification.js'
import photoViewer from './photoViewer.js'
import favoritesGeocodingDialogs from './favoritesGeocodingDialogs.js'
import tripDialogs from './tripDialogs.js'
import miscDialogs from './miscDialogs.js'
import imports from './imports.js'
import exports_ from './exports.js'

/**
 * German catalog (Deutsch).
 *
 * Loaded on demand; any key missing here falls back to English.
 *
 * Style: informal "du" with full imperative forms ("Prüfe", "Versuche", "Klicke"), short and natural
 * like modern German apps. Dates and numbers are formatted through `de-DE`, never written into the
 * strings; hard-coded numbers in labels use a thousands separator ("10.000 m"). Product and format
 * names stay as they are (GeoPulse, GPX, GeoJSON, OwnTracks, Immich, Home Assistant, OIDC, MCP, ...).
 *
 * Glossary -- keep these consistent across all files:
 *   Timeline            -> Zeitleiste
 *   Stay                -> Aufenthalt
 *   Trip                -> Strecke (timeline segment; vehicle compounds stay: Autofahrt, Zugfahrt, ...);
 *                          Reise (in Trip Plans)
 *   Distance            -> Distanz ("Strecke" is reserved for trips)
 *   Trip plan           -> Reiseplan
 *   Stop (trip plan)    -> Stopp
 *   Collaborator        -> Mitwirkende
 *   Data gap            -> Datenlücke
 *   Location source     -> Standortquelle
 *   GPS points          -> GPS-Punkte
 *   Friends             -> Freunde
 *   Favorites           -> Favoriten
 *   Dashboard           -> Übersicht
 *   Settings            -> Einstellungen
 *   Preferences         -> Einstellungen (Timeline Preferences -> Zeitleisten-Einstellungen)
 *   Geofence            -> Geofence
 *   Share link          -> Freigabelink
 *   Sign in / Sign out  -> Anmelden / Abmelden (also for Login / Logout)
 *   Sign up / Register  -> Registrieren
 *   Account             -> Konto
 *   Invitation          -> Einladung
 *   Import / Export     -> Import / Export (verbs: importieren / exportieren)
 *   Geocoding           -> Geocodierung (Reverse geocoding -> Rückwärts-Geocodierung)
 *   Backup              -> Sicherung (feminine: "die Sicherung")
 *   Map matching        -> Kartenabgleich (result: angepasste Route)
 *   Journey Insights    -> Reiseeinblicke
 *   Coverage Explorer   -> Erkundete Gebiete
 *   N/A                 -> – (en dash)
 *   Admin / administrator -> Admin / Administration ("wende dich an deine Administration")
 */
export default {
    favoriteHistory,
    missingActivity,
    nav,
    search,
    memories,
    common,
    errors,
    insights,
    badges,
    movementTypes,
    profile,
    settings,
    weather,
    auth,
    timeline,
    trips,
    data,
    sharing,
    admin,
    adminSettings,
    adminProviderSettings,
    adminAuditInvitations,
    adminCampaignsAndUsers,
    analytics,
    digest,
    maps,
    ui,
    notifications,
    friends,
    place,
    geofences,
    locationAnalytics,
    locationSources,
    timelineJobs,
    help,
    aiChat,
    geocoding,
    timelinePreferences,
    technicalData,
    classification,
    photoViewer,
    favoritesGeocodingDialogs,
    tripDialogs,
    miscDialogs,
    imports,
    exports: exports_,
}
