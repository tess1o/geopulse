package gps

import (
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/gpssource"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
	"github.com/tess1o/geopulse/backend-go/internal/zone"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h, api := handler{service}, r.API("GPS Points")
	api.User("GET /gps/points", "GpsPointResource_getGpsPoints", h.page)
	api.User("GET /gps/points/path", "GpsPointResource_getGpsPointPath", h.path)
	api.User("GET /gps/points/map", "GpsPointResource_getRawGpsMapPoints", h.dots, web.Internal)
	api.User("GET /gps/points/latest", "GpsPointResource_getLastKnownPosition", h.latest)
	api.User("GET /gps/points/status", "GpsPointResource_getGpsStatus", h.status)
	api.User("GET /gps/points/summary", "GpsPointResource_getGpsPointSummary", h.summary)
	api.User("GET /gps/points/exports", "GpsPointResource_exportGpsPoints", h.export, web.SendsText("text/csv"))
	api.User("GET /gps/points/{pointId}/location", "GpsPointResource_resolveRawGpsPointLocation", h.place)
	api.User("PUT /gps/points/{pointId}", "GpsPointResource_updateGpsPoint", h.update)
	api.User("PUT /gps/points/bulk", "GpsPointResource_updateGpsPoints", h.updateSeveral)
	api.User("DELETE /gps/points", "GpsPointResource_deleteAllGpsData", h.deleteEverything)
	api.User("DELETE /gps/points/{pointId}", "GpsPointResource_deleteGpsPoint", h.delete)
	api.User("POST /gps/points/bulk", "GpsPointResource_deleteGpsPoints", h.deleteSeveral)
	api.User("DELETE /gps/points/sources/{sourceType}", "GpsPointResource_deleteGpsPointsBySource", h.deleteOfSource)
}

// Get the GPS path
//
// Returns the GPS points of a time range as a path for drawing on a map, split into segments wherever there is a gap longer than the data-gap threshold
// from the timeline preferences. By default the path is simplified when path simplification is enabled in the timeline preferences.
func (h handler) path(r *http.Request, userID uuid.UUID, q pathRequest) (*Path, error) {
	from, to, err := q.period()
	if err != nil {
		return nil, err
	}
	path, err := h.Path(r.Context(), userID, from, to, q.Simplify)
	if err != nil {
		return nil, err
	}
	return path, nil
}

// Get raw points for the map
//
// Returns individual GPS points of a time range for showing on a map, up to `limit` points. The response says how many points match in total and whether
// the result was cut off.
func (h handler) dots(r *http.Request, userID uuid.UUID, q dotsRequest) (dotsResponse, error) {
	const most = 25_000
	limit := q.Limit
	if limit < 1 || limit > most {
		return dotsResponse{}, badLimit(most)
	}
	from, to, err := q.period()
	if err != nil {
		return dotsResponse{}, err
	}
	cfg, err := h.configs.ForUser(r.Context(), userID)
	if err != nil {
		return dotsResponse{}, err
	}
	points, total, err := store{h.db}.dots(r.Context(), userID, from, to, cfg.MaxAccuracy(), limit)
	if err != nil {
		return dotsResponse{}, err
	}
	return dotsResponse{points, total, len(points), limit, total > int64(len(points))}, nil
}

// Get the last known position
//
// Returns the most recent GPS point of the signed-in user, or an empty body when there are no points.
//
//openapi:answer Last known GPS position
func (h handler) latest(r *http.Request, userID uuid.UUID, _ web.None) (web.OrEmpty[Point], error) {
	point, err := h.Latest(r.Context(), userID)
	return web.OrEmpty[Point]{Value: point}, err
}

// Get GPS data freshness
//
// Returns when the most recent GPS point was recorded and received, how old it is, its source and device, and the total number of points. Useful for
// checking that a tracker is still sending data.
func (h handler) status(r *http.Request, userID uuid.UUID, _ web.None) (statusResponse, error) {
	now := time.Now().UTC()
	s, err := store{h.db}.status(r.Context(), userID)
	if err != nil {
		return statusResponse{}, err
	}
	response := statusResponse{GeneratedAt: now, HasGpsData: s.Total > 0, Timestamp: s.Timestamp, ReceivedAt: s.ReceivedAt, SourceType: s.SourceType, DeviceID: s.DeviceID, TotalGpsPoints: s.Total}
	if s.Timestamp != nil {
		age := now.Sub(*s.Timestamp)
		response.EpochSeconds, response.AgeSeconds, response.AgeMinutes = new(s.Timestamp.Unix()), new(int64(age/time.Second)), new(int64(age/time.Minute))
	}
	return response, nil
}

// Get GPS point counts
//
// Returns the total number of GPS points, points recorded today (in the user's timezone), and the first and last point times. When filters are given,
// also returns the number of points that match them.
func (h handler) summary(r *http.Request, userID uuid.UUID, q filterRequest) (*Summary, error) {
	f, err := q.filter()
	if err != nil {
		return nil, err
	}
	st := store{h.db}
	name, err := st.timezone(r.Context(), userID)
	if err != nil {
		return nil, err
	}
	location, err := zone.Load(name)
	if err != nil {
		location = time.UTC
	}
	now := time.Now().In(location)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	summary, err := st.summary(r.Context(), userID, today, today.AddDate(0, 0, 1))
	if err != nil {
		return nil, err
	}
	if f.narrows() {
		count, err := st.count(r.Context(), userID, f)
		if err != nil {
			return nil, err
		}
		summary.FilteredPoints = &count
	}
	return summary, nil
}

// List GPS points
//
// Returns GPS points one page at a time, with optional filters and sorting.
func (h handler) page(r *http.Request, userID uuid.UUID, in pageRequest) (pageResponse, error) {
	q, err := in.search()
	if err != nil {
		return pageResponse{}, err
	}
	includeZones := in.IncludeZones
	points, total, err := h.Page(r.Context(), userID, q.Filter, q.Order, q.page-1, q.size, includeZones)
	if err != nil {
		return pageResponse{}, err
	}
	return pageResponse{points, q.page, q.size, total, (total + int64(q.size) - 1) / int64(q.size)}, nil
}

// Export GPS points as CSV
//
// Streams the GPS points that match the filters as a CSV file download. Pass `ids` to export only specific points.
//
//openapi:answer GPS points CSV export
func (h handler) export(r *http.Request, userID uuid.UUID, q csvRequest) (web.Raw, error) {
	f, err := q.filter()
	if err != nil {
		return nil, err
	}
	if f.IDs, err = readIDs(q.IDs); err != nil {
		return nil, err
	}
	name := "all"
	if from, to := q.From, q.To; from != "" && to != "" {
		name = strings.NewReplacer(`"`, "", `\`, "").Replace(from + "_" + to)
	}
	return func(w http.ResponseWriter) error {
		return web.WriteFile(w, "gps-points-export-"+name+".csv", "text/csv; charset=utf-8", func(out io.Writer) error {
			return h.WriteCSV(web.WithoutTimeout(r), out, userID, f)
		})
	}, nil
}

// Resolve the place of a GPS point
//
// Returns the place name for a GPS point: the favorite it falls into or its reverse-geocoded address, with the ID of the matching favorite or geocoding
// result.
func (h handler) place(r *http.Request, userID uuid.UUID, q placeRequest) (*Place, error) {
	place, err := h.Place(r.Context(), userID, q.ID, q.IncludeZones)
	if err != nil {
		return nil, err
	}
	return place, nil
}

// Update a GPS point
//
// Corrects the coordinates or other fields of a GPS point. Timeline regeneration from the point's time, and a coverage update of the affected months
// when coverage is enabled, are scheduled in the background; the response says what was scheduled.
func (h handler) update(r *http.Request, userID uuid.UUID, q pointEdit) (editResponse, error) {
	points, refresh, err := h.Update(r.Context(), userID, []Edit{q.Body.edit(q.ID)})
	if err != nil {
		return editResponse{}, err
	}
	return editResponse{points[0], refresh}, nil
}

// Update several GPS points
//
// Applies corrections to several GPS points in one transaction (at most 1000, each point once). Like single edits, schedules one timeline regeneration
// from the earliest edited point, and a coverage update, in the background.
func (h handler) updateSeveral(r *http.Request, userID uuid.UUID, q editsRequest) (bulkEditResponse, error) {
	edits := make([]Edit, len(q.Edits))
	for i := range q.Edits {
		edits[i] = q.Edits[i].edit(*q.Edits[i].ID)
	}
	points, refresh, err := h.Update(r.Context(), userID, edits)
	if err != nil {
		return bulkEditResponse{}, err
	}
	return bulkEditResponse{len(points), refresh}, nil
}

// Delete a GPS point
//
// Deletes a GPS point. Timeline regeneration from the point's time, and a coverage update of the affected months when coverage is enabled, are scheduled
// in the background; the response says what was scheduled.
func (h handler) delete(r *http.Request, userID uuid.UUID, q pointID) (deleteResponse, error) {
	refresh, err := h.Delete(r.Context(), userID, q.ID)
	if err != nil {
		return deleteResponse{}, err
	}
	return deleteResponse{1, refresh}, nil
}

// Delete several GPS points
//
// Deletes the GPS points with the given IDs. Like single deletion, schedules timeline regeneration from the earliest deleted point and a coverage update
// in the background.
func (h handler) deleteSeveral(r *http.Request, userID uuid.UUID, q deleteRequest) (deleteResponse, error) {
	count, refresh, err := h.DeleteAll(r.Context(), userID, q.ids())
	if err != nil {
		return deleteResponse{}, err
	}
	return deleteResponse{count, refresh}, nil
}

// Delete the GPS points of one source
//
// Deletes every GPS point of the signed-in user that came from the given source, for example `IMMICH` to remove what Immich photo imports added. Like
// other deletions, schedules timeline regeneration from the earliest deleted point and a coverage rebuild in the background.
func (h handler) deleteOfSource(r *http.Request, userID uuid.UUID, q sourceRequest) (deleteResponse, error) {
	kind := strings.ToUpper(q.Type)
	if !gpssource.IsType(kind) {
		return deleteResponse{}, problem.BadRequest("INVALID_GPS_SOURCE", "Unknown GPS source type: "+q.Type)
	}
	count, refresh, err := h.DeleteOfSource(r.Context(), userID, kind)
	return deleteResponse{count, refresh}, err
}

// Delete all GPS data
//
// Permanently deletes all GPS points of the signed-in user together with the generated timeline (stays, trips, and data gaps). This cannot be undone.
func (h handler) deleteEverything(r *http.Request, userID uuid.UUID, _ web.None) (web.None, error) {
	if err := h.DeleteEverything(r.Context(), userID); err != nil {
		return web.None{}, err
	}
	slog.Info("all points deleted", "user", userID)
	return web.None{}, nil
}
