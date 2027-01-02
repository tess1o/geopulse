package system

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/apprise"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, s *Service) {
	h, api := handler{s}, r.API("System")
	health := api.Public("GET /system/health", "HealthResource_checkHealth", h.health)
	r.Alias("GET /api/health", health)
	api.Public("GET /system/version", "VersionResource_getVersion", h.versionInfo)
	api.Public("GET /system/version/status", "VersionResource_getVersionStatus", h.versionStatus)
	r.Public("GET /system/metrics", h.metrics)
	r.Alias("GET /api/prometheus/metrics", h.metrics)

	dashboard := r.API("Admin: Dashboard")
	dashboard.AdminView("GET /admin/dashboard", "AdminDashboardResource_getDashboardStats", h.dashboard)
	settings := r.API("Admin: System Settings")
	settings.AdminView("GET /admin/settings/logging-status", "AdminSettingsResource_getLoggingStatus", h.loggingStatus, web.Internal)
	settings.Admin("POST /admin/settings/panoramax/connection-tests", "AdminSettingsResource_testPanoramaxConnection", h.testPanoramax, web.Internal)
	settings.Admin("POST /admin/settings/system-notifications/apprise/connection-tests", "AdminSettingsResource_testAppriseConnection", h.testApprise, web.Internal)
}

//openapi:schema HealthStatus
type healthStatus string

const (
	up   healthStatus = "UP"
	down healthStatus = "DOWN"
)

//openapi:schema HealthStatusResponse
type healthResponse struct {
	Status   healthStatus `json:"status"`
	Database healthStatus `json:"database"`
}

// Check server health
//
// Returns `UP` when the server and its database are reachable. Returns `503 Service Unavailable` when the database check fails. Suitable for container
// health checks and uptime monitors.
func (h handler) health(r *http.Request, _ web.None) (healthResponse, error) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := h.db.Ping(ctx); err != nil {
		slog.Error("database is unreachable", "error", err)
		return healthResponse{}, &problem.Error{Status: http.StatusServiceUnavailable, Code: "SERVICE_UNAVAILABLE", Detail: "Database is unreachable"}
	}
	return healthResponse{up, up}, nil
}

//openapi:schema GeoPulseVersionResponse
type versionResponse struct {
	Version string `json:"version"`
	// Which implementation of the server is running.
	Backend implementation `json:"backend"`
}

// implementation tells users which of the two backends they run. The version does not say it: with a suffix it would never report updates.
//
//openapi:schema -
type implementation string

const (
	_           implementation = "java"
	thisBackend implementation = "go"
)

// Get the server version
//
// Returns the version of the running GeoPulse server.
func (h handler) versionInfo(_ *http.Request, _ web.None) (versionResponse, error) {
	return versionResponse{h.version, thisBackend}, nil
}

// Check for updates
//
// Returns the running version, the latest released version, and whether an update is available, with a link to the release notes.
func (h handler) versionStatus(r *http.Request, _ web.None) (*versionStatus, error) {
	return h.Service.versionStatus(r.Context())
}

func (h handler) metrics(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	return h.Service.metrics.Write(w)
}

// Get dashboard metrics
//
// Returns server-wide metrics for the administrator dashboard: users and GPS points (total, estimated when there are many, and last 24 hours), and
// health of backups, GPS ingestion, geocoding providers, map matching, timeline jobs, weather, and security warnings.
func (h handler) dashboard(r *http.Request, _ uuid.UUID, _ web.None) (*dashboard, error) {
	return h.Service.dashboard(r.Context())
}

//openapi:schema Source
type loggingSource string

const (
	loggingAdmin       loggingSource = "ADMIN"
	loggingEnvironment loggingSource = "ENVIRONMENT"
	loggingDefault     loggingSource = "DEFAULT"
)

//openapi:schema LoggingStatus
type loggingStatus struct {
	Configured string        `json:"configuredLevel"`
	Effective  string        `json:"effectiveLevel"`
	Source     loggingSource `json:"source"`
}

// Get logging status
//
// Returns the current application log level and related logging configuration.
func (h handler) loggingStatus(_ *http.Request, _ uuid.UUID, _ web.None) (loggingStatus, error) {
	s := h.level.Status()
	return loggingStatus{s.Configured, s.Effective, loggingSource(s.Source)}, nil
}

// Test Panoramax
//
// Checks that the configured Panoramax endpoint is reachable and offers vector tiles for the street-level imagery layer.
func (h handler) testPanoramax(r *http.Request, _ uuid.UUID, _ web.None) (tested, error) {
	v, err := h.settings.Get(r.Context())
	if err != nil {
		return tested{}, err
	}
	return testPanoramax(r.Context(), strings.TrimSpace(v.String("panoramax.endpoint"))), nil
}

//openapi:schema AppriseTestRequest
type appriseTest struct {
	Destination string       `json:"destination"`
	Mode        apprise.Mode `json:"externalRoutingMode"`
	ConfigKey   string       `json:"appriseConfigKey"`
	Tag         string       `json:"appriseTag"`
	Title       string       `json:"title"`
	Body        string       `json:"body"`
}

// Test Apprise
//
// Sends a test notification through Apprise with the given settings and returns whether it worked.
func (h handler) testApprise(r *http.Request, _ uuid.UUID, body appriseTest) (apprise.Result, error) {
	to := apprise.Route{Mode: body.Mode, URLs: body.Destination, ConfigKey: body.ConfigKey, Tag: body.Tag}
	return h.Service.testApprise(r.Context(), to, body.Title, body.Body), nil
}
