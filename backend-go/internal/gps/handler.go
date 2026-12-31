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
	h := handler{service}
	r.User("GET /gps/points", h.page)
	r.User("GET /gps/points/path", h.path)
	r.User("GET /gps/points/map", h.dots)
	r.User("GET /gps/points/latest", h.latest)
	r.User("GET /gps/points/status", h.status)
	r.User("GET /gps/points/summary", h.summary)
	r.User("GET /gps/points/exports", h.export)
	r.User("GET /gps/points/{id}/location", h.place)
	r.User("PUT /gps/points/{id}", h.update)
	r.User("PUT /gps/points/bulk", h.updateSeveral)
	r.User("DELETE /gps/points", h.deleteEverything)
	r.User("DELETE /gps/points/{id}", h.delete)
	r.User("POST /gps/points/bulk", h.deleteSeveral)
	r.User("DELETE /gps/points/sources/{type}", h.deleteOfSource)
}

func (h handler) path(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	from, to, err := period(r)
	if err != nil {
		return err
	}
	simplified := r.URL.Query().Get("simplify")
	path, err := h.Path(r.Context(), userID, from, to, simplified == "" || strings.EqualFold(simplified, "true"))
	if err != nil {
		return err
	}
	return web.WriteJSON(w, path)
}

func (h handler) dots(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	const most = 25_000
	limit := 10_000
	if err := web.Int(r, "limit", &limit); err != nil {
		return err
	}
	if limit < 1 || limit > most {
		return badLimit(most)
	}
	from, to, err := period(r)
	if err != nil {
		return err
	}
	cfg, err := h.configs.ForUser(r.Context(), userID)
	if err != nil {
		return err
	}
	points, total, err := store{h.db}.dots(r.Context(), userID, from, to, cfg.MaxAccuracy(), limit)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Points        []MapPoint `json:"points"`
		TotalCount    int64      `json:"totalCount"`
		ReturnedCount int        `json:"returnedCount"`
		Limit         int        `json:"limit"`
		Limited       bool       `json:"limited"`
	}{points, total, len(points), limit, total > int64(len(points))})
}

func (h handler) latest(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	p, err := h.Latest(r.Context(), userID)
	if err != nil {
		return err
	}
	if p == nil { // clients of the Java backend get an empty answer
		w.WriteHeader(http.StatusOK)
		return nil
	}
	return web.WriteJSON(w, p)
}

func (h handler) status(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	now := time.Now().UTC()
	s, err := store{h.db}.status(r.Context(), userID)
	if err != nil {
		return err
	}
	response := struct {
		GeneratedAt    time.Time  `json:"generatedAt"`
		HasGpsData     bool       `json:"hasGpsData"`
		Timestamp      *time.Time `json:"latestGpsPointTimestamp"`
		EpochSeconds   *int64     `json:"latestGpsPointEpochSeconds"`
		AgeSeconds     *int64     `json:"latestGpsPointAgeSeconds"`
		AgeMinutes     *int64     `json:"latestGpsPointAgeMinutes"`
		ReceivedAt     *time.Time `json:"latestGpsPointReceivedAt"`
		SourceType     *string    `json:"latestSourceType"`
		DeviceID       *string    `json:"latestDeviceId"`
		TotalGpsPoints int64      `json:"totalGpsPoints"`
	}{GeneratedAt: now, HasGpsData: s.Total > 0, Timestamp: s.Timestamp, ReceivedAt: s.ReceivedAt, SourceType: s.SourceType, DeviceID: s.DeviceID, TotalGpsPoints: s.Total}
	if s.Timestamp != nil {
		age := now.Sub(*s.Timestamp)
		response.EpochSeconds, response.AgeSeconds, response.AgeMinutes = new(s.Timestamp.Unix()), new(int64(age/time.Second)), new(int64(age/time.Minute))
	}
	return web.WriteJSON(w, response)
}

func (h handler) summary(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	f, err := readFilter(r)
	if err != nil {
		return err
	}
	st := store{h.db}
	name, err := st.timezone(r.Context(), userID)
	if err != nil {
		return err
	}
	location, err := zone.Load(name)
	if err != nil {
		location = time.UTC
	}
	now := time.Now().In(location)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	summary, err := st.summary(r.Context(), userID, today, today.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	if f.narrows() {
		count, err := st.count(r.Context(), userID, f)
		if err != nil {
			return err
		}
		summary.FilteredPoints = &count
	}
	return web.WriteJSON(w, summary)
}

func (h handler) page(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q, err := readPage(r)
	if err != nil {
		return err
	}
	includeZones := strings.EqualFold(r.URL.Query().Get("includeLocationTimezones"), "true")
	points, total, err := h.Page(r.Context(), userID, q.Filter, q.Order, q.page-1, q.size, includeZones)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Items         []Point `json:"items"`
		Page          int     `json:"page"`
		Size          int     `json:"size"`
		TotalElements int64   `json:"totalElements"`
		TotalPages    int64   `json:"totalPages"`
	}{points, q.page, q.size, total, (total + int64(q.size) - 1) / int64(q.size)})
}

func (h handler) export(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	f, err := readFilter(r)
	if err != nil {
		return err
	}
	if f.IDs, err = readIDs(r); err != nil {
		return err
	}
	name := "all"
	if from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to"); from != "" && to != "" {
		name = strings.NewReplacer(`"`, "", `\`, "").Replace(from + "_" + to)
	}
	return web.WriteFile(w, "gps-points-export-"+name+".csv", "text/csv; charset=utf-8", func(out io.Writer) error {
		return h.WriteCSV(web.WithoutTimeout(r), out, userID, f)
	})
}

func (h handler) place(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	includeZone := strings.EqualFold(r.URL.Query().Get("includeLocationTimezones"), "true")
	place, err := h.Place(r.Context(), userID, id, includeZone)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, place)
}

func (h handler) update(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	var q editRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	points, refresh, err := h.Update(r.Context(), userID, []Edit{q.edit(id)})
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		Point Point `json:"point"`
		Refresh
	}{points[0], refresh})
}

func (h handler) updateSeveral(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q editsRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	edits := make([]Edit, len(q.Edits))
	for i := range q.Edits {
		edits[i] = q.Edits[i].edit(*q.Edits[i].ID)
	}
	points, refresh, err := h.Update(r.Context(), userID, edits)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, struct {
		UpdatedCount int `json:"updatedCount"`
		Refresh
	}{len(points), refresh})
}

func (h handler) delete(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	refresh, err := h.Delete(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return writeDeleted(w, 1, refresh)
}

func (h handler) deleteSeveral(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q deleteRequest
	if err := web.ReadJSON(w, r, &q); err != nil {
		return err
	}
	count, refresh, err := h.DeleteAll(r.Context(), userID, q.ids())
	if err != nil {
		return err
	}
	return writeDeleted(w, count, refresh)
}

func (h handler) deleteOfSource(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	kind := strings.ToUpper(r.PathValue("type"))
	if !gpssource.IsType(kind) {
		return problem.BadRequest("INVALID_GPS_SOURCE", "Unknown GPS source type: "+r.PathValue("type"))
	}
	count, refresh, err := h.DeleteOfSource(r.Context(), userID, kind)
	if err != nil {
		return err
	}
	return writeDeleted(w, count, refresh)
}

func writeDeleted(w http.ResponseWriter, count int, refresh Refresh) error {
	return web.WriteJSON(w, struct {
		DeletedCount int `json:"deletedCount"`
		Refresh
	}{count, refresh})
}

func (h handler) deleteEverything(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	if err := h.DeleteEverything(r.Context(), userID); err != nil {
		return err
	}
	slog.Info("all points deleted", "user", userID)
	return web.NoContent(w)
}
