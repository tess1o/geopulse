// Package system serves the state of the installation: health, version, metrics, and the page with everything administrators should look at.
package system

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/logging"
	"github.com/tess1o/geopulse/backend-go/internal/mapmatch"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/weather"
)

// Features are what other packages know about their own state. The answers are shown as they are.
type Features struct {
	Weather     func(ctx context.Context) (*weather.Report, error)
	Geocoding   func(ctx context.Context) (*geocode.Health, error)
	MapMatching func(ctx context.Context) (*mapmatch.Health, error)
	Timelines   func() generation.Counts
	// LatestBackup returns when the newest backup in a directory was made, or the zero time.
	LatestBackup func(directory string) (time.Time, error)
}

type Service struct {
	db       *pg.Pool
	cfg      config.Metrics
	settings *settings.Store
	features Features
	level    *logging.Level
	apprise  *apprise.Client
	metrics  *metrics.Registry
	version  string

	mu     sync.Mutex
	latest *latestRelease
	counts *counts // for the metrics, or nil
}

func NewService(db *pg.Pool, cfg config.Metrics, values *settings.Store, level *logging.Level, registry *metrics.Registry, features Features, version string) *Service {
	s := &Service{db: db, cfg: cfg, settings: values, features: features, level: level, apprise: apprise.NewClient(values), metrics: registry, version: version}
	registry.Read(s.readProcess)
	registry.Read(s.readCounts)
	return s
}

//openapi:schema VersionStatusResponse
type versionStatus struct {
	CurrentVersion string `json:"currentVersion"`
	// Which implementation of the server is running.
	Backend         implementation `json:"backend"`
	LatestVersion   *string        `json:"latestVersion"`
	UpdateAvailable bool           `json:"updateAvailable"`
	ReleaseURL      string         `json:"releaseUrl"`
	PublishedAt     *string        `json:"publishedAt"`
	SourceStatus    string         `json:"sourceStatus"` // fresh, stale or unavailable
}

func (s *Service) versionStatus(ctx context.Context) (*versionStatus, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	source := "fresh"
	if s.latest == nil || time.Since(s.latest.fetchedAt) > time.Duration(max(1, v.Int("system.version-check.cache-ttl-minutes")))*time.Minute {
		latest, err := fetchLatest(ctx, v)
		switch {
		case err == nil:
			s.latest = latest
		case s.latest != nil:
			slog.Warn("cannot check for a new release", "error", err)
			source = "stale"
		default:
			slog.Warn("cannot check for a new release", "error", err)
			return &versionStatus{CurrentVersion: s.version, Backend: thisBackend, SourceStatus: "unavailable", ReleaseURL: v.String("system.version-check.release-url")}, nil
		}
	}
	l := s.latest
	return &versionStatus{s.version, thisBackend, &l.version, newer(l.version, s.version), l.url, l.publishedAt, source}, nil
}

// newer compares versions like 2.6.1. Anything else is never newer, and has nothing newer.
func newer(candidate, current string) bool {
	a, okA := numbers(candidate)
	b, okB := numbers(strings.TrimPrefix(current, "v"))
	return okA && okB && slices.Compare(a, b) > 0
}

// numbers reads a version. Zeros at its end say nothing: 1.27 is the same as 1.27.0.
func numbers(version string) (parts []int, ok bool) {
	for part := range strings.SplitSeq(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil, false
		}
		parts = append(parts, n)
	}
	for len(parts) > 0 && parts[len(parts)-1] == 0 {
		parts = parts[:len(parts)-1]
	}
	return parts, true
}

//openapi:schema AdminDashboardResponse
type dashboard struct {
	Users        int64           `json:"totalUsers"`
	ActiveUsers  int64           `json:"activeUsers24h"`
	Points       int64           `json:"totalGpsPoints"` // about, when there are many
	RecentPoints int64           `json:"gpsActivity24h"`
	Weather      *weather.Report `json:"weatherStatus"`
	Health       dashboardState  `json:"health"`
	Metrics      metricsEnabled  `json:"metricsEnabled"`
}

//openapi:schema MetricsEnabled
type metricsEnabled struct {
	User bool `json:"user"`
	GPS  bool `json:"gps"`
}

//openapi:schema Health
type dashboardState struct {
	Backup      backupHealth      `json:"backup"`
	Ingestion   ingestionHealth   `json:"ingestion"`
	Geocoding   *geocode.Health   `json:"geocoding"`
	MapMatching *mapmatch.Health  `json:"mapMatching"`
	Timeline    generation.Counts `json:"timeline"`
	Security    securityHealth    `json:"security"`
}

//openapi:schema IngestionHealth
type ingestionHealth struct {
	Latest *time.Time `json:"latestReceivedAt"`
	Points int64      `json:"pointsLast24h"`
}

//openapi:schema SecurityWarningCode
type securityWarning string

const scheduledBackupsDisabled securityWarning = "SCHEDULED_BACKUPS_DISABLED"

//openapi:schema SecurityHealth
type securityHealth struct {
	Warnings []securityWarning `json:"warnings"`
}

//openapi:schema BackupHealth
type backupHealth struct {
	Scheduled bool       `json:"scheduled"`
	Latest    *time.Time `json:"latestBackupAt"`
	MaxAge    int        `json:"healthMaxAgeDays"`
	Stale     bool       `json:"stale"`
}

func (s *Service) dashboard(ctx context.Context) (*dashboard, error) {
	d := &dashboard{}
	activity, err := store{s.db}.activity(ctx)
	if err != nil {
		return nil, err
	}
	d.Users, d.ActiveUsers, d.Points, d.RecentPoints = activity.Users, activity.ActiveUsers, activity.Points, activity.RecentPoints
	d.Health.Ingestion.Latest, d.Health.Ingestion.Points = activity.LatestReceived, activity.RecentPoints
	d.Metrics.User, d.Metrics.GPS = s.cfg.Enabled && s.cfg.Users, s.cfg.Enabled && s.cfg.Points
	if d.Weather, err = s.features.Weather(ctx); err != nil {
		return nil, err
	}
	if d.Health.Geocoding, err = s.features.Geocoding(ctx); err != nil {
		return nil, err
	}
	if d.Health.MapMatching, err = s.features.MapMatching(ctx); err != nil {
		return nil, err
	}
	d.Health.Timeline = s.features.Timelines()
	if d.Health.Backup, err = s.backupHealth(ctx); err != nil {
		return nil, err
	}
	if d.Health.Security.Warnings = []securityWarning{}; !d.Health.Backup.Scheduled {
		d.Health.Security.Warnings = append(d.Health.Security.Warnings, scheduledBackupsDisabled)
	}
	return d, nil
}

func (s *Service) backupHealth(ctx context.Context) (backupHealth, error) {
	v, err := s.settings.Get(ctx)
	if err != nil {
		return backupHealth{}, err
	}
	latest, err := s.features.LatestBackup(v.String("backup.local.path"))
	if err != nil { // the rest of the page is still useful
		slog.Warn("the backups cannot be listed", "error", err)
		return backupHealth{}, nil
	}
	b := backupHealth{Scheduled: v.Bool("backup.scheduled.enabled"), MaxAge: v.Int("backup.health.max-age-days")}
	if !latest.IsZero() {
		b.Latest = &latest
		b.Stale = b.MaxAge > 0 && time.Since(latest) > time.Duration(b.MaxAge)*24*time.Hour
	}
	return b, nil
}

// testApprise sends a message, or without a destination only asks whether the server is there.
func (s *Service) testApprise(ctx context.Context, to apprise.Route, title, text string) apprise.Result {
	return s.apprise.Test(ctx, to, title, text)
}
