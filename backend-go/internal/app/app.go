// Package app puts the backend together: which package gets what from which other.
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/assistant"
	"github.com/tess1o/geopulse/backend-go/internal/audit"
	"github.com/tess1o/geopulse/backend-go/internal/auth"
	"github.com/tess1o/geopulse/backend-go/internal/background"
	"github.com/tess1o/geopulse/backend-go/internal/backup"
	"github.com/tess1o/geopulse/backend-go/internal/campaign"
	"github.com/tess1o/geopulse/backend-go/internal/config"
	"github.com/tess1o/geopulse/backend-go/internal/correction"
	"github.com/tess1o/geopulse/backend-go/internal/coverage"
	"github.com/tess1o/geopulse/backend-go/internal/digest"
	"github.com/tess1o/geopulse/backend-go/internal/export"
	"github.com/tess1o/geopulse/backend-go/internal/favorite"
	"github.com/tess1o/geopulse/backend-go/internal/friend"
	"github.com/tess1o/geopulse/backend-go/internal/generation"
	"github.com/tess1o/geopulse/backend-go/internal/geocode"
	"github.com/tess1o/geopulse/backend-go/internal/geofence"
	"github.com/tess1o/geopulse/backend-go/internal/geonames"
	"github.com/tess1o/geopulse/backend-go/internal/gps"
	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/health"
	"github.com/tess1o/geopulse/backend-go/internal/home"
	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/imports"
	"github.com/tess1o/geopulse/backend-go/internal/ingest"
	"github.com/tess1o/geopulse/backend-go/internal/insight"
	"github.com/tess1o/geopulse/backend-go/internal/label"
	"github.com/tess1o/geopulse/backend-go/internal/logging"
	"github.com/tess1o/geopulse/backend-go/internal/mapmatch"
	"github.com/tess1o/geopulse/backend-go/internal/memories"
	"github.com/tess1o/geopulse/backend-go/internal/memory"
	"github.com/tess1o/geopulse/backend-go/internal/metrics"
	"github.com/tess1o/geopulse/backend-go/internal/note"
	"github.com/tess1o/geopulse/backend-go/internal/notification"
	"github.com/tess1o/geopulse/backend-go/internal/oidc"
	"github.com/tess1o/geopulse/backend-go/internal/pg"
	"github.com/tess1o/geopulse/backend-go/internal/place"
	"github.com/tess1o/geopulse/backend-go/internal/poi"
	"github.com/tess1o/geopulse/backend-go/internal/search"
	"github.com/tess1o/geopulse/backend-go/internal/secret"
	"github.com/tess1o/geopulse/backend-go/internal/settings"
	"github.com/tess1o/geopulse/backend-go/internal/share"
	"github.com/tess1o/geopulse/backend-go/internal/statistics"
	"github.com/tess1o/geopulse/backend-go/internal/system"
	"github.com/tess1o/geopulse/backend-go/internal/timeline"
	"github.com/tess1o/geopulse/backend-go/internal/timelineconfig"
	"github.com/tess1o/geopulse/backend-go/internal/trip"
	"github.com/tess1o/geopulse/backend-go/internal/user"
	"github.com/tess1o/geopulse/backend-go/internal/valhalla"
	"github.com/tess1o/geopulse/backend-go/internal/water"
	"github.com/tess1o/geopulse/backend-go/internal/weather"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

// App is the backend without its HTTP server, which the tests replace.
type App struct {
	Handler    http.Handler
	Endpoints  []web.Endpoint // for the OpenAPI schema; the server has no use for it
	Background *background.Group

	Settings      *settings.Store
	Timelines     *generation.Service
	Sessions      *auth.Sessions
	Jobs          *generation.Runner
	Campaigns     *campaign.Service
	Water         *water.Service
	Users         *user.Service
	Deletions     *user.Deleter
	Backups       *backup.Service
	System        *system.Service
	Sights        *poi.Service
	Level         *logging.Level
	Auth          *auth.Service
	OIDC          *oidc.Service
	Weather       *weather.Service
	Matches       *mapmatch.Service
	Exports       *export.Service
	Imports       *imports.Service
	geonames      *geonames.Importer
	Addresses     *geocode.Geocoder
	Notifications *notification.Service
	Points        *ingest.Service
	Geofences     *geofence.Service
	Insights      *insight.Service
	Coverage      *coverage.Service
	cfg           *config.Config
}

// New connects the packages. Nothing runs yet. Background work ends together with ctx.
func New(ctx context.Context, cfg *config.Config, db *pg.Pool, version string) (*App, error) {
	background := background.NewGroup(ctx)

	cipher := secret.NewCipher(cfg.EncryptionKeyLocation)
	values := settings.NewStore(db, cfg, cipher)
	timelineConfigs, err := timelineconfig.NewStore(db, cfg)
	if err != nil {
		return nil, err
	}
	backups := backup.NewService(db, cfg, values, cipher, background, version)
	values.OnChange("backup.", backups.SettingChanged)
	addresses := geocode.New(db, values, cipher, health.NewStore(db), cfg.Geocoding, version)
	zones := geonames.NewZones(db, cfg.LocationZones)
	waters := water.NewService(db, values, timelineConfigs, cfg.Water, background)
	timelines := generation.NewService(db, timelineConfigs, addresses, waters, cfg.TimelineMemoryLog)
	waters.Classifies(timelines)
	jobs := generation.NewRunner(background, timelines, db, cfg.TimelineWorkers)
	sessions := auth.NewSessions(db, cfg)
	users := user.NewService(db, cfg, values, sessions, geofence.CreateDefaultTemplates)
	signIn := auth.NewService(db, cfg, values, users, sessions)
	providers := oidc.NewService(db, cfg, values, cipher, users, sessions)

	r := web.NewRouter(cfg, signIn.Authenticate)
	measured := metrics.NewRegistry()
	measured.ReadPool(db)
	r.Measure(measured)
	backup.Routes(r, backups)
	audit.Routes(r, db)
	settings.Routes(r, values)
	values.Check("geocoding.", addresses.CheckSettings)
	values.Check("weather.", weather.CheckSettings)
	auth.Routes(r, signIn, providers.LogoutURL)
	oidc.Routes(r, providers, signIn)
	backup.TransferRoutes(r, backup.NewTransfer(values, providers, addresses), db)
	user.Routes(r, users)
	timelineconfig.Routes(r, timelineconfig.NewService(db, timelineConfigs, timelines, jobs, waters))
	explored := coverage.NewService(db, cfg.Coverage, background)
	coverage.Routes(r, explored)
	gpsPoints := gps.NewService(db, timelineConfigs, timelines, jobs, zones, waters, explored)
	timelinePage := timeline.NewHandler(timeline.NewStore(db), cfg.TimelineItemLimit, zones, gpsPoints, timelineConfigs, cfg.GPSFilter.UsualMinutes)
	timelinePage.Routes(r)
	generation.Routes(r, jobs, generation.NewDiagnostics(db, timelineConfigs, values, addresses, cfg, version))
	campaigns := campaign.NewService(db, jobs, cfg.Campaigns)
	campaign.Routes(r, campaigns)
	water.Routes(r, waters)
	correction.Routes(r, db, timelines, jobs)
	favorites := favorite.NewService(db, timelines, jobs, addresses, background)
	favorite.Routes(r, favorites)
	addresses.Manage(timelines, favorites, background)
	place.Routes(r, place.NewService(db, favorites, timelines, addresses, zones))
	statistics.Routes(r, statistics.NewService(db), users)
	insights := insight.NewService(db, values)
	insight.Routes(r, insights)
	jobs.OnRebuilt(insights.RecalculateBadges)
	photos := immich.NewService(db, cfg.Immich, zones, timelineConfigs)
	immich.Routes(r, photos)
	digest.Routes(r, digest.NewService(db, gpsPoints, photos))
	gps.Routes(r, gpsPoints)
	geonames.Routes(r, zones)
	geocode.Routes(r, addresses)
	gpssource.Routes(r, gpssource.NewService(db, cfg, cipher, signIn))
	labels := label.NewService(db, trip.FromLabels{})
	label.Routes(r, labels)
	roads := valhalla.New(values)
	trips := trip.NewService(db, label.ForTrips{}, timelinePage, gpsPoints, roads, cfg.Trips)
	trip.Routes(r, trips)
	timelines.MatchesVisits(trips)
	notes := note.NewService(db, cfg)
	note.Routes(r, notes)
	share.Routes(r, share.NewService(db, cfg.Sharing, cipher, timelinePage, gpsPoints, notes, users, photos))
	friend.Routes(r, friend.NewService(db, users, timelines))
	notifications := notification.NewService(db, values, geofence.Events{}, backup.Latest, version)
	notification.Routes(r, notifications)
	weathers := weather.NewService(db, values, background, func(ctx context.Context, tx pg.DB, n weather.Notice) error {
		return notifications.PublishToAdmins(ctx, tx, n.About, notification.Message{Source: "WEATHER", Type: n.Type, Title: n.Title, Text: n.Text, Metadata: n.Metadata, DedupeKey: n.Key})
	})
	weather.Routes(r, weathers)
	matches := mapmatch.NewService(db, values, timelineConfigs, roads, background)
	mapmatch.Routes(r, matches)
	values.OnChange("weather.", weathers.SettingChanged)
	values.OnChange("map-matching.", matches.SettingChanged)
	timelines.OnChange(func(ctx context.Context, userID uuid.UUID, from, to time.Time) error {
		return errors.Join(weathers.TimelineChanged(ctx, userID, from, to), matches.TimelineChanged(ctx, userID, from, to))
	})
	remembered := memories.NewService(db, users, zones, photos)
	memories.Routes(r, remembered)
	notifications.Memories(remembered)
	sights := poi.NewService(db, values)
	poi.Routes(r, sights)
	if err := home.Routes(r); err != nil {
		return nil, err
	}
	search.Routes(r, search.NewService(db, values, photos))
	exports := export.NewService(db, cfg.Export, values, timelineConfigs, cipher, waters, background, func(ctx context.Context, f export.Finished) error {
		_, err := notifications.Publish(ctx, notification.Message{UserID: f.UserID, Source: "EXPORT", Type: f.Type, Title: f.Title, Text: f.Text, Metadata: f.Metadata, DedupeKey: f.Key})
		return err
	}, version)
	export.Routes(r, exports)
	importing := imports.NewService(cfg.Import, imports.Dependencies{DB: db, Settings: values, Configs: timelineConfigs, Cipher: cipher, Timelines: timelines, Rebuilds: jobs, Coverage: explored, Water: waters,
		Immich: photos, Background: background, Tell: func(ctx context.Context, f imports.Finished) error {
			_, err := notifications.Publish(ctx, notification.Message{UserID: f.UserID, Source: "IMPORT", Type: f.Type, Title: f.Title, Text: f.Text, Metadata: f.Metadata, DedupeKey: f.Key})
			return err
		}}, version)
	imports.Routes(r, importing)
	explored.WaitFor(importing.Active)
	level := logging.NewLevel(values)
	values.OnChange("system.logging.", level.Changed)
	state := system.NewService(db, cfg.Metrics, values, level, measured, system.Features{
		Weather:      func(ctx context.Context) (any, error) { return weathers.Report(ctx) },
		Geocoding:    func(ctx context.Context) (any, error) { return addresses.Health(ctx) },
		MapMatching:  func(ctx context.Context) (any, error) { return matches.Health(ctx) },
		Timelines:    func() any { return jobs.Counts() },
		LatestBackup: backup.Latest,
	}, version)
	system.Routes(r, state)
	geofences := geofence.NewService(db, values, notifications)
	geofence.Routes(r, geofences)
	points := ingest.NewService(db, cfg, cipher, favorites, labels, waters, geofences)
	points.WaitFor(background.Ready)
	if cfg.Metrics.Enabled && cfg.Metrics.Work {
		for _, feature := range []interface{ Measure(*metrics.Registry) }{points, timelines, explored, waters, weathers, matches, zones} {
			feature.Measure(measured)
		}
	}
	ingest.Routes(r, points, signIn.Authenticate)
	assistant.Routes(r, assistant.NewService(db, r, users, values, cipher, version))

	return &App{Handler: r, Endpoints: r.TakeEndpoints(), Background: background, Settings: values, Sessions: sessions, Timelines: timelines, Users: users, Deletions: user.NewDeleter(db), Backups: backups, System: state, Sights: sights, Level: level, Auth: signIn, OIDC: providers, Jobs: jobs, Campaigns: campaigns, Water: waters, Weather: weathers, Matches: matches, Exports: exports, Imports: importing, geonames: geonames.NewImporter(db, values), Addresses: addresses, Notifications: notifications, Points: points, Geofences: geofences, Insights: insights, Coverage: explored, cfg: cfg}, nil
}

// Prepare does what must be done before the first request.
func (a *App) Prepare(ctx context.Context) error {
	if err := a.Backups.Begin(ctx); err != nil {
		return err
	}
	if err := a.Addresses.Check(ctx); err != nil {
		return err
	}
	if a.cfg.Scheduler { // else another backend may be rebuilding timelines
		if err := errors.Join(a.Jobs.Recover(ctx), a.Campaigns.Update(ctx), a.Coverage.Recover(ctx)); err != nil {
			return err
		}
	}
	return errors.Join(a.Exports.Begin(ctx), a.Imports.Begin(ctx), a.Users.Bootstrap(ctx), a.Auth.CreateDemoUsers(ctx))
}

// Start begins the regular work.
func (a *App) Start() {
	a.Background.Go(memory.ReleaseWhenIdle)
	a.Background.Every("log level", 0, 30*time.Second, a.Level.Update)
	if a.cfg.Metrics.Enabled {
		a.Background.Every("numbers for the metrics", 0, a.cfg.Metrics.Interval, a.System.Count)
	}
	a.Background.Go(a.OIDC.ReportCallback)
	a.Background.Go(a.Points.ListenToBroker)
	a.Background.Go(a.geonames.Run)
	a.Background.Every("expired exports", a.cfg.Export.Interval, a.cfg.Export.Interval, a.Exports.DeleteExpired)
	a.Background.Every("old imports", time.Minute, time.Minute, a.Imports.Clean)
	a.Background.Every("old export files", time.Hour, time.Hour, a.Exports.DeleteFiles)
	if a.cfg.Scheduler {
		a.Background.Go(a.Backups.Schedule)
		a.Background.Every("deleted users", 30*time.Second, 5*time.Second, a.Deletions.Run)
		a.Background.Every("drop folder", 5*time.Second, 5*time.Second, a.Imports.ScanDropFolder)
		a.Background.Every("timelines", a.cfg.TimelineDelay, a.cfg.TimelineInterval, a.Jobs.UpdateAll)
		a.Background.Every("regeneration campaigns", a.cfg.Campaigns.Delay, a.cfg.Campaigns.Interval, a.Campaigns.Run)
		a.Background.Every("coverage", a.cfg.Coverage.Delay, a.cfg.Coverage.Interval, a.Coverage.UpdateAll)
		if a.cfg.Badges.Enabled {
			a.Background.Every("badges", a.cfg.Badges.Delay, a.cfg.Badges.Interval, a.Insights.UpdateAllBadges)
		}
		a.Background.Every("water evidence", a.cfg.Water.Interval, a.cfg.Water.Interval, a.Water.Maintain)
		a.Background.At("timeline safety net", a.cfg.SafetyNet.Schedule, func(ctx context.Context) error {
			_, err := a.Jobs.CheckAll(ctx, time.Now().Add(-a.cfg.SafetyNet.Window))
			return err
		})
		a.Background.Every("ended sessions", 5*time.Minute, time.Hour, a.Sessions.DeleteEnded)
		a.Background.Every("unfinished OIDC sign-ins", 5*time.Minute, 5*time.Minute, a.OIDC.DeleteOldAttempts)
		a.Background.At("mobile codes", a.cfg.Mobile.Cleanup, a.Auth.DeleteOldCodes)
		now := func(check func(context.Context, time.Time) error) func(context.Context) error {
			return func(ctx context.Context) error { return check(ctx, time.Now()) }
		}
		a.Background.Every("missing points", 10*time.Second, time.Minute, now(a.Notifications.CheckTracking))
		a.Background.Every("missing backups", time.Minute, time.Hour, now(a.Notifications.CheckBackups))
		a.Background.Every("monthly summary", 0, 15*time.Minute, now(a.Notifications.AnnounceRewind))
		a.Background.Every("memories of the week", 0, 15*time.Minute, now(a.Notifications.AnnounceMemories))
		a.Background.Every("old sights", time.Hour, 24*time.Hour, a.Sights.DeleteOld)
		a.Background.Every("old notifications", time.Minute, a.cfg.NotificationCleanup, a.Notifications.DeleteOld)
		a.Background.Every("geofence messages", 10*time.Second, 30*time.Second, a.Geofences.Deliver)
		a.Background.Every("old geofence events", time.Minute, 12*time.Hour, a.Geofences.DeleteOld)
		a.Background.Every("weather", 10*time.Second, time.Minute, a.Weather.Check)
		a.Background.Go(func(ctx context.Context) {
			if err := a.Matches.Begin(ctx); err != nil {
				slog.Error("trips of the past are not matched with roads", "error", err)
			}
		})
		a.Background.Every("map matching", 20*time.Second, a.cfg.MapMatching.Interval, a.Matches.Check)
		a.Background.At("ways of deleted trips", a.cfg.MapMatching.Cleanup, a.Matches.DeleteOld)
		a.Background.At("old weather targets", a.cfg.WeatherCleanup, a.Weather.DeleteOld)
	}
}
