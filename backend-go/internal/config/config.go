// Package config reads the settings from the environment variables the Java backend uses.
package config

import (
	"context"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
)

// Env has the environment variables by name. Tests use what they need.
type Env map[string]string

// Environment reads the variables in the form of os.Environ.
func Environment(variables []string) Env {
	env := Env{}
	for _, variable := range variables {
		name, value, _ := strings.Cut(variable, "=")
		env[name] = value
	}
	return env
}

type Config struct {
	// Env is for the settings that administrators and users can change; the environment has their defaults.
	Env Env

	Port     string
	Migrate  bool // update the database schema at start
	Database *pgxpool.Config

	Cookies  Cookies
	CORS     []string // origins of other sites whose pages may call the API; nil for none
	Proxy    Proxy
	Sessions Sessions
	Mobile   Mobile
	Memos    Memos
	Immich   Immich
	Export   Export
	Import   Import
	Backup   Backup
	Metrics  Metrics
	Trips    Trips
	OIDC     OIDC
	Admin    Admin
	Demo     Demo

	NotificationCleanup time.Duration // how often old notifications are deleted
	WeatherCleanup      *background.Schedule
	MapMatching         MapMatching

	GPSFilter GPSFilter
	PingIsNow bool // a ping of OwnTracks counts as made when it arrives
	MQTT      MQTT

	AvatarMaxBytes    int
	CoverageByDefault bool // new users have the coverage map
	AccessLog         bool // write each request into the log
	LogJSON           bool
	InvitationURL     string // where the web application is, for the links of invitations, or ""

	Geocoding     Geocoding
	LocationZones LocationZones

	SettingsCache time.Duration // how long changes made to the settings directly in the database may go unnoticed

	// EncryptionKeyLocation is the file with the key of secrets in the database.
	EncryptionKeyLocation string

	TimelineItemLimit int

	// Scheduler runs the regular jobs. It is only for switching them off when another backend works on the same database.
	Scheduler        bool
	TimelineInterval time.Duration
	TimelineDelay    time.Duration
	TimelineWorkers  int

	GapStays  GapStays
	SafetyNet SafetyNet
	Campaigns Campaigns
	Badges    Badges
	Sharing   Sharing
	Coverage  Coverage

	Water Water

	TimelineMemoryLog bool // write to the log how much memory each part of a rebuild needs

	// MemoryOptions are the variables that tell the Go runtime how much memory to use, for the diagnostics of a job.
	MemoryOptions map[string]string
}

type Cookies struct {
	Secure bool
	Domain string
}

// Sessions says how long somebody stays signed in.
type Sessions struct {
	Idle        time.Duration // without using it
	Absolute    time.Duration // in any case
	AccessToken time.Duration // of a program, which then has to refresh it
	Retention   time.Duration // how long sessions that have ended are kept
}

// Mobile is how the app signs in with a code from the browser.
type Mobile struct {
	CodeLifetime time.Duration
	DeepLink     string // that opens the app, or "" to offer none
	Cleanup      *background.Schedule
}

// OIDC is signing in with an OpenID Connect provider, such as Google or Keycloak.
type OIDC struct {
	Enabled   bool // only tells whether to report the callback address at the start; providers can be added at any time
	Providers []Provider
	// BaseURLs are where the web application is, for the case that administrators have not set it. The first that is
	// not empty counts.
	BaseURLs []string
}

// Provider is an OpenID Connect provider from the environment.
type Provider struct {
	Name         string // in addresses and in the database
	DisplayName  string
	ClientID     string
	ClientSecret string
	DiscoveryURL string
	Scopes       string
	Icon         string
}

// Memos says how long and how many answers of the Memos servers of users are remembered.
type Memos struct {
	CacheTTL     time.Duration
	CacheEntries int
}

// MapMatching says how often trips are looked for that need their roads, and when old results are deleted.
type MapMatching struct {
	Interval time.Duration
	Cleanup  *background.Schedule
}

// Export says where files wait for their download.
type Export struct {
	Directory string
	Interval  time.Duration // how often expired files are removed
}

// Import says where files are kept until they are imported.
type Import struct {
	Directory string
	Chunks    string // for the parts of large files
}

// Immich is about the photo servers of users.
type Immich struct {
	SearchTimeout time.Duration
	CacheTTL      time.Duration // how long and how many answers are remembered
	CacheEntries  int
	FileTimeout   time.Duration
	MaxDistance   float64 // meters from a position to the city whose photos are searched
}

// Backup is how the whole database is saved and restored.
type Backup struct {
	WorkDirectory string   // for files that are being made, and the state of a restore
	Binaries      string   // where pg_dump and pg_restore are, or "" to find them
	Environment   []string // of these programs

	// Restoring creates and renames databases. That is done from another database, and by a user who may; by default that of the application.
	MaintenanceDatabase      string
	AdminUser, AdminPassword string
	SSLMode                  string // as in the address of the database, or ""

	// Cutover is set when the database is about to be replaced. From then on nothing connects to it.
	Cutover *atomic.Bool
}

// Metrics are for Prometheus. What the process and its requests do is always there.
type Metrics struct {
	Enabled  bool          // how much there is in the database, and how long work takes
	Interval time.Duration // of counting

	Points, Users, Timeline, Favorites, Geocoding, Memory, Work bool // the parts
}

// Admin says who becomes administrator.
type Admin struct {
	Email     string // the account with this address, or "" for:
	FirstUser bool
}

// GPSFilter is what new sources of points start with.
type GPSFilter struct {
	Inaccurate       bool
	MaxAccuracy      int // meters
	MaxSpeed         int // km/h
	Duplicates       bool
	DuplicateMinutes int

	// These are for all sources.
	NegativeAccuracy bool // refuse points whose accuracy is below zero
	UsualMinutes     int  // for sources that find duplicates but have no number of minutes
}

// GapStays says when a time without points during a trip was a stay, for users who want to see such stays. The zero value of a
// limit is no default.
type GapStays struct {
	// A short trip around one place, before points are missing, belongs to a stay there.
	ExcursionTime   time.Duration
	ExcursionRadius float64 // in radiuses of a stay

	// Two points that are too far apart for one stay, but too close for a journey of that time.
	SparseTime        time.Duration
	SparseMinDistance float64 // meters
	SparseMaxDistance float64
	SparseMaxSpeed    float64 // km/h

	// Two slow points at the same place.
	Stationary            bool
	StationaryTime        time.Duration
	StationaryMaxDistance float64
	StationaryMaxSpeed    float64
}

// SafetyNet is rebuilding the latest part of all timelines every night, to find and repair what differs.
type SafetyNet struct {
	Schedule *background.Schedule // nil when it is switched off
	Window   time.Duration        // how far it goes back
}

// Sharing is about links that show a location or a timeline to anybody.
type Sharing struct {
	BaseURL                  string        // of the frontend in links, or "" for the address the user sees
	MaxLinks                 int           // of each kind for a user
	LiveToken, TimelineToken time.Duration // how long the token lasts that people get for the password
}

// Coverage is about the map of explored places.
type Coverage struct {
	Interval, Delay time.Duration
	AtOnce          int    // users
	Batch           int    // new points in one transaction
	MonthBatch      int    // points in one statement when a month is made again, which is always one transaction
	WorkMem         string // of PostgreSQL, for making a month or all tiles again
}

// Badges says when the badges of all users are calculated.
type Badges struct {
	Enabled         bool
	Interval, Delay time.Duration
}

// Campaigns rebuild the timelines of many users, after an upgrade or when an administrator asks for it.
type Campaigns struct {
	Interval    time.Duration
	Delay       time.Duration
	AtOnce      int // users in each run
	MaxAttempts int // for a user
}

// Water is the map of water surfaces that boat trips need. More of it is in the settings.
type Water struct {
	File        string // with the map, instead of downloading it
	Interval    time.Duration
	UsersPerRun int // whose points are looked at by the regular job
}

// Demo is an installation where everybody can sign in as one of a few users, who cannot change anything.
type Demo struct {
	Enabled       bool
	AdminReadOnly bool // the users can see what administrators see
}

// Geocoding says how patient the backend is with geocoding servers. The other options are settings.
type Geocoding struct {
	Retries       int // after the first attempt
	RetryDelay    time.Duration
	RetryJitter   time.Duration // the delay is that much longer or shorter
	CircuitWindow int           // so many of the latest requests count
	CircuitRatio  float64       // when so many of them have failed, the server is not asked for a while
	CircuitDelay  time.Duration
	CircuitTrials int // that must succeed afterwards

	// Addresses of servers that administrators cannot change.
	GoogleURL, MapboxURL, GeoapifyURL string
}

// LocationZones is showing times in the time zone of the place where something happened.
type LocationZones struct {
	Enabled       bool
	MaxDistanceKm float64 // to the city the time zone is taken from
}

// Load reads and checks everything, so that a mistake is found when the server starts.
func Load(env Env) (*Config, error) {
	r := reader{env: env}
	// Each rebuild may need two connections: one for its transaction, and one to store an address it looked up.
	workers := max(1, r.number("GEOPULSE_TIMELINE_PROCESSING_THREADS", 2))
	c := &Config{
		Env:      env,
		Port:     r.text("PORT", "8080"),
		Migrate:  r.enabled("QUARKUS_FLYWAY_MIGRATE_AT_START", true),
		Database: r.database(2*workers + 1),
		Proxy:    r.proxy(),
		Cookies: Cookies{
			Secure: r.enabled("GEOPULSE_AUTH_SECURE_COOKIES", false),
			Domain: strings.Trim(r.text("GEOPULSE_COOKIE_DOMAIN", ""), `" `),
		},
		Sessions: Sessions{
			Idle:        r.duration("GEOPULSE_AUTH_SESSION_IDLE_TIMEOUT", 7*24*time.Hour),
			Absolute:    r.duration("GEOPULSE_AUTH_SESSION_ABSOLUTE_TIMEOUT", 90*24*time.Hour),
			AccessToken: r.duration("GEOPULSE_AUTH_ACCESS_TOKEN_LIFESPAN", 30*time.Minute),
			Retention:   r.duration("GEOPULSE_AUTH_SESSION_CLEANUP_RETENTION", 7*24*time.Hour),
		},
		Mobile: Mobile{
			CodeLifetime: time.Duration(r.number("GEOPULSE_AUTH_MOBILE_CODE_EXPIRY_SECONDS", 5)) * time.Second,
			DeepLink:     r.text("GEOPULSE_AUTH_MOBILE_DEEPLINK_URL", "app://auth/code/exchange"),
			Cleanup:      r.schedule("GEOPULSE_AUTH_MOBILE_DEEPLINK_CLEANUP_CRON", "0 0 3 1 * ?"),
		},
		Memos: Memos{
			CacheTTL:     time.Duration(max(r.number("GEOPULSE_MEMOS_NOTES_SEARCH_CACHE_TTL_SECONDS", 300), 1)) * time.Second,
			CacheEntries: max(r.number("GEOPULSE_MEMOS_NOTES_SEARCH_CACHE_MAX_ENTRIES", 200), 1),
		},
		MapMatching: MapMatching{
			Interval: r.duration("GEOPULSE_TIMELINE_MAP_MATCHING_WORKER_INTERVAL", time.Minute),
			Cleanup:  r.schedule("GEOPULSE_TIMELINE_MAP_MATCHING_CACHE_CLEANUP_CRON", "0 45 3 * * ?"),
		},
		Import: Import{
			Directory: r.text("GEOPULSE_IMPORT_TEMP_DIR", "/tmp/geopulse/imports"),
			Chunks:    r.text("GEOPULSE_IMPORT_CHUNKS_DIR", "/tmp/geopulse/chunks"),
		},
		Export: Export{
			Directory: r.text("GEOPULSE_EXPORT_TEMP_DIR", "/tmp/geopulse/exports"),
			Interval:  r.duration("GEOPULSE_EXPORT_SCHEDULER_INTERVAL", 2*time.Second),
		},
		Immich: Immich{
			SearchTimeout: time.Duration(max(r.number("GEOPULSE_IMMICH_PHOTO_SEARCH_TIMEOUT_SECONDS", 15), 1)) * time.Second,
			CacheTTL:      time.Duration(max(r.number("GEOPULSE_IMMICH_PHOTO_SEARCH_CACHE_TTL_SECONDS", 300), 1)) * time.Second,
			CacheEntries:  max(r.number("GEOPULSE_IMMICH_PHOTO_SEARCH_CACHE_MAX_ENTRIES", 200), 1),
			FileTimeout:   time.Duration(max(r.number("GEOPULSE_IMMICH_ASSET_TIMEOUT_SECONDS", 30), 1)) * time.Second,
			MaxDistance:   r.decimal("GEOPULSE_IMMICH_GEONAMES_NORMALIZATION_MAX_DISTANCE_METERS", 50_000),
		},
		OIDC: OIDC{
			Enabled:   r.enabled("GEOPULSE_OIDC_ENABLED", false),
			Providers: r.providers(),
			BaseURLs:  []string{r.text("GEOPULSE_PUBLIC_BASE_URL", ""), r.text("GEOPULSE_UI_URL", "")},
		},
		Backup: Backup{
			WorkDirectory:       r.text("GEOPULSE_BACKUP_WORK_PATH", "/data/geopulse-backups/.work"),
			Binaries:            r.text("GEOPULSE_BACKUP_BINARY_DIRECTORY", ""),
			MaintenanceDatabase: r.text("GEOPULSE_BACKUP_MAINTENANCE_DATABASE", "postgres"),
			AdminUser:           r.text("GEOPULSE_BACKUP_RESTORE_USERNAME", ""),
			AdminPassword:       r.text("GEOPULSE_BACKUP_RESTORE_PASSWORD", ""),
			Cutover:             &atomic.Bool{},
		},
		Metrics: Metrics{
			Enabled:   r.enabled("GEOPULSE_PROMETHEUS_ENABLED", false),
			Interval:  r.duration("GEOPULSE_PROMETHEUS_REFRESH_INTERVAL", 10*time.Minute),
			Points:    r.enabled("GEOPULSE_PROMETHEUS_GPS_POINTS_ENABLED", true),
			Users:     r.enabled("GEOPULSE_PROMETHEUS_USER_METRICS_ENABLED", true),
			Timeline:  r.enabled("GEOPULSE_PROMETHEUS_TIMELINE_ENABLED", true),
			Favorites: r.enabled("GEOPULSE_PROMETHEUS_FAVORITES_ENABLED", true),
			Geocoding: r.enabled("GEOPULSE_PROMETHEUS_GEOCODING_ENABLED", true),
			Memory:    r.enabled("GEOPULSE_PROMETHEUS_MEMORY_ENABLED", true),
			Work:      r.enabled("GEOPULSE_PROMETHEUS_WORKLOAD_ENABLED", true),
		},
		AccessLog:     r.enabled("GEOPULSE_HTTP_ACCESS_LOG_ENABLED", true),
		LogJSON:       r.enabled("GEOPULSE_LOG_JSON_ENABLED", true),
		InvitationURL: r.text("GEOPULSE_INVITATION_BASE_URL", ""),
		Admin: Admin{
			Email:     strings.TrimSpace(r.text("GEOPULSE_ADMIN_EMAIL", "")),
			FirstUser: r.enabled("GEOPULSE_FIRST_USER_ADMIN", true),
		},
		Demo: Demo{
			Enabled:       r.enabled("GEOPULSE_DEMO_MODE", false),
			AdminReadOnly: r.enabled("GEOPULSE_DEMO_ADMIN_READ_ONLY_ENABLED", true),
		},
		GPSFilter: GPSFilter{
			Inaccurate:       r.enabled("GEOPULSE_GPS_FILTER_INACCURATE_DATA_ENABLED", false),
			MaxAccuracy:      r.number("GEOPULSE_GPS_MAX_ALLOWED_ACCURACY", 100),
			MaxSpeed:         r.number("GEOPULSE_GPS_MAX_ALLOWED_SPEED", 250),
			Duplicates:       r.enabled("GEOPULSE_GPS_DUPLICATE_DETECTION_ENABLED", false),
			DuplicateMinutes: r.number("GEOPULSE_GPS_DUPLICATE_DETECTION_THRESHOLD_MINUTES", 2),
			NegativeAccuracy: r.enabled("GEOPULSE_GPS_FILTER_NEGATIVE_ACCURACY_ENABLED", true),
			UsualMinutes:     r.number("GEOPULSE_GPS_DUPLICATE_DETECTION_LOCATION_TIME_THRESHOLD_MINUTES", 2),
		},
		Geocoding: Geocoding{
			Retries:       r.number("GEOPULSE_GEOCODING_RETRY_MAX_RETRIES", 5),
			RetryDelay:    time.Duration(r.number("GEOPULSE_GEOCODING_RETRY_DELAY_MS", 1250)) * time.Millisecond,
			RetryJitter:   time.Duration(r.number("GEOPULSE_GEOCODING_RETRY_JITTER_MS", 250)) * time.Millisecond,
			CircuitWindow: max(1, r.number("GEOPULSE_GEOCODING_CB_REQUEST_VOLUME", 10)),
			CircuitRatio:  r.decimal("GEOPULSE_GEOCODING_CB_FAILURE_RATIO", 0.7),
			CircuitDelay:  time.Duration(r.number("GEOPULSE_GEOCODING_CB_DELAY_SECONDS", 20)) * time.Second,
			CircuitTrials: max(1, r.number("GEOPULSE_GEOCODING_CB_SUCCESS_THRESHOLD", 2)),
			// Quarkus derives these names from its properties.
			GoogleURL:   r.text("QUARKUS_REST_CLIENT_GOOGLEMAPS_API_URL", "https://maps.googleapis.com/maps/api"),
			MapboxURL:   r.text("QUARKUS_REST_CLIENT_MAPBOX_API_URL", "https://api.mapbox.com"),
			GeoapifyURL: r.text("QUARKUS_REST_CLIENT_GEOAPIFY_API_URL", "https://api.geoapify.com"),
		},
		LocationZones: LocationZones{
			Enabled:       r.enabled("GEOPULSE_TIMEZONE_LOCATION_ENABLED", true),
			MaxDistanceKm: r.decimal("GEOPULSE_TIMEZONE_LOCATION_MAX_DISTANCE_KM", 200),
		},
		MQTT:      r.mqtt(),
		PingIsNow: r.enabled("GEOPULSE_OWNTRACKS_PING_TIMESTAMP_OVERRIDE", false),
		// This is no variable of application.properties; Quarkus derives the name from the property.
		WeatherCleanup:        r.schedule("GEOPULSE_WEATHER_TARGET_CLEANUP_JOB_CRON", "0 30 3 * * ?"),
		NotificationCleanup:   r.duration("GEOPULSE_NOTIFICATIONS_USER_NOTIFICATIONS_CLEANUP_SCHEDULER_CADENCE", 12*time.Hour),
		AvatarMaxBytes:        r.number("GEOPULSE_AVATAR_MAX_SIZE_BYTES", 1<<20),
		EncryptionKeyLocation: r.text("GEOPULSE_AI_ENCRYPTION_KEY_LOCATION", "file:/app/keys/ai-encryption-key.txt"),
		TimelineItemLimit:     r.number("GEOPULSE_TIMELINE_VIEW_ITEM_LIMIT", 150),
		Scheduler:             r.enabled("GEOPULSE_SCHEDULER_ENABLED", true),
		TimelineInterval:      r.duration("GEOPULSE_TIMELINE_JOB_INTERVAL", 5*time.Minute),
		TimelineDelay:         r.duration("GEOPULSE_TIMELINE_JOB_DELAY", time.Minute),
		TimelineWorkers:       workers,
		GapStays: GapStays{
			ExcursionTime:   time.Duration(max(0, r.number("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_IN_TRIP_LOCAL_EXCURSION_MAX_DURATION_MINUTES", 30))) * time.Minute,
			ExcursionRadius: max(0.1, r.decimal("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_IN_TRIP_LOCAL_EXCURSION_RADIUS_MULTIPLIER", 2)),

			SparseTime:        time.Duration(max(0, r.number("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_SPARSE_IN_TRIP_MIN_GAP_DURATION_FLOOR_HOURS", 3))) * time.Hour,
			SparseMinDistance: r.decimal("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_SPARSE_IN_TRIP_MIN_BOUNDARY_DISTANCE_METERS", 150),
			SparseMaxDistance: r.decimal("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_SPARSE_IN_TRIP_MAX_BOUNDARY_DISTANCE_METERS", 800),
			SparseMaxSpeed:    r.decimal("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_SPARSE_IN_TRIP_MAX_IMPLIED_SPEED_KMH", 1),

			Stationary:            r.enabled("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_STATIONARY_BOUNDARY_IN_TRIP_ENABLED", true),
			StationaryTime:        time.Duration(max(0, r.number("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_STATIONARY_BOUNDARY_IN_TRIP_MIN_GAP_DURATION_FLOOR_HOURS", 3))) * time.Hour,
			StationaryMaxDistance: r.decimal("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_STATIONARY_BOUNDARY_IN_TRIP_MAX_BOUNDARY_DISTANCE_METERS", 100),
			StationaryMaxSpeed:    r.decimal("GEOPULSE_TIMELINE_GAP_STAY_INFERENCE_STATIONARY_BOUNDARY_IN_TRIP_MAX_IMPLIED_SPEED_KMH", 1),
		},
		SafetyNet: SafetyNet{
			Schedule: r.schedule("GEOPULSE_TIMELINE_SAFETY_NET_CRON", "0 30 3 * * ?"),
			Window:   time.Duration(r.number("GEOPULSE_TIMELINE_SAFETY_NET_WINDOW_HOURS", 48)) * time.Hour,
		},
		Campaigns: Campaigns{
			Interval:    r.duration("GEOPULSE_TIMELINE_REGENERATION_CAMPAIGN_INTERVAL", 5*time.Minute),
			Delay:       r.duration("GEOPULSE_TIMELINE_REGENERATION_CAMPAIGN_DELAY", 2*time.Minute),
			AtOnce:      max(1, r.number("GEOPULSE_TIMELINE_REGENERATION_CAMPAIGN_MAX_CONCURRENT_TASKS", 2)),
			MaxAttempts: r.number("GEOPULSE_TIMELINE_REGENERATION_CAMPAIGN_MAX_ATTEMPTS", 5),
		},
		Sharing: Sharing{
			BaseURL:       strings.TrimSpace(r.text("GEOPULSE_SHARE_BASE_URL", "")),
			MaxLinks:      r.number("GEOPULSE_SHARING_MAX_LINKS_PER_USER", 10),
			LiveToken:     time.Duration(r.number("GEOPULSE_SHARING_TEMP_TOKEN_LIFESPAN", 1800)) * time.Second,
			TimelineToken: time.Duration(r.number("GEOPULSE_SHARING_TEMP_TOKEN_TIMELINE_LIFESPAN", 7200)) * time.Second,
		},
		Coverage: Coverage{
			Interval:   r.duration("GEOPULSE_COVERAGE_JOB_INTERVAL", 2*time.Hour),
			Delay:      r.durationOrZero("GEOPULSE_COVERAGE_JOB_DELAY", 0),
			AtOnce:     max(1, r.number("GEOPULSE_COVERAGE_PROCESSING_MAX_CONCURRENT_TASKS", 2)),
			Batch:      max(1, r.number("GEOPULSE_COVERAGE_PROCESSING_BATCH_SIZE", 50_000)),
			MonthBatch: max(1, r.number("GEOPULSE_COVERAGE_PROCESSING_MONTH_CHUNK_POINTS", 100_000)),
			WorkMem:    r.text("GEOPULSE_COVERAGE_PROCESSING_WORK_MEM", "64MB"),
		},
		Badges: Badges{
			Enabled:  r.enabled("GEOPULSE_BADGES_CALCULATION_ENABLED", true),
			Interval: r.duration("GEOPULSE_BADGES_CALCULATION_INTERVAL", 30*time.Minute),
			Delay:    r.duration("GEOPULSE_BADGES_CALCULATION_DELAY", 5*time.Minute),
		},
		Water: Water{
			File:        strings.TrimSpace(r.text("GEOPULSE_WATER_DATASET_LOCAL_PATH", "")),
			Interval:    r.duration("GEOPULSE_BOAT_WATER_EVIDENCE_MAINTENANCE_INTERVAL", 15*time.Minute),
			UsersPerRun: max(1, r.number("GEOPULSE_BOAT_WATER_EVIDENCE_MAINTENANCE_MAX_USERS_PER_RUN", 25)),
		},
		Trips: Trips{
			VisitDistance:     r.decimal("GEOPULSE_TRIP_VISIT_MATCHING_MAX_DISTANCE_METERS", 400),
			AutoThreshold:     r.decimal("GEOPULSE_TRIP_VISIT_MATCHING_AUTO_THRESHOLD", 0.85),
			SuggestThreshold:  r.decimal("GEOPULSE_TRIP_VISIT_MATCHING_SUGGEST_THRESHOLD", 0.55),
			ExactNameDistance: r.decimal("GEOPULSE_TRIP_VISIT_MATCHING_EXACT_NAME_BOOST_DISTANCE_METERS", 120),
			MatchAfterRebuild: r.enabled("GEOPULSE_TRIP_VISIT_MATCHING_AUTO_APPLY_ON_REGENERATION", true),
			SummaryMinVisits:  r.number("GEOPULSE_TRIP_SUMMARY_PLACES_PAGE", 1),
			SummaryMaxPlaces:  r.number("GEOPULSE_TRIP_SUMMARY_PLACES_PAGE_SIZE", 10000),
		},
		TimelineMemoryLog: r.enabled("GEOPULSE_TIMELINE_MEMORY_DIAGNOSTICS_ENABLED", false),
	}
	if !r.enabled("GEOPULSE_AUTH_MOBILE_DEEPLINK_CLEANUP_ENABLED", true) {
		c.Mobile.Cleanup = nil
	}
	if !r.enabled("GEOPULSE_TIMELINE_SAFETY_NET_ENABLED", true) {
		c.SafetyNet.Schedule = nil
	}
	if r.enabled("GEOPULSE_CORS_ENABLED", false) {
		c.CORS = r.list("GEOPULSE_CORS_ORIGINS", r.text("GEOPULSE_UI_URL", "http://localhost:5555"))
	}
	if r.enabled("GEOPULSE_SETTINGS_CACHE_ENABLED", true) {
		c.SettingsCache = r.durationOrZero("GEOPULSE_SETTINGS_CACHE_TTL", time.Hour)
	}
	for _, name := range []string{"PATH", "HOME", "LANG", "LC_ALL"} {
		if value := r.text(name, ""); value != "" {
			c.Backup.Environment = append(c.Backup.Environment, name+"="+value)
		}
	}
	if c.Database != nil {
		if u, err := url.Parse(strings.TrimPrefix(r.text("GEOPULSE_POSTGRES_URL", ""), "jdbc:")); err == nil {
			c.Backup.SSLMode = u.Query().Get("sslmode")
		}
		c.Database.BeforeConnect = func(context.Context, *pgx.ConnConfig) error {
			if c.Backup.Cutover.Load() {
				return errors.New("the database is being replaced")
			}
			return nil
		}
	}
	c.MemoryOptions = map[string]string{}
	for _, name := range []string{"GOMEMLIMIT", "GOGC"} {
		if value := r.text(name, ""); value != "" {
			c.MemoryOptions[name] = value
		}
	}
	return c, errors.Join(r.problems...)
}

// database reads how to connect. The pool has at least the given number of connections when it is needed.
func (r *reader) database(connections int) *pgxpool.Config {
	const name = "GEOPULSE_POSTGRES_URL"
	u, err := url.Parse(strings.TrimPrefix(r.text(name, ""), "jdbc:"))
	if err != nil || u.Host == "" {
		r.problem(name, "must be set to jdbc:postgresql://host:port/database")
		return nil
	}
	// Other JDBC driver options mean nothing here, and PostgreSQL rejects settings it does not know.
	options := url.Values{}
	if mode := u.Query().Get("sslmode"); mode != "" {
		options.Set("sslmode", mode)
	}
	u.RawQuery = options.Encode()

	c, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		r.problem(name, err.Error())
		return nil
	}
	c.ConnConfig.User = r.text("GEOPULSE_POSTGRES_USERNAME", c.ConnConfig.User)
	c.ConnConfig.Password = r.text("GEOPULSE_POSTGRES_PASSWORD", c.ConnConfig.Password)
	c.ConnConfig.RuntimeParams["application_name"] = "geopulse-go"
	c.ConnConfig.RuntimeParams["timezone"] = "UTC"
	c.ConnConfig.RuntimeParams["jit"] = "off"
	// Every connection costs PostgreSQL 13 to 18 MB. One stays open, because opening it doubles the time of the next
	// request. More than a few only help when many users load a page at the same moment.
	c.MinConns = int32(r.number("GEOPULSE_DB_POOL_MIN_SIZE", 1))
	c.MaxConns = int32(max(r.number("GEOPULSE_DB_POOL_MAX_SIZE", 0), connections))
	c.MaxConnIdleTime = r.durationOrZero("GEOPULSE_DB_POOL_IDLE_REMOVAL_INTERVAL", time.Minute)
	c.MaxConnLifetime = r.durationOrZero("GEOPULSE_DB_POOL_MAX_LIFETIME", 30*time.Minute)
	// Zero disables retirement in Agroal. In pgx it would expire the connection immediately.
	if c.MaxConnIdleTime == 0 {
		c.MaxConnIdleTime = math.MaxInt64
	}
	if c.MaxConnLifetime == 0 {
		c.MaxConnLifetime = math.MaxInt64
	}
	c.HealthCheckPeriod = min(30*time.Second, c.MaxConnIdleTime)
	if acquisition := r.durationOrZero("GEOPULSE_DB_POOL_ACQUISITION_TIMEOUT", time.Minute); acquisition > 0 {
		c.ConnConfig.Tracer = pg.AcquisitionTimeout(acquisition)
	}
	const timeout = "GEOPULSE_DATABASE_TRANSACTION_TIMEOUT_MINUTES"
	minutes := r.number(timeout, 60)
	if minutes > math.MaxInt32/60_000 {
		r.problem(timeout, "exceeds PostgreSQL's transaction limit of 35791 minutes")
	} else {
		c.ConnConfig.RuntimeParams["transaction_timeout"] = strconv.Itoa(minutes) + "min"
	}
	c.AfterConnect = func(_ context.Context, db *pgx.Conn) error {
		// Clients get all times in UTC, whatever the time zone of the server is.
		db.TypeMap().RegisterType(&pgtype.Type{Name: "timestamptz", OID: pgtype.TimestamptzOID, Codec: &pgtype.TimestamptzCodec{ScanLocation: time.UTC}})
		return nil
	}
	return c
}

// Trips is for planned trips. A stop counts as visited when a stay was near enough and long enough.
type Trips struct {
	VisitDistance     float64 // meters; stays farther away are no visit
	AutoThreshold     float64 // how sure it must be, from 0 to 1, to mark the stop as visited
	SuggestThreshold  float64 // and to suggest it
	ExactNameDistance float64 // meters up to which a stay with the same name is always a visit
	MatchAfterRebuild bool

	SummaryMinVisits int // for a place to count; Java calls it the page
	SummaryMaxPlaces int
}
