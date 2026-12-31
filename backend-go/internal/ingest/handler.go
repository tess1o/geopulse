package ingest

import (
	"encoding/json/jsontext"
	"net/http"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct {
	*Service
	authenticate web.Authenticator // for API tokens
}

func Routes(r *web.Router, service *Service, authenticate web.Authenticator) {
	h := handler{service, authenticate}
	// Trackers sign in with the credentials of their source. Many in the field still use the old addresses.
	for _, route := range []struct {
		method, path, old string
		handler           web.Handler
	}{
		{"POST", "/owntracks", "/api/owntracks", h.fromOwnTracks},
		{"POST", "/gpslogger", "/api/gpslogger", h.fromGPSLogger},
		{"POST", "/colota", "/api/colota", h.fromColota},
		{"POST", "/overland", "/api/overland", h.fromOverland},
		{"POST", "/traccar", "/api/traccar", h.fromTraccar},
		{"POST", "/home-assistant", "/api/homeassistant", h.fromHomeAssistant},
		{"POST", "/home-assistant/batch", "", h.queueOfHomeAssistant},
		{"POST", "/dawarich/points", "/api/dawarich/api/v1/points", h.fromDawarich},
		{"GET", "/dawarich/health", "/api/dawarich/api/v1/health", h.dawarichHealth},
		{"GET", "/dawarich/stats", "/api/dawarich/api/v1/stats", h.dawarichStats},
	} {
		r.Public(route.method+" /gps/ingest"+route.path, route.handler)
		if route.old != "" {
			r.Legacy(route.method+" "+route.old, route.handler)
		}
	}
	r.User("POST /gps/points", h.fromApp)
}

const maxBody = 32 << 20 // trackers that were offline for long send everything at once

func read(w http.ResponseWriter, r *http.Request, v any) (given bool, err error) {
	return web.ReadOptionalJSON(w, r, v, maxBody)
}

func errUnauthenticated() error {
	return problem.Unauthorized("AUTHENTICATION_REQUIRED", "Authentication required")
}

// signIn checks a username and password.
func (h handler) signIn(r *http.Request, sourceType string) (*Source, error) {
	username, password, ok := r.BasicAuth()
	if !ok {
		return nil, errUnauthenticated()
	}
	src, err := h.byPassword(r.Context(), sourceType, username, password)
	if err == nil && src == nil {
		err = errUnauthenticated()
	}
	return src, err
}

// sources returns those with the token that is sent. There is at least one.
func (h handler) sources(r *http.Request, sourceType string) ([]Source, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return nil, errUnauthenticated()
	}
	return h.withToken(r, sourceType, token)
}

func (h handler) withToken(r *http.Request, sourceType, token string) ([]Source, error) {
	sources, err := store{h.db}.byToken(r.Context(), sourceType, token)
	if err == nil && len(sources) == 0 {
		err = errUnauthenticated()
	}
	return sources, err
}

// done is the answer of most trackers.
func done(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusOK)
	return nil
}

// fromOwnTracks answers with an empty list, whatever happens to the message: the app repeats messages that fail.
func (h handler) fromOwnTracks(w http.ResponseWriter, r *http.Request) error {
	var message jsontext.Value
	given, err := read(w, r, &message)
	if err != nil {
		return err
	}
	accepted := func() error { return web.WriteJSON(w, []string{}) }
	if !given {
		return accepted()
	}
	if !isEncrypted(message) {
		if l, err := parseLocation(message); err != nil {
			return err
		} else if l == nil {
			return accepted()
		}
	}
	src, err := h.signIn(r, "OWNTRACKS")
	if err != nil {
		return err
	}
	if err := h.ownTracks(r.Context(), src, message, strings.TrimSpace(r.Header.Get("X-Limit-D"))); err != nil {
		return err
	}
	return accepted()
}

func (h handler) fromGPSLogger(w http.ResponseWriter, r *http.Request) error {
	var message jsontext.Value
	given, err := read(w, r, &message)
	if err != nil {
		return err
	}
	var l *location
	if given {
		if l, err = parseLocation(message); err != nil {
			return err
		}
	}
	if l == nil {
		return done(w)
	}
	src, err := h.signIn(r, "GPSLOGGER")
	if err != nil {
		return err
	}
	device := strings.TrimSpace(r.Header.Get("X-Limit-D"))
	if device == "" {
		device = unknownDevice
	}
	p, err := l.point(device, metersPerSecond)
	if err != nil {
		return err
	}
	if _, err := h.receive(r.Context(), src, p); err != nil {
		return err
	}
	return web.WriteJSON(w, []string{})
}

func (h handler) fromColota(w http.ResponseWriter, r *http.Request) error {
	var message colota
	if _, err := read(w, r, &message); err != nil {
		return err
	}
	src, err := h.signIn(r, "COLOTA")
	if err != nil {
		return err
	}
	p, err := message.point()
	if err != nil {
		return err
	}
	if _, err := h.receive(r.Context(), src, p); err != nil {
		return err
	}
	return web.WriteJSON(w, []string{})
}

func (h handler) fromOverland(w http.ResponseWriter, r *http.Request) error {
	var message overland
	if _, err := read(w, r, &message); err != nil {
		return err
	}
	sources, err := h.sources(r, "OVERLAND")
	if err != nil {
		return err
	}
	if message.Locations == nil {
		return malformed("There are no locations")
	}
	if _, err := h.receive(r.Context(), &sources[0], message.points()...); err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]string{"result": "ok"})
}

func (h handler) fromDawarich(w http.ResponseWriter, r *http.Request) error {
	var message overland
	if _, err := read(w, r, &message); err != nil {
		return err
	}
	sources, err := h.withToken(r, "DAWARICH", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if err != nil {
		return err
	}
	if message.Locations == nil {
		return malformed("There are no locations")
	}
	if _, err := h.receive(r.Context(), &sources[0], message.dawarichPoints()...); err != nil {
		return err
	}
	return done(w)
}

// dawarichHealth and dawarichStats are what the app of Dawarich asks for before it sends anything.
func (h handler) dawarichHealth(w http.ResponseWriter, r *http.Request) error {
	message := "Hey, I'm alive!"
	if _, err := h.withToken(r, "DAWARICH", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")); err == nil {
		message = "Hey, I'm alive and authenticated!"
	}
	w.Header().Set("X-Dawarich-Response", message)
	w.Header().Set("X-Dawarich-Version", "0.30.8")
	return web.WriteJSON(w, map[string]string{"status": "ok"})
}

func (h handler) dawarichStats(w http.ResponseWriter, r *http.Request) error {
	if _, err := h.withToken(r, "DAWARICH", r.URL.Query().Get("api_key")); err != nil {
		return err
	}
	// Made-up numbers, as from the Java backend: the app only wants to see that there are some.
	return web.WriteJSON(w, map[string]any{"totalDistanceKm": 1000, "totalPointsTracked": 0, "totalReverseGeocodedPoints": 200, "totalCountriesVisited": 1,
		"totalCitiesVisited": 2, "yearlyStats": []any{map[string]any{"year": 2025, "totalDistanceKm": 100, "totalCountriesVisited": 2, "totalCitiesVisited": 1,
			"monthlyDistanceKm": map[string]int{"january": 0, "february": 0, "march": 0, "april": 200, "may": 0, "june": 100, "july": 0, "august": 0, "september": 0,
				"october": 0, "november": 0, "december": 0}}}})
}

func (h handler) fromTraccar(w http.ResponseWriter, r *http.Request) error {
	var message traccar
	if _, err := read(w, r, &message); err != nil {
		return err
	}
	sources, err := h.sources(r, "TRACCAR")
	if err != nil {
		return err
	}
	for _, src := range message.routes(sources) {
		if _, err := h.receive(r.Context(), &src, message.point()); err != nil {
			return err
		}
	}
	return done(w)
}

func (h handler) fromHomeAssistant(w http.ResponseWriter, r *http.Request) error {
	var message homeAssistant
	if _, err := read(w, r, &message); err != nil {
		return err
	}
	src, err := h.homeAssistant(w, r)
	if err != nil {
		return err
	}
	if _, err := h.receive(r.Context(), src, message.point()); err != nil {
		return err
	}
	return done(w)
}

// queueOfHomeAssistant takes what Home Assistant has collected while the server was not there.
func (h handler) queueOfHomeAssistant(w http.ResponseWriter, r *http.Request) error {
	var queue []*homeAssistant
	if _, err := read(w, r, &queue); err != nil {
		return err
	}
	src, err := h.homeAssistant(w, r)
	if err != nil {
		return err
	}
	const most = 1000
	if len(queue) > most {
		return (&problem.Error{Status: http.StatusRequestEntityTooLarge, Code: "PAYLOAD_TOO_LARGE", Detail: "Too many locations in one request"}).
			With(map[string]any{"maxPoints": most, "received": len(queue)})
	}
	sum, err := h.receive(r.Context(), src, batch(queue)...)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, sum)
}

// homeAssistant finds the source by its own token or by an API token, which may be in either header.
func (h handler) homeAssistant(w http.ResponseWriter, r *http.Request) (*Source, error) {
	const kind = "HOME_ASSISTANT"
	token, isBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.Header.Get("Authorization") == "" {
		token = strings.TrimSpace(r.Header.Get("X-API-Key"))
		isBearer = token != ""
	}
	if !isBearer {
		return nil, errUnauthenticated()
	}
	if !strings.HasPrefix(token, "gp_sa_") {
		sources, err := h.withToken(r, kind, token)
		if err != nil {
			return nil, err
		}
		return &sources[0], nil
	}
	who, err := h.authenticate(r)
	if err != nil {
		return nil, err
	}
	if err := who.Require(w, web.ScopeIngest); err != nil {
		return nil, err
	}
	src, err := store{h.db}.byAPIToken(r.Context(), kind, *who.Token)
	switch {
	case err != nil:
		return nil, err
	case src == nil:
		return nil, problem.Forbidden("GPS_SOURCE_NOT_CONNECTED", "No Home Assistant location source is connected to this API token. Add one under Location Sources, choosing \"GeoPulse integration\".").
			With(map[string]any{"apiTokenId": who.Token})
	case !src.Active: // the token is fine, so Home Assistant should not ask for another one
		return nil, problem.Forbidden("GPS_SOURCE_DISABLED", "The Home Assistant location source is disabled in GeoPulse").With(map[string]any{"sourceId": src.ID})
	}
	return src, nil
}

func (h handler) fromApp(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var message appPoints
	if _, err := read(w, r, &message); err != nil {
		return err
	}
	device := r.Header.Get("X-Device-Id")
	if device == "" {
		device = "MOBILE APP"
	}
	if _, err := h.receive(r.Context(), h.app(userID), message.points(device)...); err != nil {
		return err
	}
	return web.WriteJSON(w, map[string]string{"status": "success", "data": "OK"})
}
