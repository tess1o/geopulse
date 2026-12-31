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
	h := handler{s}
	r.Public("GET /system/health", h.health)
	r.Alias("GET /api/health", h.health)
	r.Public("GET /system/version", func(w http.ResponseWriter, _ *http.Request) error {
		return web.WriteJSON(w, map[string]string{"version": s.version})
	})
	r.Public("GET /system/version/status", h.versionStatus)
	r.Public("GET /system/metrics", h.metrics)
	r.Alias("GET /api/prometheus/metrics", h.metrics)
	r.AdminView("GET /admin/dashboard", h.dashboard)
	r.AdminView("GET /admin/settings/logging-status", func(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) error {
		return web.WriteJSON(w, s.level.Status())
	})
	r.Admin("POST /admin/settings/panoramax/connection-tests", h.testPanoramax)
	r.Admin("POST /admin/settings/system-notifications/apprise/connection-tests", h.testApprise)
}

func (h handler) health(w http.ResponseWriter, r *http.Request) error {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := h.db.Ping(ctx); err != nil {
		slog.Error("database is unreachable", "error", err)
		return &problem.Error{Status: http.StatusServiceUnavailable, Code: "SERVICE_UNAVAILABLE", Detail: "Database is unreachable"}
	}
	return web.WriteJSON(w, map[string]string{"status": "UP", "database": "UP"})
}

func (h handler) versionStatus(w http.ResponseWriter, r *http.Request) error {
	status, err := h.Service.versionStatus(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, status)
}

func (h handler) metrics(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	return h.Service.metrics.Write(w)
}

func (h handler) dashboard(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	d, err := h.Service.dashboard(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, d)
}

func (h handler) testPanoramax(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	v, err := h.settings.Get(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, testPanoramax(r.Context(), strings.TrimSpace(v.String("panoramax.endpoint"))))
}

type mode apprise.Mode

func (m *mode) UnmarshalText(text []byte) error {
	return web.OneOf(m, text, mode(apprise.URLs), mode(apprise.KeyTag))
}

func (h handler) testApprise(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	var body struct {
		Destination string `json:"destination"`
		Mode        mode   `json:"externalRoutingMode"`
		ConfigKey   string `json:"appriseConfigKey"`
		Tag         string `json:"appriseTag"`
		Title       string `json:"title"`
		Body        string `json:"body"`
	}
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	to := apprise.Route{Mode: apprise.Mode(body.Mode), URLs: body.Destination, ConfigKey: body.ConfigKey, Tag: body.Tag}
	return web.WriteJSON(w, h.Service.testApprise(r.Context(), to, body.Title, body.Body))
}
