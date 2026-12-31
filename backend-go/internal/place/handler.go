package place

import (
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /places/{type}/{id}", h.details)
	r.User("PUT /places/{type}/{id}", h.rename)
	r.User("GET /places/{type}/{id}/photo-search-window", h.photoWindow)
	r.User("GET /places/{type}/{id}/visits", at(readPlace, h.visits))
	r.User("GET /places/{type}/{id}/visits/export", at(readPlace, h.export))

	r.User("GET /trip-planning/searches", h.searchForPlan)
	r.User("GET /trip-planning/suggestions", h.suggest)

	r.User("GET /location-analytics/search", h.search)
	r.User("GET /location-analytics/map/places", h.mapPlaces)
	r.User("GET /location-analytics/cities", h.cities)
	r.User("GET /location-analytics/cities/{name}", at(named(City), h.region))
	r.User("GET /location-analytics/cities/{name}/visits", at(named(City), h.visits))
	r.User("GET /location-analytics/cities/{name}/visits/export", at(named(City), h.export))
	r.User("GET /location-analytics/countries", h.countries)
	r.User("GET /location-analytics/countries/{name}", at(named(Country), h.region))
	r.User("GET /location-analytics/countries/{name}/cities", at(named(Country), h.citiesIn))
	r.User("GET /location-analytics/countries/{name}/visits", at(named(Country), h.visits))
	r.User("GET /location-analytics/countries/{name}/visits/export", at(named(Country), h.export))
}

// at is for endpoints that do the same for places, cities and countries.
func at(read func(*http.Request) (Where, error), handle func(http.ResponseWriter, *http.Request, uuid.UUID, Where) error) web.UserHandler {
	return func(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
		where, err := read(r)
		if err != nil {
			return err
		}
		return handle(w, r, userID, where)
	}
}

func named(kind Kind) func(*http.Request) (Where, error) {
	return func(r *http.Request) (Where, error) { return Where{Kind: kind, Name: r.PathValue("name")}, nil }
}

func (h handler) details(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	where, err := readPlace(r)
	if err != nil {
		return err
	}
	return respond[*Details](w)(h.Details(r.Context(), userID, where, wantsZones(r)))
}

func respond[T any](w http.ResponseWriter) func(T, error) error {
	return func(v T, err error) error {
		if err != nil {
			return err
		}
		return web.WriteJSON(w, v)
	}
}

func (h handler) rename(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	where, err := readPlace(r)
	if err != nil {
		return err
	}
	var body renameRequest
	if err := web.ReadJSON(w, r, &body); err != nil {
		return err
	}
	if err := h.Rename(r.Context(), userID, where, strings.TrimSpace(body.Name), body.ExpectedRevision); err != nil {
		return err
	}
	return web.NoContent(w)
}

func (h handler) photoWindow(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	where, err := readPlace(r)
	if err != nil {
		return err
	}
	radius, err := web.Number(r, "radiusMeters")
	if err != nil {
		return err
	}
	if radius == nil {
		radius = new(100.0)
	}
	return respond[*PhotoWindow](w)(h.PhotoWindow(r.Context(), userID, where, *radius))
}

func (h handler) visits(w http.ResponseWriter, r *http.Request, userID uuid.UUID, where Where) error {
	page, err := readPage(r)
	if err != nil {
		return err
	}
	visits, total, err := h.Visits(r.Context(), userID, where, page, wantsZones(r))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Items         []Visit `json:"items"`
		Page          int     `json:"page"`
		Size          int     `json:"size"`
		TotalElements int64   `json:"totalElements"`
		TotalPages    int64   `json:"totalPages"`
	}{visits, page.Number, page.Size, total, (total + int64(page.Size) - 1) / int64(page.Size)})
}

func (h handler) export(w http.ResponseWriter, r *http.Request, userID uuid.UUID, where Where) error {
	sortBy, ascending := readOrder(r)
	file, err := h.Export(web.WithoutTimeout(r), userID, where, sortBy, ascending)
	if err != nil {
		return err
	}
	return web.WriteFile(w, file.Name, "text/csv; charset=utf-8", file.Write)
}

func (h handler) region(w http.ResponseWriter, r *http.Request, userID uuid.UUID, where Where) error {
	return respond[*Region](w)(h.Region(r.Context(), userID, where))
}

func (h handler) cities(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return respond[[]CitySummary](w)(store{h.db, userID}.cities(r.Context()))
}

func (h handler) countries(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	return respond[[]CountrySummary](w)(store{h.db, userID}.countries(r.Context()))
}

func (h handler) citiesIn(w http.ResponseWriter, r *http.Request, userID uuid.UUID, where Where) error {
	country, err := h.Region(r.Context(), userID, where)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, country.Cities)
}

func (h handler) search(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	text, at, err := readSearch(r)
	if err != nil {
		return err
	}
	return respond[[]Match](w)(h.Search(r.Context(), userID, text, r.URL.Query().Get("type"), at))
}

func (h handler) mapPlaces(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	filter, err := readMapFilter(r)
	if err != nil {
		return err
	}
	return respond[[]MapPlace](w)(h.MapPlaces(r.Context(), userID, filter))
}

func (h handler) searchForPlan(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	text, limit := strings.TrimSpace(r.URL.Query().Get("q")), usualPlanPlaces
	if err := web.Int(r, "limit", &limit); err != nil {
		return err
	}
	near, err := readPosition(r)
	switch {
	case tooShort(text):
		return errPlanSearch("q must be at least 2 characters").With(map[string]any{"minLength": minSearch})
	case err != nil:
		return err
	}
	at, err := optionalInstant(r, "at")
	if err != nil {
		return errPlanSearch("at must be an ISO-8601 instant")
	}
	if at == nil {
		at = new(time.Now())
	}
	return respond[*PlanPlaces](w)(h.SearchForPlan(r.Context(), userID, text, near, limit, *at))
}

func (h handler) suggest(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	at, err := readPosition(r)
	if err != nil {
		return err
	}
	if at == nil {
		return errPlanSearch("lat and lon are required")
	}
	return respond[*PlanSuggestion](w)(h.Suggest(r.Context(), userID, at.Lat, at.Lon))
}
