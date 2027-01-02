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
	h, api := handler{s}, r.API("Places to Visit")
	api.User("GET /poi/search", "PoiResource_search", h.search)
	api.User("GET /poi/images/{poiId}/thumbnail", "PoiResource_thumbnail", h.thumbnail, web.Sends("image/jpeg", "image/png", "image/webp"),
		web.Fails(404, "No usable image for this place"))
	r.API("Admin: System Settings").Admin("POST /admin/settings/poi/connection-tests", "AdminSettingsResource_testPoiConnection", h.test, web.Internal)
}

type searchQuery struct {
	Latitude, Longitude *float64
	Meters              int
	Limit               *int
}

func (q *searchQuery) Read(p *web.Parameters) {
	q.Meters = 8000
	p.Query("latitude", &q.Latitude, "Latitude of the center, in decimal degrees. Required.", 41.9028)
	p.Query("longitude", &q.Longitude, "Longitude of the center, in decimal degrees. Required.", 12.4964)
	p.Query("radiusMeters", &q.Meters, "Search radius in meters, from 500 to 50000. Defaults to 8000.")
	p.Query("limit", &q.Limit, "Maximum number of places, up to 60.")
}

//openapi:schema PoiSearchResponseDto
type found struct {
	Results     []Place `json:"results"`
	Attribution string  `json:"dataAttribution"`
	Cached      bool    `json:"cached"`
}

// Find places to visit nearby
//
// Returns notable places (sights, museums, landmarks) around a point, based on Wikidata, with a photo when available. Results are cached per area for
// all users.
//
//openapi:answer Places around the given point
func (h handler) search(r *http.Request, _ uuid.UUID, q searchQuery) (*found, error) {
	lat, lon := q.Latitude, q.Longitude
	switch {
	case lat == nil || lon == nil:
		return nil, problem.BadRequest("INVALID_POI_REQUEST", "latitude and longitude are required")
	case !(*lat >= -90 && *lat <= 90 && *lon >= -180 && *lon <= 180):
		return nil, problem.BadRequest("INVALID_POI_REQUEST", "Invalid latitude or longitude")
	}
	places, cached, err := h.Search(r.Context(), *lat, *lon, q.Meters, q.Limit)
	return &found{places, "Place data from Wikidata (CC0)", cached}, err
}

type imageID struct{ ID int64 }

func (q *imageID) Read(p *web.Parameters) {
	p.Path("poiId", &q.ID, "Place ID from the search results.")
}

// Get a place photo
//
// Returns the cached thumbnail of a place's photo. The `X-Image-License`, `X-Image-Author`, and `X-Image-Source` headers carry the attribution required
// by the image license.
//
//openapi:answer Cached thumbnail of the place's photo
func (h handler) thumbnail(r *http.Request, _ uuid.UUID, q imageID) (web.Raw, error) {
	i, err := h.Thumbnail(r.Context(), q.ID)
	if err != nil {
		return nil, err
	}
	if i == nil {
		return nil, problem.NotFound("POI_IMAGE_NOT_FOUND", "No usable image for this place")
	}
	return func(w http.ResponseWriter) error {
		header := w.Header()
		header.Set("Content-Type", i.ContentType)
		header.Set("Cache-Control", "private, max-age=86400")
		for name, text := range map[string]string{"X-Image-License": i.License, "X-Image-Author": i.Author, "X-Image-Source": i.Page} {
			header.Set(name, strings.Join(strings.Fields(text), " "))
		}
		_, err := w.Write(i.Bytes)
		return err
	}, nil
}

// Test place discovery
//
// Checks that the Wikidata and Wikimedia Commons endpoints used by **Places to Visit** are reachable.
func (h handler) test(r *http.Request, _ uuid.UUID, _ web.None) (*tested, error) {
	return h.Service.test(r.Context())
}
