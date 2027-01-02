package ingest

import (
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
	h, api := handler{service, authenticate}, r.API("GPS Tracker Ingest")
	fromOwnTracks := api.Public("POST /gps/ingest/owntracks", "OwnTracksResource_handleOwnTracks", h.fromOwnTracks, web.Accepts(web.GPSSourceBasic))
	r.Legacy("POST /api/owntracks", fromOwnTracks)
	fromGPSLogger := api.Public("POST /gps/ingest/gpslogger", "GpsLoggerResource_handleGpsLogger", h.fromGPSLogger, web.Accepts(web.GPSSourceBasic))
	r.Legacy("POST /api/gpslogger", fromGPSLogger)
	fromColota := api.Public("POST /gps/ingest/colota", "ColotaResource_handleColota", h.fromColota, web.Accepts(web.GPSSourceBasic))
	r.Legacy("POST /api/colota", fromColota)
	fromOverland := api.Public("POST /gps/ingest/overland", "OverlandResource_handleOverland", h.fromOverland, web.Accepts(web.GPSSourceToken))
	r.Legacy("POST /api/overland", fromOverland)
	fromTraccar := api.Public("POST /gps/ingest/traccar", "TraccarResource_handleTraccar", h.fromTraccar, web.Accepts(web.GPSSourceToken), web.Status(200))
	r.Legacy("POST /api/traccar", fromTraccar)
	fromHomeAssistant := api.Public("POST /gps/ingest/home-assistant", "HomeAssistantResource_handleHA", h.fromHomeAssistant, web.Accepts(web.GPSSourceToken, web.APIToken), web.Status(200))
	r.Legacy("POST /api/homeassistant", fromHomeAssistant)
	api.Public("POST /gps/ingest/home-assistant/batch", "HomeAssistantResource_handleHABatch", h.queueOfHomeAssistant, web.Accepts(web.GPSSourceToken, web.APIToken), web.Fails(413, "More than 1000 locations in one request"))
	fromDawarich := api.Public("POST /gps/ingest/dawarich/points", "DawarichResource_handleDawarichGet", h.fromDawarich, web.Accepts(web.GPSSourceToken), web.Status(200))
	r.Legacy("POST /api/dawarich/api/v1/points", fromDawarich)
	dawarichHealth := api.Public("GET /gps/ingest/dawarich/health", "DawarichResource_handleDawarichHealth", h.dawarichHealth, web.Internal)
	r.Legacy("GET /api/dawarich/api/v1/health", dawarichHealth)
	dawarichStats := api.Public("GET /gps/ingest/dawarich/stats", "DawarichResource_handleDawarichStats", h.dawarichStats, web.Accepts(web.GPSSourceQueryKey), web.Internal)
	r.Legacy("GET /api/dawarich/api/v1/stats", dawarichStats)
	points := r.API("GPS Points")
	points.User("POST /gps/points", "GpsPointResource_ingestMobileAppPoints", h.fromApp)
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

// Ingest OwnTracks location
//
// Receives an OwnTracks HTTP-mode message and stores location updates as GPS points for the user who owns the OwnTracks GPS source. Encrypted payloads
// are decrypted with the source's encryption key. Messages other than `location`, and payloads that cannot be decrypted, are accepted and ignored, as is
// an empty body. OwnTracks points of interest and tags in the message are stored too.
//
//openapi:answer Message accepted or ignored. The body is an empty JSON array.
func (h handler) fromOwnTracks(r *http.Request, q ownTracksRequest) ([]any, error) {
	if !q.Given {
		return []any{}, nil
	}
	if !isEncrypted(q.Raw) {
		if l, err := parseLocation(q.Raw); err != nil {
			return nil, err
		} else if l == nil {
			return []any{}, nil
		}
	}
	src, err := h.signIn(r, "OWNTRACKS")
	if err != nil {
		return nil, err
	}
	return []any{}, h.ownTracks(r.Context(), src, q.Raw, strings.TrimSpace(q.Device))
}

// Ingest GPSLogger location
//
// Receives a location update from GPSLogger for Android, sent in the OwnTracks JSON format, and stores it as a GPS point for the user who owns the
// GPSLogger GPS source. Messages whose `_type` is not `location`, and empty bodies, are ignored.
//
//openapi:answer Location accepted or ignored. The body is an empty JSON array.
func (h handler) fromGPSLogger(r *http.Request, q loggerRequest) (web.OrEmpty[[]any], error) {
	var l *location
	if q.Given {
		var err error
		if l, err = parseLocation(q.Raw); err != nil {
			return web.OrEmpty[[]any]{}, err
		}
	}
	if l == nil {
		return web.OrEmpty[[]any]{}, nil
	}
	src, err := h.signIn(r, "GPSLOGGER")
	if err != nil {
		return web.OrEmpty[[]any]{}, err
	}
	device := strings.TrimSpace(q.Device)
	if device == "" {
		device = unknownDevice
	}
	p, err := l.point(device, metersPerSecond)
	if err != nil {
		return web.OrEmpty[[]any]{}, err
	}
	_, err = h.receive(r.Context(), src, p)
	return web.OrEmpty[[]any]{Value: new([]any{})}, err
}

// Ingest Colota location
//
// Receives a location update from the Colota app and stores it as a GPS point for the user who owns the Colota GPS source.
//
//openapi:answer Location accepted. The body is an empty JSON array.
func (h handler) fromColota(r *http.Request, q bodyRequest[colota]) ([]any, error) {
	message := q.Body
	src, err := h.signIn(r, "COLOTA")
	if err != nil {
		return nil, err
	}
	p, err := message.point()
	if err != nil {
		return nil, err
	}
	if _, err := h.receive(r.Context(), src, p); err != nil {
		return nil, err
	}
	return []any{}, nil
}

// Ingest Overland locations
//
// Receives a batch of locations from the Overland app and stores them as GPS points for the user who owns the Overland GPS source. Overland removes the
// batch from the device once it receives `{"result": "ok"}`.
//
//openapi:answer Batch accepted
func (h handler) fromOverland(r *http.Request, q bodyRequest[overland]) (overlandResult, error) {
	message := q.Body
	sources, err := h.sources(r, "OVERLAND")
	if err != nil {
		return overlandResult{}, err
	}
	if message.Locations == nil {
		return overlandResult{}, malformed("There are no locations")
	}
	if _, err := h.receive(r.Context(), &sources[0], message.points()...); err != nil {
		return overlandResult{}, err
	}
	return overlandResult{Result: "ok"}, nil
}

// Ingest Dawarich points
//
// Receives a batch of points in the Dawarich `/api/v1/points` format and stores them as GPS points for the user who owns the Dawarich GPS source. Lets
// apps that support Dawarich send data to GeoPulse.
//
//openapi:answer Points accepted
func (h handler) fromDawarich(r *http.Request, q bodyRequest[dawarich]) (web.None, error) {
	message := overland(q.Body)
	sources, err := h.withToken(r, "DAWARICH", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if err != nil {
		return web.None{}, err
	}
	if message.Locations == nil {
		return web.None{}, malformed("There are no locations")
	}
	if _, err := h.receive(r.Context(), &sources[0], message.dawarichPoints()...); err != nil {
		return web.None{}, err
	}
	return web.None{}, nil
}

// Check Dawarich API health
//
// Dawarich-compatible health check that clients call to test the server connection. Always returns `200`; the `X-Dawarich-Response` header says whether
// the supplied token is valid.
//
//openapi:answer Dawarich-compatible health response
func (h handler) dawarichHealth(r *http.Request, _ web.None) (web.With[healthResponse], error) {
	message := "Hey, I'm alive!"
	if _, err := h.withToken(r, "DAWARICH", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")); err == nil {
		message = "Hey, I'm alive and authenticated!"
	}
	return web.With[healthResponse]{Body: healthResponse{Status: "ok"}, Before: func(w http.ResponseWriter) {
		w.Header().Set("X-Dawarich-Response", message)
		w.Header().Set("X-Dawarich-Version", "0.30.8")
	}}, nil
}

// Get Dawarich stats
//
// Dawarich-compatible statistics endpoint used by some clients to verify the token. The returned numbers are placeholders, not real statistics.
//
//openapi:answer Dawarich-compatible statistics
func (h handler) dawarichStats(r *http.Request, q statsRequest) (statsResponse, error) {
	if _, err := h.withToken(r, "DAWARICH", q.APIKey); err != nil {
		return statsResponse{}, err
	}
	// Dawarich clients require the same placeholder statistics as on the Java server.
	return statsResponse{TotalDistance: 1000, GeocodedPoints: 200, Countries: 1, Cities: 2,
		Years: []yearlyStats{{Year: 2025, Distance: 100, Countries: 2, Cities: 1, Months: monthlyStats{April: 200, June: 100}}}}, nil
}

// Ingest Traccar position
//
// Receives a position forwarded by a Traccar server and stores it as a GPS point. Several Traccar GPS sources can share one token: the position is
// stored for every active source whose device ID matches the position's device or, when none matches, for every source without a device ID.
//
//openapi:answer Position accepted, or ignored when no source matches the device
func (h handler) fromTraccar(r *http.Request, q bodyRequest[traccar]) (web.None, error) {
	message := q.Body
	sources, err := h.sources(r, "TRACCAR")
	if err != nil {
		return web.None{}, err
	}
	for _, src := range message.routes(sources) {
		if _, err := h.receive(r.Context(), &src, message.point()); err != nil {
			return web.None{}, err
		}
	}
	return web.None{}, nil
}

// Ingest Home Assistant location
//
// Receives a location update from Home Assistant and stores it as a GPS point. Send either the token of a Home Assistant GPS source (the
// `configuration.yaml` setup), or a personal API token with the `gps:ingest` scope; points sent with an API token go to the Home Assistant source
// connected to it in Location Sources. `latitude` and `longitude` are required; leave out unknown values instead of sending 0.
//
//openapi:answer Location accepted
func (h handler) fromHomeAssistant(r *http.Request, q homeAssistantRequest[homeAssistant]) (web.None, error) {
	src, err := h.homeAssistant(r)
	if err != nil {
		return web.None{}, err
	}
	_, err = h.receive(r.Context(), src, q.Body.point())
	return web.None{}, err
}

// Ingest Home Assistant locations in bulk
//
// Receives up to 1000 location updates in one request, for example points a Home Assistant integration queued while GeoPulse was unreachable. Every item
// uses the single-location format and must include a timestamp; items without one are skipped. Returns how many points were stored and skipped.
//
//openapi:answer Batch processed
func (h handler) queueOfHomeAssistant(r *http.Request, q homeAssistantRequest[[]*homeAssistant]) (*Summary, error) {
	src, err := h.homeAssistant(r)
	if err != nil {
		return nil, err
	}
	const most = 1000
	if len(q.Body) > most {
		return nil, (&problem.Error{Status: http.StatusRequestEntityTooLarge, Code: "PAYLOAD_TOO_LARGE", Detail: "Too many locations in one request"}).
			With(map[string]any{"maxPoints": most, "received": len(q.Body)})
	}
	summary, err := h.receive(r.Context(), src, batch(q.Body)...)
	return &summary, err
}

// homeAssistant finds the source by its own token or by an API token, which may be in either header.
func (h handler) homeAssistant(r *http.Request) (*Source, error) {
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
	if err := who.Require(web.ScopeIngest); err != nil {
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

// Upload points from the mobile app
//
// Stores a batch of GPS points sent by the GeoPulse mobile app for the signed-in user. The server-wide default filters for inaccurate points and
// duplicates apply. Third-party tracker apps should use the **GPS Tracker Ingest** endpoints instead.
func (h handler) fromApp(r *http.Request, userID uuid.UUID, q appRequest) (appResponse, error) {
	device := q.Device
	if device == "" {
		device = "MOBILE APP"
	}
	if _, err := h.receive(r.Context(), h.app(userID), q.Body.points(device)...); err != nil {
		return appResponse{}, err
	}
	return appResponse{Status: "success", Data: "OK"}, nil
}
