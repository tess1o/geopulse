package immich

import (
	"cmp"
	"io"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("Immich")
	api.User("GET /integrations/immich", "ImmichResource_getImmichConfig", h.connection, web.Also(204, "Immich is not configured"))
	api.User("PUT /integrations/immich", "ImmichResource_updateImmichConfig", h.connect)
	api.User("POST /integrations/immich/connection-tests", "ImmichResource_testImmichConnection", h.test, web.Internal)
	api.User("GET /integrations/immich/albums", "ImmichResource_listAlbums", h.albums)
	api.User("GET /integrations/immich/photos/search", "ImmichResource_searchPhotos", h.search)
	api.User("GET /integrations/immich/photos/map-markers", "ImmichResource_getPhotoMapMarkers", h.markers, web.Internal)
	api.User("GET /integrations/immich/photos/by-marker", "ImmichResource_getPhotosForMapMarker", h.byMarker, web.Internal)
	api.User("GET /integrations/immich/photos/{photoId}/thumbnail", "ImmichResource_getPhotoThumbnail", h.thumbnail, web.Sends("image/jpeg"))
	api.User("GET /integrations/immich/photos/{photoId}/preview", "ImmichResource_getPhotoPreview", h.preview, web.Sends("image/jpeg"))
	api.User("GET /integrations/immich/photos/{photoId}/download", "ImmichResource_downloadPhoto", h.download, web.Sends("image/jpeg"))
	api.User("GET /integrations/immich/timeline-imports/preview", "ImmichResource_previewTimelineImport", h.plan)
}

// Get Immich settings
//
// Returns the signed-in user's Immich server URL, API key, and whether the integration is enabled, or `204 No Content` when Immich is not configured.
//
//openapi:answer Immich configuration
func (h handler) connection(r *http.Request, userID uuid.UUID, _ web.None) (answer web.Maybe[connection], err error) {
	p, err := store{h.db}.preferences(r.Context(), userID)
	if err != nil || p == nil {
		return answer, err
	}
	c := connection{Enabled: p.Enabled}
	if p.ServerURL != "" {
		c.ServerURL = &p.ServerURL
	}
	if p.APIKey != "" {
		c.APIKey = new(mask)
	}
	answer.Value = &c
	return answer, nil
}

//openapi:schema UpdateImmichConfigRequest
type connectRequest struct {
	ServerURL string `json:"serverUrl" example:"https://immich.example.com"`
	APIKey    string `json:"apiKey" example:"immich-api-key"`
	Enabled   *bool  `json:"enabled" example:"true"`
}

func (q *connectRequest) Validate(c *problem.Check) {
	c.NotBlank("serverUrl", q.ServerURL, "Server URL is required")
	c.NotBlank("apiKey", q.APIKey, "API key is required")
	c.Given("enabled", q.Enabled != nil, "Enabled flag is required")
}

// Save Immich settings
//
// Saves the Immich server URL and API key of the signed-in user and enables or disables the integration.
//
//openapi:answer Immich configuration updated
func (h handler) connect(r *http.Request, userID uuid.UUID, q connectRequest) (web.None, error) {
	return web.None{}, h.Connect(r.Context(), userID, q.ServerURL, q.APIKey, *q.Enabled)
}

//openapi:schema TestImmichConnectionRequest
type testRequest struct {
	ServerURL string `json:"serverUrl"`
	APIKey    string `json:"apiKey"`
}

func (q *testRequest) Validate(c *problem.Check) {
	c.NotBlank("serverUrl", q.ServerURL, "Server URL is required")
}

// Test an Immich connection
//
// Checks that GeoPulse can reach an Immich server with the given URL and API key, without saving them. When the API key is omitted, the saved key is
// used.
func (h handler) test(r *http.Request, userID uuid.UUID, q testRequest) (*Tested, error) {
	return h.Test(r.Context(), userID, q.ServerURL, q.APIKey)
}

// List Immich albums
//
// Returns the albums in the user's Immich library, for example to pick an album for a share link.
func (h handler) albums(r *http.Request, userID uuid.UUID, _ web.None) ([]Album, error) {
	return h.Albums(r.Context(), userID)
}

func errSearch(detail string) *problem.Error {
	return problem.BadRequest("INVALID_IMMICH_SEARCH", detail)
}

type photoQuery struct {
	From, To, City, Country     string
	Latitude, Longitude, Radius *float64
	boundErr                    error
}

func (q *photoQuery) Read(p *web.Parameters) {
	p.Query("from", &q.From, "Start of the time range, as an ISO-8601 date-time with offset. Required.", "2025-06-01T00:00:00Z")
	p.Query("to", &q.To, "End of the time range, as an ISO-8601 date-time with offset. Required.", "2025-06-30T23:59:59Z")
	p.QueryWith("latitude", &q.Latitude, q.readBound("latitude", &q.Latitude), "Latitude of a search center. Use with `longitude` and `radiusMeters`.")
	p.QueryWith("longitude", &q.Longitude, q.readBound("longitude", &q.Longitude), "Longitude of a search center.")
	p.Query("city", &q.City, "Only photos Immich places in this city.")
	p.Query("country", &q.Country, "Only photos Immich places in this country.")
	p.QueryWith("radiusMeters", &q.Radius, q.readBound("radiusMeters", &q.Radius), "Search radius around the center, in meters.")
}

func (q photoQuery) query() (Query, error) {
	from, e1 := time.Parse(time.RFC3339, q.From)
	to, e2 := time.Parse(time.RFC3339, q.To)
	if e1 != nil || e2 != nil || from.IsZero() || to.IsZero() {
		return Query{}, errSearch("startDate and endDate must use ISO-8601 format")
	}
	if q.boundErr != nil {
		return Query{}, q.boundErr
	}
	result := Query{From: from, To: to, City: q.City, Country: q.Country, Radius: q.Radius}
	if q.Latitude != nil && q.Longitude != nil {
		result.Near = &Position{*q.Latitude, *q.Longitude}
	}
	return result, nil
}

func (q *photoQuery) readBound(name string, value **float64) func(string) error {
	return func(text string) error {
		if q.boundErr != nil {
			return nil
		}
		number, err := strconv.ParseFloat(text, 64)
		if err != nil {
			q.boundErr = problem.NotFound("NOT_FOUND", "Invalid value for "+name)
		} else {
			*value = &number
		}
		return nil
	}
}

type photoSearch struct {
	photoQuery
	Limit *int
}

func (q *photoSearch) Read(p *web.Parameters) {
	p.Query("limit", &q.Limit, "Maximum number of photos.")
	q.photoQuery.Read(p)
}

// Search Immich photos
//
// Searches the user's Immich library for photos taken in a time range, optionally near a location or in a city or country. Returns photo metadata; load
// the images through the thumbnail, preview, and download endpoints.
func (h handler) search(r *http.Request, userID uuid.UUID, q photoSearch) (Found, error) {
	query, err := q.query()
	if err != nil {
		return Found{}, err
	}
	photos, err := h.Search(r.Context(), userID, query)
	if err != nil {
		return Found{}, err
	}
	return photos.Limited(*cmp.Or(q.Limit, new(0))), nil
}

type markersQuery struct {
	photoQuery
	Precision *int
}

func (q *markersQuery) Read(p *web.Parameters) {
	p.Query("coordinatePrecision", &q.Precision, "Decimal places used to group nearby photos into one marker.")
	q.photoQuery.Read(p)
}

func (q markersQuery) decimals() int { return max(3, min(6, *cmp.Or(q.Precision, new(4)))) }

// Get photo map markers
//
// Returns Immich photos matching the search, grouped into map markers by rounded coordinates, with the number of photos per marker.
func (h handler) markers(r *http.Request, userID uuid.UUID, q markersQuery) (Markers, error) {
	query, err := q.query()
	if err != nil {
		return Markers{}, err
	}
	photos, err := h.Search(r.Context(), userID, query)
	if err != nil {
		return Markers{}, err
	}
	return markers(photos.List, q.decimals()), nil
}

type markerQuery struct {
	markersQuery
	Limit    *int
	Lat, Lon *float64
}

func (q *markerQuery) Read(p *web.Parameters) {
	p.Query("coordinatePrecision", &q.Precision, "Decimal places used to group nearby photos into one marker.")
	p.Query("limit", &q.Limit, "Maximum number of photos.")
	p.Query("markerLatitude", &q.Lat, "Latitude of the marker. Required.")
	p.Query("markerLongitude", &q.Lon, "Longitude of the marker. Required.")
	q.photoQuery.Read(p)
}

// List photos of a map marker
//
// Returns the photos behind one marker from the map-markers endpoint. Send the same search parameters and precision, plus the marker coordinates.
func (h handler) byMarker(r *http.Request, userID uuid.UUID, q markerQuery) (Found, error) {
	if q.Lat == nil || q.Lon == nil {
		return Found{}, errSearch("markerLatitude and markerLongitude are required").With(map[string]any{"fields": "markerLatitude,markerLongitude"})
	}
	query, err := q.query()
	if err != nil {
		return Found{}, err
	}
	photos, err := h.Search(r.Context(), userID, query)
	if err != nil {
		return Found{}, err
	}
	photos.List = atMarker(photos.List, Position{*q.Lat, *q.Lon}, q.decimals())
	return photos.Limited(*cmp.Or(q.Limit, new(0))), nil
}

type photoID struct{ ID string }

func (q *photoID) Read(p *web.Parameters) { p.Path("photoId", &q.ID, "Immich asset ID.") }

// Get a photo thumbnail
//
// Returns a small JPEG thumbnail of an Immich photo, fetched through GeoPulse.
//
//openapi:answer Immich photo thumbnail
func (h handler) thumbnail(r *http.Request, userID uuid.UUID, q photoID) (web.Raw, error) {
	return h.photo(r, userID, q.ID, Thumbnail)
}

// Get a photo preview
//
// Returns a larger JPEG preview of an Immich photo, fetched through GeoPulse.
//
//openapi:answer Immich photo preview
func (h handler) preview(r *http.Request, userID uuid.UUID, q photoID) (web.Raw, error) {
	return h.photo(r, userID, q.ID, Preview)
}

// Download a photo
//
// Downloads the original file of an Immich photo.
//
//openapi:answer Original Immich photo
func (h handler) download(r *http.Request, userID uuid.UUID, q photoID) (web.Raw, error) {
	return h.photo(r, userID, q.ID, Original)
}

func (h handler) photo(r *http.Request, userID uuid.UUID, id string, v Variant) (web.Raw, error) {
	file, err := h.Open(web.WithoutTimeout(r), userID, id, v)
	if err != nil {
		return nil, err
	}
	return func(w http.ResponseWriter) error { return WritePhoto(w, id, v, file) }, nil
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

type importPreviewQuery struct {
	AlbumIDs   []string
	Start, End string
}

func (q *importPreviewQuery) Read(p *web.Parameters) {
	// Album IDs can be repeated, and the handler reads the complete list.
	p.QueryWith("albumIds", &q.AlbumIDs, func(string) error { return nil }, "Only photos in at least one of these albums. Repeat for several albums.")
	p.Query("startTime", &q.Start, "Only photos taken at or after this time, as an ISO-8601 date-time with offset. Send together with `endTime`.", "2015-01-01T00:00:00Z")
	p.Query("endTime", &q.End, "Only photos taken at or before this time. Send together with `startTime`.", "2015-12-31T23:59:59Z")
}

// Preview a timeline import from Immich photos
//
// Reads the user's own Immich photos, optionally only those in some albums and taken in a time range, and returns the stays an import would add to the
// timeline and the photos it would leave out. Nothing is saved. Photos only fill days without other GPS data. Reading a large library can take a while.
func (h handler) plan(r *http.Request, userID uuid.UUID, _ importPreviewQuery) (planned, error) {
	f := PhotoFilter{AlbumIDs: r.URL.Query()["albumIds"]}
	for name, end := range map[string]**time.Time{"startTime": &f.From, "endTime": &f.To} {
		var t time.Time
		if err := web.Instant(r, name, &t); err != nil {
			return planned{}, errSearch(name + " must use ISO-8601 format")
		}
		if !t.IsZero() {
			*end = &t
		}
	}
	plan, err := h.Plan(web.WithoutTimeout(r), userID, f)
	if err != nil {
		return planned{}, err
	}
	return plan.answer(), nil
}
