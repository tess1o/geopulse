package gpssource

import (
	"net/http"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /gps/sources", h.list)
	r.User("GET /gps/sources/current", h.current, web.ScopeRead, web.ScopeIngest)
	r.User("GET /gps/sources/defaults", h.showDefaults)
	r.User("GET /gps/sources/owntracks/mqtt-config", h.broker)
	r.User("GET /gps/sources/telemetry/{type}", h.fields)
	r.User("PUT /gps/sources/telemetry/{type}", h.changeFields)
	r.User("DELETE /gps/sources/telemetry/{type}", h.resetFields)
	r.User("POST /gps/sources", h.add)
	r.User("PUT /gps/sources/{id}", h.update)
	r.User("PATCH /gps/sources/{id}/status", h.activate)
	r.User("DELETE /gps/sources/{id}", h.delete)
}

func (h handler) list(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	sources, err := store{h.db}.sources(r.Context(), userID)
	if err != nil {
		return err
	}
	if !web.WhoIs(r).Allows() { // a limited API token must not learn the tokens of other trackers
		for i := range sources {
			sources[i].Token = nil
		}
	}
	return web.WriteJSON(w, sources)
}

// current describes the source of the API token that is sent, without anything secret.
func (h handler) current(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	token := web.WhoIs(r).Token
	if token == nil {
		return problem.NotFound("GPS_SOURCE_NOT_FOUND", "This request is not authenticated with an API token")
	}
	s, err := store{h.db}.ofAPIToken(r.Context(), userID, *token)
	if err != nil {
		return err
	}
	if s == nil {
		return problem.NotFound("GPS_SOURCE_NOT_FOUND", "No location source is connected to this API token yet")
	}
	return web.WriteJSON(w, struct {
		ID           uuid.UUID `json:"id"`
		Type         Type      `json:"type"`
		Active       bool      `json:"active"`
		IngestStatus *Status   `json:"ingestStatus"`
	}{s.ID, s.Type, s.Active, s.IngestStatus})
}

func (h handler) showDefaults(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) error {
	return web.WriteJSON(w, h.defaults)
}

func (h handler) broker(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) error {
	return web.WriteJSON(w, map[string]any{"mqttEnabled": h.mqtt.Enabled, "brokerHost": h.mqtt.Host, "brokerPort": h.mqtt.Port, "tlsEnabled": h.mqtt.TLS.Enabled})
}

type fieldsResponse struct {
	SourceType Type    `json:"sourceType"`
	Customized bool    `json:"customized"`
	Mapping    []Field `json:"mapping"`
}

func (h handler) fields(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	t, err := parseType(r.PathValue("type"))
	if err != nil {
		return err
	}
	response := fieldsResponse{SourceType: t, Mapping: usualFields(t)}
	rows, err := store{h.db}.fields(r.Context(), userID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.SourceType == t {
			response.Customized, response.Mapping = true, tidy(row.Mapping)
		}
	}
	return web.WriteJSON(w, response)
}

func (h handler) changeFields(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var fields []*Field
	if err := web.ReadJSON(w, r, &fields); err != nil {
		return err
	}
	t, err := parseType(r.PathValue("type"))
	if err != nil {
		return err
	}
	var wanted []Field
	for _, f := range fields {
		if f != nil {
			wanted = append(wanted, *f)
		}
	}
	wanted = tidy(wanted)
	if err := (store{h.db}).saveFields(r.Context(), userID, t, wanted); err != nil {
		return err
	}
	return web.WriteJSON(w, fieldsResponse{t, true, wanted})
}

func (h handler) resetFields(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	t, err := parseType(r.PathValue("type"))
	if err != nil {
		return err
	}
	if err := (store{h.db}).deleteFields(r.Context(), userID, t); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) add(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q addRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	if q.NewAPIToken != nil {
		if err := web.WhoIs(r).Require(w, web.ScopeAll); err != nil {
			return err
		}
	}
	added, err := h.Add(r.Context(), userID, q.source(), web.ClientIP(r))
	if err != nil {
		return err
	}
	return web.WriteCreated(w, added)
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q updateRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return invalid("The ID of the source is not valid")
	}
	if err := h.Update(r.Context(), userID, id, q.update()); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) activate(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	var q struct {
		Status bool `json:"status"`
	}
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	found, err := store{h.db}.activate(r.Context(), userID, id, q.Status)
	if err != nil {
		return err
	}
	if !found {
		return errNotFound(id)
	}
	return web.NoContent(w)
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return err
	}
	revoke := r.URL.Query().Get("revokeApiToken") == "true"
	if revoke {
		if err := web.WhoIs(r).Require(w, web.ScopeAll); err != nil {
			return err
		}
	}
	if err := h.Delete(r.Context(), userID, id, revoke, web.ClientIP(r)); err != nil {
		return err
	}
	return web.NoContent(w)
}
