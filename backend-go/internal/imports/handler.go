package imports

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/tess1o/geopulse/backend-go/internal/immich"
	"github.com/tess1o/geopulse/backend-go/internal/problem"
	"github.com/tess1o/geopulse/backend-go/internal/web"
)

type handler struct{ *Service }

// Routes: a token that may only add points can import files too, but not delete anything with them.
func Routes(r *web.Router, service *Service) {
	h := handler{service}
	r.User("POST /imports", h.upload, web.ScopeImport)
	r.User("GET /imports", h.all, web.ScopeImport, web.ScopeRead)
	r.User("GET /imports/{id}", h.one, web.ScopeImport, web.ScopeRead)
	r.User("DELETE /imports/{id}", h.remove, web.ScopeImport)
	r.User("POST /import-uploads", h.begin, web.ScopeImport)
	r.User("GET /import-uploads/{id}", h.uploadStatus, web.ScopeImport, web.ScopeRead)
	r.User("DELETE /import-uploads/{id}", h.abortUpload, web.ScopeImport)
	r.User("PUT /import-uploads/{id}/parts/{part}", h.part, web.ScopeImport)
	r.User("POST /import-uploads/{id}/completion", h.completeUpload, web.ScopeImport)
	r.User("POST /debug-imports", h.uploadDebug)
	r.User("GET /debug-imports/{id}", h.oneDebug)
	r.User("POST /integrations/immich/timeline-imports", h.fromPhotos)
}

func (h handler) upload(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	if h.Active(userID) {
		return errActive
	}
	most, err := h.maxSize(r.Context())
	if err != nil {
		return err
	}
	j := newJob(userID, "", "", Options{})
	f, err := h.readForm(w, r, j, "file", most)
	if err != nil {
		return err
	}
	refuse := func(err error) error {
		if j.path != "" {
			_ = os.Remove(j.path)
		}
		return err
	}
	format, err := parseFormat(f.values["format"])
	if err != nil {
		return refuse(err)
	}
	if !f.file || f.size == 0 {
		return refuse(problem.BadRequest("INVALID_IMPORT_FILE", "No file provided"))
	}
	if format, err = resolve(format, j.name); err != nil {
		return refuse(err)
	}
	options, err := parseOptions(f.values["options"])
	if err != nil {
		return refuse(err)
	}
	if options.Clear { // the scope import only adds data
		if err := web.WhoIs(r).Require(w, web.ScopeWrite); err != nil {
			return refuse(err)
		}
	}
	ready := newJob(userID, format, j.name, options)
	ready.path, ready.size = j.path, f.size
	if err := h.start(ready); err != nil {
		return refuse(err)
	}
	return web.WriteJSON(w, ready.response())
}

func (h handler) all(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	page, size := 0, 10
	if err := web.Int(r, "page", &page); err != nil {
		return err
	}
	if err := web.Int(r, "size", &size); err != nil {
		return err
	}
	switch {
	case size < 1 || size > 100:
		return problem.BadRequest("INVALID_LIMIT", "Limit must be between 1 and 100").With(map[string]any{"min": 1, "max": 100})
	case page < 0:
		return problem.BadRequest("INVALID_PAGE", "Page must not be negative").With(map[string]any{"min": 0})
	}
	jobs := h.list(userID)
	answer := struct {
		Items   []response `json:"items"`
		Page    int        `json:"page"`
		Size    int        `json:"size"`
		HasNext bool       `json:"hasNext"`
	}{[]response{}, page, size, len(jobs) > (page+1)*size}
	for _, j := range jobs[min(len(jobs), page*size):min(len(jobs), (page+1)*size)] {
		answer.Items = append(answer.Items, j.response())
	}
	return web.WriteJSON(w, answer)
}

func (h handler) read(r *http.Request, userID uuid.UUID) (*job, error) {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return nil, err
	}
	if j := h.find(userID, id); j != nil {
		return j, nil
	}
	return nil, problem.NotFound("IMPORT_JOB_NOT_FOUND", "Import job not found").With(map[string]any{"importJobId": id.String()})
}

func (h handler) one(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	j, err := h.read(r, userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, j.response())
}

func (h handler) remove(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	j, err := h.read(r, userID)
	if err != nil {
		return err
	}
	h.forget(userID, j.id)
	return web.NoContent(w)
}

func (h handler) begin(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var q uploadRequest
	given, err := web.ReadOptionalJSON(w, r, &q, maxValue)
	if err != nil {
		return err
	}
	if !given {
		return problem.BadRequest("INVALID_IMPORT_REQUEST", "Upload request is required")
	}
	format, err := parseFormat(q.Format)
	if err != nil {
		return err
	}
	var options Options
	if q.Options != nil {
		options = *q.Options
		if err := options.check(); err != nil {
			return err
		}
		if options.Clear {
			if err := web.WhoIs(r).Require(w, web.ScopeWrite); err != nil {
				return err
			}
		}
	}
	u, err := h.Service.begin(r.Context(), userID, q.Name, q.Size, format, options)
	if err != nil {
		return err
	}
	size, err := h.partSize(r.Context())
	if err != nil {
		return err
	}
	return web.WriteJSON(w, uploadStarted{u.id, u.parts, size, u.expiresAt.Format(time.RFC3339Nano)})
}

func (h handler) readUpload(r *http.Request, userID uuid.UUID) (*upload, error) {
	id, err := web.PathUUID(r, "id")
	if err != nil {
		return nil, err
	}
	return h.findUpload(userID, id)
}

func (h handler) uploadStatus(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	u, err := h.readUpload(r, userID)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, u.status())
}

func (h handler) abortUpload(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	u, err := h.readUpload(r, userID)
	if err != nil {
		return err
	}
	h.abort(u)
	return web.NoContent(w)
}

func (h handler) part(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	u, err := h.readUpload(r, userID)
	if err != nil {
		return err
	}
	number, err := strconv.Atoi(r.PathValue("part"))
	if err != nil {
		return problem.NotFound("NOT_FOUND", "Resource not found")
	}
	if err := u.accepts(number); err != nil {
		return err
	}
	if !u.has(number) {
		most, err := h.partSize(r.Context())
		if err != nil {
			return err
		}
		r.Body = http.MaxBytesReader(w, r.Body, most+maxValue)
		parts, err := r.MultipartReader()
		if err != nil {
			return problem.BadRequest("INVALID_IMPORT_CHUNK", "No chunk data provided")
		}
		for {
			p, err := parts.NextPart()
			if err != nil {
				return problem.BadRequest("INVALID_IMPORT_CHUNK", "No chunk data provided")
			}
			if p.FormName() == "chunk" {
				if err := u.save(number, p); err != nil {
					return err
				}
				break
			}
		}
	}
	st := u.status()
	return web.WriteJSON(w, partSaved{number, st.Received, st.Parts, st.Progress, st.Complete})
}

func (h handler) completeUpload(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	u, err := h.readUpload(r, userID)
	if err != nil {
		return err
	}
	j, err := h.complete(u)
	if err != nil {
		return err
	}
	return web.WriteJSON(w, j.response())
}

func (h handler) fromPhotos(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	var f immich.PhotoFilter
	if err := web.ReadJSON(w, r, &f); err != nil {
		return err
	}
	if err := h.immich.CanPlan(r.Context(), userID, &f); err != nil {
		return err
	}
	j := newJob(userID, photos, "Immich photos", Options{})
	j.photos, j.text = &f, "Reading data from Immich photos..."
	if err := h.start(j); err != nil {
		return err
	}
	return web.WriteJSON(w, j.response())
}

type debugResponse struct {
	Job    response     `json:"job"`
	Report *debugReport `json:"report,omitzero"`
}

func (j *job) debugResponse() debugResponse {
	r := j.response()
	j.mu.Lock()
	defer j.mu.Unlock()
	return debugResponse{r, j.report}
}

func errDebug(detail string) error { return problem.BadRequest("INVALID_DEBUG_IMPORT", detail) }

func (h handler) uploadDebug(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	if h.Active(userID) {
		return errActive
	}
	most, err := h.maxSize(r.Context())
	if err != nil {
		return err
	}
	j := newJob(userID, debug, "", Options{})
	f, err := h.readForm(w, r, j, "file", most)
	if err != nil {
		return err
	}
	switch {
	case !f.file:
		err = errDebug("No file uploaded")
	case !strings.HasSuffix(strings.ToLower(j.name), ".zip"):
		err = errDebug("File must be a ZIP archive")
	case !hasDebugPoints(j.path):
		err = errDebug("ZIP file missing required gps_data.json")
	}
	if err == nil {
		wanted := func(name string) bool { return !strings.EqualFold(strings.TrimSpace(f.values[name]), "false") }
		j.size, j.debug = f.size, &debugOptions{clear: wanted("clearExistingData"), config: wanted("updateTimelineConfig"), timezone: wanted("updateTimezone")}
		err = h.start(j)
	}
	if err != nil {
		if j.path != "" {
			_ = os.Remove(j.path)
		}
		return err
	}
	return web.WriteJSON(w, j.debugResponse())
}

func (h handler) oneDebug(w http.ResponseWriter, r *http.Request, userID uuid.UUID) error {
	j, err := h.read(r, userID)
	if err != nil || j.format != debug {
		return problem.NotFound("IMPORT_JOB_NOT_FOUND", "Debug import job not found")
	}
	return web.WriteJSON(w, j.debugResponse())
}
