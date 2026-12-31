package poi

import (
	"net/http"
	"strings"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, s *Service) {
	h := handler{s}
	r.User("GET /poi/search", h.search)
	r.User("GET /poi/images/{id}/thumbnail", h.thumbnail)
	r.Admin("POST /admin/settings/poi/connection-tests", h.test)
}

func (h handler) search(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	lat, err := web.Number(r, "latitude")
	if err != nil {
		return err
	}
	lon, err := web.Number(r, "longitude")
	if err != nil {
		return err
	}
	meters := 8000
	if err := web.Int(r, "radiusMeters", &meters); err != nil {
		return err
	}
	var limit *int
	if r.URL.Query().Has("limit") {
		limit = new(0)
		if err := web.Int(r, "limit", limit); err != nil {
			return err
		}
	}
	switch {
	case lat == nil || lon == nil:
		return problem.BadRequest("INVALID_POI_REQUEST", "latitude and longitude are required")
	case !(*lat >= -90 && *lat <= 90 && *lon >= -180 && *lon <= 180):
		return problem.BadRequest("INVALID_POI_REQUEST", "Invalid latitude or longitude")
	}
	places, cached, err := h.Search(r.Context(), *lat, *lon, meters, limit)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Results     []Place `json:"results"`
		Attribution string  `json:"dataAttribution"`
		Cached      bool    `json:"cached"`
	}{places, "Place data from Wikidata (CC0)", cached})
}

func (h handler) thumbnail(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	i, err := h.Thumbnail(r.Context(), id)
	if err != nil {
		return err
	}
	if i == nil {
		return problem.NotFound("POI_IMAGE_NOT_FOUND", "No usable image for this place")
	}
	header := w.Header()
	header.Set("Content-Type", i.ContentType)
	header.Set("Cache-Control", "private, max-age=86400")
	for name, text := range map[string]string{"X-Image-License": i.License, "X-Image-Author": i.Author, "X-Image-Source": i.Page} {
		header.Set(name, strings.Join(strings.Fields(text), " "))
	}
	_, err = w.Write(i.Bytes)
	return err
}

func (h handler) test(w http.ResponseWriter, r *http.Request, _ uuid.UUID) error {
	t, err := h.Service.test(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, t)
}
