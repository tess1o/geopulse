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
	h, api := handler{service}, r.API("Import")
	api.User("POST /imports", "ImportResource_uploadFile", h.upload, web.Scopes(web.ScopeImport))
	api.User("GET /imports", "ImportResource_getImportJobs", h.all, web.Scopes(web.ScopeImport, web.ScopeRead))
	api.User("GET /imports/{importJobId}", "ImportResource_getImportStatus", h.one, web.Scopes(web.ScopeImport, web.ScopeRead))
	api.User("DELETE /imports/{importJobId}", "ImportResource_deleteImportJob", h.remove, web.Scopes(web.ScopeImport))
	api.User("POST /import-uploads", "ImportUploadResource_initializeChunkedUpload", h.begin, web.Internal, web.Scopes(web.ScopeImport))
	api.User("GET /import-uploads/{uploadId}", "ImportUploadResource_getUploadStatus", h.uploadStatus, web.Internal, web.Scopes(web.ScopeImport, web.ScopeRead))
	api.User("DELETE /import-uploads/{uploadId}", "ImportUploadResource_abortUpload", h.abortUpload, web.Internal, web.Scopes(web.ScopeImport))
	api.User("PUT /import-uploads/{uploadId}/parts/{chunkIndex}", "ImportUploadResource_uploadChunk", h.part, web.Internal, web.Scopes(web.ScopeImport))
	api.User("POST /import-uploads/{uploadId}/completion", "ImportUploadResource_completeChunkedUpload", h.completeUpload, web.Internal, web.Scopes(web.ScopeImport))
	api.User("POST /debug-imports", "DebugImportResource_uploadDebugData", h.uploadDebug, web.Internal)
	api.User("GET /debug-imports/{importJobId}", "DebugImportResource_getDebugImport", h.oneDebug, web.Internal)
	photos := r.API("Immich")
	photos.User("POST /integrations/immich/timeline-imports", "ImmichResource_startTimelineImport", h.fromPhotos)
}

type fileInput struct{ writer http.ResponseWriter }

//openapi:schema -
type fileForm struct {
	File    web.Upload `json:"file"`
	Format  fileFormat `json:"format"`
	Options Options    `json:"options"`
}

func (q *fileInput) Read(p *web.Parameters) {
	p.Form("multipart/form-data", &fileForm{}, func(w http.ResponseWriter, _ *http.Request) error {
		q.writer = w
		return nil
	})
}

// Import a file
//
// Uploads a file and starts an import job. Supported formats: `owntracks` (.json), `gpx` (.gpx, or .zip with several GPX files), `google-timeline`
// (.json), `geojson` (.json, .geojson), `csv` (.csv), and `geopulse` (.zip created by a GeoPulse export). The optional `options` part (JSON) can limit
// the import to a time range and replace existing data in that range. Only one import can run at a time. The import runs in the background; poll `GET
// /api/v1/imports/{importJobId}` for progress. A reverse proxy in front of GeoPulse may limit the upload size.
func (h handler) upload(r *http.Request, userID uuid.UUID, q fileInput) (out response, err error) {
	if h.Active(userID) {
		return out, errActive
	}
	most, err := h.maxSize(r.Context())
	if err != nil {
		return out, err
	}
	j := newJob(userID, "", "", Options{})
	f, err := h.readForm(q.writer, r, j, "file", most)
	if err != nil {
		return out, err
	}
	refuse := func(err error) error {
		if j.path != "" {
			_ = os.Remove(j.path)
		}
		return err
	}
	format, err := parseFormat(f.values["format"])
	if err != nil {
		return out, refuse(err)
	}
	if !f.file || f.size == 0 {
		return out, refuse(problem.BadRequest("INVALID_IMPORT_FILE", "No file provided"))
	}
	if format, err = resolve(format, j.name); err != nil {
		return out, refuse(err)
	}
	options, err := parseOptions(f.values["options"])
	if err != nil {
		return out, refuse(err)
	}
	if options.Clear { // the scope import only adds data
		if err := web.WhoIs(r).Require(web.ScopeWrite); err != nil {
			return out, refuse(err)
		}
	}
	ready := newJob(userID, format, j.name, options)
	ready.path, ready.size = j.path, f.size
	if err := h.start(ready); err != nil {
		return out, refuse(err)
	}
	return ready.response(), nil
}

type importPage struct {
	Page int
	Size int
}

func (q *importPage) Read(p *web.Parameters) {
	q.Size = 10
	p.Query("page", &q.Page, "Page number, starting at 0.")
	p.Query("size", &q.Size, "Page size, from 1 to 100. Defaults to 10.")
}

//openapi:schema SliceResponseImportJobResponse
type jobsPage struct {
	Items   []response `json:"items"`
	Page    int        `json:"page"`
	Size    int        `json:"size"`
	HasNext bool       `json:"hasNext"`
}

// List import jobs
//
// Returns the import jobs of the signed-in user, newest first, one page at a time. Jobs are kept in memory and the list is cleared when the server
// restarts.
func (h handler) all(r *http.Request, userID uuid.UUID, q importPage) (out jobsPage, err error) {
	page, size := q.Page, q.Size
	switch {
	case size < 1 || size > 100:
		return out, problem.BadRequest("INVALID_LIMIT", "Limit must be between 1 and 100").With(map[string]any{"min": 1, "max": 100})
	case page < 0:
		return out, problem.BadRequest("INVALID_PAGE", "Page must not be negative").With(map[string]any{"min": 0})
	}
	jobs := h.list(userID)
	answer := jobsPage{[]response{}, page, size, len(jobs) > (page+1)*size}
	for _, j := range jobs[min(len(jobs), page*size):min(len(jobs), (page+1)*size)] {
		answer.Items = append(answer.Items, j.response())
	}
	return answer, nil
}

type importID struct{ ID uuid.UUID }

func (q *importID) Read(p *web.Parameters) { p.Path("importJobId", &q.ID, "Import job ID.") }

func (h handler) read(userID, id uuid.UUID) (*job, error) {
	if j := h.find(userID, id); j != nil {
		return j, nil
	}
	return nil, problem.NotFound("IMPORT_JOB_NOT_FOUND", "Import job not found").With(map[string]any{"importJobId": id.String()})
}

// Get an import job
//
// Returns the status, progress, and result of an import job.
func (h handler) one(r *http.Request, userID uuid.UUID, q importID) (out response, err error) {
	j, err := h.read(userID, q.ID)
	if err != nil {
		return out, err
	}
	return j.response(), nil
}

// Delete an import job
//
// Removes an import job from the job list. Data that was already imported is kept.
func (h handler) remove(r *http.Request, userID uuid.UUID, q importID) (out web.None, err error) {
	j, err := h.read(userID, q.ID)
	if err != nil {
		return out, err
	}
	h.forget(userID, j.id)
	return out, nil
}

type beginInput struct {
	Body   uploadRequest
	writer http.ResponseWriter
}

func (q *beginInput) Read(p *web.Parameters) {
	p.BodyWith(&q.Body, func(w http.ResponseWriter, r *http.Request) error {
		q.writer = w
		given, err := web.ReadOptionalJSON(w, r, &q.Body, maxValue)
		if err == nil && !given {
			return problem.BadRequest("INVALID_IMPORT_REQUEST", "Upload request is required")
		}
		return err
	})
}

// Start a chunked upload
//
// Starts uploading a large import file in parts. Send the file name, total size, import format, and optional import options. The response contains the
// upload ID, the chunk size the server expects, the number of chunks, and when the upload expires. Then upload every chunk and call the completion
// endpoint. Only one chunked upload and one import job can be active at a time.
func (h handler) begin(r *http.Request, userID uuid.UUID, in beginInput) (out uploadStarted, err error) {
	q := in.Body
	format, err := parseFormat(q.Format)
	if err != nil {
		return out, err
	}
	var options Options
	if q.Options != nil {
		options = *q.Options
		if err := options.check(); err != nil {
			return out, err
		}
		if options.Clear {
			if err := web.WhoIs(r).Require(web.ScopeWrite); err != nil {
				return out, err
			}
		}
	}
	u, err := h.Service.begin(r.Context(), userID, q.Name, q.Size, format, options)
	if err != nil {
		return out, err
	}
	size, err := h.partSize(r.Context())
	if err != nil {
		return out, err
	}
	return uploadStarted{u.id, u.parts, size, u.expiresAt.Format(time.RFC3339Nano)}, nil
}

type uploadID struct{ ID uuid.UUID }

func (q *uploadID) Read(p *web.Parameters) { p.Path("uploadId", &q.ID, "Upload ID.") }

// Get chunked upload status
//
// Returns which chunks have been received, the progress, and whether the upload is complete or expired. Use it to resume an interrupted upload.
func (h handler) uploadStatus(r *http.Request, userID uuid.UUID, q uploadID) (out uploadStatus, err error) {
	u, err := h.findUpload(userID, q.ID)
	if err != nil {
		return out, err
	}
	return u.status(), nil
}

// Cancel a chunked upload
//
// Cancels a chunked upload and deletes the chunks received so far.
func (h handler) abortUpload(r *http.Request, userID uuid.UUID, q uploadID) (out web.None, err error) {
	u, err := h.findUpload(userID, q.ID)
	if err != nil {
		return out, err
	}
	h.abort(u)
	return out, nil
}

//openapi:schema -
type chunkForm struct {
	Chunk web.Upload `json:"chunk"`
}

type chunkInput struct {
	uploadID
	Index  chunkIndex
	writer http.ResponseWriter
}

type chunkIndex struct {
	number int
	err    error
}

func (chunkIndex) SchemaOf() any { return 0 }

func (c *chunkIndex) UnmarshalText(text []byte) error {
	// Look up the upload before reporting an invalid chunk index.
	c.number, c.err = strconv.Atoi(string(text))
	return nil
}

func (q *chunkInput) Read(p *web.Parameters) {
	p.Path("uploadId", &q.ID, "Upload ID returned when the upload was started.")
	p.Path("chunkIndex", &q.Index, "Zero-based chunk index.")
	p.Form("multipart/form-data", &chunkForm{}, func(w http.ResponseWriter, _ *http.Request) error {
		q.writer = w
		return nil
	})
}

// Upload a chunk
//
// Uploads one part of a chunked upload as the multipart field `chunk`. Chunks can arrive in any order; sending a chunk again is ignored.
func (h handler) part(r *http.Request, userID uuid.UUID, q chunkInput) (out partSaved, err error) {
	u, err := h.findUpload(userID, q.ID)
	if err != nil {
		return out, err
	}
	if q.Index.err != nil {
		return out, problem.NotFound("NOT_FOUND", "Resource not found")
	}
	number, w := q.Index.number, q.writer
	if err := u.accepts(number); err != nil {
		return out, err
	}
	if !u.has(number) {
		most, err := h.partSize(r.Context())
		if err != nil {
			return out, err
		}
		r.Body = http.MaxBytesReader(w, r.Body, most+maxValue)
		parts, err := r.MultipartReader()
		if err != nil {
			return out, problem.BadRequest("INVALID_IMPORT_CHUNK", "No chunk data provided")
		}
		for {
			p, err := parts.NextPart()
			if err != nil {
				return out, problem.BadRequest("INVALID_IMPORT_CHUNK", "No chunk data provided")
			}
			if p.FormName() == "chunk" {
				if err := u.save(number, p); err != nil {
					return out, err
				}
				break
			}
		}
	}
	st := u.status()
	return partSaved{number, st.Received, st.Parts, st.Progress, st.Complete}, nil
}

// Finish a chunked upload
//
// Assembles the uploaded chunks and starts the import job. Fails if any chunk is missing. Returns the import job; poll `GET
// /api/v1/imports/{importJobId}` for progress.
func (h handler) completeUpload(r *http.Request, userID uuid.UUID, q uploadID) (out response, err error) {
	u, err := h.findUpload(userID, q.ID)
	if err != nil {
		return out, err
	}
	j, err := h.complete(u)
	if err != nil {
		return out, err
	}
	return j.response(), nil
}

// Import timeline stays from Immich photos
//
// Starts an import job that adds the stays the preview shows: GPS points with the source `IMMICH`, placed where the photos were taken. Re-importing a
// period replaces the Immich points an earlier import added there. Only one import can run at a time; poll `GET /api/v1/imports/{importJobId}` for
// progress. Delete `/api/v1/gps/points/sources/IMMICH` to remove everything Immich imports added.
func (h handler) fromPhotos(r *http.Request, userID uuid.UUID, f immich.PhotoFilter) (out response, err error) {
	if err := h.immich.CanPlan(r.Context(), userID, &f); err != nil {
		return out, err
	}
	j := newJob(userID, photos, "Immich photos", Options{})
	j.photos, j.text = &f, "Reading data from Immich photos..."
	if err := h.start(j); err != nil {
		return out, err
	}
	return j.response(), nil
}

//openapi:schema DebugImportJobResponse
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

type debugInput struct{ writer http.ResponseWriter }

//openapi:schema -
type debugForm struct {
	File           web.Upload `json:"file"`
	Clear          bool       `json:"clearExistingData" openapi:"default=true"`
	UpdateConfig   bool       `json:"updateTimelineConfig" openapi:"default=true"`
	UpdateTimezone bool       `json:"updateTimezone" openapi:"default=true"`
}

func (q *debugInput) Read(p *web.Parameters) {
	p.Form("multipart/form-data", &debugForm{}, func(w http.ResponseWriter, _ *http.Request) error {
		q.writer = w
		return nil
	})
}

// Start a debug import
//
// Starts a background import of a ZIP archive created by `POST /api/v1/exports/debug`, which is used to reproduce timeline issues. By default, the
// user's existing data is deleted first and the timeline settings and timezone from the archive are applied. Poll `GET
// /api/v1/debug-imports/{importJobId}` until the job is `completed`; its report compares the regenerated timeline with the one in the archive. Intended
// for troubleshooting, not for regular imports.
func (h handler) uploadDebug(r *http.Request, userID uuid.UUID, q debugInput) (out debugResponse, err error) {
	if h.Active(userID) {
		return out, errActive
	}
	most, err := h.maxSize(r.Context())
	if err != nil {
		return out, err
	}
	j := newJob(userID, debug, "", Options{})
	f, err := h.readForm(q.writer, r, j, "file", most)
	if err != nil {
		return out, err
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
		return out, err
	}
	return j.debugResponse(), nil
}

type debugID struct {
	ID  uuid.UUID
	err error
}

func (q *debugID) Read(p *web.Parameters) {
	p.Path("importJobId", q, "Import job ID.")
}

func (debugID) SchemaOf() any { return uuid.UUID{} }

func (q *debugID) UnmarshalText(text []byte) error {
	q.ID, q.err = uuid.Parse(string(text))
	return nil
}

// Get a debug import job
//
// Returns the status and progress of a debug import. When it is `completed`, the response includes a report: the user's description of the problem, how
// the regenerated timeline compares with the one in the archive, and reasons the two may differ other than a bug.
func (h handler) oneDebug(r *http.Request, userID uuid.UUID, q debugID) (out debugResponse, err error) {
	if q.err != nil {
		return out, problem.NotFound("IMPORT_JOB_NOT_FOUND", "Debug import job not found")
	}
	j, err := h.read(userID, q.ID)
	if err != nil || j.format != debug {
		return out, problem.NotFound("IMPORT_JOB_NOT_FOUND", "Debug import job not found")
	}
	return j.debugResponse(), nil
}
