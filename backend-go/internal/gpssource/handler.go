package gpssource

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("GPS Sources")
	api.User("GET /gps/sources", "GpsSourceConfigResource_getGpsSourceConfigs", h.list)
	api.User("GET /gps/sources/current", "GpsSourceConfigResource_getConnectedSource", h.current, web.Scopes(web.ScopeRead, web.ScopeIngest))
	api.User("GET /gps/sources/defaults", "GpsSourceConfigResource_getDefaultFilteringValues", h.showDefaults)
	api.User("GET /gps/sources/owntracks/mqtt-config", "GpsSourceConfigResource_getOwnTracksMqttConfig", h.broker)
	api.User("GET /gps/sources/telemetry/{sourceType}", "GpsSourceConfigResource_getTelemetryMapping", h.fields)
	api.User("PUT /gps/sources/telemetry/{sourceType}", "GpsSourceConfigResource_upsertTelemetryMapping", h.changeFields)
	api.User("DELETE /gps/sources/telemetry/{sourceType}", "GpsSourceConfigResource_resetTelemetryMapping", h.resetFields)
	api.User("POST /gps/sources", "GpsSourceConfigResource_addGpsSourceConfig", h.add, web.Created)
	api.User("PUT /gps/sources/{id}", "GpsSourceConfigResource_updateGpsConfigSource", h.update)
	api.User("PATCH /gps/sources/{id}/status", "GpsSourceConfigResource_updateStatus", h.activate)
	api.User("DELETE /gps/sources/{id}", "GpsSourceConfigResource_deleteGpsSourceConfig", h.delete)
}

type sourceTypeRequest struct{ SourceType string }

func (q *sourceTypeRequest) Read(p *web.Parameters) {
	p.Path("sourceType", &q.SourceType, "GPS source type, for example `OWNTRACKS`, `OVERLAND`, `TRACCAR`, `HOME_ASSISTANT`, `GPSLOGGER`, `COLOTA`, or `DAWARICH`. Case-insensitive.", "OWNTRACKS")
}

type changeFieldsRequest struct {
	sourceTypeRequest
	Fields []*Field
}

func (q *changeFieldsRequest) Read(p *web.Parameters) {
	p.Body(&q.Fields)
	q.sourceTypeRequest.Read(p)
}

type updateSourceRequest struct {
	ID   string
	Body updateRequest
}

func (q *updateSourceRequest) Read(p *web.Parameters) {
	p.Body(&q.Body)
	p.Path("id", &q.ID, "GPS source ID.")
}

type sourceID struct{ ID uuid.UUID }

func (q *sourceID) Read(p *web.Parameters) {
	p.Path("id", &q.ID, "GPS source ID.")
}

//openapi:schema UpdateGpsSourceConfigStatusDto
type statusBody struct {
	Status bool `json:"status" example:"false"`
}

type activateRequest struct {
	sourceID
	Body statusBody
}

func (q *activateRequest) Read(p *web.Parameters) {
	q.sourceID.Read(p)
	p.Body(&q.Body)
}

type deleteSourceRequest struct {
	sourceID
	Revoke *bool
}

func (q *deleteSourceRequest) Read(p *web.Parameters) {
	q.sourceID.Read(p)
	p.QueryWith("revokeApiToken", &q.Revoke, func(text string) error {
		q.Revoke = new(text == "true")
		return nil
	}, "Also revoke the API token the source is connected to. Needs a signed-in session or a full-access token.")
}

//openapi:schema ConnectedGpsSourceDTO
type connectedSource struct {
	ID   uuid.UUID `json:"id"`
	Type Type      `json:"type" example:"HOME_ASSISTANT" openapi:"as=string"`
	// False when the user disabled the source; locations sent with the token are then rejected with `GPS_SOURCE_DISABLED`.
	Active bool `json:"active"`
	// Latest ingest activity; null until the first location arrives.
	IngestStatus *Status `json:"ingestStatus"`
}

//openapi:schema OwnTracksMqttConfigDTO
type mqttSettings struct {
	Enabled bool   `json:"mqttEnabled"`
	Host    string `json:"brokerHost"`
	Port    int    `json:"brokerPort"`
	TLS     bool   `json:"tlsEnabled"`
}

// List GPS sources
//
// Returns the GPS sources of the signed-in user: type, credentials (username or token), device filter, active status, and point filtering settings. For
// an API token without full access, source tokens are left out (`token` is null).
func (h handler) list(r *http.Request, userID uuid.UUID, _ web.None) ([]Source, error) {
	sources, err := store{h.db}.sources(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	if !web.WhoIs(r).Allows() { // a limited API token must not learn the tokens of other trackers
		for i := range sources {
			sources[i].Token = nil
		}
	}
	return sources, nil
}

// Get the source of the calling API token
//
// Returns the location source connected to the API token used for this request (a Home Assistant source set up with a personal API token) with its
// ingest status: when data last arrived and why the last point was skipped. Never returns credentials. Works with a token that has `read` or
// `gps:ingest`. Returns 404 when the token is not connected to a source yet, or the request is not authenticated with an API token.
func (h handler) current(r *http.Request, userID uuid.UUID, _ web.None) (connectedSource, error) {
	token := web.WhoIs(r).Token
	if token == nil {
		return connectedSource{}, problem.NotFound("GPS_SOURCE_NOT_FOUND", "This request is not authenticated with an API token")
	}
	s, err := store{h.db}.ofAPIToken(r.Context(), userID, *token)
	if err != nil {
		return connectedSource{}, err
	}
	if s == nil {
		return connectedSource{}, problem.NotFound("GPS_SOURCE_NOT_FOUND", "No location source is connected to this API token yet")
	}
	return connectedSource{s.ID, s.Type, s.Active, s.IngestStatus}, nil
}

// Get default point filters
//
// Returns the server defaults for filtering inaccurate points (maximum accuracy and speed) and detecting duplicates. New GPS sources start with these
// values.
func (h handler) showDefaults(_ *http.Request, _ uuid.UUID, _ web.None) (Filter, error) {
	return h.defaults, nil
}

// Get OwnTracks MQTT settings
//
// Returns whether the built-in MQTT broker for OwnTracks is enabled, and the host, port, and TLS setting to configure in the OwnTracks app.
func (h handler) broker(_ *http.Request, _ uuid.UUID, _ web.None) (mqttSettings, error) {
	return mqttSettings{h.mqtt.Enabled, h.mqtt.Host, h.mqtt.Port, h.mqtt.TLS.Enabled}, nil
}

//openapi:schema GpsSourceTypeTelemetryConfigDTO
type fieldsResponse struct {
	SourceType Type    `json:"sourceType" openapi:"as=string"`
	Customized bool    `json:"customized"`
	Mapping    []Field `json:"mapping"`
}

// Get telemetry mapping
//
// Returns how extra fields sent by a GPS source type (such as battery level or charging state) are labeled, typed, and shown in GeoPulse. Returns the
// user's customized mapping, or the defaults when none is saved.
func (h handler) fields(r *http.Request, userID uuid.UUID, q sourceTypeRequest) (fieldsResponse, error) {
	t, err := parseType(q.SourceType)
	if err != nil {
		return fieldsResponse{}, err
	}
	response := fieldsResponse{SourceType: t, Mapping: usualFields(t)}
	rows, err := store{h.db}.fields(r.Context(), userID)
	if err != nil {
		return fieldsResponse{}, err
	}
	for _, row := range rows {
		if row.SourceType == t {
			response.Customized, response.Mapping = true, tidy(row.Mapping)
		}
	}
	return response, nil
}

// Save telemetry mapping
//
// Replaces the telemetry mapping of a GPS source type for the signed-in user. Each entry maps a payload field (`key`) to a label, type (`boolean`,
// `number`, or `string`), unit, and where it is displayed.
func (h handler) changeFields(r *http.Request, userID uuid.UUID, q changeFieldsRequest) (fieldsResponse, error) {
	t, err := parseType(q.SourceType)
	if err != nil {
		return fieldsResponse{}, err
	}
	var wanted []Field
	for _, f := range q.Fields {
		if f != nil {
			wanted = append(wanted, *f)
		}
	}
	wanted = tidy(wanted)
	if err := (store{h.db}).saveFields(r.Context(), userID, t, wanted); err != nil {
		return fieldsResponse{}, err
	}
	return fieldsResponse{t, true, wanted}, nil
}

// Reset telemetry mapping
//
// Deletes the customized telemetry mapping of a GPS source type so the defaults are used again.
//
//openapi:answer Telemetry mapping reset
func (h handler) resetFields(r *http.Request, userID uuid.UUID, q sourceTypeRequest) (web.None, error) {
	t, err := parseType(q.SourceType)
	if err != nil {
		return web.None{}, err
	}
	return web.None{}, (store{h.db}).deleteFields(r.Context(), userID, t)
}

// Create a GPS source
//
// Creates a GPS source that a tracker app can send data to. Basic-auth sources (OwnTracks, GPSLogger, Colota) need a username and password; token
// sources (Overland, Traccar, Home Assistant, Dawarich) need a token. A Home Assistant source for the GeoPulse Home Assistant integration uses a
// personal API token instead: pass `apiTokenId` to connect an existing token with the `gps:ingest` scope, or `newApiToken` to create one (its secret is
// returned once in `apiTokenSecret`).
//
//openapi:answer GPS source created
func (h handler) add(r *http.Request, userID uuid.UUID, q addRequest) (*Source, error) {
	if q.NewAPIToken != nil {
		if err := web.WhoIs(r).Require(web.ScopeAll); err != nil {
			return nil, err
		}
	}
	return h.Add(r.Context(), userID, q.source(), web.ClientIP(r))
}

// Update a GPS source
//
// Updates the credentials, device filter, and point filtering settings of a GPS source.
//
//openapi:answer GPS source updated
func (h handler) update(r *http.Request, userID uuid.UUID, q updateSourceRequest) (web.None, error) {
	id, err := uuid.Parse(q.ID)
	if err != nil {
		return web.None{}, invalid("The ID of the source is not valid")
	}
	return web.None{}, h.Update(r.Context(), userID, id, q.Body.update())
}

// Enable or disable a GPS source
//
// Turns a GPS source on or off. Data sent to a disabled source is rejected.
//
//openapi:answer GPS source status updated
func (h handler) activate(r *http.Request, userID uuid.UUID, q activateRequest) (web.None, error) {
	found, err := store{h.db}.activate(r.Context(), userID, q.ID, q.Body.Status)
	if err != nil {
		return web.None{}, err
	}
	if !found {
		return web.None{}, errNotFound(q.ID)
	}
	return web.None{}, nil
}

// Delete a GPS source
//
// Deletes a GPS source. Its credentials stop working immediately. GPS points already received are kept. For a source connected to a personal API token,
// set `revokeApiToken` to also revoke that token; otherwise locations sent with it create the source again.
//
//openapi:answer GPS source deleted
func (h handler) delete(r *http.Request, userID uuid.UUID, q deleteSourceRequest) (web.None, error) {
	revoke := q.Revoke != nil && *q.Revoke
	if revoke {
		if err := web.WhoIs(r).Require(web.ScopeAll); err != nil {
			return web.None{}, err
		}
	}
	return web.None{}, h.Delete(r.Context(), userID, q.ID, revoke, web.ClientIP(r))
}
