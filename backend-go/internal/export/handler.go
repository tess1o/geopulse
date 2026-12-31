package export

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("GET /exports", h.all, web.ScopeExport, web.ScopeRead)
	r.User("POST /exports", h.create, web.ScopeExport)
	r.User("POST /exports/debug", h.createDebug, web.ScopeExport)
	r.User("GET /exports/csv-template", h.template, web.ScopeExport, web.ScopeRead)
	r.User("GET /exports/trips/{id}/gpx", h.trip, web.ScopeExport, web.ScopeRead)
	r.User("GET /exports/stays/{id}/gpx", h.stay, web.ScopeExport, web.ScopeRead)
	r.User("GET /exports/{id}", h.one, web.ScopeExport, web.ScopeRead)
	r.User("GET /exports/{id}/content", h.content, web.ScopeExport, web.ScopeRead)
	r.User("DELETE /exports/{id}", h.remove, web.ScopeExport)
}

func errNotFound() error { return problem.NotFound("EXPORT_NOT_FOUND", "Export job not found") }

func (h handler) read(r *http.Request, userID uuid.UUID) (*job, error) {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return nil, err
	}
	j := h.find(userID, id)
	if j == nil {
		return nil, errNotFound()
	}
	return j, nil
}

func (h handler) create(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q createRequest
	given, err := web.ReadOptionalJSON(w, r, &q, 1<<20)
	if err != nil {
		return err
	}
	if !given {
		return problem.BadRequest("INVALID_EXPORT_REQUEST", "Request body is required")
	}
	request, err := q.request(time.Now())
	if err != nil {
		return err
	}
	return h.begin(w, r, userID, request)
}

func (h handler) createDebug(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	q := debugRequest{Timeline: true, Configuration: true}
	if _, err := web.ReadOptionalJSON(w, r, &q, 1<<20); err != nil {
		return err
	}
	request, err := q.request(time.Now())
	if err != nil {
		return err
	}
	return h.begin(w, r, userID, request)
}

func (h handler) begin(w http.ResponseWriter, r *http.Request, userID uuid.UUID, request Request) error {
	j, err := h.start(r.Context(), userID, request)
	if err != nil {
		return err
	}
	return h.answer(w, r, j)
}

func (h handler) answer(w http.ResponseWriter, r *http.Request, j *job) error {
	lifetime, err := h.lifetime(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, j.response(lifetime))
}

func (h handler) one(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	j, err := h.read(r, userID)
	if err != nil {
		return err
	}
	return h.answer(w, r, j)
}

func (h handler) all(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	page, size := 0, 10
	if err := web.Int(r, "page", &page); err != nil {
		return err
	}
	if err := web.Int(r, "size", &size); err != nil {
		return err
	}
	lifetime, err := h.lifetime(r.Context())
	if err != nil {
		return err
	}
	page, size = max(0, page), min(50, max(1, size))
	jobs := h.list(userID)
	answer := slice{Items: []response{}, Page: page, Size: size, HasNext: len(jobs) > (page+1)*size}
	for _, j := range jobs[min(len(jobs), page*size):min(len(jobs), (page+1)*size)] {
		answer.Items = append(answer.Items, j.response(lifetime))
	}
	return web.WriteJSON(w, answer)
}

func (h handler) remove(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	j, err := h.read(r, userID)
	if err != nil {
		return err
	}
	if !h.delete(userID, j.id) {
		return errNotFound()
	}
	return web.NoContent(w)
}

func (h handler) content(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	j, err := h.read(r, userID)
	if err != nil {
		return err
	}
	lifetime, err := h.lifetime(r.Context())
	if err != nil {
		return err
	}
	file := j.ready()
	switch {
	case file == nil:
		return problem.Conflict("EXPORT_NOT_READY", "Export is not ready for download")
	case time.Since(j.createdAt) > lifetime:
		return problem.Gone("EXPORT_EXPIRED", "Export has expired")
	}
	in, err := os.Open(file.path)
	if err != nil {
		return problem.Gone("EXPORT_FILE_MISSING", "Export file not found")
	}
	defer in.Close()
	w.Header().Set("Content-Length", strconv.FormatInt(file.size, 10))
	return web.WriteFile(w, j.fileName(file), file.contentType, func(w io.Writer) error { _, err := io.Copy(w, in); return err })
}

func (j *job) fileName(f *file) string {
	name := map[Format]string{ownTracks: "owntracks-export", gpx: "geopulse-gpx-export", debug: "geopulse-debug"}[j.Format]
	if name == "" {
		name = "geopulse-export"
	}
	return fmt.Sprintf("%s-%s-%d%s", name, j.userID.String()[:8], j.createdAt.Unix(), f.extension)
}

func (h handler) template(w http.ResponseWriter, _ *http.Request, _ uuid.UUID) error {
	return web.WriteFile(w, "geopulse-gps-import-template.csv", "text/csv; charset=utf-8", func(w io.Writer) error {
		_, err := io.Copy(w, strings.NewReader(`timestamp,latitude,longitude,accuracy,velocity,altitude,battery,device_id,source_type
2024-01-15T10:30:00Z,37.7749,-122.4194,10.5,5.2,100.0,85.0,device123,CSV
2024-01-15T10:35:00Z,37.7750,-122.4195,8.3,12.8,105.2,84.8,,CSV
2024-01-15T10:40:00Z,37.7751,-122.4196,,15.5,,,device789,GPX
`))
		return err
	})
}

func (h handler) trip(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	file, err := h.Trip(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return writeOne(w, "trip", id, file)
}

func (h handler) stay(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	id, err := web.PathID(r, "id")
	if err != nil {
		return err
	}
	file, err := h.Stay(r.Context(), userID, id)
	if err != nil {
		return err
	}
	return writeOne(w, "stay", id, file)
}

func writeOne(w http.ResponseWriter, kind string, id int64, file []byte) error {
	return web.WriteFile(w, fmt.Sprintf("%s-%d-%d.gpx", kind, id, time.Now().Unix()), "application/gpx+xml", func(w io.Writer) error { _, err := w.Write(file); return err })
}
