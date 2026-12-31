package immich

import (
	"io"
	"net/http"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /integrations/immich", h.connection)
	r.User("PUT /integrations/immich", h.connect)
	r.User("POST /integrations/immich/connection-tests", h.test)
	r.User("GET /integrations/immich/albums", h.albums)
	r.User("GET /integrations/immich/photos/search", h.search)
	r.User("GET /integrations/immich/photos/map-markers", h.markers)
	r.User("GET /integrations/immich/photos/by-marker", h.byMarker)
	r.User("GET /integrations/immich/photos/{id}/thumbnail", h.photo(Thumbnail))
	r.User("GET /integrations/immich/photos/{id}/preview", h.photo(Preview))
	r.User("GET /integrations/immich/photos/{id}/download", h.photo(Original))
	r.User("GET /integrations/immich/timeline-imports/preview", h.plan)
}

func (h handler) connection(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	p, err := store{h.db}.preferences(r.Context(), userID)
	if err != nil {
		return err
	}
	if p == nil {
		return web.NoContent(w)
	}
	c := connection{Enabled: p.Enabled}
	if p.ServerURL != "" {
		c.ServerURL = &p.ServerURL
	}
	if p.APIKey != "" {
		c.APIKey = new(mask)
	}
	return web.WriteJSON(w, c)
}

type connectRequest struct {
	ServerURL string `json:"serverUrl"`
	APIKey    string `json:"apiKey"`
	Enabled   *bool  `json:"enabled"`
}

func (q *connectRequest) Validate(c *problem.Check) {
	c.NotBlank("serverUrl", q.ServerURL, "Server URL is required")
	c.NotBlank("apiKey", q.APIKey, "API key is required")
	c.Given("enabled", q.Enabled != nil, "Enabled flag is required")
}

func (h handler) connect(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q connectRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	if err := h.Connect(r.Context(), userID, q.ServerURL, q.APIKey, *q.Enabled); err != nil {
		return err
	}
	return web.NoContent(w)
}

type testRequest struct {
	ServerURL string `json:"serverUrl"`
	APIKey    string `json:"apiKey"`
}

func (q *testRequest) Validate(c *problem.Check) {
	c.NotBlank("serverUrl", q.ServerURL, "Server URL is required")
}

func (h handler) test(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q testRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	result, err := h.Test(r.Context(), userID, q.ServerURL, q.APIKey)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, result)
}

func (h handler) albums(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	albums, err := h.Albums(r.Context(), userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, albums)
}

func errSearch(detail string) *problem.Error {
	return problem.BadRequest("INVALID_IMMICH_SEARCH", detail)
}

func readQuery(r *http.Request) (q Query, err error) {
	for name, t := range map[string]*time.Time{"from": &q.From, "to": &q.To} {
		if err := web.Instant(r, name, t); err != nil || t.IsZero() {
			return q, errSearch("startDate and endDate must use ISO-8601 format")
		}
	}
	lat, err := web.Number(r, "latitude")
	if err != nil {
		return q, err
	}
	lon, err := web.Number(r, "longitude")
	if err != nil {
		return q, err
	}
	if lat != nil && lon != nil {
		q.Near = &Position{*lat, *lon}
	}
	q.City, q.Country = r.URL.Query().Get("city"), r.URL.Query().Get("country")
	q.Radius, err = web.Number(r, "radiusMeters")
	return q, err
}

func (h handler) search(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var limit int
	if err := web.Int(r, "limit", &limit); err != nil {
		return err
	}
	q, err := readQuery(r)
	if err != nil {
		return err
	}
	photos, err := h.Search(r.Context(), userID, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, photos.Limited(limit))
}

// decimals of the coordinates that make photos be at the same place on the map
func readDecimals(r *http.Request) (int, error) {
	decimals := 4
	err := web.Int(r, "coordinatePrecision", &decimals)
	return max(3, min(6, decimals)), err
}

func (h handler) markers(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	decimals, err := readDecimals(r)
	if err != nil {
		return err
	}
	q, err := readQuery(r)
	if err != nil {
		return err
	}
	photos, err := h.Search(r.Context(), userID, q)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, markers(photos.List, decimals))
}

func (h handler) byMarker(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	decimals, err := readDecimals(r)
	if err != nil {
		return err
	}
	var limit int
	if err := web.Int(r, "limit", &limit); err != nil {
		return err
	}
	lat, err := web.Number(r, "markerLatitude")
	if err != nil {
		return err
	}
	lon, err := web.Number(r, "markerLongitude")
	if err != nil {
		return err
	}
	if lat == nil || lon == nil {
		return errSearch("markerLatitude and markerLongitude are required").With(map[string]any{"fields": "markerLatitude,markerLongitude"})
	}
	q, err := readQuery(r)
	if err != nil {
		return err
	}
	photos, err := h.Search(r.Context(), userID, q)
	if err != nil {
		return err
	}
	photos.List = atMarker(photos.List, Position{*lat, *lon}, decimals)
	return web.WriteJSON(w, photos.Limited(limit))
}

func (h handler) photo(v Variant) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		id := r.PathValue("id")
		file, err := h.Open(web.WithoutTimeout(r), userID, id, v)
		if err != nil {
			return err
		}
		return WritePhoto(w, id, v, file)
	}
}

// WritePhoto sends a photo and closes it.
func WritePhoto(w http.ResponseWriter, id string, v Variant, file io.ReadCloser) error {
	defer file.Close()
	w.Header().Set("Cache-Control", "max-age=3600")
	copyTo := func(w io.Writer) error { _, err := io.Copy(w, file); return err }
	if v == Original {
		return web.WriteFile(w, "photo_"+id+".jpg", "image/jpeg", copyTo)
	}
	w.Header().Set("Content-Type", "image/jpeg")
	return copyTo(w)
}

func (h handler) plan(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	f := PhotoFilter{AlbumIDs: r.URL.Query()["albumIds"]}
	for name, end := range map[string]**time.Time{"startTime": &f.From, "endTime": &f.To} {
		var t time.Time
		if err := web.Instant(r, name, &t); err != nil {
			return errSearch(name + " must use ISO-8601 format")
		}
		if !t.IsZero() {
			*end = &t
		}
	}
	plan, err := h.Plan(web.WithoutTimeout(r), userID, f)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, plan.answer())
}
