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
	h, api := handler{service}, r.API("Export")
	read, write := web.Scopes(web.ScopeExport, web.ScopeRead), web.Scopes(web.ScopeExport)
	unknown, tooMany := web.Fails(404, "Export job not found"), web.Fails(429, "Too many active export jobs")
	api.User("GET /exports", "ExportResource_listExportJobs", h.all, read)
	api.User("POST /exports", "ExportResource_createExport", h.create, write, web.Fails(400, "Invalid export request"), tooMany)
	api.User("POST /exports/debug", "ExportResource_createDebugExport", h.createDebug, write, web.Internal, web.Fails(400, "Invalid debug export request"), tooMany)
	api.User("GET /exports/csv-template", "ExportResource_downloadCsvTemplate", h.template, read, web.Sends("text/csv"))
	api.User("GET /exports/trips/{tripId}/gpx", "ExportResource_exportSingleTrip", h.trip, read, web.Sends("application/gpx+xml"), web.Fails(404, "Trip not found"), web.Fails(500, broken))
	api.User("GET /exports/stays/{stayId}/gpx", "ExportResource_exportSingleStay", h.stay, read, web.Sends("application/gpx+xml"), web.Fails(404, "Stay not found"), web.Fails(500, broken))
	api.User("GET /exports/{exportJobId}", "ExportResource_getExportStatus", h.one, read, unknown)
	api.User("GET /exports/{exportJobId}/content", "ExportResource_downloadExport", h.content, read, web.Sends("application/zip", "application/json", "application/gpx+xml", "application/geo+json", "text/csv"),
		unknown, web.Fails(409, "Export job is not ready"), web.Fails(410, "Export expired or file missing"))
	api.User("DELETE /exports/{exportJobId}", "ExportResource_deleteExportJob", h.remove, write, unknown)
}

const broken = "Internal Server Error: the server encountered an unexpected condition that prevented it from fulfilling the request"

func errNotFound() error { return problem.NotFound("EXPORT_NOT_FOUND", "Export job not found") }

func (h handler) read(userID, id uuid.UUID) (*job, error) {
	j := h.find(userID, id)
	if j == nil {
		return nil, errNotFound()
	}
	return j, nil
}

// Start an export
//
// Starts a background export of a time range. Formats: `geopulse` (ZIP that can be imported back into GeoPulse; list what to include in `dataTypes`,
// such as `rawgps`, `timeline`, `favorites`, or `timelinelabels`; without `dataTypes` only raw GPS points are exported), and `gpx`, `owntracks`,
// `geojson`, and `csv` (raw GPS points). Poll `GET /api/v1/exports/{exportJobId}` until the status is `completed`, then download the file from
// `downloadUrl`. The number of export jobs per user is limited.
//
//openapi:answer Export job created
func (h handler) create(r *http.Request, userID uuid.UUID, q createExport) (*response, error) {
	request, err := q.body.request(time.Now())
	if err != nil {
		return nil, err
	}
	return h.begin(r, userID, request)
}

// Start a debug export
//
// Starts a background export of a ZIP archive with GPS data, favorites, matched places, manual timeline corrections, GPS source filter settings, the
// state of the timeline and optionally the timeline and timeline settings, for a time range widened to the timeline events it touches. All coordinates
// are shifted by the given longitude offset to hide real locations and all place names are anonymized; `latitudeShift` must be 0, because a latitude
// shift changes distances. `issueDescription` and `issueTime` describe the problem. Poll `GET /api/v1/exports/{exportJobId}` and download the archive
// like any export. Share it when reporting a timeline issue; it can be loaded with `POST /api/v1/debug-imports`.
//
//openapi:answer Debug export job created
func (h handler) createDebug(r *http.Request, userID uuid.UUID, q createDebugExport) (*response, error) {
	request, err := q.body.request(time.Now())
	if err != nil {
		return nil, err
	}
	return h.begin(r, userID, request)
}

func (h handler) begin(r *http.Request, userID uuid.UUID, request Request) (*response, error) {
	j, err := h.start(r.Context(), userID, request)
	if err != nil {
		return nil, err
	}
	return h.answer(r, j)
}

func (h handler) answer(r *http.Request, j *job) (*response, error) {
	lifetime, err := h.lifetime(r.Context())
	if err != nil {
		return nil, err
	}
	return new(j.response(lifetime)), nil
}

// Get an export job
//
// Returns the status and progress of an export job. When it is `completed`, the response includes `downloadUrl` and the time the file expires.
//
//openapi:answer Export job status
func (h handler) one(r *http.Request, userID uuid.UUID, q jobID) (*response, error) {
	j, err := h.read(userID, q.ID)
	if err != nil {
		return nil, err
	}
	return h.answer(r, j)
}

// List export jobs
//
// Returns the export jobs of the signed-in user, newest first, one page at a time.
//
//openapi:answer Export jobs
func (h handler) all(r *http.Request, userID uuid.UUID, q jobsQuery) (answer slice, err error) {
	lifetime, err := h.lifetime(r.Context())
	if err != nil {
		return answer, err
	}
	page, size := max(0, q.Page), min(50, max(1, q.Size))
	jobs := h.list(userID)
	answer = slice{Items: []response{}, Page: page, Size: size, HasNext: len(jobs) > (page+1)*size}
	for _, j := range jobs[min(len(jobs), page*size):min(len(jobs), (page+1)*size)] {
		answer.Items = append(answer.Items, j.response(lifetime))
	}
	return answer, nil
}

// Delete an export job
//
// Deletes an export job and its file.
//
//openapi:answer Export job deleted
func (h handler) remove(_ *http.Request, userID uuid.UUID, q jobID) (web.None, error) {
	j, err := h.read(userID, q.ID)
	if err == nil && !h.delete(userID, j.id) {
		err = errNotFound()
	}
	return web.None{}, err
}

// Download an export
//
// Downloads the file of a completed export job. The content type depends on the export format. Returns `409` while the job is still running and `410`
// after the file has expired.
//
//openapi:answer Export file
func (h handler) content(r *http.Request, userID uuid.UUID, q jobID) (web.Raw, error) {
	j, err := h.read(userID, q.ID)
	if err != nil {
		return nil, err
	}
	lifetime, err := h.lifetime(r.Context())
	if err != nil {
		return nil, err
	}
	file := j.ready()
	switch {
	case file == nil:
		return nil, problem.Conflict("EXPORT_NOT_READY", "Export is not ready for download")
	case time.Since(j.createdAt) > lifetime:
		return nil, problem.Gone("EXPORT_EXPIRED", "Export has expired")
	}
	in, err := os.Open(file.path)
	if err != nil {
		return nil, problem.Gone("EXPORT_FILE_MISSING", "Export file not found")
	}
	return func(w http.ResponseWriter) error {
		defer in.Close()
		w.Header().Set("Content-Length", strconv.FormatInt(file.size, 10))
		return web.WriteFile(w, j.fileName(file), file.contentType, func(w io.Writer) error { _, err := io.Copy(w, in); return err })
	}, nil
}

func (j *job) fileName(f *file) string {
	name := map[Format]string{ownTracks: "owntracks-export", gpx: "geopulse-gpx-export", debug: "geopulse-debug"}[j.Format]
	if name == "" {
		name = "geopulse-export"
	}
	return fmt.Sprintf("%s-%s-%d%s", name, j.userID.String()[:8], j.createdAt.Unix(), f.extension)
}

// Download the CSV import template
//
// Returns an example CSV file with the columns the CSV import accepts.
//
//openapi:answer CSV import template
func (h handler) template(*http.Request, uuid.UUID, web.None) (web.Raw, error) {
	return func(w http.ResponseWriter) error {
		return web.WriteFile(w, "geopulse-gps-import-template.csv", "text/csv; charset=utf-8", func(w io.Writer) error {
			_, err := io.Copy(w, strings.NewReader(`timestamp,latitude,longitude,accuracy,velocity,altitude,battery,device_id,source_type
2024-01-15T10:30:00Z,37.7749,-122.4194,10.5,5.2,100.0,85.0,device123,CSV
2024-01-15T10:35:00Z,37.7750,-122.4195,8.3,12.8,105.2,84.8,,CSV
2024-01-15T10:40:00Z,37.7751,-122.4196,,15.5,,,device789,GPX
`))
			return err
		})
	}, nil
}

// Download a trip as GPX
//
// Returns the GPS track of a single timeline trip as a GPX file.
//
//openapi:answer Trip exported as GPX
func (h handler) trip(r *http.Request, userID uuid.UUID, q tripID) (web.Raw, error) {
	file, err := h.Trip(r.Context(), userID, q.ID)
	return one("trip", q.ID, file), err
}

// Download a stay as GPX
//
// Returns the GPS points of a single timeline stay as a GPX file.
//
//openapi:answer Stay exported as GPX
func (h handler) stay(r *http.Request, userID uuid.UUID, q stayID) (web.Raw, error) {
	file, err := h.Stay(r.Context(), userID, q.ID)
	return one("stay", q.ID, file), err
}

func one(kind string, id int64, file []byte) web.Raw {
	return func(w http.ResponseWriter) error {
		return web.WriteFile(w, fmt.Sprintf("%s-%d-%d.gpx", kind, id, time.Now().Unix()), "application/gpx+xml", func(w io.Writer) error { _, err := w.Write(file); return err })
	}
}
